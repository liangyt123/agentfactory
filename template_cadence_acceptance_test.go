package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/finevisual"
	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestTemplateAcceptanceReplaysCadencePolicyWithoutSkippingReview(t *testing.T) {
	ctx := context.Background()
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	put := func(x any) artifact.Ref {
		t.Helper()
		r, err := saveJSON(ctx, store, x)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	sha := func(ch string) string { return strings.Repeat(ch, 64) }
	motion := &templateMotionStudy{SourceSHA: sha("a"), AudioStatus: "unavailable"}
	for i := 0; i < 6; i++ {
		c := motionClip{StartFrame: int64(16 * i), EndFrame: int64(16 * (i + 1)), FrameSheet: artifact.Ref{SHA256: sha("b"), Size: 32, MediaType: "image/jpeg"}}
		for f := c.StartFrame; f < c.EndFrame; f++ {
			c.SampleFrames = append(c.SampleFrames, f)
		}
		motion.Clips = append(motion.Clips, c)
		motion.Findings = append(motion.Findings, motionFinding{Sample: i, Status: "reviewed", Motion: "Static composition through the measured hold."})
	}
	profile := put(templateReference{Motion: motion, Rhythm: finevisual.Rhythm{SourceSHA: sha("a"), Samples: 80, LowPermille: 182}})
	resolved, err := templaterules.Register(ctx, filepath.Join(t.TempDir(), "rules.sqlite"), templaterules.Version{
		Name: "review-fixture", Version: "1", TemplateSHA256: sha("a"),
		Evidence: templaterules.Ref{SHA256: profile.SHA256, Size: profile.Size, MediaType: profile.MediaType},
		Rule: templaterules.Rule{Policy: templaterules.Policy, MedianShotFrames: 90,
			Mechanisms: []templaterules.Mechanism{{Role: "explain", Structure: "presenter", Progression: "clean-cut"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	rule := put(ruleEvidence{Profile: profile, Selection: resolved})
	captions := put(map[string]bool{"fixture": true})
	record := hfPlanRecord{TemplateRule: &rule, DirectorPolicy: audienceSkillStoryboardPolicy, CaptionEvidence: &captions, Plan: videoingest.EditingPlan{
		SchemaVersion: videoingest.EditingPlanSchema, SourceSHA256: sha("c"), SourceDurationMS: 3000, Frames: 90, FPS: 30, Width: 720, Height: 1280, Layout: "full",
		Captions:     []videoingest.EditingCaption{{StartFrame: 0, EndFrame: 90, Text: "Fixed source caption."}},
		SceneProgram: &videoingest.SceneProgram{Scenes: []videoingest.Scene{{StartFrame: 0, EndFrame: 90, Presenter: videoingest.FullScenePresenter(), Background: "#101722"}}},
	}}
	p := cadencePassSceneFixture()
	check := func(record hfPlanRecord, mutate func(*templateFineAttempt, *templateAcceptance), pass bool) {
		t.Helper()
		plan := put(record)
		render := hfRenderRecord{Plan: plan, Receipt: videoingest.HyperFramesReceipt{Status: "rendered_structural_checks_passed", VideoSHA256: sha("d")}}
		renderRef := put(render)
		a := templateFineAttempt{Plan: plan, Render: renderRef, Rhythm: finevisual.Rhythm{SourceSHA: sha("d"), Samples: 12, LowPermille: 422, LongestLowMS: 3200},
			Visual: finevisual.Report{Passed: true, SourceSHA: sha("c"), VideoSHA: sha("d")}, Editorial: []sceneVisualVerdict{p}}
		r := templateAcceptance{Reference: profile, Candidate: plan, VideoSHA: sha("d"), Editorial: []sceneVisualVerdict{p}}
		if mutate != nil {
			mutate(&a, &r)
		}
		r.Development = put(a)
		if err := verifyTemplateAcceptance(ctx, store, put(r), profile, renderRef, render); (err == nil) != pass {
			t.Fatalf("publication replay pass=%t, got %v", pass, err)
		}
	}
	check(record, nil, true)
	check(record, func(a *templateFineAttempt, _ *templateAcceptance) { a.Visual.Passed = false }, false)
	check(record, func(a *templateFineAttempt, _ *templateAcceptance) { a.Visual.SourceSHA = sha("a") }, false)
	check(record, func(a *templateFineAttempt, _ *templateAcceptance) { a.Rhythm.Samples = 0 }, false)
	check(record, func(a *templateFineAttempt, _ *templateAcceptance) { a.Editorial[0].Legibility = "repair" }, false)
	check(record, func(_ *templateFineAttempt, r *templateAcceptance) { r.Editorial[0].Continuity = "uncertain" }, false)
	check(record, func(_ *templateFineAttempt, r *templateAcceptance) { r.Editorial[0].Sound = "uncertain" }, false)
	check(record, func(_ *templateFineAttempt, r *templateAcceptance) { r.Editorial[0].Samples = nil }, false)
	check(record, func(a *templateFineAttempt, _ *templateAcceptance) {
		a.EditorialStatus = editorialNotRunObjectiveFailure
	}, false)
	legacy := record
	legacy.DirectorPolicy = ""
	check(legacy, nil, false)
	unbound := record
	unbound.TemplateRule = &captions
	check(unbound, nil, false)
}
