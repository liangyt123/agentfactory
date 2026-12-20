package main

import (
	"github.com/liangyt123/agentfactory/internal/frameproof"

	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/liangyt123/agentfactory/finevisual"
	"github.com/liangyt123/agentfactory/productioncycle"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

type templateFineAttempt struct {
	Frames          *frameproof.Report   `json:"frame_observations,omitempty"`
	Plan            artifact.Ref         `json:"plan"`
	Render          artifact.Ref         `json:"render"`
	Rhythm          finevisual.Rhythm    `json:"rhythm"`
	Visual          finevisual.Report    `json:"visual"`
	Editorial       []sceneVisualVerdict `json:"editorial"`
	EditorialStatus string               `json:"editorial_status,omitempty"`
	Screen          *artifact.Ref        `json:"screen,omitempty"`
	ScreenReview    *artifact.Ref        `json:"screen_review,omitempty"`
}

const editorialNotRunObjectiveFailure = "not_run_objective_failure"

func (a templateFineAttempt) screenCases(ref finevisual.Rhythm, sceneCount int, policy templateCadencePolicy) ([]productioncycle.CaseResult, bool) {
	rhythm := policy.check(ref, a.Rhythm, a.Visual.VideoSHA)
	skipped := !rhythm.Passed || !a.Visual.Passed
	if a.Frames != nil && !a.Frames.Passed {
		skipped = true
	}
	cases := []productioncycle.CaseResult{
		rhythm,
		{ID: "sampled_visual", Passed: a.Visual.Passed},
		{ID: "editorial_av", Passed: !skipped && policy.editorialPassed(a.Editorial, sceneCount)},
	}
	if a.Frames != nil {
		cases = append(cases, productioncycle.CaseResult{ID: "locked_frame_behavior", Passed: a.Frames.Passed})
	}
	return cases, skipped
}

// Select scene batches using actual measured failed windows or pixel
// observations. Do not replace unrelated scene data or raw speech.
func templateRepairTargets(p videoingest.SceneProgram, attempt templateFineAttempt, ref finevisual.Rhythm, policy templateCadencePolicy) map[int]bool {
	out := map[int]bool{}
	mark := func(start, end int64) {
		for i, s := range p.Scenes {
			if s.StartFrame < end && s.EndFrame > start {
				out[i] = true
			}
		}
	}
	if attempt.Frames != nil {
		for _, o := range attempt.Frames.Cases {
			if !o.Passed {
				mark(int64(o.Start), int64(o.End))
			}
		}
	}
	for _, v := range attempt.Editorial {
		if v.Scene >= 0 && v.Scene < len(p.Scenes) && !v.passed() {
			out[v.Scene] = true
		}
	}
	for _, o := range attempt.Visual.Observations {
		if len(o.Issues) != 0 {
			mark(o.Frame, o.Frame+1)
		}
	}
	for _, o := range attempt.Visual.Cards {
		if len(o.Issues) != 0 {
			mark(o.Frame, o.Frame+1)
		}
	}
	if policy == cadenceGate && !finevisual.RhythmScreen(ref, attempt.Rhythm) {
		windows := append([]finevisual.RhythmWindow{}, attempt.Rhythm.Windows...)
		sort.SliceStable(windows, func(i, j int) bool { return windows[i].LowPermille > windows[j].LowPermille })
		for _, w := range windows[:min(4, len(windows))] {
			mark(int64(w.StartMS)*30/1000, (int64(w.EndMS)*30+999)/1000)
		}
	}
	return out
}

// The shared production cycle owns scheduling and repair budget. This
// adapter binds actual renders and localizes quality defects to scene data.
func runTemplateFineCycle(ctx context.Context, store artifact.Store, resources productionResources, handlers []productionHandler, initial artifact.Ref, sourceSHA string, repairs int, journal *productioncycle.Journal) (productionValues, artifact.Ref, error) {
	if resources.TemplateProfile == nil || resources.TemplateModel == nil {
		return nil, artifact.Ref{}, errors.New("template cycle requires measured reference and authorized planner")
	}
	profile, err := artifact.ReadJSON[templateReference](ctx, store, *resources.TemplateProfile, maxArtifact)
	if err != nil {
		return nil, artifact.Ref{}, err
	}
	ref := profile.Rhythm
	original, err := artifact.ReadJSON[hfPlanRecord](ctx, store, initial, maxArtifact)
	if err != nil || original.SceneEvidence == nil || original.Plan.SceneProgram == nil || original.Media == nil {
		return nil, artifact.Ref{}, errors.New("template cycle requires a source-bound initial program")
	}
	policy := templateCadenceFor(original)
	base, err := sceneBaseDigest(original)
	if err != nil {
		return nil, artifact.Ref{}, err
	}
	load := func(ctx context.Context, r artifact.Ref) (hfPlanRecord, error) {
		record, err := artifact.ReadJSON[hfPlanRecord](ctx, store, r, maxArtifact)
		if err != nil || record.SceneEvidence == nil || record.Plan.SceneProgram == nil {
			return record, errors.New("invalid template scene candidate")
		}
		actual, err := sceneBaseDigest(record)
		if err != nil || actual != base {
			return record, errors.New("scene repair changed immutable base plan")
		}
		e, err := artifact.ReadJSON[templateSceneEvidence](ctx, store, *record.SceneEvidence, maxArtifact)
		if err != nil || e.Reference != *resources.TemplateProfile || e.Base != base {
			return record, errors.New("scene repair changed reference evidence")
		}
		if !sameRecipeJSON(e.Program, *record.Plan.SceneProgram) {
			return record, errors.New("scene program differs from evidence")
		}
		return record, record.Plan.Validate()
	}
	renderer := registeredProductionRenderer(handlers)
	if renderer.Execute == nil {
		return nil, artifact.Ref{}, errors.New("trusted HyperFrames capability unavailable")
	}
	dev, err := saveJSON(ctx, store, map[string]any{"scope": "template-rhythm-and-sampled-pixels", "base": base, "reference": *resources.TemplateProfile, "cadence_policy": policy})
	if err != nil {
		return nil, artifact.Ref{}, err
	}
	hold, err := saveJSON(ctx, store, map[string]any{"scope": "same-input-render-identity", "base": base})
	if err != nil {
		return nil, artifact.Ref{}, err
	}
	attempts := map[artifact.Ref]artifact.Ref{}
	var selected productionValues
	var selectedEvidence artifact.Ref
	opt := productioncycle.Options{
		Initial: initial, MaxRepairs: repairs, PhaseTimeout: 45 * time.Minute, Journal: journal,
		Development: productioncycle.Suite{Ref: dev, CaseIDs: []string{policy.caseID(), "sampled_visual", "editorial_av"}},
		Holdout:     productioncycle.Suite{Ref: hold, CaseIDs: []string{"actual_render_identity", "editorial_holdout_av"}},
		CheckCandidate: func(ctx context.Context, r artifact.Ref) error {
			_, err := load(ctx, r)
			return err
		},
		CheckRevision: func(ctx context.Context, a, b artifact.Ref) error {
			_, err := load(ctx, b)
			return err
		},
	}
	if resources.FrameAcceptance != nil {
		opt.Development.CaseIDs = append(opt.Development.CaseIDs, "locked_frame_behavior")
	}
	var routeFailure *boundNativeRouteFailure
	opt.Verify = func(ctx context.Context, candidate, suite artifact.Ref) (productioncycle.Verification, error) {
		v := productioncycle.Verification{Candidate: candidate, Suite: suite}
		record, err := load(ctx, candidate)
		if err != nil {
			return v, err
		}
		if suite == hold {
			evidence, ok := attempts[candidate]
			if !ok {
				return v, errors.New("no actual render for candidate")
			}
			a, err := artifact.ReadJSON[templateFineAttempt](ctx, store, evidence, maxArtifact)
			if err != nil || a.Plan != candidate {
				return v, errors.New("unbound render evidence")
			}
			r, err := artifact.ReadJSON[hfRenderRecord](ctx, store, a.Render, maxArtifact)
			if err != nil || r.Plan != candidate || r.Receipt.Status != "rendered_structural_checks_passed" {
				return v, errors.New("unbound render receipt")
			}
			if err := verifyHFOutputBinding(ctx, store, candidate, record, r); err != nil {
				return v, err
			}
			path, err := containedMediaPath(resources.renderRoot(), filepath.Join(filepath.FromSlash(r.Directory), "final.mp4"))
			if err != nil {
				return v, err
			}
			identity, err := videoingest.RoughCutSource(ctx, path, videoingest.FFmpegToolchain{})
			if err != nil {
				return v, err
			}
			if l := resources.FrameAcceptance; l != nil && (a.Frames == nil || a.Frames.Contract != l.Digest() || a.Frames.Video != r.Receipt.VideoSHA256 || !a.Frames.Passed) {
				return v, errors.New("no bound prelocked frame observations")
			}
			development, _ := a.screenCases(ref, len(record.Plan.SceneProgram.Scenes), policy)
			for _, gate := range development {
				if !gate.Passed {
					return v, errors.New("independent verification lacks accepted development evidence")
				}
			}
			passed := identity.SHA256 == r.Receipt.VideoSHA256 && identity.SHA256 == a.Rhythm.SourceSHA && a.Visual.VideoSHA == identity.SHA256
			editorial, err := editorialPlanForReplay(ctx, store, record)
			if err != nil {
				return v, err
			}
			items, err := reviewTemplateScenes(ctx, store, resources.TemplateModel, profile, record.Plan, path, r.Receipt.VideoSHA256, true, editorial, policy)
			if err != nil {
				return v, err
			}
			editorialPassed := policy.editorialPassed(items, len(record.Plan.SceneProgram.Scenes))
			v.Receipt, err = saveJSON(ctx, store, templateAcceptance{Reference: *resources.TemplateProfile, Development: evidence, Candidate: candidate, VideoSHA: r.Receipt.VideoSHA256, Editorial: items})
			if err != nil {
				return v, err
			}
			v.Cases = []productioncycle.CaseResult{{ID: "actual_render_identity", Passed: passed}, {ID: "editorial_holdout_av", Passed: editorialPassed}}
			if policy == cadenceDiagnostic && passed && !editorialPassed && adjudicatedEditorialRejection(items) {
				if err := writeTemplateEditorialRejection(resources.OutputRoot, "holdout", candidate, a.Render, r.Receipt.VideoSHA256, v.Receipt); err != nil {
					return v, err
				}
			}
			if passed && editorialPassed {
				selected, err = capabilityOutput("render", a.Render)
				selectedEvidence = v.Receipt
			}
			return v, err
		}
		if suite != dev {
			return v, errors.New("unknown template evaluation suite")
		}
		var rref artifact.Ref
		prior := resources.ReviewRender
		if prior != nil && candidate == initial {
			if prior.Plan != candidate || record.ParagraphEvidence == nil || record.AssetLock == nil {
				return v, errors.New("rendered-candidate resume requires the exact initial locked editorial plan")
			}
			rref = prior.Render
		} else {
			rref, err = runRegisteredProductionRender(ctx, renderer, candidate)
			if err != nil {
				errors.As(err, &routeFailure)
				return v, err
			}
		}
		r, err := artifact.ReadJSON[hfRenderRecord](ctx, store, rref, maxArtifact)
		if err != nil || r.Plan != candidate || r.Receipt.Status != "rendered_structural_checks_passed" {
			return v, errors.New("render differs from scene candidate")
		}
		if err := verifyHFOutputBinding(ctx, store, candidate, record, r); err != nil {
			return v, err
		}
		path, err := containedMediaPath(resources.renderRoot(), filepath.Join(filepath.FromSlash(r.Directory), "final.mp4"))
		if err != nil {
			return v, err
		}
		_, source, _, _, err := loadCompositionMediaFromRoots(ctx, store, resources.mediaRoots(), *record.Media)
		if err != nil {
			return v, err
		}
		if prior != nil && candidate == initial {
			if prior.Video != r.Receipt.VideoSHA256 {
				return v, errors.New("rendered-candidate resume video differs from recorded production receipt")
			}
			rechecked, verifyErr := videoingest.RoughCutSource(ctx, path, videoingest.FFmpegToolchain{})
			if verifyErr != nil || rechecked.SHA256 != prior.Video {
				return v, errors.New("rendered-candidate resume could not verify actual MP4 identity")
			}
			if err := afterRenderEditorialHook(ctx, store, record, path, source, nil); err != nil {
				return v, err
			}
			fmt.Fprintf(os.Stderr, "Reviewing exact previously rendered candidate without re-encoding: %s\n", prior.Video)
		}
		if resources.BGM != nil {
			rref, err = attachBGMMix(ctx, store, resources, rref)
			if err != nil {
				return v, err
			}
			r, err = artifact.ReadJSON[hfRenderRecord](ctx, store, rref, maxArtifact)
			if err != nil || r.Receipt.Music == nil {
				return v, errors.New("required mixed development candidate missing")
			}
			path, err = containedMediaPath(resources.renderRoot(), filepath.Join(filepath.FromSlash(r.Directory), "final.mp4"))
			if err != nil {
				return v, err
			}
		}
		rhythm, err := finevisual.MeasureRhythm(ctx, path)
		if err != nil || rhythm.SourceSHA != r.Receipt.VideoSHA256 {
			return v, errors.New("unbound candidate rhythm evidence")
		}
		visual, err := measureFinePlan(ctx, record.Plan, source, path, r.Receipt.VideoSHA256)
		if err != nil {
			return v, err
		}
		screen, err := screenRenderedVideo(ctx, path, r.Receipt.VideoSHA256, record.Plan, visual, rhythm)
		if err != nil {
			return v, err
		}
		if record.CaptionEvidence != nil {
			captions, readErr := artifact.ReadJSON[captionDecisionEvidence](ctx, store, *record.CaptionEvidence, maxArtifact)
			if readErr != nil || captions.SourceSHA != record.Plan.SourceSHA256 || captions.Transcript != record.Transcript || len(captions.Verdicts) != len(record.Plan.Captions) {
				return v, errors.New("caption screening evidence identity mismatch")
			}
			for i, verdict := range captions.Verdicts {
				if verdict.Status != "retain" || verdict.Before != verdict.After {
					cue := record.Plan.Captions[i]
					screen.Risks = append(screen.Risks, videoRisk{max(0, cue.StartFrame*1000/int64(record.Plan.FPS)-1000), min(record.Plan.Frames*1000/int64(record.Plan.FPS), cue.EndFrame*1000/int64(record.Plan.FPS)+1000), "caption_disagreement", "Caption reconciliation changed displayed wording"})
				}
			}
		}
		if record.CaptionTextEvidence != nil {
			textEvidence, readErr := artifact.ReadJSON[captionTextEvidence](ctx, store, *record.CaptionTextEvidence, maxArtifact)
			if readErr != nil || textEvidence.Schema != "agentfactory.caption-text-evidence/v1" {
				return v, errors.New("invalid text caption screening evidence")
			}
			resolution, readErr := artifact.ReadJSON[captionResolution](ctx, store, textEvidence.Resolution, maxArtifact)
			if readErr != nil || resolution.Preflight != textEvidence.Preflight || len(resolution.Verdicts) != len(record.Plan.Captions) {
				return v, errors.New("unbound text caption screening evidence")
			}
			for i, verdict := range resolution.Verdicts {
				if verdict.Status != "retain" || verdict.Before != verdict.After {
					cue := record.Plan.Captions[i]
					screen.Risks = append(screen.Risks, videoRisk{max(0, cue.StartFrame*1000/int64(record.Plan.FPS)-1000), min(record.Plan.Frames*1000/int64(record.Plan.FPS), cue.EndFrame*1000/int64(record.Plan.FPS)+1000), "caption_disagreement", "Archived text-only caption candidate contains a correction or uncertainty"})
				}
			}
		}
		// Keep the measured failed attempt and its repair evidence before any
		// external review. A skipped review cannot approve the candidate.
		a := templateFineAttempt{Plan: candidate, Render: rref, Rhythm: rhythm, Visual: visual}
		if l := resources.FrameAcceptance; l != nil {
			obs, err := l.Verify(ctx, path)
			if err != nil {
				return v, err
			}
			if obs.Video != r.Receipt.VideoSHA256 {
				return v, errors.New("frame observation candidate changed")
			}
			a.Frames = &obs
		}
		sceneCount := len(record.Plan.SceneProgram.Scenes)
		cases, skipped := a.screenCases(ref, sceneCount, policy)
		rhythmWithinBand, visualPassed := finevisual.RhythmScreen(ref, rhythm), visual.Passed
		checkpoint := templateCandidateQualityCheckpoint{
			Schema: "agentfactory.template-candidate-checkpoint/v1", Plan: candidate, Render: rref, Video: r.Receipt.VideoSHA256,
			Rhythm: &rhythmWithinBand, Evidence: &rhythm, Cadence: policy, Visual: &visualPassed, Status: "candidate_not_editorially_verified",
		}
		if err := writeDecision(filepath.Join(resources.OutputRoot, "candidate-"+rref.SHA256+".json"), checkpoint); err != nil {
			return v, err
		}

		if skipped {
			identity, verifyErr := videoingest.RoughCutSource(ctx, path, videoingest.FFmpegToolchain{})
			if verifyErr != nil || identity.SHA256 != r.Receipt.VideoSHA256 || a.Visual.VideoSHA != identity.SHA256 {
				return v, errors.New("candidate changed during objective screening")
			}
			screenRef, saveErr := saveJSON(ctx, store, screen)
			if saveErr != nil {
				return v, saveErr
			}
			a.Screen, a.EditorialStatus = &screenRef, editorialNotRunObjectiveFailure
			v.Receipt, err = saveJSON(ctx, store, a)
			if err != nil {
				return v, err
			}
			attempts[candidate] = v.Receipt
			v.Cases = cases
			return v, nil
		}
		if err := sampleScreenRisks(ctx, store, path, record.Plan, &screen); err != nil {
			return v, err
		}
		screenIdentity, err := videoingest.RoughCutSource(ctx, path, videoingest.FFmpegToolchain{})
		if err != nil || screenIdentity.SHA256 != r.Receipt.VideoSHA256 {
			return v, errors.New("candidate changed during screening")
		}
		screenRef, err := saveJSON(ctx, store, screen)
		if err != nil {
			return v, err
		}
		// Persist before external review, so unavailable media reviewers do not
		// erase diagnostic evidence.
		fmt.Fprintln(os.Stderr, "Video screen artifact:", screenRef.SHA256)
		var screenReview *artifact.Ref
		screenProvider, err := candidateReviewProvider(ctx, resources.TemplateModel)
		if err != nil {
			return v, err
		}
		reviewRef, screenReviewErr := reviewScreenSamples(ctx, store, screenProvider, record.Plan, screen, screenRef)
		if screenReviewErr != nil {
			unknownRef, saveErr := saveJSON(ctx, store, map[string]any{"schema": "agentfactory.video-screen-review-unavailable/v1", "screen": screenRef, "status": "uncertain", "reason": screenReviewErr.Error()})
			if saveErr != nil {
				return v, saveErr
			}
			screenReview = &unknownRef
			fmt.Fprintln(os.Stderr, "Sampled frame review unavailable artifact:", unknownRef.SHA256)
		} else if reviewRef.SHA256 != "" {
			screenReview = &reviewRef
			fmt.Fprintln(os.Stderr, "Sampled frame review artifact:", reviewRef.SHA256)
		}
		editorial, err := editorialPlanForReplay(ctx, store, record)
		if err != nil {
			return v, err
		}
		items, err := reviewTemplateScenes(ctx, store, resources.TemplateModel, profile, record.Plan, path, r.Receipt.VideoSHA256, false, editorial, policy)
		if err != nil {
			return v, err
		}
		a.Editorial, a.Screen, a.ScreenReview = items, &screenRef, screenReview
		v.Receipt, err = saveJSON(ctx, store, a)
		if err != nil {
			return v, err
		}
		attempts[candidate] = v.Receipt
		v.Cases, _ = a.screenCases(ref, sceneCount, policy)
		if policy == cadenceDiagnostic && !policy.editorialPassed(items, sceneCount) && adjudicatedEditorialRejection(items) {
			if err := writeTemplateEditorialRejection(resources.OutputRoot, "development", candidate, rref, r.Receipt.VideoSHA256, v.Receipt); err != nil {
				return v, err
			}
		}
		return v, nil
	}
	opt.Repair = func(ctx context.Context, candidate, suite artifact.Ref, last productioncycle.Verification) (artifact.Ref, error) {
		record, err := load(ctx, candidate)
		if err != nil {
			return artifact.Ref{}, err
		}
		a, err := artifact.ReadJSON[templateFineAttempt](ctx, store, last.Receipt, maxArtifact)
		if err != nil || a.Plan != candidate {
			return artifact.Ref{}, errors.New("repair requires actual candidate evidence")
		}
		localized, err := playbackRepairTargets(ctx, store, record.Plan, a)
		if err != nil {
			return artifact.Ref{}, err
		}
		for _, v := range a.Editorial {
			// These are explicitly synthesized nonpassing placeholders when the
			// whole-film reviewer found a localized defect. Do not treat all of
			// them as failed scenes, nor a missing capability as an audio defect.
			if localized == nil && v.Sound != "pass" {
				return artifact.Ref{}, fmt.Errorf("scene %d requires audio capability or review: %s", v.Scene, v.Reason)
			}
		}
		if localized == nil && policy == cadenceDiagnostic && (a.Frames == nil || a.Frames.Passed) {
			// Numeric cadence does not open this repair path. A real hard-gate
			// rejection must not silently retry the same Skill.
			return artifact.Ref{}, errors.New("fixed-rule render failed required quality review; route to Skill feedback before retry")
		}
		targets := localized
		if targets == nil {
			targets = templateRepairTargets(*record.Plan.SceneProgram, a, ref, policy)
		}
		if len(targets) == 0 {
			return artifact.Ref{}, errors.New("no actionable scene interval")
		}
		updated, err := reviseTemplateScenes(ctx, store, record, *resources.TemplateProfile, resources.TemplateModel, targets,
			map[string]any{"rhythm": a.Rhythm, "visual": a.Visual, "editorial": a.Editorial, "frame_defects": repairFrameDefects(a.Frames)})
		if err != nil {
			return artifact.Ref{}, err
		}
		if sameRecipeJSON(record.Plan.SceneProgram, updated.Plan.SceneProgram) {
			return artifact.Ref{}, errors.New("targeted repair produced no observable scene change; do not rerender identical media")
		}
		return saveJSON(ctx, store, updated)
	}
	report, err := productioncycle.Run(ctx, opt)
	if routeFailure != nil && report.Status != "holdout_passed" {
		var alreadyBound *boundNativeRouteFailure
		if !errors.As(err, &alreadyBound) {
			err = errors.Join(err, routeFailure)
		}
	}
	if experienceErr := recordSceneExperience(ctx, store, resources.ExperienceRoot, profile.Rhythm.SourceSHA, report); experienceErr != nil {
		err = errors.Join(err, experienceErr)
	}
	if saveErr := writeLocalVideoJSON(filepath.Join(resources.OutputRoot, "template-finecycle.json"), report); saveErr != nil {
		return nil, artifact.Ref{}, errors.Join(err, saveErr)
	}
	if evidenceErr := writeSkillOptEvidence(ctx, store, resources, sourceSHA, report); evidenceErr != nil {
		err = errors.Join(err, evidenceErr)
	}
	if err != nil {
		return nil, artifact.Ref{}, err
	}
	if report.Status != "holdout_passed" || selected == nil {
		return nil, artifact.Ref{}, fmt.Errorf("template finecut screening blocked: %s (%s)", report.Status, report.FailureStage)
	}
	// Return the accepted scene plan together with its actual rendered video.
	p, err := capabilityOutput("editing_plan", report.Current)
	if err != nil {
		return nil, artifact.Ref{}, err
	}
	selected["editing_plan"] = p["editing_plan"]
	return selected, selectedEvidence, nil
}
