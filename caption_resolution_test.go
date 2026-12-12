package main

import (
	"context"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
	"strings"
	"testing"
)

func TestCaptionResolutionRejectsChangesOutsideDisputedCues(t *testing.T) {
	source := videoingest.Source{SHA256: strings.Repeat("a", 64), DurationMS: 3000}
	speech := videoingest.Speech{SchemaVersion: "agentfactory.asr/v1", SourceSHA256: source.SHA256, DurationMS: 3000, Provider: "fixture", Model: "fixture", Language: "zh", Segments: []videoingest.SpeechSegment{{Start: 0, End: 1, Text: "避开", Words: []videoingest.SpeechWord{{Start: 0, End: 1, Text: "避开", Probability: 1}}}, {Start: 1.5, End: 2.5, Text: "两家", Words: []videoingest.SpeechWord{{Start: 1.5, End: 2.5, Text: "两家", Probability: 1}}}}}
	p, err := videoingest.BuildEditingPlan(source, speech, 90, "", "full")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Captions) != 2 {
		t.Fatal(p.Captions)
	}
	draft := captionPreflight{Draft: []captionVerdict{{Cue: 0, Before: p.Captions[0].Text, After: p.Captions[0].Text, Status: "uncertain", Reason: "needs probe"}, {Cue: 1, Before: p.Captions[1].Text, After: p.Captions[1].Text, Status: "retain", Reason: "agree"}}, Probes: []asrHypothesis{{Window: asrWindow{First: 0, End: 1}}}}
	choices := []captionVerdict{{Cue: 0, Before: p.Captions[0].Text, After: p.Captions[0].Text, Status: "retain", Reason: "agree"}}
	verdicts, uncertain, err := applyCaptionResolution(p, draft, choices)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	prior, err := saveJSON(ctx, store, draft)
	if err != nil {
		t.Fatal(err)
	}
	e := captionResolution{Schema: "agentfactory.caption-resolution/v1", Preflight: prior, Verdicts: verdicts, Uncertain: uncertain}
	ref, err := saveJSON(ctx, store, e)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = loadCaptionResolution(ctx, store, p, draft, prior, ref); err != nil {
		t.Fatal(err)
	}
	e.Verdicts[1].After = "三家"
	e.Verdicts[1].Status = "correct"
	ref, err = saveJSON(ctx, store, e)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = loadCaptionResolution(ctx, store, p, draft, prior, ref); err == nil {
		t.Fatal("non-disputed caption modified")
	}
}
