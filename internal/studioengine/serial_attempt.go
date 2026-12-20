package studioengine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
)

func (e engine) PrivateSerial() bool { return e.privateSerial }

func IsWaitingForLocalAssets(err error) bool {
	var b *Blocked
	return errors.As(err, &b) && b.Code == "waiting_assets"
}

type serialAttempt struct {
	output, prior string
	assetArgs     []string
	finished      bool
}

// This is the existing Studio order directory. The producer requires a fresh
// output on resume; do not overwrite its reports, original source or media.
func selectSerialAttempt(ctx context.Context, r Request) (serialAttempt, error) {
	var out serialAttempt
	if err := os.Mkdir(r.OutputDir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return out, blocked("storage_unavailable")
	}
	if info, err := os.Lstat(r.OutputDir); err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return out, blocked("output_conflict")
	}
	args, err := serialAssetArgs(ctx, r.OutputDir)
	if err != nil {
		return out, err
	}
	next := 1
	for ; next <= 4; next++ {
		attempt := filepath.Join(r.OutputDir, fmt.Sprintf("attempt-%02d", next))
		info, statErr := os.Lstat(attempt)
		if errors.Is(statErr, os.ErrNotExist) {
			break
		}
		if statErr != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
			return out, blocked("output_conflict")
		}
		out.prior = attempt
	}
	if out.prior != "" {
		var report finalReport
		endErr := readSerialJSON(filepath.Join(out.prior, "run.json"), receiptLimit, &report)
		if endErr == nil {
			if report.SourceSHA256 != r.SourceSHA256 || report.Schema != "agentfactory.local-video-run/v1" {
				return out, blocked("interrupted_unverified")
			}
			if report.Status == privateReviewedStatus || report.Stage == "complete" {
				out.output, out.finished = out.prior, true
				return out, nil // all receipts are independently checked again
			}
			if !isAssetWait(report, r.SourceSHA256) {
				return out, blocked("quality_not_accepted")
			}
		} else if !errors.Is(endErr, os.ErrNotExist) || !serialProcessLifetimeBound() {
			return out, blocked("interrupted_unverified")
		}
		var previous []string
		if err := readSerialJSON(out.prior+".inputs.json", 8192, &previous); err != nil {
			return out, blocked("interrupted_unverified")
		}
		unchanged := slices.Equal(previous, args)
		if endErr == nil && unchanged {
			return out, blocked("waiting_assets")
		}
		if endErr != nil && !unchanged {
			return out, blocked("interrupted_unverified")
		}
		// An interrupted ASR call without a committed reference is ambiguous.
		// Stop rather than running ASR again. Existing CLI revalidates these
		// checkpoint bytes, original media, ASR provenance and rule on resume.
		if !fileConfig(filepath.Join(out.prior, "source-asr-plan-ref.json"), false) &&
			!fileConfig(filepath.Join(out.prior, "accepted-roughcut-ref.json"), false) &&
			!fileConfig(filepath.Join(out.prior, "single-pass-original-asr-ref.json"), false) {
			return out, blocked("interrupted_unverified")
		}
	}
	if next > 4 {
		return out, blocked("recovery_budget_exhausted")
	}
	out.output = filepath.Join(r.OutputDir, fmt.Sprintf("attempt-%02d", next))
	if err := writeAttemptInputs(out.output+".inputs.json", args); err != nil {
		return out, err
	}
	if len(args) != 0 {
		out.assetArgs = args[:len(args)-1] // final field is the locked library identity
	}
	return out, nil
}

func writeAttemptInputs(path string, args []string) error {
	// Idempotent if a process stopped before creating its fresh output.
	var old []string
	if err := readSerialJSON(path, 8192, &old); err == nil {
		if slices.Equal(old, args) {
			return nil
		}
		return blocked("interrupted_unverified")
	} else if !errors.Is(err, os.ErrNotExist) {
		return blocked("interrupted_unverified")
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_EXCL|os.O_CREATE, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(raw)
	return errors.Join(err, f.Sync(), f.Close())
}

func readSerialJSON(path string, limit int64, out any) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > limit {
		return blocked("interrupted_unverified")
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(raw)) != info.Size() {
		return blocked("interrupted_unverified")
	}
	return json.Unmarshal(raw, out)
}

// Consume only existing authorized local CAS and reveal/carry receipts. The
// operator atomically places the library ref last; no UI upload or network
// provider can fill these slots. The producer validates all source bindings.
func serialAssetArgs(ctx context.Context, job string) ([]string, error) {
	lib := filepath.Join(job, "asset-library-ref.json")
	if _, err := os.Lstat(lib); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	reveal := filepath.Join(job, "asset-reveal-approval.json")
	refHash, err1 := serialAssetHash(ctx, lib, 4096)
	revealHash, err2 := serialAssetHash(ctx, reveal, 24<<10)
	if err1 != nil || err2 != nil {
		return nil, blocked("asset_approval_invalid")
	}
	args := []string{"-asset-library", lib, "-asset-scene-cues", "-asset-reveal-approval", reveal, "-asset-reveal-sha256", revealHash}
	carry := filepath.Join(job, "asset-carry-approval.json")
	if _, err := os.Lstat(carry); !errors.Is(err, os.ErrNotExist) {
		sha, err := serialAssetHash(ctx, carry, 24<<10)
		if err != nil {
			return nil, blocked("asset_approval_invalid")
		}
		args = append(args, "-asset-carry-approval", carry, "-asset-carry-sha256", sha)
	}
	// Carry the source ref digest in the identity as well. The CLI verifies
	// the exact content-addressed library against the reveal approval.
	return append(args, refHash), nil
}

func serialAssetHash(ctx context.Context, path string, limit int64) (string, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > limit {
		return "", blocked("asset_approval_invalid")
	}
	return fileSHA(ctx, path)
}
