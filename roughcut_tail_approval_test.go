package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestSourceTailRealPrivateEvidence(t *testing.T) {
	source, m, p := os.Getenv("AF_TAIL_TEST_SOURCE"), os.Getenv("AF_TAIL_TEST_APPROVAL"), os.Getenv("AF_TAIL_TEST_PLAN")
	if source == "" || m == "" || p == "" {
		t.Skip("private real-source evidence fixture unavailable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var a videoingest.SourceTailApproval
	var plan videoingest.RoughCutPlan
	if err := decodeCutFile(m, &a); err != nil {
		t.Fatal(err)
	}
	if err := decodeCutFile(p, &plan); err != nil {
		t.Fatal(err)
	}
	store, err := artifact.NewFilesystem(filepath.Join(t.TempDir(), "cas"), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	got, err := bindSourceTailApproval(ctx, store, plan, source, videoingest.FFmpegToolchain{}, a)
	if err != nil {
		t.Fatal(err)
	}
	plan.Tail = &got
	edl, err := videoingest.BuildRoughCutEDL(plan, nil)
	if err != nil || edl.Keep[len(edl.Keep)-1].Source.End != a.CutFrame {
		t.Fatalf("wrong terminal composition: %v", err)
	}
	t.Log(fmt.Sprintf("source-frame cut=%d duration-removed=%d frames and two original-byte matches", a.CutFrame, edl.SourceFrames-edl.OutputFrames))
	a.AudioSHA256 = strings.Repeat("1", 64)
	if _, err := bindSourceTailApproval(ctx, store, plan, source, videoingest.FFmpegToolchain{}, a); err == nil {
		t.Fatal("altered evidence not blocked")
	}
}
