package main

import (
	"context"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestCaptionPreflightNormalizationValidationIsIdempotent(t *testing.T) {
	ctx := context.Background()
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	source := videoingest.Source{SHA256: strings.Repeat("a", 64), DurationMS: 3000}
	speech := videoingest.Speech{
		SchemaVersion: "agentfactory.asr/v1", SourceSHA256: source.SHA256,
		DurationMS: 3000, Provider: "fixture", Model: "fixture", Language: "zh",
		Segments: []videoingest.SpeechSegment{{Start: 0, End: 2, Text: "避开", Words: []videoingest.SpeechWord{{Start: 0, End: 2, Text: "避开", Probability: 1}}}},
	}
	plan, err := videoingest.BuildEditingPlan(source, speech, 90, "", "full")
	if err != nil {
		t.Fatal(err)
	}
	transcript, err := saveJSON(ctx, store, speech)
	if err != nil {
		t.Fatal(err)
	}
	media, err := saveJSON(ctx, store, map[string]string{"fixture": "source"})
	if err != nil {
		t.Fatal(err)
	}
	record := hfPlanRecord{SchemaVersion: "agentfactory.hyperframes-plan/v1", Media: &media, Transcript: transcript, Plan: plan}
	base, err := captionBaseDigest(record)
	if err != nil {
		t.Fatal(err)
	}
	hypotheses := captionHypotheses{Base: base, Transcript: transcript, Items: []captionHypothesis{{Cue: 0, Actual: plan.Captions[0].Text}}}
	hypothesisRef, err := saveJSON(ctx, store, hypotheses)
	if err != nil {
		t.Fatal(err)
	}
	draft := captionPreflight{
		Schema: "agentfactory.caption-preflight/v1", Base: base, Hypotheses: hypothesisRef,
		Draft: []captionVerdict{{Cue: 0, Before: plan.Captions[0].Text, After: "避開", Status: captionStatusUncertain, Reason: "text candidate awaits focused ASR"}},
	}
	draft.Normalizations = normalizeCaptionVerdicts(plan.Captions, 0, draft.Draft)
	windows, err := captionProbeWindows(plan, draft.Draft)
	if err != nil || len(windows) != 1 {
		t.Fatalf("expected one focused ASR window, windows=%v err=%v", windows, err)
	}
	draft.Probes = []asrHypothesis{{Window: windows[0]}}

	for range 2 {
		if err := validateCaptionPreflight(record, hypotheses, draft); err != nil {
			t.Fatalf("repeated validation %q failed: %v", draft.Draft[0].After, err)
		}
	}
	if draft.Draft[0].After != "避開" {
		t.Fatalf("current validation rewrote the source-bound LLM draft: %q", draft.Draft[0].After)
	}
}
