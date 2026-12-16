package main

import (
	"context"
	"github.com/liangyt123/agentfactory/finevisual"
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
}
