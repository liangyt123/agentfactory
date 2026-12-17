package main

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestHistoricalTightFocusReplaysOriginalAnchorsWithoutChangingDefault(t *testing.T) {
	source := videoingest.Source{SHA256: strings.Repeat("c", 64), DurationMS: 15000}
	original := []videoingest.SpeechWord{{Start: 5, End: 5.2, Text: "锚", Probability: .9}, {Start: 5.2, End: 6, Text: "旧判", Probability: .4}}
	base := videoingest.Speech{SchemaVersion: "agentfactory.asr/v1", SourceSHA256: source.SHA256, DurationMS: 15000, Provider: "fixture", Model: "fixture", Language: "zh",
		Segments: []videoingest.SpeechSegment{{Start: 5, End: 6, Text: "锚旧判", Words: original}}}
	w := asrWindow{First: 0, End: 1, StartMS: 3000, EndMS: 9000}
	old, err := focusASRWindowsForReplay(base, w, historicalTightASRContext, 1)
	if err != nil || len(old) != 4 || old[2].StartMS != 4400 || old[2].EndMS != 7500 {
		t.Fatalf("incorrect historical probe geometry: %v / %v", old, err)
	}
	fresh, err := groupedFocusASRWindows(base, w, []int{1})
	if err != nil || fresh[2] == old[2] {
		t.Fatalf("current probe policy changed: %v / %v", fresh, err)
	}
	probes := make([]asrHypothesis, len(old))
	for i, w := range old {
		probes[i].Window = w
	}
	probes[2].Alternative = []videoingest.SpeechSegment{{Start: 5.25, End: 6, Text: "新判", Words: []videoingest.SpeechWord{{Start: 5.25, End: 6, Text: "新判", Probability: .9}}}}
	d := asrFocusDecision{Status: "resolved", Reason: "measured", Patches: []asrFocusPatch{{First: 0, End: 2, Parts: []asrFocusSpan{{Probe: -1, First: 0, End: 1}, {Probe: 2, First: 0, End: 1}}}}}
	got, err := fuseASRFocusForReplay(base, source, w, probes, d, historicalTightASRContext, 1)
	if err != nil || len(speechWords(got)) != 2 || speechWords(got)[0] != original[0] {
		t.Fatalf("valid old anchor not replayed: %v / %v", got, err)
	}
	if _, err := fuseASRFocus(base, source, w, probes, d, 1); err == nil {
		t.Fatal("historical anchor accepted on default policy")
	}
	if _, err := fuseASRFocusForReplay(base, source, w, probes, d, "unknown/v2", 1); err == nil {
		t.Fatal("unknown receipt version accepted")
	}
	bad := d
	bad.Patches = []asrFocusPatch{{First: 0, End: 2, Parts: []asrFocusSpan{{Probe: -1, First: 0, End: 2}}}}
	if _, err := fuseASRFocusForReplay(base, source, w, probes, bad, historicalTightASRContext, 1); err == nil {
		t.Fatal("historical anchor copied the disputed target")
	}
	gotProbes := append([]asrHypothesis(nil), probes...)
	gotProbes[2].Window = fresh[2]
	if _, err := fuseASRFocusForReplay(base, source, w, gotProbes, d, historicalTightASRContext, 1); err == nil {
		t.Fatal("different measured probe window passed replay")
	}
	bad.Patches = []asrFocusPatch{{First: 1, End: 2, Parts: []asrFocusSpan{{Probe: -1, First: 0, End: 1}, {Probe: 2, First: 0, End: 1}}}}
	if _, err := fuseASRFocusForReplay(base, source, w, probes, bad, historicalTightASRContext, 1); err == nil {
		t.Fatal("anchor outside patch accepted")
	}
}

func TestHistoricalASRPrivateReceiptReplaysExactArtifact(t *testing.T) {
	path, cas, basePath, reviewPath := os.Getenv("AF_HISTORIC_ASR_SOURCE"), os.Getenv("AF_HISTORIC_ASR_CAS"), os.Getenv("AF_HISTORIC_ASR_PLAN"), os.Getenv("AF_HISTORIC_ASR_REVIEW")
	if path == "" || cas == "" || basePath == "" || reviewPath == "" {
		t.Skip("explicit private source and original receipt required")
	}
	ctx := context.Background()
	src, err := videoingest.RoughCutSource(ctx, path, videoingest.FFmpegToolchain{})
	if err != nil {
		t.Fatal(err)
	}
	store, err := artifact.NewFilesystem(cas, maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	var p, r artifact.Ref
	if err := decodeCutFile(basePath, &p); err != nil {
		t.Fatal(err)
	}
	if err := decodeCutFile(reviewPath, &r); err != nil {
		t.Fatal(err)
	}
	base, err := artifact.ReadJSON[videoingest.RoughCutPlan](ctx, store, p, maxArtifact)
	if err != nil || base.Source != src {
		t.Fatalf("private source mismatch: %v", err)
	}
	e, err := artifact.ReadJSON[asrWindowEvidence](ctx, store, r, maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	got, err := replayASRWindowReview(ctx, store, src, base.Transcript, r)
	if err != nil || got != e.Result {
		t.Fatalf("exact approved result not reproduced: got %+v want %+v / %v", got, e.Result, err)
	}
	t.Logf("source %s / receipt %s -> exact approved transcript %s", src.SHA256, r.SHA256, got.SHA256)
}
