package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const continuityTrialEffect = templaterules.DetailIndependentEmphasis

type continuityTrialReceipt struct {
	Schema             string                         `json:"schema"`
	Scope              string                         `json:"scope"`
	OriginalPlan       artifact.Ref                   `json:"original_verified_plan"`
	OriginalRuleSHA    string                         `json:"original_verified_rule_sha256"`
	TrialRule          string                         `json:"trial_rule"`
	TrialRuleSHA       string                         `json:"trial_rule_sha256"`
	ContinuityEnabled  bool                           `json:"caption_independent_emphasis"`
	CaptionsSHA        string                         `json:"captions_sha256"`
	AssetsSHA          string                         `json:"asset_placements_sha256"`
	RenderedProgramSHA string                         `json:"rendered_program_sha256"`
	Windows            []continuityTrialWindow        `json:"windows"`
	ReferenceLayout    *chapterLayoutRequirement      `json:"verified_chapter_layout,omitempty"`
	Chapter            *chapterDirectorReceipt        `json:"chapter_director,omitempty"`
	Render             videoingest.HyperFramesReceipt `json:"render"`
}

type continuityTrialWindow struct {
	Family      string `json:"family"`
	Asset       int    `json:"asset_index"`
	AssetSHA    string `json:"asset_sha256"`
	Start       int64  `json:"start_frame"`
	CaptionEnd  int64  `json:"caption_end_exclusive"`
	RenderedEnd int64  `json:"rendered_end_exclusive"`
}

func runTemplateContinuityTrialRender(args []string) error {
	fs := flag.NewFlagSet("template-continuity-trial-render", flag.ContinueOnError)
	from := fs.String("from", "", "immutable original accepted editing-plan reference")
	source := fs.String("source", "", "exact already-verified normalized target roughcut")
	cas := fs.String("artifacts", "", "original private plan and evidence artifact store")
	out := fs.String("output", "", "new private candidate-only output directory")
	db := fs.String("template-rule-db", "", "SQLite trial rule database")
	selector := fs.String("template-rule", "", "exact name@version of the trial rule")
	ruleSHA := fs.String("template-rule-sha256", "", "independently pinned trial rule digest")
	exe := fs.String("hf-executable", "", "absolute trusted Node or HyperFrames executable")
	entry := fs.String("hf-entry", "", "absolute pinned HyperFrames entry")
	docPath := fs.String("chapter-document-assets", "", "trusted manifest of source-bound square derivatives for a presenter-free chapter")
	layoutPath := fs.String("chapter-reference-layout", "", "optional trusted measured layout contract; reject unsupported geometry before planning")
	chapterDir := fs.String("chapter-decisions", "", "new private decision directory for one optional integrated director paragraph pass")
	execute := fs.Bool("execute", false, "authorize local candidate-only rendering")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 || !*execute || !canonicalEditorialHash(*ruleSHA) {
		return errors.New("continuity trial requires explicit local execution and a pinned rule digest")
	}
	for _, p := range []string{*from, *source, *cas, *out, *db, *exe, *entry} {
		if !filepath.IsAbs(p) {
			return errors.New("continuity trial paths must be absolute")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	sel, err := templaterules.Parse(*selector)
	if err != nil {
		return err
	}
	trial, err := templaterules.Resolve(ctx, *db, sel)
	if err != nil {
		return err
	}
	if err := trial.Verify(); err != nil || trial.Digest != *ruleSHA {
		return errors.New("continuity trial rule does not match the pinned digest")
	}
	ref, err := parseRecipeArtifactRef(*from)
	if err != nil {
		return err
	}
	store, err := artifact.NewFilesystem(*cas, maxArtifact)
	if err != nil {
		return err
	}
	r, err := artifact.ReadJSON[hfPlanRecord](ctx, store, *ref, maxArtifact)
	if err != nil {
		return fmt.Errorf("read original accepted plan: %w", err)
	}
	if r.SchemaVersion != "agentfactory.hyperframes-plan/v1" || r.TemplateRule == nil || r.AssetEvidence == nil || r.SceneEvidence == nil || r.ReplicaApproval != nil || r.Plan.SceneProgram == nil {
		return errors.New("continuity trial requires a source-bound private fixed-rule plan")
	}
	if r.Media != nil {
		// Production checkpoints wrap the normalized oral source in a
		// verified roughcut media descriptor. Keep that lineage intact;
		// do not treat an arbitrary composition source as direct input.
		_, approved, _, err := loadCompositionMedia(ctx, store, filepath.Dir(*from), *r.Media)
		if err != nil || approved != *source {
			return errors.New("trial source differs from the verified roughcut export")
		}
	}
	binding, err := verifyAndBindHFPlanForRender(ctx, store, r, *source)
	if err != nil {
		return fmt.Errorf("verify exact reviewed plan: %w", err)
	}
	base, err := readRuleResolution(ctx, store, *r.TemplateRule)
	if err != nil {
		return err
	}
	if err := verifyContinuityTrialProjection(ctx, store, base.Selection, trial); err != nil {
		return err
	}
	on, err := continuityTrialActivation(base.Selection.Rule, trial.Rule)
	if err != nil {
		return err
	}
	windows, err := continuityTrialApprovedWindows(ctx, store, r, base.Selection.Digest)
	if err != nil {
		return err
	}
	p, intervals, err := projectContinuityTrial(r.Plan, windows, on)
	if err != nil {
		return err
	}
	var signedLayout *chapterLayoutRequirement
	var documents map[int]chapterDocumentVariant
	if *docPath != "" {
		if *layoutPath == "" || !filepath.IsAbs(*docPath) {
			return errors.New("chapter documents require an absolute manifest and a reference layout contract")
		}
		documents, err = readChapterDocumentVariants(*docPath, p, windows)
		if err != nil {
			return err
		}
	}
	if *layoutPath != "" {
		if *chapterDir == "" || !filepath.IsAbs(*layoutPath) {
			return errors.New("reference layout requires an integrated director paragraph pass and an absolute contract path")
		}
		var v chapterLayoutRequirement
		if err := readNarrativeFile(*layoutPath, 8<<10, &v); err != nil {
			return err
		}
		if len(documents) > 0 && v.PresenterVisibility != "hidden" {
			return errors.New("document derivatives require an explicit presenter-free reference")
		}
		if err := verifyChapterLayoutWithDocuments(v, trial.Digest, len(documents) > 0); err != nil {
			return err
		}
		signedLayout = &v
	}
	var chapter *chapterDirectorReceipt
	if *chapterDir != "" {
		if !on || !filepath.IsAbs(*chapterDir) {
			return errors.New("paragraph pass requires a new absolute decision directory and a verified continuity rule")
		}
		library, err := directorAssetSubjects(ctx, store, r)
		if err != nil {
			return err
		}
		p, chapter, err = runChapterDirector(ctx, *chapterDir, p, windows, library, signedLayout, documents)
		if err != nil {
			return err
		}
		for i, rng := range p.PrivateImageRanges {
			intervals[i].RenderedEnd = rng.End
		}
	}
	if err := p.Validate(); err != nil {
		return fmt.Errorf("validate trial projection: %w", err)
	}
	result := continuityTrialReceipt{
		Schema: "agentfactory.continuity-trial-render/v1", Scope: "candidate-only; not publication or independent editorial acceptance",
		OriginalPlan: *ref, OriginalRuleSHA: base.Selection.Digest, TrialRule: sel.String(), TrialRuleSHA: trial.Digest,
		ContinuityEnabled: on, Chapter: chapter, ReferenceLayout: signedLayout, CaptionsSHA: binding.CaptionsSHA, AssetsSHA: binding.AssetsSHA, Windows: intervals,
	}
	result.RenderedProgramSHA, err = renderIdentityJSON(p.SceneProgram)
	if err != nil {
		return err
	}
	result.Render, err = videoingest.RenderHyperFrames(ctx, videoingest.HyperFrames{Executable: *exe, Entry: *entry}, videoingest.FFmpegToolchain{}, p, *source, *out)
	if err != nil {
		return err
	}
	if n := result.Render.Narration; n == nil || n.Mode != "exact_aac_copy" || n.Packets < 1 || !canonicalEditorialHash(n.PCMHash) {
		return errors.New("continuity trial lacks exact source narration packet and PCM proof")
	}
	if err := writeLocalVideoJSON(filepath.Join(*out, "continuity-trial.json"), result); err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(result)
}

func continuityTrialActivation(base, trial templaterules.Rule) (bool, error) {
	for _, d := range base.Details {
		if d.Attribute == "continuity" && d.Value == continuityTrialEffect {
			return false, errors.New("continuity trial starting rule already enables the tested instruction")
		}
	}
	on := false
	projected := trial
	projected.Details = nil
	for _, d := range trial.Details {
		if d.Attribute == "continuity" && d.Value == continuityTrialEffect {
			if on || len(d.Stills) == 0 {
				return false, errors.New("ambiguous or unwitnessed continuity trial detail")
			}
			on = true
			continue
		}
		projected.Details = append(projected.Details, d)
	}
	if on {
		// This is the only allowed Unknown bookkeeping change for this arm.
		filter := func(xs []string) []string {
			var out []string
			for _, x := range xs {
				if x != "continuity" {
					out = append(out, x)
				}
			}
			return out
		}
		base.Unknown = filter(base.Unknown)
		projected.Unknown = filter(projected.Unknown)
	}
	if !sameRecipeJSON(base, projected) {
		return false, errors.New("trial changes rule fields other than the tested continuity detail")
	}
	return on, nil
}

func continuityTrialApprovedWindows(ctx context.Context, store artifact.Store, r hfPlanRecord, ruleSHA string) ([]privateCarryWindow, error) {
	e, err := artifact.ReadJSON[fineAssetEvidence](ctx, store, *r.AssetEvidence, maxArtifact)
	if err != nil || e.CarryApproval == nil || e.RevealApproval == nil || !e.SceneOnly || e.Ledger.Ranker != fineassets.SceneCaptionRanker || len(e.Acquisition) != 0 {
		return nil, errors.New("continuity trial requires the original independently approved carry and reveal evidence")
	}
	a, err := readPrivateCarryJSON[privateCarryApproval](ctx, store, *e.CarryApproval, 24<<10)
	if err != nil {
		return nil, err
	}
	lib, err := readPrivateCarryJSON[fineassets.Library](ctx, store, e.Library, maxArtifact)
	if err != nil {
		return nil, err
	}
	speech, err := readPrivateCarryJSON[videoingest.Speech](ctx, store, r.Transcript, maxArtifact)
	if err != nil {
		return nil, err
	}
	clock, err := newDirectorClock(r.Plan, speech)
	if err != nil {
		return nil, err
	}
	windows, err := compilePrivateCarry(a, r, clock, lib, ruleSHA, e.Library)
	if err != nil {
		return nil, err
	}
	mins, err := assetRevealLimits(ctx, store, r, clock)
	if err != nil {
		return nil, err
	}
	for _, w := range windows {
		if t, ok := mins[w.Asset]; !ok || t != w.Start {
			return nil, errors.New("continuity trial window lacks matching independent reveal")
		}
	}
	return windows, nil
}

func projectContinuityTrial(p videoingest.EditingPlan, ws []privateCarryWindow, on bool) (videoingest.EditingPlan, []continuityTrialWindow, error) {
	if p.SceneProgram == nil || len(ws) == 0 || len(p.PrivateImageRanges) != len(ws) {
		return p, nil, errors.New("continuity trial requires exact carried scene coverage")
	}
	next := p
	next.SceneProgram = &videoingest.SceneProgram{Scenes: append([]videoingest.Scene(nil), p.SceneProgram.Scenes...)}
	next.PrivateImageRanges = nil
	out := make([]continuityTrialWindow, 0, len(ws))
	changed := false
	j := 0
	for i, w := range ws {
		r := p.PrivateImageRanges[i]
		if r.Asset != w.Asset || r.Start != w.Start || r.End != w.End || w.BaseEnd <= w.Start || w.BaseEnd > w.End ||
			w.Asset < 1 || w.Asset > len(p.Assets) || w.AssetSHA != p.Assets[w.Asset-1].SHA ||
			videoingest.PrivateScenePhotoEnd(p, p.Assets[w.Asset-1]) != w.BaseEnd {
			return p, nil, errors.New("continuity trial differs from the original verified visual range")
		}
		for j < len(next.SceneProgram.Scenes) && next.SceneProgram.Scenes[j].StartFrame < w.Start {
			j++
		}
		if j == len(next.SceneProgram.Scenes) {
			return p, nil, errors.New("continuity trial scene is missing")
		}
		s := next.SceneProgram.Scenes[j]
		if s.StartFrame != w.Start || s.EndFrame != w.End || s.PrivatePresenterDuringVisual || !videoingest.PrivateScenePresenterClear(s) ||
			len(s.Layers) != 1 || s.Layers[0].Asset != w.Asset || s.Layers[0].Kind != "image" ||
			s.Layers[0].Delay != 0 || (s.Layers[0].End != 0 && int64(s.Layers[0].End) != w.End-w.Start) {
			return p, nil, errors.New("continuity trial could not match a host-owned source image")
		}
		e := w.End
		if w.BaseEnd < w.End {
			changed = true
			if i+1 == len(ws) || ws[i+1].Family != w.Family || ws[i+1].Start != w.End {
				return p, nil, errors.New("continuity trial extension lacks the adjacent same-family reveal")
			}
		}
		if !on && w.BaseEnd < w.End {
			e = w.BaseEnd
			s.Layers = append([]videoingest.SceneLayer(nil), s.Layers...)
			s.Layers[0].End = int(e - w.Start)
			var err error
			s, err = videoingest.BindPrivatePresenterToVisual(s)
			if err != nil {
				return p, nil, err
			}
			next.SceneProgram.Scenes[j] = s
		} else {
			next.PrivateImageRanges = append(next.PrivateImageRanges, r)
		}
		out = append(out, continuityTrialWindow{w.Family, w.Asset, w.AssetSHA, w.Start, w.BaseEnd, e})
	}
	if !changed {
		return p, nil, errors.New("no authorized extension differs between trial arms")
	}
	return next, out, nil
}
