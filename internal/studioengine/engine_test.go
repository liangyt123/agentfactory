package studioengine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/liangyt123/agentfactory/internal/videoproduction"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/internal/storyplayback"
	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func mockPut(t *testing.T, s artifact.Store, o any) artifact.Ref {
	t.Helper()
	raw, err := json.Marshal(o)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := s.Put(context.Background(), bytes.NewReader(raw), "application/json")
	if err != nil {
		t.Fatal(err)
	}
	return ref
}

func TestVerifyFinalUsesPinnedRuleAndRealArtifactHash(t *testing.T) {
	ctx := context.Background()
	out := t.TempDir()
	store, err := artifact.NewFilesystem(filepath.Join(out, "cas"), receiptLimit)
	if err != nil {
		t.Fatal(err)
	}
	profile := mockPut(t, store, map[string]string{"kind": "private-profile"})
	v, err := templaterules.Register(ctx, filepath.Join(out, "rules.sqlite"), templaterules.Version{
		Name: "one", Version: "1", TemplateSHA256: strings.Repeat("a", 64),
		Evidence: templaterules.Ref{SHA256: profile.SHA256, Size: profile.Size, MediaType: profile.MediaType},
		Rule:     templaterules.Rule{Policy: templaterules.Policy, MedianShotFrames: 48, Mechanisms: []templaterules.Mechanism{{Role: "establish", Structure: "presenter", Progression: "clean-cut"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	final := filepath.Join(out, "final.mp4")
	data := []byte("test bytes, not a playable video")
	sum := sha256.Sum256(data)
	id := hex.EncodeToString(sum[:])
	sourceSHA := strings.Repeat("c", 64)
	roughSHA := strings.Repeat("b", 64)
	original := mockPut(t, store, map[string]any{"source": map[string]string{"sha256": sourceSHA}})
	export := mockPut(t, store, map[string]any{"plan": original, "receipt": map[string]string{"video_sha256": roughSHA}})
	media := mockPut(t, store, map[string]any{"schema_version": "agentfactory.rendered-media/v1", "export": export, "video_sha256": roughSHA})
	speech := mockPut(t, store, map[string]string{"source_sha256": roughSHA})
	rough := mockPut(t, store, map[string]any{"schema_version": "agentfactory.roughcut-composition-verification/v1", "media": media, "transcript": speech, "passed": true})
	captionBody := map[string]any{"schema": AutomatedCaptionEvidenceSchema, "source_sha256": roughSHA, "transcript": speech,
		"base_plan_sha256": strings.Repeat("d", 64),
		"automation":       map[string]artifact.Ref{"aligned_asr_hypotheses": speech, "text_preflight": speech, "focused_text_resolution": speech},
		"verdicts":         []map[string]any{{"cue": 0, "status": "retain", "after": "Actual opening and answer"}},
	}
	caption := mockPut(t, store, captionBody)
	selected := mockPut(t, store, map[string]any{"template_rule": v, "template_profile": profile})
	editing := videoingest.EditingPlan{SchemaVersion: videoingest.EditingPlanSchema, SourceSHA256: roughSHA, SourceDurationMS: 1000,
		FPS: 30, Frames: 30, Width: 720, Height: 1280, Layout: "full",
		Captions: []videoingest.EditingCaption{{StartFrame: 0, EndFrame: 30, Text: "Actual opening and answer"}}}
	captionPlan := stageEditingHandoff{Schema: "agentfactory.hyperframes-plan/v1", Media: &media, Speech: speech,
		Caption: &caption, Plan: editing}
	captionRef := mockPut(t, store, captionPlan)
	story := mockPut(t, store, map[string]any{"schema": "agentfactory.paragraph-visual-plan/v2", "source_sha256": roughSHA,
		"resolved_rule_sha256": v.Digest, "caption_clock_sha256": handoffJSONDigest(editing.Captions),
		"beats": []map[string]string{{"visual": "presenter"}}})
	paragraphPlan := captionPlan
	paragraphPlan.Paragraph, paragraphPlan.Rule = &story, &selected
	paragraph := mockPut(t, store, paragraphPlan)
	editing.SceneProgram = &videoingest.SceneProgram{Scenes: []videoingest.Scene{{StartFrame: 0, EndFrame: 30, Presenter: videoingest.FullScenePresenter(), Background: "#101722"}}}
	scene := mockPut(t, store, map[string]any{"reference": profile, "program": editing.SceneProgram})
	editingPlan := paragraphPlan
	editingPlan.Scene, editingPlan.Plan = &scene, editing
	plan := mockPut(t, store, editingPlan)
	copyProof := videoingest.NarrationReceipt{Mode: "exact_aac_copy", Packets: 50, TimeBase: "1/48000", PCMHash: strings.Repeat("e", 64)}
	render := mockPut(t, store, map[string]any{"plan": plan, "receipt": map[string]any{"status": "rendered_structural_checks_passed", "video_sha256": id, "source_sha256": roughSHA, "narration": copyProof},
		"input_binding": map[string]any{"scene_evidence": scene, "source_sha256": roughSHA, "registered_rule_sha256": v.Digest}})
	steps := map[string]artifact.Ref{}
	for stage, row := range map[string]map[string]artifact.Ref{
		"roughcut": {"media": media}, "reasr": {"transcript": speech}, "captions": {"caption_plan": captionRef},
		"paragraph": {"paragraph_plan": paragraph}, "editing": {"editing_plan": plan}, "render": {"render": render},
	} {
		steps[stage] = mockPut(t, store, row)
	}
	sceneID := 0
	passed := []deliveryVerdict{{Scene: &sceneID, Samples: []string{strings.Repeat("f", 64)}, Composition: "pass", Relevance: "pass",
		Legibility: "pass", Style: "pass", Motion: "pass", Sound: "pass", Continuity: "pass"}}
	clip := strings.Repeat("d", 64)
	rep := storyplayback.Receipt{Schema: storyplayback.Schema, Video: id, Frames: 30, Beats: []storyplayback.Beat{{Cue: 0, Start: 0, End: 30}}, Clips: []storyplayback.Clip{{Start: 0, End: 30, SHA: clip}}, Verdict: storyplayback.Verdict{Access: "continuous_av", Status: "pass", Reason: "Synthetic release-gate fixture only.", Media: []string{clip}, Observations: []storyplayback.Observation{{Frame: 17, Reason: "Synthetic observation for the complete test beat."}}}}
	refClip := strings.Repeat("1", 64)
	rep.Reference = &storyplayback.Reference{Schema: "agentfactory.reference-playback/v1", Selector: v.Name + "@" + v.Version.Version, Rule: v.Digest, Source: v.TemplateSHA256, Profile: profile.SHA256, Frames: 60, Clips: []storyplayback.Clip{{Start: 0, End: 30, SHA: refClip}}}
	refFrame := int64(12)
	rep.Verdict.Reference = rep.Reference.Digest()
	rep.Verdict.Observations[0].Role = "introduce"
	rep.Verdict.Observations[0].ReferenceClip, rep.Verdict.Observations[0].ReferenceFrame = refClip, &refFrame
	for _, dimension := range storyplayback.Dimensions() {
		rep.Verdict.Aspects = append(rep.Verdict.Aspects, storyplayback.Aspect{Dimension: dimension, Role: "introduce", Witness: refClip, FilmFrame: 17, ReferenceFrame: 12, FilmEnd: 25, ReferenceEnd: 21, Result: "matches", ReferenceFact: dimension + ": synthetic original observation.", CandidateFact: "Synthetic different observed frame.", Rationale: "Receipt replay fixture, not a visual qualification."})
	}
	passed[0].StoryStatus = "pass"
	passed[0].Story = mockPut(t, store, rep)
	development := mockPut(t, store, map[string]any{"plan": plan, "render": render, "editorial": passed, "visual": map[string]any{"passed": true, "video_sha256": id}})
	rep.Holdout = true
	passed[0].Story = mockPut(t, store, rep)
	editorial := mockPut(t, store, map[string]any{"reference": profile, "candidate": plan, "video_sha256": id, "development": development, "editorial": passed})
	finalSpeech := mockPut(t, store, map[string]string{"source_sha256": id})
	review := mockPut(t, store, map[string]any{"render": render, "transcript": finalSpeech, "review": map[string]string{"status": "retained_text_agrees_with_output_asr"}})
	r := finalReport{State: videoproduction.State{SchemaVersion: videoproduction.RunSchema, Stage: videoproduction.StageComplete, Status: "template_editorial_checks_passed",
		SourceSHA256: sourceSHA, Final: final}, TemplateCheck: editorial, FinalReview: review, Rule: selected, RoughReview: rough, Steps: steps}

	write := func(path string, b []byte) {
		t.Helper()
		if err := os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeReport := func(r finalReport) {
		t.Helper()
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		write(filepath.Join(out, "run.json"), b)
	}
	write(final, data)
	writeReport(r)
	if found, err := verifyFinal(ctx, store, out, v); err != nil || found != id {
		t.Fatalf("verifyFinal=%q, %v", found, err)
	}
	t.Run("publish exact full normal-speed review only", func(t *testing.T) {
		for _, tc := range []string{"missing", "stale", "uncertain", "stills", "unreviewed-tail", "wrong-beat", "wrong-stage", "wrong-clip", "missing-template", "other-selector", "missing-type", "out-of-witness", "wrong-film-frame", "still-for-motion", "generic-repeated-style"} {
			bad := rep
			bad.Clips = append([]storyplayback.Clip(nil), rep.Clips...)
			bad.Beats = append([]storyplayback.Beat(nil), rep.Beats...)
			switch tc {
			case "missing-template":
				bad.Reference = nil
			case "other-selector":
				foreign := *bad.Reference
				foreign.Selector = "another-template@v1"
				bad.Reference, bad.Verdict.Reference = &foreign, foreign.Digest()
			case "missing-type":
				bad.Verdict.Aspects = bad.Verdict.Aspects[1:]
			case "still-for-motion", "generic-repeated-style":
				bad.Verdict.Aspects = append([]storyplayback.Aspect(nil), rep.Verdict.Aspects...)
				if tc == "still-for-motion" {
					bad.Verdict.Aspects[4].FilmEnd = bad.Verdict.Aspects[4].FilmFrame + 1
				} else {
					bad.Verdict.Aspects[2].ReferenceFact = bad.Verdict.Aspects[1].ReferenceFact
					bad.Verdict.Aspects[2].CandidateFact = bad.Verdict.Aspects[1].CandidateFact
				}
			case "out-of-witness", "wrong-film-frame":
				bad.Verdict.Aspects = append([]storyplayback.Aspect(nil), rep.Verdict.Aspects...)
				if tc == "out-of-witness" {
					bad.Verdict.Aspects[0].ReferenceFrame = 30
				} else {
					bad.Verdict.Aspects[0].FilmFrame = 30
				}
			case "stale":
				bad.Video = roughSHA
			case "uncertain":
				bad.Verdict.Status = "uncertain"
			case "stills":
				bad.Verdict.Access = "stills"
			case "unreviewed-tail":
				bad.Clips[0].End--
			case "wrong-beat":
				bad.Beats[0].End--
			case "wrong-stage":
				bad.Holdout = false
			case "wrong-clip":
				bad.Clips[0].SHA = roughSHA
			}
			sc := append([]deliveryVerdict(nil), passed...)
			sc[0].Story = mockPut(t, store, bad)
			if tc == "missing" {
				sc[0].Story = artifact.Ref{}
			}
			rr := r
			rr.TemplateCheck = mockPut(t, store, map[string]any{"reference": profile, "candidate": plan, "video_sha256": id, "development": development, "editorial": sc})
			writeReport(rr)
			if _, err := verifyFinal(ctx, store, out, v); err == nil {
				t.Fatalf("published %s", tc)
			}
		}
		writeReport(r)
	})
	t.Run("only matching original transcript and narration proof can attest unchanged final audio", func(t *testing.T) {
		good := videoingest.ExactNarrationReview{Status: videoingest.ExactNarrationStatus, SourceSHA: roughSHA, VideoSHA: id, Proof: copyProof}
		for i := 0; i < 4; i++ {
			proof, trans := good, speech
			switch i {
			case 1:
				proof.Proof.PCMHash = strings.Repeat("a", 64)
			case 2:
				trans = finalSpeech
			case 3:
				proof.VideoSHA = roughSHA
			}
			v2 := r
			v2.FinalReview = mockPut(t, store, map[string]any{"render": render, "transcript": trans, "review": proof})
			writeReport(v2)
			_, err := verifyFinal(ctx, store, out, v)
			if (err == nil) != (i == 0) {
				t.Fatalf("case %d: %v", i, err)
			}
		}
		writeReport(r)
	})
	for _, test := range []struct {
		name   string
		change func(*finalReport)
	}{
		{"render_only", func(r *finalReport) { r.Status = "candidate_needs_review" }},
		{"skip_audio", func(r *finalReport) { r.SkipAudio = true }},
		{"missing_receipt", func(r *finalReport) { r.TemplateCheck = artifact.Ref{} }},
		{"archival_caption_evidence_cannot_publish", func(r *finalReport) {
			legacy := mockPut(t, store, map[string]any{"source_sha256": roughSHA, "transcript": speech, "verdicts": []map[string]string{{"status": "retain"}}})
			badPlan := captionPlan
			badPlan.Caption = &legacy
			steps := make(map[string]artifact.Ref, len(r.Steps))
			for k, ref := range r.Steps {
				steps[k] = ref
			}
			steps["captions"] = mockPut(t, store, map[string]artifact.Ref{"caption_plan": mockPut(t, store, badPlan)})
			r.Steps = steps
		}},
		{"missing_roughcut_verification", func(r *finalReport) { r.RoughReview = artifact.Ref{} }},
		{"missing_holdout_audio", func(r *finalReport) {
			uncertain := append([]deliveryVerdict(nil), passed...)
			uncertain[0].Sound = "uncertain"
			r.TemplateCheck = mockPut(t, store, map[string]any{"reference": profile, "candidate": plan, "video_sha256": id, "development": development, "editorial": uncertain})
		}},
		{"required_visuals_not_sourced", func(r *finalReport) {
			missingImageStory := mockPut(t, store, map[string]any{"schema": "agentfactory.paragraph-visual-plan/v2", "source_sha256": roughSHA,
				"resolved_rule_sha256": v.Digest, "caption_clock_sha256": handoffJSONDigest(editing.Captions),
				"beats": []map[string]any{{"visual": "required_images", "image_slots": []map[string]int{{"cue": 0}}}}})
			withIntent, withoutImage := paragraphPlan, editingPlan
			withIntent.Paragraph, withoutImage.Paragraph = &missingImageStory, &missingImageStory
			newSteps := make(map[string]artifact.Ref, len(r.Steps))
			for k, ref := range r.Steps {
				newSteps[k] = ref
			}
			newSteps["paragraph"] = mockPut(t, store, map[string]artifact.Ref{"paragraph_plan": mockPut(t, store, withIntent)})
			newSteps["editing"] = mockPut(t, store, map[string]artifact.Ref{"editing_plan": mockPut(t, store, withoutImage)})
			r.Steps = newSteps
		}},
		{"wrong_render_review", func(r *finalReport) { r.FinalReview = editorial }},
		{"candidate_path", func(r *finalReport) { r.Final = filepath.Join(out, "candidate", "final.mp4") }},
		{"unbound_rule", func(r *finalReport) { r.Rule = mockPut(t, store, map[string]string{"name": "changed"}) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			bad := r
			test.change(&bad)
			writeReport(bad)
			if _, e := verifyFinal(ctx, store, out, v); e == nil {
				t.Fatal("accepted invalid report")
			}
		})
	}
	for stage := range r.Steps {
		t.Run("cannot_skip_"+stage, func(t *testing.T) {
			skipped := r
			skipped.Steps = make(map[string]artifact.Ref, len(r.Steps))
			for id, ref := range r.Steps {
				if id != stage {
					skipped.Steps[id] = ref
				}
			}
			writeReport(skipped)
			if _, err := verifyFinal(ctx, store, out, v); err == nil {
				t.Fatalf("deliverable accepted with no %s hook", stage)
			}
		})
	}
	writeReport(r)
	skillSHA := strings.Repeat("d", 64)
	if _, err := VerifyCandidateVideo(ctx, store, out, v, sourceSHA, skillSHA); err == nil {
		t.Fatal("regular production receipt did not bind a candidate")
	}
	candidate := r
	candidate.SourceSHA256, candidate.CandidateSkillSHA256 = sourceSHA, skillSHA
	writeReport(candidate)
	if got, err := VerifyCandidateVideo(ctx, store, out, v, sourceSHA, skillSHA); err != nil || got != id {
		t.Fatalf("candidate verification %q: %v", got, err)
	}
	for _, mutate := range []func(*finalReport){
		func(x *finalReport) { x.SourceSHA256 = strings.Repeat("e", 64) },
		func(x *finalReport) { x.CandidateSkillSHA256 = strings.Repeat("e", 64) },
		func(x *finalReport) { x.ResumedFrom = "old-run" },
	} {
		x := candidate
		mutate(&x)
		writeReport(x)
		if _, err := VerifyCandidateVideo(ctx, store, out, v, sourceSHA, skillSHA); err == nil {
			t.Fatal("stale candidate evidence accepted")
		}
	}
	writeReport(r)
	write(final, []byte("wrong content"))
	if _, err = verifyFinal(ctx, store, out, v); err == nil {
		t.Fatal("accepted wrong output bytes")
	}
}

func TestMissingEngineDoesNotAdvanceJob(t *testing.T) {
	p := t.TempDir()
	e := engine{}
	_, err := e.Run(context.Background(), Request{
		Kind: "render", Workspace: p, SourcePath: filepath.Join(p, "source.mp4"), SourceSHA256: strings.Repeat("a", 64),
		OutputDir: filepath.Join(p, "output"), Selection: "tmpl_" + strings.Repeat("1", 32) + "@1",
	}, func(string) error { t.Fatal("advanced"); return nil })
	var b *Blocked
	if !errors.As(err, &b) || b.Code != "engine_unavailable" {
		t.Fatalf("got %v", err)
	}
}

func TestProgressUsesOnlyKnownStages(t *testing.T) {
	var got []string
	var transport bytes.Buffer
	transport.WriteString("Video stage started: original_offline_asr\n" + strings.Repeat("X", 3000) + "\n")
	source := strings.Repeat("a", 64)
	unrelated := videoproduction.Begin(&videoproduction.State{SourceSHA256: strings.Repeat("b", 64)}, nil, &transport)
	unrelated.Enter("original_offline_asr")
	r := videoproduction.Begin(&videoproduction.State{SourceSHA256: source}, nil, &transport)
	for _, stage := range []string{"roughcut_checkpoint_verify", "template_scene_planning", "template_scene_planning", "production_dag", "template_quality_review"} {
		r.Enter(stage)
	}
	if err := r.Finish(videoproduction.BlockReview, true); err != nil {
		t.Fatal(err)
	}
	blocker, err := videoproduction.Observe(&transport, source, func(s string) error { got = append(got, s); return nil })
	if want := []string{"direct", "render", "verify"}; err != nil || !reflect.DeepEqual(got, want) || blocker != videoproduction.BlockReview {
		t.Fatalf("got %v/%v/%v want %v", got, blocker, err, want)
	}
}

func TestPrivatePathRejectsPathOutsideWorkspaceAndSymlinks(t *testing.T) {
	p := t.TempDir()
	if !privatePath(p, filepath.Join(p, "out")) || privatePath(p, filepath.Join(filepath.Dir(p), "out")) {
		t.Fatal("unexpected containment result")
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(p, "redirect")); err != nil {
		t.Skip(err)
	}
	if privatePath(p, filepath.Join(p, "redirect", "out")) {
		t.Fatal("allowed path through symlink")
	}
}
