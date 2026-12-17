package studioengine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func mockPut(t *testing.T, s artifact.Store, o any) artifact.Ref {
	t.Helper()
	raw, err := json.Marshal(o)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := s.Put(context.Background(), bytes.NewReader(raw), "application/json")
	if err != nil {
		t.Fatal(err)
	}
	return ref
}

func TestVerifyFinalUsesPinnedRuleAndRealArtifactHash(t *testing.T) {
	ctx := context.Background()
	out := t.TempDir()
	store, err := artifact.NewFilesystem(filepath.Join(out, "cas"), receiptLimit)
	if err != nil {
		t.Fatal(err)
	}
	profile := mockPut(t, store, map[string]string{"kind": "private-profile"})
	v, err := templaterules.Register(ctx, filepath.Join(out, "rules.sqlite"), templaterules.Version{
		Name: "one", Version: "1", TemplateSHA256: strings.Repeat("a", 64),
		Evidence: templaterules.Ref{SHA256: profile.SHA256, Size: profile.Size, MediaType: profile.MediaType},
		Rule:     templaterules.Rule{Policy: templaterules.Policy, MedianShotFrames: 48, Mechanisms: []templaterules.Mechanism{{Role: "establish", Structure: "presenter", Progression: "clean-cut"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	final := filepath.Join(out, "final.mp4")
	data := []byte("test bytes, not a playable video")
	sum := sha256.Sum256(data)
	id := hex.EncodeToString(sum[:])
	plan := mockPut(t, store, map[string]string{"kind": "test-plan"})
	render := mockPut(t, store, map[string]any{"plan": plan, "receipt": map[string]string{"status": "rendered_structural_checks_passed", "video_sha256": id}})
	ref := mockPut(t, store, map[string]artifact.Ref{"render": render})
	editorial := mockPut(t, store, map[string]any{"reference": profile, "candidate": plan, "video_sha256": id})
	review := mockPut(t, store, map[string]any{"render": render, "review": map[string]string{"status": "retained_text_agrees_with_output_asr"}})
	selected := mockPut(t, store, map[string]any{"template_rule": v})
	r := finalReport{Schema: "agentfactory.local-video-run/v1", Stage: "complete", Status: "template_editorial_checks_passed",
		Final: final, TemplateCheck: editorial, FinalReview: review, Rule: selected, Steps: map[string]artifact.Ref{"render": ref}}
	write := func(path string, b []byte) {
		t.Helper()
		if err := os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeReport := func(r finalReport) {
		t.Helper()
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		write(filepath.Join(out, "run.json"), b)
	}
	write(final, data)
	writeReport(r)
	if found, err := verifyFinal(ctx, store, out, v); err != nil || found != id {
		t.Fatalf("verifyFinal=%q, %v", found, err)
	}
	for _, test := range []struct {
		name   string
		change func(*finalReport)
	}{
		{"render_only", func(r *finalReport) { r.Status = "candidate_needs_review" }},
		{"skip_audio", func(r *finalReport) { r.SkipAudio = true }},
		{"missing_receipt", func(r *finalReport) { r.TemplateCheck = artifact.Ref{} }},
		{"wrong_render_review", func(r *finalReport) { r.FinalReview = editorial }},
		{"candidate_path", func(r *finalReport) { r.Final = filepath.Join(out, "candidate", "final.mp4") }},
		{"unbound_rule", func(r *finalReport) { r.Rule = mockPut(t, store, map[string]string{"name": "changed"}) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			bad := r
			test.change(&bad)
			writeReport(bad)
			if _, e := verifyFinal(ctx, store, out, v); e == nil {
				t.Fatal("accepted invalid report")
			}
		})
	}
	writeReport(r)
	sourceSHA, skillSHA := strings.Repeat("c", 64), strings.Repeat("d", 64)
	if _, err := VerifyCandidateVideo(ctx, store, out, v, sourceSHA, skillSHA); err == nil {
		t.Fatal("regular production receipt did not bind a candidate")
	}
	candidate := r
	candidate.SourceSHA256, candidate.CandidateSkillSHA256 = sourceSHA, skillSHA
	writeReport(candidate)
	if got, err := VerifyCandidateVideo(ctx, store, out, v, sourceSHA, skillSHA); err != nil || got != id {
		t.Fatalf("candidate verification %q: %v", got, err)
	}
	for _, mutate := range []func(*finalReport){
		func(x *finalReport) { x.SourceSHA256 = strings.Repeat("e", 64) },
		func(x *finalReport) { x.CandidateSkillSHA256 = strings.Repeat("e", 64) },
		func(x *finalReport) { x.ResumedFrom = "old-run" },
	} {
		x := candidate
		mutate(&x)
		writeReport(x)
		if _, err := VerifyCandidateVideo(ctx, store, out, v, sourceSHA, skillSHA); err == nil {
			t.Fatal("stale candidate evidence accepted")
		}
	}
	writeReport(r)
	write(final, []byte("wrong content"))
	if _, err = verifyFinal(ctx, store, out, v); err == nil {
		t.Fatal("accepted wrong output bytes")
	}
}

func TestMissingEngineDoesNotAdvanceJob(t *testing.T) {
	p := t.TempDir()
	e := engine{}
	_, err := e.Run(context.Background(), Request{
		Kind: "render", Workspace: p, SourcePath: filepath.Join(p, "source.mp4"), SourceSHA256: strings.Repeat("a", 64),
		OutputDir: filepath.Join(p, "output"), Selection: "tmpl_" + strings.Repeat("1", 32) + "@1",
	}, func(string) error { t.Fatal("advanced"); return nil })
	var b *Blocked
	if !errors.As(err, &b) || b.Code != "engine_unavailable" {
		t.Fatalf("got %v", err)
	}
}

func TestProgressUsesOnlyKnownStages(t *testing.T) {
	var got []string
	p := &progressWriter{stage: func(s string) error { got = append(got, s); return nil }}
	for _, s := range []string{"private log\nVideo stage sta", "rted: original_offline_asr\nVideo stage started: source_asr_window_review\n", strings.Repeat("X", 3000) + "\nVideo stage started: template_scene_planning\n", "Video stage started: production_dag\nVideo stage started: template_quality_review\n"} {
		if _, err := p.Write([]byte(s)); err != nil {
			t.Fatal(err)
		}
	}
	if want := []string{"transcribe", "direct", "render", "verify"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestPrivatePathRejectsPathOutsideWorkspaceAndSymlinks(t *testing.T) {
	p := t.TempDir()
	if !privatePath(p, filepath.Join(p, "out")) || privatePath(p, filepath.Join(filepath.Dir(p), "out")) {
		t.Fatal("unexpected containment result")
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(p, "redirect")); err != nil {
		t.Skip(err)
	}
	if privatePath(p, filepath.Join(p, "redirect", "out")) {
		t.Fatal("allowed path through symlink")
	}
}
