package main

import (
	"context"
	"os"
	"slices"
	"testing"

	"github.com/liangyt123/agentfactory/videoingest"
)

// Private production inputs stay outside Git. This opt-in probe remeasures
// source PCM with the production scanner and can assert known tail IDs.
func TestRoughcutSeamPrivateSourceFixture(t *testing.T) {
	source, planPath, approvalPath := os.Getenv("AF_SEAM_SOURCE"), os.Getenv("AF_SEAM_PLAN"), os.Getenv("AF_SEAM_APPROVAL")
	if source == "" || planPath == "" || approvalPath == "" {
		t.Skip("provide explicit private seam fixture paths")
	}
	var p videoingest.RoughCutPlan
	var a videoingest.CutApproval
	if err := decodeCutFile(planPath, &p); err != nil {
		t.Fatal(err)
	}
	if err := decodeCutFile(approvalPath, &a); err != nil {
		t.Fatal(err)
	}
	flags, err := videoingest.ScreenRoughcutRetakeSeams(context.Background(), source, videoingest.FFmpegToolchain{}, p, a.IDs)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, f := range flags {
		ids = append(ids, f.CandidateID)
	}
	t.Logf("signal IDs (not audio verdicts): %v", ids)
	if id := os.Getenv("AF_SEAM_EXPECT_SIGNAL"); id != "" && !slices.Contains(ids, id) {
		t.Fatalf("known seam did not raise a signal: %s", id)
	}
	if id := os.Getenv("AF_SEAM_EXPECT_NO_SIGNAL"); id != "" && slices.Contains(ids, id) {
		t.Fatalf("known clean seam raised a signal: %s", id)
	}
}

func TestRoughcutSeamPrivateProtectedPlan(t *testing.T) {
	planPath, approvalPath, manifest, transcript := os.Getenv("AF_SEAM_PLAN"), os.Getenv("AF_SEAM_APPROVAL"), os.Getenv("AF_SEAM_MANIFEST"), os.Getenv("AF_SEAM_TRANSCRIPT")
	if planPath == "" || approvalPath == "" || manifest == "" || transcript == "" {
		t.Skip("provide explicit private seam plan and ASR paths")
	}
	var p videoingest.RoughCutPlan
	var a videoingest.CutApproval
	var speech videoingest.Speech
	var m roughcutSeamManifest
	for name, v := range map[string]any{planPath: &p, approvalPath: &a, manifest: &m, transcript: &speech} {
		if err := decodeCutFile(name, v); err != nil {
			t.Fatal(err)
		}
	}
	windows, err := bindRoughcutSeams(p, a, speech, m)
	if err != nil {
		t.Fatal(err)
	}
	if path := os.Getenv("AF_SEAM_EXPORT_WINDOWS"); path != "" {
		if err := writeLocalVideoJSON(path, windows); err != nil {
			t.Fatal(err)
		}
	}
	old, err := videoingest.BuildRoughCutEDL(p, a.IDs)
	if err != nil {
		t.Fatal(err)
	}
	out, _, _, err := prepareSeamOnset(p, speech, m, old)
	if err != nil {
		t.Fatal(err)
	}
	out.Candidates = slices.Clone(out.Candidates)
	for _, patch := range m.Seams {
		i := slices.IndexFunc(out.Candidates, func(c videoingest.CutCandidate) bool { return c.ID == patch.CandidateID })
		out.Candidates[i].Range.EndMS = patch.NewEndMS
		out.Candidates[i].AcousticFrames = nil
	}
	next, err := videoingest.BuildRoughCutEDL(out, a.IDs)
	if err != nil {
		t.Fatal(err)
	}
	if err := ensureSeamsOnly(old, next, m.Seams); err != nil {
		t.Fatal(err)
	}
	if path := os.Getenv("AF_SEAM_READ_HYPOTHESES"); path != "" {
		var h []asrHypothesis
		if err := decodeCutFile(path, &h); err != nil {
			t.Fatal(err)
		}
		if len(h) != len(windows) {
			t.Fatal("independent probe coverage mismatch")
		}
		var guard []asrHypothesis
		if gp := os.Getenv("AF_SEAM_READ_GUARD"); gp != "" {
			if err := decodeCutFile(gp, &guard); err != nil {
				t.Fatal(err)
			}
			if len(guard) != len(windows) {
				t.Fatal("independent short probe coverage mismatch")
			}
		}
		for i, s := range m.Seams {
			var g *asrHypothesis
			if len(guard) == len(windows) {
				g = &guard[i]
			}
			conflict, err := validateSeamReadback(out, old, s, windows[i], h[i], g)
			if err != nil {
				t.Errorf("%s: %v", s.CandidateID, err)
			} else if conflict {
				t.Logf("%s next retained word supported by short probe; actual-audio conflict still requires review", s.CandidateID)
			} else {
				t.Logf("%s complete independent guard passed", s.CandidateID)
			}
		}
	}
	t.Logf("structural dry run only (%d edges): %d → %d frames; no listening or approval was fabricated", len(m.Seams), old.OutputFrames, next.OutputFrames)
}
