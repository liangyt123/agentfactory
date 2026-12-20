package studioengine

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/liangyt123/agentfactory/internal/videoproduction"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestSerialUsesSameOrderAcrossCheckpointAndAuthorizedAssetArrival(t *testing.T) {
	ctx := context.Background()
	job := filepath.Join(t.TempDir(), "same-order")
	source := strings.Repeat("9", 64)
	req := Request{OutputDir: job, SourceSHA256: source}
	before, err := selectSerialAttempt(ctx, req)
	if err != nil || before.prior != "" || len(before.assetArgs) != 0 {
		t.Fatalf("initial selection: %#v %v", before, err)
	}
	if err := os.Mkdir(before.output, 0700); err != nil {
		t.Fatal(err)
	}
	write := func(path, raw string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = selectSerialAttempt(ctx, req); err == nil {
		t.Fatal("interrupted work without ASR evidence must not start a new attempt")
	}
	// Synthetic checkpoint fixture: actual CAS/media proof validation is in
	// video-produce, not the filesystem selection adapter exercised here.
	write(filepath.Join(before.output, "single-pass-original-asr-ref.json"), "{}")
	if serialProcessLifetimeBound() {
		restarted, err := selectSerialAttempt(ctx, req)
		if err != nil || restarted.prior != before.output || restarted.output == before.output {
			t.Fatalf("resume selection: %#v %v", restarted, err)
		}
		// No real second attempt was started. Clear its test-only prelaunch
		// identity before proceeding to the alternative asset-wait case.
		if err = os.Remove(restarted.output + ".inputs.json"); err != nil {
			t.Fatal(err)
		}
	}
	report, _ := json.Marshal(finalReport{State: videoproduction.State{SourceSHA256: source, SchemaVersion: videoproduction.RunSchema, Stage: videoproduction.StageAssetWait, Status: videoproduction.WaitingAssets}})
	write(filepath.Join(before.output, "run.json"), string(report))
	if _, err = selectSerialAttempt(ctx, req); !IsWaitingForLocalAssets(err) {
		t.Fatalf("no retry without changed approved inputs: %v", err)
	}
	write(filepath.Join(job, "asset-reveal-approval.json"), "{}")
	write(filepath.Join(job, "asset-library-ref.json"), "{}")
	after, err := selectSerialAttempt(ctx, req)
	if err != nil || after.prior != before.output || after.output != filepath.Join(job, "attempt-02") ||
		!slices.Contains(after.assetArgs, "-asset-reveal-sha256") {
		t.Fatalf("did not reuse same order after local evidence: %#v %v", after, err)
	}
	if _, err := os.Stat(filepath.Join(before.output, "run.json")); errors.Is(err, os.ErrNotExist) {
		t.Fatal("resume must never overwrite original evidence")
	}
}
