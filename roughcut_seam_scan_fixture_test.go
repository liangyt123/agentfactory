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
