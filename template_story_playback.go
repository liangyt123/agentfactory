package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/liangyt123/agentfactory/internal/storyplayback"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
	"os"
	"strings"
)

const spokenStoryReviewVersion = "continuous-phone-playback/v3"

type storyPlaybackBeat = storyplayback.Beat
type storyPlaybackIssue = storyplayback.Observation
type storyPlaybackVerdict = storyplayback.Verdict

// Require a full normal-speed phone view inside the existing editorial check.
// Short productions have one continuous file; bounded longer ones use ordered
// contiguous A/V segments of the same duration and no skipped gap. JPEG/WAV
// may inform other diagnostics but never substitute for this evidence.
func reviewSpokenStory(ctx context.Context, store artifact.Store, p *decisionProvider, plan videoingest.EditingPlan, path, sha string, holdout bool, editorial *paragraphVisualPlan) (storyPlaybackVerdict, error) {
	var empty storyPlaybackVerdict
	if editorial == nil || len(editorial.Beats) == 0 {
		return empty, errors.New("phone playback needs verified full-story beats")
	}
	var beatClock []storyPlaybackBeat
	for _, b := range editorial.Beats {
		if b.FirstCue < 0 || b.LastCue < b.FirstCue || b.LastCue >= len(plan.Captions) {
			return empty, errors.New("invalid story playback cue bounds")
		}
		beatClock = append(beatClock, storyPlaybackBeat{Cue: b.FirstCue, Start: plan.Captions[b.FirstCue].StartFrame, End: plan.Captions[b.LastCue].EndFrame})
	}
	if q := localAesthetic(ctx); q != nil {
		return reviewLocalAesthetics(ctx, store, q, plan, path, sha, holdout, beatClock, editorial)
	}
	var segments []storyplayback.Clip
	var baseline *storyplayback.Reference
	var witnesses []decisionMedia
	save := func(v storyPlaybackVerdict) (storyPlaybackVerdict, error) {
		ref, err := saveJSON(ctx, store, storyplayback.Receipt{Schema: storyplayback.Schema, Reference: baseline, Video: sha, Holdout: holdout, Frames: plan.Frames, Beats: beatClock, Clips: segments, Verdict: v})
		if err == nil {
			v.Receipt = &ref
			fmt.Fprintf(os.Stderr, "Story normal-speed editorial review: status=%s evidence=%s\n", v.Status, ref.SHA256)
		}
		return v, err
	}
	blocked := func(reason string) (storyPlaybackVerdict, error) {
		return save(storyPlaybackVerdict{Access: "unavailable", Status: "uncertain", Reason: reason})
	}
	// A native frozen-rule producer must never wait for a human to assert a
	// pass. Only an explicitly provisioned, isolated automatic reviewer receives
	// any private reference. Diagnostics outside this path cannot produce a
	// publishable receipt without the selected-template comparison.
	if rel := runtimeRelease(ctx); rel != nil {
		if !isolatedTemplateReview(p) {
			return blocked("No configured isolated automatic 1x MP4 comparator; private source was not dispatched.")
		}
		var err error
		baseline, witnesses, err = privateReferenceWitnesses(rel.active, os.Getenv("AF_PRIVATE_TEMPLATE_REVIEW_LIBRARY"))
		if err != nil {
			return blocked(err.Error())
		}
	}
	if p == nil || !p.bridge.supportsAttachment("video/mp4") {
		return blocked("Selected reviewer cannot play continuous MP4; stills and separate audio cannot establish full-story, normal-speed continuity.")
	}
	const segment int64 = 1800
	if plan.Frames <= 0 || plan.Frames > 6*segment {
		return blocked("Full candidate exceeds the bounded normal-speed review request; no portion can stand in for the whole story.")
	}
	var media []decisionMedia

	var hashes []string
	for at := int64(0); at < plan.Frames; at += segment {
		end := min(at+segment, plan.Frames)
		clip, err := extractPhonePlayback(ctx, path, at, end, segment, 365)
		if err != nil {
			return empty, err
		}
		h := digest(clip)
		hashes = append(hashes, h)
		media = append(media, decisionMedia{Bytes: clip, Type: "video/mp4", Role: fmt.Sprintf("candidate 360x640 continuous at 1x, original timeline [%d,%d)", at, end)})
		segments = append(segments, storyplayback.Clip{Start: at, End: end, SHA: h})
	}
	spec := decisionSpecification{
		Schema: "agentfactory.decision-spec/v1", OutputKind: "continuous_story_playback",
		RequiredInputFields: []string{"clips", "beats", "review_at", "candidate_sha256"},
		Constraints: map[string]any{
			"access_values": []string{"continuous_av", "unavailable"}, "status_values": []string{"pass", "repair", "uncertain"},
			"required_result_fields": []string{"access", "status", "played_clip_sha256", "reason"},
			"required_clip_order":    hashes, "requires_embedded_av_at_original_speed": true,
			"one_timed_observation_per_beat_for_continuous_access":                   true,
			"unavailable_can_only_be_uncertain_without_played_clips_or_observations": true,
			"repair_requires_localized_observed_issue":                               true,
		},
	}
	fields := map[string]any{"clips": segments, "beats": beatClock, "review_at": "360x640 at 1x with embedded sound", "candidate_sha256": sha}
	if baseline != nil {
		media = append(media, witnesses...)
		spec.RequiredInputFields = append(spec.RequiredInputFields, "selected_reference")
		fields["selected_reference"] = map[string]any{"manifest": baseline, "manifest_sha256": baseline.Digest(), "required_dimensions": storyplayback.Dimensions(), "measured_rule": runtimeRelease(ctx).active.rule.Rule}
		if splitCandidateReview(ctx) != nil {
			fields["frozen_release_sha256"] = runtimeRelease(ctx).pin
		}

	}
	input, err := decisionInput(fields, spec)
	if err != nil {
		return empty, err
	}
	prompt := `Play every attached 360x640 clip fully, with embedded audio at 1x without interruption or skipped portions, in exact order. If you cannot truly play the media that way, return unavailable and uncertain; frames, filenames, transcript, or another reviewer cannot substitute. Report an actual timed observation in each approved beat interval, not a restatement of a planned cue. Judge the opening question, meaningful on-speech updates, evidence as it is spoken, contrast and payoff together; flag readability of the full picture at phone scale and whether the music/timing/joins support the meaning. Useful holds are fine. More motion or decorative changes are not proof. Distinguish an unavailable playback from a defect. Do not copy example placeholders. Return the exact result object: {"access":"continuous_av","status":"repair","played_clip_sha256":["<copy exact hash of each fully played clip in order>"],"beat_observations":[{"frame":123,"issue":true,"reason":"<actual timed observation for this beat; one per beat, in order>"}],"reason":"<actual decision reason>"}; statuses pass|repair|uncertain. Set issue=true only on an actually observed defect; repair requires at least one. If no continuous playback possible return {"access":"unavailable","status":"uncertain","played_clip_sha256":[],"reason":"<actual limitation>"}. INPUT:\n` + string(input)
	if baseline != nil {
		prompt += `\nIn addition to the unbroken CANDIDATE playback, play the separately labeled reference witnesses from the exact selected template. Compare like editorial roles rather than timestamps, matching subjects or identical pixels. For EACH beat observation also give comparable_role, reference_clip_sha256, reference_frame (original reference timeline). For a passing film, include reference_manifest_sha256 plus aesthetic_comparisons (one object per required dimension): dimension, comparable_role, reference_clip_sha256, reference_frame, candidate_frame, result ("matches" or "intentional_improvement"), observed_reference, observed_candidate, reason. Motion and narrative continuity cannot be established by a still: for these two dimensions also supply reference_end_exclusive and candidate_end_exclusive covering the actual compared event. Each dimension needs its own observations, not repeated copies. Show what held attention or obscured it in each actual shot: foreground/background hierarchy and negative space; readable text scale and hold; color, light, depth; whether insert, presenter and graphics belong to one composition; what moves or holds and why; continuity between ideas. Cite actual observations in both films. Improvement must explain preserved template language and audience benefit. If any dimension or role lacks a comparable reference or cannot be seen, return uncertain, not pass. If an observed wrong treatment occurs, return repair and mark its precise candidate frame in beat_observations. A palette match, an opening shell, matching text, a global score or green tests alone do not establish taste. Never accept a deliberate substitution of a static photo for an evidenced in-scene transformation.`
	}
	purpose := "scene-visual-full-story"
	if holdout {
		purpose = "scene-visual-full-story-holdout"
	}
	v, err := externalMediaDecision(ctx, p, purpose, prompt, media, func(v storyPlaybackVerdict) error {
		if err := validateStoryPlayback(v, hashes, beatClock); err != nil {
			return err
		}
		if baseline != nil && v.Status == "pass" && !baseline.Comparisons(v, plan.Frames) {
			return errors.New("missing role-matched observations of the exact selected template in the final film")
		}
		return nil
	}, spec)
	if err != nil {
		return empty, err
	}
	return save(v)
}

func validateStoryPlayback(v storyPlaybackVerdict, hashes []string, beats []storyPlaybackBeat) error {
	if !editorialReason(v.Reason, 1200) {
		return errors.New("story playback must describe its actual result or limitation")
	}
	if v.Access == "unavailable" && v.Status == "uncertain" && len(v.Media) == 0 && len(v.Observations) == 0 {
		return nil
	}
	if v.Access != "continuous_av" || len(hashes) == 0 || !sameRecipeJSON(v.Media, hashes) || len(v.Observations) != len(beats) || v.Status != "pass" && v.Status != "repair" && v.Status != "uncertain" {
		return errors.New("no full-story certification without exact continuous media and a verdict for every beat")
	}
	issues := 0
	for i, o := range v.Observations {
		if o.Issue {
			issues++
		}
		if o.Frame < beats[i].Start || o.Frame >= beats[i].End || !editorialReason(o.Reason, 350) {
			return fmt.Errorf("missing scoped playback evidence for story beat %d", i)
		}
	}
	if (v.Status == "repair") != (issues > 0) {
		return errors.New("repair requires a localized observed playback issue; pass/uncertain cannot claim one")
	}
	return nil
}

func unpassedSpokenStory(scenes []videoingest.Scene, v storyPlaybackVerdict) []sceneVisualVerdict {
	out := make([]sceneVisualVerdict, len(scenes))
	for i := range out {
		reason := v.Reason
		out[i] = sceneVisualVerdict{Scene: i, Composition: "uncertain", Relevance: "uncertain", Legibility: "uncertain", Style: "uncertain", Motion: "uncertain", Sound: "uncertain", Continuity: "uncertain", Reason: strings.ToValidUTF8(reason[:min(len(reason), 1200)], ""), Samples: v.Media, Story: v.Receipt, StoryStatus: v.Status}
		for _, o := range v.Observations {
			if v.Status == "repair" && o.Issue && o.Frame >= scenes[i].StartFrame && o.Frame < scenes[i].EndFrame {
				out[i].Relevance = "repair"
				out[i].Reason = o.Reason
				break
			}
		}
	}
	return out
}
