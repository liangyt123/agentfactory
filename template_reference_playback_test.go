package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

func TestSplitCandidateRejectsMissingOrSelfReviewer(t *testing.T) {
	author, err := newDecisionProvider("external", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	author.agentPull = true
	ctx := context.WithValue(t.Context(), releaseContextKey{}, &releaseRuntime{})
	for _, review := range []*decisionProvider{nil, author, {kind: "external", reviewOnly: true, bridge: &decisionBridge{privateTemplateReview: true, supportsVideo: true}}} {
		c := context.WithValue(ctx, candidateReviewerKey{}, &candidateReviewer{Author: author, Review: review})
		if _, err := candidateReviewProvider(c, author); !errors.Is(err, errReferencePreflight) {
			t.Fatalf("missing, self or non-AV reviewer: %v", err)
		}
		if err := preflightReferenceReview(c, author); !errors.Is(err, errReferencePreflight) {
			t.Fatalf("preflight admitted invalid route: %v", err)
		}
	}
	// Normal (non split) provider resolution is unchanged.
	if p, e := candidateReviewProvider(ctx, author); e != nil || p != author {
		t.Fatal(p, e)
	}
}

func TestIndependentReviewerTransportOnlyAndFresh(t *testing.T) {
	// These synthetic bytes intentionally prove transport and freshness only.
	// They are not a playback certification and this fixture never renders.
	author, err := newDecisionProvider("external", 4*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	author.agentPull = true
	root := t.TempDir()
	if err := author.bind(root); err != nil {
		t.Fatal(err)
	}
	review, err := newDecisionProvider("external", 4*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	review.reviewOnly = true
	c := context.WithValue(t.Context(), candidateReviewerKey{}, &candidateReviewer{Author: author, Review: review})
	if err := bindCandidateReviewer(c, root); err != nil {
		t.Fatal(err)
	}
	type verdict struct {
		Status string `json:"status"`
	}
	var prior, prevChallenge string
	var calls int
	review.bridge = &decisionBridge{privateTemplateReview: true, supportsVideo: true, supportsMixedMedia: true, slots: make(chan struct{}, 1)}
	media := []decisionMedia{{Bytes: []byte("synthetic decoded candidate fixture, no playback"), Type: "video/mp4", Role: "candidate"}, {Bytes: []byte("synthetic selected reference fixture"), Type: "video/mp4", Role: "selected reference"}}
	review.bridge.review = func(ctx context.Context, path, sha string) (json.RawMessage, error) {
		calls++
		raw, e := readDecision(path)
		if e != nil {
			return nil, e
		}
		var req decisionRequest
		if e = decodeDecision(raw, &req); e != nil {
			return nil, e
		}
		if req.ReviewChallenge == "" || req.ReviewChallenge == prevChallenge || req.PullDeadline != nil || len(req.Attachments) != 2 ||
			req.Attachments[0].SHA256 != digest(media[0].Bytes) || req.Attachments[1].SHA256 != digest(media[1].Bytes) {
			return nil, errors.New("private live request not bound to intervals and evidence")
		}
		prevChallenge = req.ReviewChallenge
		var s bytes.Buffer
		if e = runDecisionNext([]string{"-run", root}, &s); e != nil || !strings.Contains(s.String(), "waiting") || strings.Contains(s.String(), req.ID) {
			return nil, errors.New("producer could see the independent review request")
		}
		args := []string{"-request", path, "-request-sha256", sha, "-reviewer", "planning agent"}
		if err := runDecisionSubmit(args, strings.NewReader(`{"status":"pass"}`)); err == nil || !strings.Contains(err.Error(), "file submission forbidden") {
			return nil, fmt.Errorf("producer file accepted or wrong marker: %v", err)
		}
		if _, e = os.Lstat(filepath.Join(filepath.Dir(path), "response.json")); !os.IsNotExist(e) {
			return nil, errors.New("producer created a review response file")
		}
		if prior == "" {
			prior = sha
		} else {
			sha = prior
		} // Valid previous envelope; invalid for this request.
		return json.Marshal(decisionResponse{Schema: "agentfactory.external-decision-response/v1", RequestSHA256: sha, Reviewer: "isolated synthetic transport", Result: json.RawMessage(`{"status":"pass"}`)})
	}
	run := func() (verdict, error) {
		return externalMediaDecision(c, review, "scene-visual-full-story", "same candidate fingerprint and frozen reference across attempts", media, func(v verdict) error {
			if v.Status != "pass" {
				return errors.New("test verdict malformed")
			}
			return nil
		})
	}
	if v, err := run(); err != nil || v.Status != "pass" || calls != 1 {
		t.Fatal(v, err, calls)
	}
	if _, err := run(); err == nil || !strings.Contains(err.Error(), "identity mismatch") || calls != 2 {
		t.Fatal(err, calls)
	}
	files, err := filepath.Glob(filepath.Join(review.root, "*", "accepted.json"))
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	raw, err := readDecision(filepath.Join(filepath.Dir(files[0]), "bridge-reply.json"))
	if err != nil {
		t.Fatal(err)
	}
	var receipt map[string]any
	b, err := readDecision(files[0])
	if err != nil || json.Unmarshal(b, &receipt) != nil || receipt["response_sha256"] != digest(raw) {
		t.Fatal("audited bytes differ from direct transport receipt", err)
	}
	if _, err := externalMediaDecision(c, review, "caption-text-preflight", "test disallowed production use", media, func(v verdict) error { return nil }); err == nil || calls != 2 {
		t.Fatal("review bridge used for a production decision", err, calls)
	}
}
