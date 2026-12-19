package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/internal/storyplayback"
	"github.com/liangyt123/agentfactory/templaterules"
)

func TestTemplateWitnessesDoNotBorrowFromAnotherSelectorOrChangedClip(t *testing.T) {
	root := t.TempDir()
	r := releasedRule{entry: frozenEntry{Selector: "weather@one", ProfileSHA: strings.Repeat("2", 64)}, rule: templaterules.Resolved{Version: templaterules.Version{TemplateSHA256: strings.Repeat("3", 64)}, Digest: strings.Repeat("4", 64)}}
	dir := filepath.Join(root, r.rule.Digest)
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	b := []byte(strings.Repeat("witness fixture ", 100))
	ref := storyplayback.Reference{Schema: "agentfactory.reference-playback/v1", Selector: r.entry.Selector, Rule: r.rule.Digest, Source: r.rule.TemplateSHA256, Profile: r.entry.ProfileSHA, Frames: 95, Clips: []storyplayback.Clip{{Start: 32, End: 95, SHA: digest(b)}}}
	m, err := json.Marshal(ref)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), m, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "00.mp4"), b, 0600); err != nil {
		t.Fatal(err)
	}
	got, media, err := privateReferenceWitnesses(r, root)
	if err != nil || got.Digest() != ref.Digest() || len(media) != 1 {
		t.Fatalf("failed witness binding: %v", err)
	}
	other := r
	other.entry.Selector = "other@one"
	if _, _, err := privateReferenceWitnesses(other, root); err == nil {
		t.Fatal("cross-template witness accepted")
	}
	if err := os.WriteFile(filepath.Join(dir, "00.mp4"), append(b, '!'), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := privateReferenceWitnesses(r, root); err == nil {
		t.Fatal("changed reference bytes accepted")
	}
	if isolatedTemplateReview(&decisionProvider{agentPull: true}) || isolatedTemplateReview(&decisionProvider{bridge: &decisionBridge{supportsVideo: true}}) {
		t.Fatal("human-file or unapproved external route may not receive a private reference")
	}
}

func TestPrivateTemplateEnrollmentExtractsPlayableAudioVideoAndRejectsSubstitutions(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(t.TempDir(), "original.mp4")
	ff := exec.CommandContext(t.Context(), "ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=144x256:r=30", "-f", "lavfi", "-i", "sine=frequency=330:sample_rate=48000", "-t", "2", "-c:v", "libx264", "-threads", "1", "-c:a", "aac", file)
	if msg, err := ff.CombinedOutput(); err != nil {
		t.Fatalf("encode real private-reference fixture: %v %s", err, msg)
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	r := releasedRule{entry: frozenEntry{Selector: "demo@one", ProfileSHA: strings.Repeat("2", 64)}, rule: templaterules.Resolved{Version: templaterules.Version{TemplateSHA256: digest(raw)}, Digest: strings.Repeat("4", 64)}}
	var receipt bytes.Buffer
	if err := enrollPrivateReference(t.Context(), r, file, root, "0:30,30:60", &receipt); err != nil {
		t.Fatal(err)
	}
	ref, media, err := privateReferenceWitnesses(r, root)
	if err != nil || len(media) != 2 || ref.Clips[0].SHA == ref.Clips[1].SHA || !strings.Contains(receipt.String(), ref.Digest()) {
		t.Fatalf("missing distinct source witnesses: %v", err)
	}
	for _, clip := range []string{"00.mp4", "01.mp4"} {
		path := filepath.Join(root, r.rule.Digest, clip)
		cmd := exec.CommandContext(t.Context(), "ffprobe", "-v", "error", "-count_frames", "-show_entries", "stream=codec_type,nb_read_frames", "-of", "csv=p=0", path)
		got, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(got), "video,30") || !strings.Contains(string(got), "audio,") {
			t.Fatalf("expected 30 real decoded frames and audio: %s %v", got, err)
		}
	}
	wrong := r
	wrong.rule.TemplateSHA256 = strings.Repeat("f", 64)
	if err := enrollPrivateReference(t.Context(), wrong, file, root, "0:30", &receipt); err == nil {
		t.Fatal("source not matching frozen template was accepted")
	}
	ctx := context.WithValue(t.Context(), releaseContextKey{}, &releaseRuntime{active: r})
	if err := preflightReferenceReview(ctx, &decisionProvider{agentPull: true}); !errors.Is(err, errReferencePreflight) {
		t.Fatal("release may not await a human or treat a handoff as an automatic reviewer")
	}
}
