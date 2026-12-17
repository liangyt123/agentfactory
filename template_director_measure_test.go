package main

import (
	"context"
	"github.com/liangyt123/agentfactory/finevisual"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
	"strings"
	"testing"
)

func TestDirectorReservesExactMeasurementBeforeDispatch(t *testing.T) {
	ctx := context.Background()
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	sha := strings.Repeat("b", 64)
	refSHA := strings.Repeat("a", 64)
	text := "一个是本季，预计交付率稳在17%，随后复查"
	p := videoingest.EditingPlan{SchemaVersion: videoingest.EditingPlanSchema, SourceSHA256: sha, SourceDurationMS: 6000, Frames: 180, FPS: 30, Width: 720, Height: 1280, Layout: "full", Captions: []videoingest.EditingCaption{{StartFrame: 0, EndFrame: 180, Text: text}}}
	speech := videoingest.Speech{SchemaVersion: "agentfactory.asr/v1", SourceSHA256: sha, DurationMS: 6000, Provider: "test", Model: "test", Language: "zh", Segments: []videoingest.SpeechSegment{{End: 6, Text: text, Words: []videoingest.SpeechWord{{End: .8, Text: "一个是本季"}, {Start: .8, End: 2, Text: "预计交付率稳在"}, {Start: 2, End: 3, Text: "17%"}, {Start: 3, End: 6, Text: "随后复查"}}}}}
	tr, err := saveJSON(ctx, store, speech)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := saveJSON(ctx, store, templateReference{Rhythm: finevisual.Rhythm{SourceSHA: refSHA, Samples: 6}, Cuts: videoingest.HyperFramesMeasurement{SourceSHA256: refSHA}, ShotFrames: 180})
	if err != nil {
		t.Fatal(err)
	}
	original := hfPlanRecord{Plan: p, Transcript: tr}
	cfg := &decisionProvider{kind: "external", root: t.TempDir()}
	got, err := buildTemplateScenes(ctx, store, original, ref, cfg)
	if err != nil || cfg.counter.Load() != 0 {
		t.Fatal("reserved evidence should not call model", err)
	}
	l := got.Plan.SceneProgram.Scenes[0].Layers[1]
	if l.Text != "预计交付率稳在17%" || l.Delay != 60 || l.End != 180 {
		t.Fatal("did not preserve target or number onset", l)
	}
	e, err := artifact.ReadJSON[templateSceneEvidence](ctx, store, *got.SceneEvidence, maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	e.Program.Scenes[0].Layers[1].Delay--
	corrupt, err := saveJSON(ctx, store, e)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := replayTemplateScenes(ctx, store, original, corrupt); err == nil {
		t.Fatal("premature replayed label accepted")
	}
	c, err := newDirectorClock(p, speech)
	if err != nil {
		t.Fatal(err)
	}
	c.Words = nil
	if _, ok := c.measuredShot(sceneSlot{StartFrame: 0, EndFrame: p.Frames}); ok {
		t.Fatal("measurement invented without timing")
	}
}
