package main

import (
	"context"
	"github.com/liangyt123/agentfactory/finevisual"
	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
	"strings"
	"testing"
)

func TestDirectorClassifiesWithStableOrderedSourceClaims(t *testing.T) {
	ctx := context.Background()
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	sha := strings.Repeat("c", 64)
	refSHA := strings.Repeat("d", 64)
	p := videoingest.EditingPlan{SchemaVersion: videoingest.EditingPlanSchema, SourceSHA256: sha, SourceDurationMS: 9000, Frames: 270, FPS: 30, Width: 720, Height: 1280, Layout: "full"}
	speech := videoingest.Speech{SchemaVersion: "agentfactory.asr/v1", SourceSHA256: sha, DurationMS: 9000, Provider: "test", Model: "test", Language: "zh"}
	for i, parts := range [][2]string{{"常见的有", "两种机芯"}, {"第一种是", "机械机芯"}, {"第二种是", "石英机芯"}} {
		start := float64(3 * i)
		text := parts[0] + parts[1]
		p.Captions = append(p.Captions, videoingest.EditingCaption{StartFrame: int64(i * 90), EndFrame: int64((i + 1) * 90), Text: text})
		speech.Segments = append(speech.Segments, videoingest.SpeechSegment{Start: start, End: start + 3, Text: text, Words: []videoingest.SpeechWord{{Start: start, End: start + 1, Text: parts[0]}, {Start: start + 1, End: start + 3, Text: parts[1]}}})
	}
	tr, err := saveJSON(ctx, store, speech)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := saveJSON(ctx, store, templateReference{Rhythm: finevisual.Rhythm{SourceSHA: refSHA, Samples: 6}, Cuts: videoingest.HyperFramesMeasurement{SourceSHA256: refSHA}, ShotFrames: 90})
	if err != nil {
		t.Fatal(err)
	}
	original := hfPlanRecord{Plan: p, Transcript: tr}
	cfg := &decisionProvider{kind: "external", root: t.TempDir()}
	got, err := buildTemplateScenes(ctx, store, original, ref, cfg)
	if err != nil || cfg.counter.Load() != 0 {
		t.Fatal("known classification should not call model", err)
	}
	scenes := got.Plan.SceneProgram.Scenes
	if len(scenes) != 3 || len(got.Plan.StoryboardCarries) != 6 {
		t.Fatal("classification coverage")
	}
	for i, expect := range []map[string]int{{"两种机芯": 30}, {"两种机芯": 0, "机械机芯": 30}, {"两种机芯": 0, "机械机芯": 0, "石英机芯": 30}} {
		seen := 0
		for _, layer := range scenes[i].Layers {
			if layer.Text == "" {
				continue
			}
			delay, ok := expect[layer.Text]
			if !ok || layer.Delay != delay {
				t.Fatal("classification label selected or revealed unsafely", i, layer.Text, layer.Delay)
			}
			seen++
		}
		if seen != len(expect) {
			t.Fatal("missing or stale label", i)
		}
	}
	if _, err := videoingest.CompileHyperFrames(got.Plan); err != nil {
		t.Fatal("storyboard did not compile", err)
	}
	changed := got.Plan
	changed.StoryboardCarries = nil
	if _, err := videoingest.CompileHyperFrames(changed); err == nil {
		t.Fatal("previous row accepted without authorized carry")
	}
	e, err := artifact.ReadJSON[templateSceneEvidence](ctx, store, *got.SceneEvidence, maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	e.Program.Scenes[2].Layers[len(e.Program.Scenes[2].Layers)-1].Delay--
	bad, err := saveJSON(ctx, store, e)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := replayTemplateScenes(ctx, store, original, bad); err == nil {
		t.Fatal("early second branch replay accepted")
	}
	speech.Segments[2].Words[1].Text = "无法确认"
	c, err := newDirectorClock(p, speech)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.orderedPairs()) != 0 {
		t.Fatal("untimed second group was manufactured")
	}
	speech.Segments[2].Words[1].Text = "石英机芯"
	c, err = newDirectorClock(p, speech)
	if err != nil {
		t.Fatal(err)
	}
	slots := []sceneSlot{{StartFrame: 0, EndFrame: 90}, {StartFrame: 90, EndFrame: 180}, {StartFrame: 180, EndFrame: 270}}
	if len(c.storyboard(sourceBranchPolicy, slots)) != 3 {
		t.Fatal("fixture must project the inferred sequence before ownership is applied")
	}
	required := reservedStoryboardShot{Scene: videoingest.Scene{
		StartFrame: 90, EndFrame: 180, Layers: []videoingest.SceneLayer{{Kind: "image", Asset: 1}},
	}}
	reserved, err := fixedStoryboardReservations(c, slots, templaterules.Rule{}, audienceSkillStoryboardPolicy, map[int]reservedStoryboardShot{1: required}, nil)
	if err != nil || len(reserved) != 1 || !sameRecipeJSON(reserved[1], required) {
		t.Fatalf("required exhibit lost, or a partial inferred sequence remains: %+v, %v", reserved, err)
	}
}

func TestDirectorSplitsExampleAcrossExactlyOneAdjacentCue(t *testing.T) {
	c := directorClock{
		Cues: []videoingest.EditingCaption{
			{StartFrame: 0, EndFrame: 84, Text: "这个赛道重点关注两类企业"},
			{StartFrame: 84, EndFrame: 171, Text: "一类是像闪迪、SK海力士这样的"},
			{StartFrame: 171, EndFrame: 258, Text: "原厂享受涨价和紧缺的红利"},
			{StartFrame: 258, EndFrame: 318, Text: "二是国内的模组厂商"},
		},
		Words: []sourceOnset{{Frame: 48, Text: "两"}, {Frame: 54, Text: "类"}, {Frame: 60, Text: "起"},
			{Frame: 85, Text: "一类是像"}, {Frame: 112, Text: "闪迪"}, {Frame: 157, Text: "这样的"},
			{Frame: 172, Text: "原"}, {Frame: 179, Text: "厂"}, {Frame: 199, Text: "享受涨价"},
			{Frame: 259, Text: "二是"}, {Frame: 272, Text: "国内的"}, {Frame: 280, Text: "模组厂商"}},
	}
	pairs := c.orderedPairs()
	if len(pairs) != 1 {
		t.Fatal("split branch was missed", pairs)
	}
	e := pairs[0]
	if e.Overview.Text != "两类" || e.Overview.First != 48 || e.B.Text != "原厂" || e.B.First != 172 || e.B.Cue != 2 ||
		e.B2.Text != "国内的模组厂商" || e.B2.First != 272 {
		t.Fatal("branch changed approved wording or timing", e)
	}
	slot := sceneSlot{StartFrame: 250, EndFrame: 311}
	got, ok := c.branchProjection(slot, e)
	if !ok {
		t.Fatal("no classification scene")
	}
	active := map[string]int{}
	for _, l := range got.Scene.Layers {
		if l.Box.Y+l.Box.H > 460 {
			t.Fatal("classification panel crosses into presenter area", l.Box)
		}
		if l.Text != "" {
			active[l.Text] = l.Delay
		}
	}
	if len(active) != 3 || active["两类"] != 0 || active["原厂"] != 0 || active["国内的模组厂商"] != 22 {
		t.Fatal("first branch did not persist or second was early", active)
	}
	bad := c
	bad.Words = append([]sourceOnset(nil), c.Words...)
	bad.Words[6].Text = "圆"
	if len(bad.orderedPairs()) != 0 {
		t.Fatal("cross-cue label allowed without original word evidence")
	}
	bad = c
	bad.Cues = append([]videoingest.EditingCaption(nil), c.Cues...)
	bad.Cues[2].StartFrame += 16
	if len(bad.orderedPairs()) != 0 {
		t.Fatal("cross-cue label bridged an excessive gap")
	}
}

func TestEditorialResumeBindsLegacyPlanAndRejectsUnrelatedChanges(t *testing.T) {
	ctx := context.Background()
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	sha, referenceSHA := strings.Repeat("f", 64), strings.Repeat("a", 64)
	plan := videoingest.EditingPlan{SchemaVersion: videoingest.EditingPlanSchema, SourceSHA256: sha, SourceDurationMS: 12000, Frames: 360, FPS: 30, Width: 720, Height: 1280, Layout: "full"}
	speech := videoingest.Speech{SchemaVersion: "agentfactory.asr/v1", SourceSHA256: sha, DurationMS: 12000, Provider: "fixture", Model: "fixture", Language: "zh"}
	parts := [][2]string{{"常见有", "两类机器"}, {"第一类是", "冷却机器"}, {"第二类是", "加热机器"}, {"接着解释", "成本调整"}}
	for i, line := range parts {
		start := float64(i * 3)
		text := line[0] + line[1]
		plan.Captions = append(plan.Captions, videoingest.EditingCaption{StartFrame: int64(i * 90), EndFrame: int64((i + 1) * 90), Text: text})
		speech.Segments = append(speech.Segments, videoingest.SpeechSegment{Start: start, End: start + 3, Text: text, Words: []videoingest.SpeechWord{{Start: start, End: start + 1, Text: line[0]}, {Start: start + 1, End: start + 3, Text: line[1]}}})
	}
	tr, err := saveJSON(ctx, store, speech)
	if err != nil {
		t.Fatal(err)
	}
	base := hfPlanRecord{Plan: plan, Transcript: tr}
	h, err := sceneBaseDigest(base)
	if err != nil {
		t.Fatal(err)
	}
	profile := templateReference{Rhythm: finevisual.Rhythm{SourceSHA: referenceSHA, Samples: 6}, Cuts: videoingest.HyperFramesMeasurement{SourceSHA256: referenceSHA}, ShotFrames: 90}
	ref, err := saveJSON(ctx, store, profile)
	if err != nil {
		t.Fatal(err)
	}
	var old videoingest.SceneProgram
	for i := range parts {
		old.Scenes = append(old.Scenes, videoingest.Scene{StartFrame: int64(i * 90), EndFrame: int64((i + 1) * 90), Presenter: videoingest.SceneBox{W: 720, H: 1280}, Background: "#101722"})
	}
	previous, err := saveJSON(ctx, store, templateSceneEvidence{Base: h, Reference: ref, Program: old, Model: "fixture", Mechanisms: usedSceneMechanisms(old)})
	if err != nil {
		t.Fatal(err)
	}
	updated, carry, err := refreshVerifiedBranches(ctx, store, base, profile, old)
	if err != nil || len(carry) == 0 || sameRecipeJSON(updated, old) || !sameRecipeJSON(updated.Scenes[3], old.Scenes[3]) {
		t.Fatal("incorrect scoped changes", err)
	}
	e := templateSceneEvidence{Base: h, Reference: ref, Program: updated, Model: "fixture", RefreshFrom: &previous,
		DisplayPolicy: videoingest.CaptionDisplayPolicy, StoryboardPolicy: sourceBranchPolicy, TimingPolicy: directorTimingPolicy, Mechanisms: usedSceneMechanisms(updated)}
	newRef, err := saveJSON(ctx, store, e)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := replayTemplateScenes(ctx, store, base, newRef); err != nil {
		t.Fatal(err)
	}
	e.Program.Scenes[3].Background = "#ffffff"
	tampered, err := saveJSON(ctx, store, e)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := replayTemplateScenes(ctx, store, base, tampered); err == nil {
		t.Fatal("unrelated scene change was accepted on replay")
	}
}
