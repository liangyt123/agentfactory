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

func TestCaptionTextEvidenceReplayAndUncertainty(t *testing.T) {
	ctx := context.Background()
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	source := videoingest.Source{SHA256: strings.Repeat("a", 64), DurationMS: 3000}
	speech := videoingest.Speech{SchemaVersion: "agentfactory.asr/v1", SourceSHA256: source.SHA256, DurationMS: 3000, Provider: "fixture", Model: "fixture", Language: "zh", Segments: []videoingest.SpeechSegment{{Start: 0, End: 1, Text: "避开", Words: []videoingest.SpeechWord{{Start: 0, End: 1, Text: "避开", Probability: 1}}}}}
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
	h := captionHypotheses{Base: base, Media: media, Transcript: transcript, Items: []captionHypothesis{{Cue: 0, Actual: plan.Captions[0].Text}}}
	hRef, err := saveJSON(ctx, store, h)
	if err != nil {
		t.Fatal(err)
	}
	verdict := captionVerdict{Cue: 0, Before: plan.Captions[0].Text, After: "避開", Status: "correct", Reason: "text correction"}
	draft := captionPreflight{Schema: "agentfactory.caption-preflight/v1", Base: base, Hypotheses: hRef, Draft: []captionVerdict{verdict}, Probes: []asrHypothesis{}}
	draftRef, err := saveJSON(ctx, store, draft)
	if err != nil {
		t.Fatal(err)
	}
	resolution := captionResolution{Schema: "agentfactory.caption-resolution/v1", Preflight: draftRef, Verdicts: draft.Draft, Uncertain: []int{}}
	resolutionRef, err := saveJSON(ctx, store, resolution)
	if err != nil {
		t.Fatal(err)
	}
	result, err := applyCaptionTextDecision(ctx, store, record, draftRef, resolutionRef)
	if err != nil {
		t.Fatal(err)
	}
	if result.CaptionTextEvidence == nil || result.CaptionEvidence != nil || result.Plan.Captions[0].Text != "避開" {
		t.Fatalf("wrong output: %+v", result)
	}
	replay, err := replayCaptionTextDecision(ctx, store, record, *result.CaptionTextEvidence)
	if err != nil || !sameRecipeJSON(replay, result) {
		t.Fatal("replay mismatch", err)
	}
	uncertainVerdict := captionVerdict{Cue: 0, Before: plan.Captions[0].Text, After: plan.Captions[0].Text, Status: "uncertain", Reason: "ambiguous"}
	windows, err := captionProbeWindows(plan, []captionVerdict{uncertainVerdict})
	if err != nil || len(windows) != 1 {
		t.Fatal("invalid uncertainty fixture", err)
	}
	uncertainDraft := captionPreflight{Schema: "agentfactory.caption-preflight/v1", Base: base, Hypotheses: hRef, Draft: []captionVerdict{uncertainVerdict}, Probes: []asrHypothesis{{Window: windows[0]}}}
	uncertainRef, err := saveJSON(ctx, store, uncertainDraft)
	if err != nil {
		t.Fatal(err)
	}
	uncertainResolution := captionResolution{Schema: "agentfactory.caption-resolution/v1", Preflight: uncertainRef, Verdicts: uncertainDraft.Draft, Uncertain: []int{0}}
	uncertainResolutionRef, err := saveJSON(ctx, store, uncertainResolution)
	if err != nil {
		t.Fatal(err)
	}
	uncertainResult, err := applyCaptionTextDecision(ctx, store, record, uncertainRef, uncertainResolutionRef)
	if err != nil || uncertainResult.Plan.Captions[0].Text != record.Plan.Captions[0].Text {
		t.Fatal("uncertain caption changed", err)
	}
	altered := record
	altered.Plan.Captions = append([]videoingest.EditingCaption(nil), record.Plan.Captions...)
	altered.Plan.Captions[0].Text = "different"
	if _, err := replayCaptionTextDecision(ctx, store, altered, *result.CaptionTextEvidence); err == nil {
		t.Fatal("accepted altered source")
	}
}
