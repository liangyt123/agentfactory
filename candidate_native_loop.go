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
	"strings"
	"time"

	"github.com/liangyt123/agentfactory/internal/frameproof"
	"github.com/liangyt123/agentfactory/internal/strictyaml"
	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func candidateAt(t narrativeTarget, i int) narrativePresentationCue {
	return narrativePresentationCue{Cue: i, Quote: t.Cues[i].Text}
}

// A topic/source identity approval is not a storyboard. Never fabricate it.
// Camera times come from approved speech, not reference seconds or a receipt supplied as a target shot list.
func deriveCandidateOpening(t narrativeTarget, r narrativeClassifierResult) (narrativeTarget, narrativeAnnotations, error) {
	var a narrativeAnnotations
	if t.Presentation != nil {
		return t, a, errors.New("manual_storyboard: target must not specify presentation cues")
	}
	_, ix, e := classifyNarrative(t)
	if e != nil {
		return t, a, e
	}
	a, e = bindNarrativeRoles(t, ix, r)
	if e != nil {
		return t, a, e
	}
	if r.Status != "identified" {
		return t, a, fmt.Errorf("semantic_no_match [0,%d)", t.Frames)
	}
	var report, pivot, foreground int = -1, -1, -1
	for _, role := range r.Roles {
		switch role.Role {
		case "reported_claim":
			report = ix[role.Cue].Cue
		case "reframe":
			pivot = ix[role.Cue].Cue
			if entry, ok := ix[role.Preparation]; ok {
				foreground = entry.Cue
			}
		}
	}
	if report < 1 || foreground <= report || foreground >= pivot || pivot+1 >= len(t.Cues) {
		return t, a, fmt.Errorf("unsupported_narrative_sequence [0,%d): need grounded setup, report, preparation, pivot and release", t.Frames)
	}
	if t.SubjectContinuity == nil {
		return t, a, fmt.Errorf("source_identity_evidence_missing [%d,%d): upstream did not bind the neutral subject across these cues", t.Cues[report].StartFrame, t.Cues[pivot].EndFrame)
	}
	t.Presentation = &narrativePresentationRequest{Schema: narrativePresentationSchema, Intro: candidateAt(t, report-1), Foreground: candidateAt(t, foreground), Pivot: candidateAt(t, pivot), Release: candidateAt(t, pivot+1)}
	a.TargetSHA256, e = narrativeTargetDigest(t)
	return t, a, e
}

func candidateOutput(path string, v any) error {
	b, e := strictyaml.Encode(v)
	if e != nil {
		return e
	}
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_EXCL|os.O_CREATE, 0600)
	if e != nil {
		return e
	}
	_, e = f.Write(b)
	return errors.Join(e, f.Close())
}

// Reuse the actual native opening compiler and registered frame checker. The model may
// choose roles but cannot see, create or relax the independent frame acceptance contract.
func runCandidateLoop(args []string, w io.Writer) (runErr error) {
	f := flag.NewFlagSet("template-candidate-loop", flag.ContinueOnError)
	ref := f.String("reference", "", "registered private reference MP4")
	speech := f.String("reference-speech", "", "source-bound ASR receipt from the original reference, once")
	speechPin := f.String("reference-speech-sha256", "", "frozen receipt file SHA256")
	src := f.String("source", "", "normalized new narration MP4")
	target := f.String("target", "", "approved cue/asset inventory, no storyboard")
	targetPin := f.String("target-sha256", "", "independent normalized cue inventory digest")
	sourcePin := f.String("source-sha256", "", "approved source digest")
	rulePin := f.String("rule-sha256", "", "frozen rule digest")
	db := f.String("template-rule-db", "", "registered SQLite")
	sel := f.String("template-rule", "", "exact template version")
	cas := f.String("artifacts", "", "private CAS")
	proof := f.String("frame-spec", "", "independent pre-generation YAML")
	pin := f.String("frame-spec-sha256", "", "predeclared acceptance digest")
	bridge := f.String("decision-bridge", "", "authorized automatic external text decision bridge, never manual response")
	out := f.String("output", "", "new private candidate directory")
	exe := f.String("hf-executable", "", "trusted HyperFrames executable")
	entry := f.String("hf-entry", "", "trusted HyperFrames entry")
	if e := f.Parse(args); e != nil {
		return e
	}
	if f.NArg() != 0 || *bridge == "" || *sel == "" || !filepath.IsAbs(*out) || !filepath.IsAbs(*exe) || !filepath.IsAbs(*entry) {
		return errors.New("candidate requires automatic bridge, exact template, native renderer and absolute new output")
	}
	lock, e := frameproof.Lock(*proof, *pin, *sourcePin, *rulePin)
	if e != nil {
		return fmt.Errorf("unfrozen_frame_contract: %w", e)
	}
	var t narrativeTarget
	if e = readNarrativeFile(*target, 2<<20, &t); e != nil {
		return e
	}
	h, e := narrativeTargetDigest(t)
	if e != nil || h != *targetPin || verifyNarrativeTarget(t) != nil || t.Presentation != nil || t.Frames > 750 {
		return errors.New("requires pinned opening cue inventory, no hand-authored storyboard, at most 750 frames")
	}
	ctx, c := context.WithTimeout(context.Background(), 12*time.Minute)
	defer c()
	id, n, e := videoingest.InspectEditingSource(ctx, *src, videoingest.FFmpegToolchain{})
	if e != nil || id.SHA256 != *sourcePin || n != t.Frames {
		return fmt.Errorf("source_clock_mismatch [0,%d)", t.Frames)
	}
	store, e := artifact.NewFilesystem(*cas, maxArtifact)
	if e != nil {
		return e
	}
	_, rule, e := resolveTemplateRuleProduction(ctx, store, *db, *sel)
	if e != nil {
		return e
	}
	s := rule.Selection
	if s.Digest != *rulePin || s.TemplateSHA256 == id.SHA256 || s.Rule.Narrative == nil || s.Rule.Narrative.Policy != templaterules.NarrativeFusedOpening {
		return fmt.Errorf("unregistered_reference_grammar [0,%d)", n)
	}
	if e = os.Mkdir(*out, 0700); e != nil {
		return e
	}
	stage := "reference_observation"
	defer func() {
		if runErr != nil {
			e := candidateOutput(filepath.Join(*out, "blocked.yaml"), map[string]any{"stage": stage, "detail": runErr.Error(), "target_frame_scope": []int64{0, n}, "status": "blocked", "publish": false})
			if e != nil {
				runErr = errors.Join(runErr, e)
			}
		}
	}()
	obs, e := observeCandidate(ctx, *ref, s.TemplateSHA256, 3600)
	if e != nil {
		return e
	}
	if e = attachCandidateSpeech(ctx, *ref, *speech, *speechPin, &obs); e != nil {
		return fmt.Errorf("reference_utterance_evidence [0,%d): %w", obs.Frames, e)
	}
	if e = candidateOutput(filepath.Join(*out, "reference.yaml"), obs); e != nil {
		return e
	}
	if len(obs.Edges) == 0 {
		return fmt.Errorf("missing_visual_change [0,%d) on reference clock", obs.Frames)
	}
	stage = "semantic_match"
	req, ix, e := classifyNarrative(t)
	if e != nil {
		return e
	}
	// Target timings and test specimens are withheld. Reference times support
	// source-bound citations and must never be copied onto the target clock.
	modelData, e := json.Marshal(map[string]any{"target_cues": req.Prompt.Cues, "reference_discourse_grammar": s.Rule.Narrative.Steps, "reference_utterances_with_measured_changes": obs.Cues})
	if e != nil {
		return e
	}
	p, e := newDecisionProvider("external", 90*time.Second)
	if e != nil {
		return e
	}
	rawCfg, e := readDecision(*bridge)
	if e != nil {
		return fmt.Errorf("automatic_provider_unavailable [0,%d): %w", n, e)
	}
	var transport struct{ Transport, Revision string }
	if e = json.Unmarshal(rawCfg, &transport); e != nil {
		return e
	}
	if transport.Transport != "acp" || strings.Contains(strings.ToLower(transport.Revision), "handoff") {
		return fmt.Errorf("automatic_provider_unavailable [0,%d): candidate requires a configured direct ACP text provider, not a file handoff", n)
	}
	closeBridge, e := connectDecisionBridge(ctx, *bridge, p)
	if e != nil {
		return fmt.Errorf("automatic_provider_unavailable [0,%d): %w", n, e)
	}
	defer closeBridge()
	if e = p.bind(*out); e != nil {
		return e
	}
	prompt := req.Prompt.Instruction + " Find the same discourse relation in an actual pair of reference utterances, not shared nouns. Source times and measured pixel events are evidence, not target timing. For identified, return {target:{status,roles},reference:{reported_claim:{id,quote},reframe:{id,quote},measured_peak_frame:<listed peak inside either cited utterance>}}. Each quote must exactly match the complete original utterance. The target reframe must cite a distinct preparation between report and pivot. If unsupported return {target:{status:no_match,roles:[]}} only. Keep the external response envelope and use exact request_sha256. " + string(modelData)
	var provider externalDecisionReceipt
	paired, e := externalMediaDecisionWithReceipt(ctx, p, "candidate-opening-match", prompt, nil, func(r candidatePairedResult) error {
		if e := validateCandidatePair(r, obs); e != nil {
			return e
		}
		_, e := bindNarrativeRoles(t, ix, r.Target)
		return e
	}, &provider)
	classified := paired.Target
	if e != nil {
		return e
	}
	if e = candidateOutput(filepath.Join(*out, "match.yaml"), map[string]any{"provider_receipt": provider, "result": paired, "reference_sha256": s.TemplateSHA256, "target_sha256": h, "rule_sha256": s.Digest}); e != nil {
		return e
	}
	stage = "director"
	authored, roles, e := deriveCandidateOpening(t, classified)
	if e != nil {
		return e
	}
	exists := func(x narrativeTargetAsset) bool {
		b, e := readProductionBlob(ctx, store, narrativeArtifact(x.Evidence), 24<<20)
		return e == nil && digest(b) == x.Evidence.SHA256
	}
	plan, e := compileNarrativePlan(authored, roles, s, exists, true)
	if e != nil {
		var missing *narrativeAssetBlocked
		if errors.As(e, &missing) && missing.Cue >= 0 && missing.Cue < len(t.Cues) {
			q := t.Cues[missing.Cue]
			return fmt.Errorf("%w [%d,%d)", e, q.StartFrame, q.EndFrame)
		}
		return e
	}
	plan.Classification = "automatic-bridge-with-validated-source-clock"
	plan.AutoStatus = classified.Status
	plan.AutoRequestSHA256 = provider.RequestSHA256
	if e = candidateOutput(filepath.Join(*out, "director.yaml"), plan); e != nil {
		return e
	}
	if plan.Presentation == nil || plan.Presentation.Status != "identified" || len(plan.Presentation.Events) != 4 {
		return fmt.Errorf("unproven_native_presentation [0,%d): %v", n, plan.Presentation)
	}
	stage = "native_render"
	ev := plan.Presentation.Events
	var image []byte
	for _, x := range t.Assets {
		if x.ID == ev[0].BackgroundAsset && x.Evidence.SHA256 == ev[0].BackgroundSHA {
			image, e = readProductionBlob(ctx, store, narrativeArtifact(x.Evidence), 24<<20)
			if e != nil {
				return e
			}
			break
		}
	}
	native := videoingest.EditingPlan{SchemaVersion: videoingest.EditingPlanSchema, SourceSHA256: id.SHA256, SourceDurationMS: id.DurationMS, Frames: n, FPS: 30, Width: 720, Height: 1280, Layout: "full", Captions: t.Cues, OpeningBackdrop: &videoingest.OpeningBackdrop{Intro: ev[0].Frame, Foreground: ev[1].Frame, Pivot: ev[2].Frame, Release: ev[3].Frame, ImageSHA256: ev[0].BackgroundSHA, Image: image}}
	if e = native.Validate(); e != nil {
		return e
	}
	renderDir := filepath.Join(*out, "render")
	render, e := videoingest.RenderHyperFrames(ctx, videoingest.HyperFrames{Executable: *exe, Entry: *entry}, videoingest.FFmpegToolchain{}, native, *src, renderDir)
	if e != nil {
		return e
	}
	stage = "frame_verification"
	v, e := proveDelivery(ctx, lock, filepath.Join(renderDir, "final.mp4"), render.VideoSHA256)
	summary := map[string]any{"scope": "private candidate; technical frame evidence, not aesthetic acceptance or promotion", "publish": false, "source_sha256": id.SHA256, "rule_sha256": s.Digest, "frame_contract_sha256": lock.Digest(), "native_render": render, "verification": v}
	if writeErr := candidateOutput(filepath.Join(*out, "verification.yaml"), summary); writeErr != nil {
		return errors.Join(e, writeErr)
	}
	if e != nil {
		return e
	}
	return json.NewEncoder(w).Encode(summary)
}
