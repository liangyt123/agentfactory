package main

import (
	"encoding/json"
	"os"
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
