package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const privateCandidatePlanFile = "private-candidate-plan.json"
const privateCandidateMediaFile = "candidate-not-for-delivery.mp4"
const privateCandidateRenderFile = "private-candidate-render.json"

type privateCandidatePlan struct {
	Schema   string       `json:"schema"`
	Source   string       `json:"original_source_sha256"`
	Pin      string       `json:"frozen_release_sha256"`
	Selector string       `json:"selection"`
	Plan     artifact.Ref `json:"editing_plan"`
	Rule     artifact.Ref `json:"resolved_rule"`
	Caption  artifact.Ref `json:"original_caption_review"`
	Rough    artifact.Ref `json:"roughcut_review"`
	Audio    string       `json:"bgm_approval_sha256,omitempty"`
}

type privateCandidateRender struct {
	Schema   string       `json:"schema"`
	PlanSHA  string       `json:"plan_checkpoint_sha256"`
	Render   artifact.Ref `json:"structural_render_evidence"`
	VideoSHA string       `json:"candidate_sha256"`
	Frames   int64        `json:"candidate_frames_30fps"`
}

func newPrivateCandidatePlan(ctx context.Context, plan artifact.Ref, r localVideoRun, music *backgroundMusic) (privateCandidatePlan, error) {
	state := runtimeRelease(ctx)
	if state == nil || !canonicalEditorialHash(r.SourceSHA256) || r.TemplateRule == nil ||
		r.ASRReviewStatus != "source_words_reviewed" || r.ASRReview == nil || r.RoughReview == nil {
		return privateCandidatePlan{}, errors.New("private candidate requires the same immutable template, original caption review, and verified roughcut as production")
	}
	c := privateCandidatePlan{Schema: "agentfactory.private-candidate-plan/v1", Source: r.SourceSHA256, Pin: state.pin, Selector: state.active.entry.Selector,
		Plan: plan, Rule: *r.TemplateRule, Caption: *r.ASRReview, Rough: *r.RoughReview}
	if music != nil {
		c.Audio = music.Pin
	}
	return c, nil
}

func verifyPrivateCandidatePlan(ctx context.Context, store artifact.Store, c privateCandidatePlan, mediaRoots []string) (hfPlanRecord, error) {
	var empty hfPlanRecord
	f := runtimeRelease(ctx)
	if f == nil || c.Schema != "agentfactory.private-candidate-plan/v1" || c.Pin != f.pin || c.Selector != f.active.entry.Selector || !canonicalEditorialHash(c.Source) {
		return empty, errors.New("private checkpoint does not match the trusted frozen selection")
	}
	for _, ref := range []artifact.Ref{c.Caption, c.Rough} {
		if _, err := readProductionBlob(ctx, store, ref, maxArtifact); err != nil {
			return empty, errors.New("private checkpoint is missing independently verified source and caption bytes")
		}
	}
	record, err := artifact.ReadJSON[hfPlanRecord](ctx, store, c.Plan, maxArtifact)
	if err != nil || record.Media == nil || record.TemplateRule == nil || *record.TemplateRule != c.Rule ||
		record.DirectorPolicy != audienceSkillStoryboardPolicy || record.ParagraphEvidence == nil ||
		record.AssetLock == nil || record.SceneEvidence == nil || record.Plan.SceneProgram == nil {
		return empty, errors.New("private checkpoint lacks a real, fully locked source-bound director plan")
	}
	rule, err := readRuleResolution(ctx, store, c.Rule)
	if err != nil || rule.FrozenRelease != c.Pin || rule.Selection.Digest != f.active.rule.Digest {
		return empty, errors.New("saved storyboard belongs to a different template digest")
	}
	export, path, _, _, err := loadCompositionMediaFromRoots(ctx, store, mediaRoots, *record.Media)
	if err != nil {
		return empty, err
	}
	plan, _, err := loadCutDecisionInputs(ctx, store, export.Plan, export.Approval)
	if err != nil || plan.Source.SHA256 != c.Source || validateSourceCaptionEvidence(ctx, store, c.Caption, plan) != nil {
		return empty, errors.New("private checkpoint caption or original source does not match the roughcut")
	}
	var rough struct {
		Schema     string       `json:"schema_version"`
		Media      artifact.Ref `json:"media"`
		Transcript artifact.Ref `json:"transcript"`
		Passed     bool         `json:"passed"`
	}
	if err := artifactReadSubset(ctx, store, c.Rough, &rough); err != nil || !rough.Passed ||
		rough.Schema != "agentfactory.roughcut-composition-verification/v1" || rough.Media != *record.Media || rough.Transcript != record.Transcript {
		return empty, errors.New("private checkpoint lacks the exact passing roughcut audio verification")
	}
	if err := verifyHFPlanForRender(ctx, store, record, path); err != nil {
		return empty, err
	}
	return record, nil
}

func registeredProductionRenderer(handlers []productionHandler) productionHandler {
	for _, h := range handlers {
		if h.Descriptor.Domain == "video" && h.Descriptor.ID == "hyperframes_render" {
			return h
		}
	}
	return productionHandler{}
}

func runRegisteredProductionRender(ctx context.Context, renderer productionHandler, plan artifact.Ref) (artifact.Ref, error) {
	if renderer.Execute == nil {
		return artifact.Ref{}, errors.New("trusted HyperFrames capability unavailable")
	}
	p, _ := json.Marshal(plan)
	out, err := renderer.Execute(ctx, productionValues{"editing_plan": p})
	if err != nil {
		return artifact.Ref{}, err
	}
	return capabilityRef(out, "render")
}

func renderPrivateCandidate(ctx context.Context, store artifact.Store, res productionResources, handlers []productionHandler, c privateCandidatePlan, planSHA string) (privateCandidateRender, error) {
	var empty privateCandidateRender
	record, err := verifyPrivateCandidatePlan(ctx, store, c, res.mediaRoots())
	if err != nil {
		return empty, err
	}
	var audio string
	if res.BGM != nil {
		audio = res.BGM.Pin
	}
	if audio != c.Audio {
		return empty, errors.New("private resume requires the exact recorded BGM approval")
	}
	ref, err := runRegisteredProductionRender(ctx, registeredProductionRenderer(handlers), c.Plan)
	if err != nil {
		return empty, err
	}
	if res.BGM != nil {
		ref, err = attachBGMMix(ctx, store, res, ref)
		if err != nil {
			return empty, err
		}
	}
	r, err := artifact.ReadJSON[hfRenderRecord](ctx, store, ref, maxArtifact)
	if err != nil || r.Receipt.Status != "rendered_structural_checks_passed" {
		return empty, errors.New("private result has no structurally verified real media")
	}
	if err := verifyHFOutputBinding(ctx, store, c.Plan, record, r); err != nil {
		return empty, err
	}
	path, err := containedMediaPath(res.renderRoot(), filepath.Join(filepath.FromSlash(r.Directory), "final.mp4"))
	if err != nil {
		return empty, err
	}
	result := privateCandidateRender{Schema: "agentfactory.private-candidate-render/v1", PlanSHA: planSHA,
		Render: ref, VideoSHA: r.Receipt.VideoSHA256, Frames: r.Receipt.VideoFrames}
	if err := archivePrivateCandidateMedia(ctx, res.OutputRoot, path, result); err != nil {
		return empty, err
	}
	return result, nil
}

func archivePrivateCandidateMedia(ctx context.Context, root, path string, r privateCandidateRender) error {
	if _, err := fullPhoneDecode(ctx, path, r.VideoSHA, r.Frames); err != nil {
		return err
	}
	if err := writeDecision(filepath.Join(root, privateCandidateRenderFile), r); err != nil {
		return err
	}
	return copyAcceptedVideoVerified(path, filepath.Join(root, privateCandidateMediaFile), r.VideoSHA)
}

func runPrivateCandidateResume(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("video-private-candidate-resume", flag.ContinueOnError)
	bgm := addBGMFlags(fs)
	prior := fs.String("prior", "", "private run directory containing the complete pinned storyboard checkpoint")
	check := fs.String("checkpoint-sha256", "", "exact announced checkpoint digest")
	renderRun := fs.String("render-run", "", "existing private structurally verified render directory (no re-encoding)")
	renderPin := fs.String("render-checkpoint-sha256", "", "exact checkpoint of the existing private render")
	root := fs.String("output", "", "new private output directory")
	ruleDB := fs.String("template-rule-db", "", "original frozen SQLite release")
	projectDB := fs.String("project-db", "", "original authoritative target YAML project SQLite, if applicable")
	cas := fs.String("artifacts", "", "original private CAS")
	hf := fs.String("hf-executable", "", "absolute local HyperFrames runtime")
	entry := fs.String("hf-entry", "", "absolute HyperFrames entry")
	openingSample := fs.String("opening-sample", "", "independently approved opening exhibit YAML; render a non-release five-second prefix only")
	openingPin := fs.String("opening-sample-sha256", "", "exact opening exhibit YAML digest")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || !filepath.IsAbs(*prior) || !filepath.IsAbs(*root) ||
		(*renderRun == "" && (!filepath.IsAbs(*hf) || !filepath.IsAbs(*entry) || *renderPin != "")) ||
		(*renderRun != "" && (!filepath.IsAbs(*renderRun) || !canonicalEditorialHash(*renderPin))) || *cas == "" || *ruleDB == "" || !canonicalEditorialHash(*check) || !isolatedReviewNetwork() {
		return errors.New("private resume requires an isolated runtime, pinned private checkpoint, exact frozen SQLite and fresh absolute output")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Minute)
	defer cancel()
	c, err := readPrivateCandidatePlan(*prior, *check)
	if err != nil {
		return err
	}
	ctx, err = bindFrozenTemplate(ctx, *ruleDB, c.Pin, c.Selector)
	if err != nil {
		return err
	}
	ctx, err = bindPrivateProjectDB(ctx, *ruleDB, *projectDB)
	if err != nil {
		return err
	}
	store, err := artifact.NewFilesystem(*cas, maxArtifact)
	if err != nil {
		return err
	}
	roots, err := videoResumeMediaRoots(*prior)
	if err != nil {
		return err
	}
	music, err := bgm.load()
	if err != nil {
		return err
	}
	if err := os.Mkdir(*root, 0700); err != nil {
		return err
	}
	if *openingSample != "" || *openingPin != "" {
		if *renderRun != "" || music != nil || !filepath.IsAbs(*openingSample) || !canonicalEditorialHash(*openingPin) {
			return errors.New("opening sample requires the pinned private opening exhibit and cannot mix or restore a finished film")
		}
		return renderPrivateOpeningSample(ctx, store, c, roots, *openingSample, *openingPin, *root, videoingest.HyperFrames{Executable: *hf, Entry: *entry}, out)
	}
	if *renderRun != "" {
		r, err := restorePrivateCandidateMedia(ctx, store, c, *check, roots, *renderRun, *renderPin, *root)
		if err != nil {
			return err
		}
		return emitPrivateCandidate(out, r, *root)
	}
	res := productionResources{OutputRoot: *root, MediaRoots: roots, TemplateRule: &c.Rule, SourceOnlyCaptions: true,
		HFExecutable: *hf, HFEntry: *entry, BGM: music}
	r, err := renderPrivateCandidate(ctx, store, res, applicationProductionCatalog(store, res), c, *check)
	if err != nil {
		return err
	}
	return emitPrivateCandidate(out, r, *root)
}

func artifactReadSubset(ctx context.Context, store artifact.Store, ref artifact.Ref, target any) error {
	b, err := readProductionBlob(ctx, store, ref, maxArtifact)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, target)
}

func bindPrivateProjectDB(ctx context.Context, rule, project string) (context.Context, error) {
	if project == "" {
		return ctx, nil
	}
	dst, err := separateProjectDB(rule, project)
	if err != nil {
		return ctx, err
	}
	return videoProjectContext(ctx, dst), nil
}

func readPrivateCandidatePlan(prior, sha string) (privateCandidatePlan, error) {
	path := filepath.Join(prior, privateCandidatePlanFile)
	raw, err := readVideoResumeFile(path)
	var c privateCandidatePlan
	if err != nil || digest(raw) != sha || decodeDecision(raw, &c) != nil {
		return c, errors.New("private storyboard checkpoint digest or contents do not match")
	}
	return c, nil
}

func emitPrivateCandidate(out io.Writer, r privateCandidateRender, root string) error {
	raw, err := readVideoResumeFile(filepath.Join(root, privateCandidateRenderFile))
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(map[string]any{"status": "private_candidate_not_for_delivery",
		"candidate": filepath.Join(root, privateCandidateMediaFile), "candidate_sha256": r.VideoSHA, "frames": r.Frames,
		"candidate_plan_checkpoint_sha256": r.PlanSHA, "private_render_checkpoint_sha256": digest(raw), "release_receipt": false})
}

func savePrivateCandidatePlan(root string, c privateCandidatePlan) (string, error) {
	path := filepath.Join(root, privateCandidatePlanFile)
	if err := writeDecision(path, c); err != nil {
		return "", err
	}
	raw, err := readVideoResumeFile(path)
	if err != nil {
		return "", err
	}
	sha := digest(raw)
	fmt.Fprintln(os.Stderr, "Private storyboard checkpoint:", sha)
	return sha, nil
}

type privateCandidateStart struct {
	Schema    string `json:"schema"`
	Source    string `json:"source_sha256"`
	Pin       string `json:"release_sha256"`
	Selection string `json:"selection"`
}

func rememberPrivateCandidateStart(root, prior string, state privateCandidateStart) (bool, error) {
	const file = "private-candidate-scope.json"
	continued := false
	if prior != "" {
		raw, err := readVideoResumeFile(filepath.Join(prior, file))
		if err == nil {
			var before privateCandidateStart
			if decodeDecision(raw, &before) != nil || before != state {
				return false, errors.New("private recovery changed the original template or source")
			}
			continued = true
		} else if !os.IsNotExist(err) {
			return false, err
		}
	}
	return continued, writeDecision(filepath.Join(root, file), state)
}

func restorePrivateCandidateMedia(ctx context.Context, store artifact.Store, c privateCandidatePlan, planPin string, roots []string, previous, renderPin, output string) (privateCandidateRender, error) {
	var empty privateCandidateRender
	raw, err := readVideoResumeFile(filepath.Join(previous, privateCandidateRenderFile))
	var r privateCandidateRender
	if err != nil || digest(raw) != renderPin || decodeDecision(raw, &r) != nil || r.Schema != "agentfactory.private-candidate-render/v1" ||
		r.PlanSHA != planPin || !canonicalEditorialHash(r.VideoSHA) || r.Frames <= 0 {
		return empty, errors.New("private render checkpoint changed")
	}
	record, err := verifyPrivateCandidatePlan(ctx, store, c, roots)
	if err != nil {
		return empty, err
	}
	receipt, err := artifact.ReadJSON[hfRenderRecord](ctx, store, r.Render, maxArtifact)
	if err != nil || receipt.Plan != c.Plan || receipt.Receipt.VideoSHA256 != r.VideoSHA ||
		receipt.Receipt.VideoFrames != r.Frames || receipt.Receipt.Status != "rendered_structural_checks_passed" {
		return empty, errors.New("saved private render differs from the actual production receipt")
	}
	if c.Audio != "" && (receipt.Receipt.Music == nil || receipt.Receipt.Music.ApprovalSHA != c.Audio ||
		!receipt.Receipt.Music.Validate(r.VideoSHA, r.Frames)) {
		return empty, errors.New("saved private render lost the approved music node")
	}
	if err := verifyHFOutputBinding(ctx, store, c.Plan, record, receipt); err != nil {
		return empty, err
	}
	path, err := containedMediaPath(previous, privateCandidateMediaFile)
	if err != nil {
		path, err = containedMediaPath(previous, filepath.Join(filepath.FromSlash(receipt.Directory), "final.mp4"))
		if err != nil {
			return empty, err
		}
	}
	if err := archivePrivateCandidateMedia(ctx, output, path, r); err != nil {
		return empty, err
	}
	return r, nil
}
