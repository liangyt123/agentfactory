package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestPreviewTranscriptRequiresExactPCM(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("FFmpeg unavailable")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("FFprobe unavailable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	dir := t.TempDir()
	preview := filepath.Join(dir, "preview.m4a")
	actual := filepath.Join(dir, "actual.mp4")
	changed := filepath.Join(dir, "changed.mp4")
	run := func(args ...string) {
		t.Helper()
		if raw, err := exec.CommandContext(ctx, "ffmpeg", append([]string{"-v", "error", "-nostdin", "-n"}, args...)...).CombinedOutput(); err != nil {
			t.Fatal(err, string(raw))
		}
	}
	run("-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000:duration=3", "-c:a", "aac", preview)
	run("-f", "lavfi", "-i", "color=c=blue:s=160x90:r=30:d=3", "-i", preview, "-c:v", "libx264", "-c:a", "copy", actual)
	run("-i", actual, "-c:v", "copy", "-af", "volume=0.5", "-c:a", "aac", changed)
	tools := videoingest.FFmpegToolchain{}
	identity, err := videoingest.MeasureASRAudioInput(ctx, preview, tools)
	if err != nil {
		t.Fatal(err)
	}
	store, err := artifact.NewFilesystem(filepath.Join(dir, "artifacts"), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(preview)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := store.Put(ctx, f, "audio/mp4")
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	// Synthetic transcript only exercises exact-input transfer validation;
	// the tone is not speech or an ASR accuracy test.
	speech := videoingest.Speech{SchemaVersion: "agentfactory.asr/v1", SourceSHA256: identity.MediaSHA256, DurationMS: identity.DurationMS, Provider: "fixture", Model: "fixture", Language: "en", Segments: []videoingest.SpeechSegment{{Start: .5, End: 1, Text: "fixture", Words: []videoingest.SpeechWord{{Start: .5, End: 1, Text: "fixture", Probability: 1}}}}}
	transcript, err := saveJSON(ctx, store, speech)
	if err != nil {
		t.Fatal(err)
	}
	e := roughcutAudioEvidence{Audio: ref, Input: identity, Transcript: transcript}
	rebound, matched, err := bindPreviewTranscript(ctx, store, e, actual)
	if err != nil || !matched || rebound.SourceSHA256 == speech.SourceSHA256 || !sameRecipeJSON(rebound.Segments, speech.Segments) {
		t.Fatal(matched, err)
	}
	if _, matched, err := bindPreviewTranscript(ctx, store, e, changed); err != nil || matched {
		t.Fatal("changed PCM should force fresh ASR", matched, err)
	}
	e.Input.Samples++
	if _, _, err := bindPreviewTranscript(ctx, store, e, actual); err == nil {
		t.Fatal("tampered preview accepted")
	}
}

// Optional private-media test performs fresh ASR on the preview and compares
// it with the independently measured prior actual video, not a fabricated
// transcript or an assumed model response. No private files are checked in.
func TestAudioFirstRecordedEvidence(t *testing.T) {
	prior, source, artifacts := os.Getenv("AF_PERF_REPLAY_ROOT"), os.Getenv("AF_PERF_REPLAY_SOURCE"), os.Getenv("AF_PERF_REPLAY_ARTIFACTS")
	python, model := os.Getenv("AF_PERF_ASR_PYTHON"), os.Getenv("AF_PERF_ASR_MODEL")
	if prior == "" || source == "" || artifacts == "" || python == "" || model == "" {
		t.Skip("private source-bound ASR fixture unavailable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	store, err := artifact.NewFilesystem(artifacts, maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	var approval videoingest.CutApproval
	if err := decodeCutFile(filepath.Join(prior, "approval.json"), &approval); err != nil {
		t.Fatal(err)
	}
	plan, err := artifact.ReadJSON[videoingest.RoughCutPlan](ctx, store, approval.Plan, maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	attemptRef, err := parseRecipeArtifactRef(filepath.Join(prior, "actual-attempt-ref.json"))
	if err != nil || attemptRef == nil {
		t.Fatal(err)
	}
	a, err := artifact.ReadJSON[autoCutAttempt](ctx, store, *attemptRef, maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	m, err := capabilityRef(a.Results["roughcut"], "media")
	if err != nil {
		t.Fatal(err)
	}
	s, err := capabilityRef(a.Results["reasr"], "transcript")
	if err != nil {
		t.Fatal(err)
	}
	_, video, _, err := loadCompositionMedia(ctx, store, prior, m)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	start := time.Now()
	e, tokens, err := previewRoughcutAudio(ctx, store, productionResources{Source: source, OutputRoot: root, ASRPython: python, ASRModel: model}, plan, approval)
	if err != nil {
		t.Fatal(err)
	}
	previewTime := time.Since(start)
	actual, matched, err := bindPreviewTranscript(ctx, store, e, video)
	if err != nil || !matched {
		t.Fatal("real preview differs from actual audio", matched, err)
	}
	want, err := artifact.ReadJSON[videoingest.Speech](ctx, store, s, maxArtifact)
	if err != nil || !sameRecipeJSON(actual, want) {
		t.Fatal("fresh preview recognition differs from original real ASR", err)
	}
	segments := autoRetakeSegments(tokens)
	recall, err := recallActualRetakes(tokens)
	if err != nil || !sameRecipeJSON(segments, a.Segments) || validateRecallCoverage(a.Audit, recall, segments) != nil {
		t.Fatal("prior actual semantic evidence differs", err)
	}
	b, _ := json.Marshal(e.Input)
	t.Logf("fresh preview+ASR=%s, segments=%d, tokens=%d, exact previous ASR and review inputs, %s", previewTime, len(segments), len(tokens), b)
}
