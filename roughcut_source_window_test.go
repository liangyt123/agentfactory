package main

import (
	"context"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScopedSourceSpeechIsMeasuredAndRejectsPartialWords(t *testing.T) {
	raw := videoingest.Source{SHA256: strings.Repeat("1", 64), DurationMS: 1000}
	clip := videoingest.Source{SHA256: strings.Repeat("2", 64), DurationMS: 220}
	sp := videoingest.Speech{SchemaVersion: "agentfactory.asr/v1", Provider: "faster-whisper/1.2", Model: "sha256:private", Language: "zh", SourceSHA256: raw.SHA256, DurationMS: 1000, Segments: []videoingest.SpeechSegment{{Text: "甲乙", Start: .180, End: .620, Words: []videoingest.SpeechWord{{Start: .180, End: .300, Text: "甲", Probability: .8}, {Start: .4, End: .620, Text: "乙", Probability: .9}}}}}
	edl := videoingest.RoughCutEDL{FPS: 30, OutputFrames: 24, Keep: []videoingest.TimelineSpan{{Source: videoingest.FrameRange{Start: 6, End: 30}, Output: videoingest.FrameRange{Start: 0, End: 24}, AudioSource: &videoingest.SampleRange{Start: 10080, End: 48000}}}}
	out, err := scopedSourceSpeech(sp, raw, clip, edl, 190, 410)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Segments) != 1 || out.Segments[0].Text != "乙" || out.Segments[0].Start != 0 || out.Segments[0].End != .220 || out.Segments[0].Words[0].Probability != .9 || out.Provider != rawWindowProvider {
		t.Fatalf("incorrect measured word: %#v", out)
	}
	if _, err = scopedSourceSpeech(sp, raw, clip, edl, 191, 410); err == nil {
		t.Fatal("accepted scope that cut a spoken word")
	}
	if _, err = scopedSourceSpeech(sp, raw, clip, edl, 190, 409); err == nil {
		t.Fatal("accepted truncated end word")
	}
	if _, err = scopedSourceSpeech(sp, raw, clip, edl, 0, 410); err == nil {
		t.Fatal("accepted internal audio edit that cuts a word")
	}
	if err = verifyScopedSourceClock(context.Background(), nil, clip, out); err == nil {
		t.Fatal("replay accepted naked projection")
	}
}

// Independent pre-existing native source scope: optional real-media regression;
// no source audio is included in the checkout.
func TestSourceScopeRealMediaReplay(t *testing.T) {
	root := os.Getenv("AF_SCOPE_REAL_FIXTURE")
	if root == "" {
		t.Skip("private source/clock fixtures not installed")
	}
	ctx := context.Background()
	store, err := artifact.NewFilesystem(filepath.Join(root, "af-real.xOOYip/artifacts"), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	re := filepath.Join(root, "chip-pair-dec18")
	valid := filepath.Join(re, "native-aligned", "source.mp4")
	id, err := videoingest.InspectScopedEditingSource(ctx, valid, videoingest.FFmpegToolchain{}, 1809)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = videoingest.InspectScopedEditingSource(ctx, filepath.Join(re, "native-window", "source.mp4"), videoingest.FFmpegToolchain{}, 1809); err == nil {
		t.Fatal("20ms short AAC admitted")
	}
	plan, err := parseRecipeArtifactRef(filepath.Join(re, "native-aligned", "plan-ref.json"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := artifact.ReadJSON[videoingest.RoughCutPlan](ctx, store, *plan, maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	s, err := artifact.ReadJSON[videoingest.Speech](ctx, store, p.Transcript, maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	if err := verifyScopedSourceClock(ctx, store, id, s); err != nil {
		t.Fatal(err)
	}
	s.Segments[0].Words[0].Text = "篡改"
	if err = verifyScopedSourceClock(ctx, store, id, s); err == nil {
		t.Fatal("forged subtitle accepted by native replay")
	}
}
