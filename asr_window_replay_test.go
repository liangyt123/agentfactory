package main

import (
	"context"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestReplayASRReviewRejectsChangedBaseAndResult(t *testing.T) {
	ctx := context.Background()
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	save := func(v any) artifact.Ref {
		t.Helper()
		r, err := saveJSON(ctx, store, v)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	source := videoingest.Source{SHA256: strings.Repeat("a", 64), DurationMS: 6000}
	seg := func(a, b float64, text string) videoingest.SpeechSegment {
		return videoingest.SpeechSegment{Start: a, End: b, Text: text, Words: []videoingest.SpeechWord{{Start: a, End: b, Text: text, Probability: .9}}}
	}
	base := videoingest.Speech{SchemaVersion: "agentfactory.asr/v1", SourceSHA256: source.SHA256, DurationMS: 6000, Provider: "fixture", Model: "fixture", Language: "zh", Segments: []videoingest.SpeechSegment{seg(0, .5, "前文"), seg(2, 3.5, "公司"), seg(4, 4.5, "结尾")}}
	baseRef := save(base)
	windows, err := suspiciousASRWindows(base, source)
	if err != nil || len(windows) != 1 {
		t.Fatal(windows, err)
	}
	w := windows[0]
	probes, err := focusASRWindows(base, w)
	if err != nil {
		t.Fatal(err)
	}
	measured := []asrHypothesis{}
	for _, p := range probes {
		measured = append(measured, asrHypothesis{Window: p})
	}
	measured[0].Alternative = []videoingest.SpeechSegment{seg(2, 2.4, "公")}
	measured[1].Alternative = []videoingest.SpeechSegment{seg(3.1, 3.5, "公司")}
	decision := asrFocusDecision{Status: "resolved", Reason: "measured restart", Patches: []asrFocusPatch{{First: 1, End: 2, Parts: []asrFocusSpan{{Probe: 0, First: 0, End: 1}, {Probe: 1, First: 0, End: 1}}}}}
	fused, err := fuseASRFocus(base, source, w, measured, decision, 1)
	if err != nil {
		t.Fatal(err)
	}
	alternatives := []asrHypothesis{{Window: w, Alternative: fused}}
	choices := []asrWindowVerdict{{Window: 0, Choice: "replace", Reason: "resolved"}}
	revised, err := applyASRWindowReview(base, source, windows, alternatives, choices)
	if err != nil {
		t.Fatal(err)
	}
	e := asrWindowEvidence{Base: baseRef, Hypotheses: save([]asrHypothesis{{Window: w}}), Decisions: []asrWindowVerdict{{Window: 0, Choice: "uncertain", Reason: "needs focus", FocusWords: []int{1}}}, Result: save(revised), Focus: []asrFocusReceipt{{Window: 0, Targets: []int{1}, Probes: save(measured), Decision: decision}}}
	ref := save(e)
	if got, err := replayASRWindowReview(ctx, store, source, baseRef, ref); err != nil || got != e.Result {
		t.Fatal(got, err)
	}
	if _, err := replayASRWindowReview(ctx, store, source, e.Result, ref); err == nil {
		t.Fatal("different base accepted")
	}
	e.Result = baseRef
	if _, err := replayASRWindowReview(ctx, store, source, baseRef, save(e)); err == nil {
		t.Fatal("different result accepted")
	}
	e.Result = save(revised)
	e.Focus = nil
	if _, err := replayASRWindowReview(ctx, store, source, baseRef, save(e)); err == nil {
		t.Fatal("unresolved focus accepted")
	}
}
