package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

type localVideoReadiness struct {
	Status              string `json:"status"`
	SourceSHA           string `json:"source_sha256"`
	RuleSHA             string `json:"rule_sha256"`
	AssetCoverage       string `json:"asset_coverage"`
	EditorialAcceptance string `json:"editorial_acceptance"`
}

func verifyLocalRenderRuntime(ctx context.Context, python string) error {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	browser := os.Getenv("HYPERFRAMES_BROWSER_PATH")
	if !filepath.IsAbs(browser) {
		return errors.New("set HYPERFRAMES_BROWSER_PATH to the installed headless browser before production")
	}
	if _, err := exec.LookPath(browser); err != nil {
		return fmt.Errorf("HyperFrames browser is not executable: %w", err)
	}
	probes := []struct {
		name string
		exe  string
		args []string
	}{
		{"headless browser", browser, []string{"--version"}},
		{"local ASR installation", python, []string{"-B", "-c", "import faster_whisper"}},
	}
	for _, p := range probes {
		buf := boundedRuntimeBuffer{limit: 4096}
		cmd := exec.CommandContext(ctx, p.exe, p.args...)
		cmd.Stdout, cmd.Stderr = &buf, &buf
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("%s readiness failed: %w (%s)", p.name, err, strings.TrimSpace(string(buf.Bytes())))
		}
	}
	if err := videoingest.CheckEditingFont(); err != nil {
		return err
	}
	// HyperFrames uses a private loopback HTTP server, even in offline runs.
	// Prove a local connection works in this exact process network namespace.
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp4", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("HyperFrames local loopback is unavailable: %w", err)
	}
	defer listener.Close()
	dial := net.Dialer{Timeout: 2 * time.Second}
	conn, err := dial.DialContext(ctx, "tcp4", listener.Addr().String())
	if err != nil {
		return fmt.Errorf("HyperFrames could not connect to its local loopback: %w", err)
	}
	return conn.Close()
}

func localReadinessReport(ctx context.Context, sourceSHA, db, selector, expected, cas, output string, plan *paragraphVisualPlan, assets *fineAssetConfig, reveal assetRevealApproval) (localVideoReadiness, error) {
	var out localVideoReadiness
	if _, err := os.Lstat(output); !errors.Is(err, os.ErrNotExist) {
		return out, errors.New("choose a new output directory for production")
	}
	parent := filepath.Dir(output)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return out, err
	}
	probe, err := os.CreateTemp(parent, ".video-ready-")
	if err != nil {
		return out, fmt.Errorf("production output is not writable: %w", err)
	}
	if err := errors.Join(probe.Close(), os.Remove(probe.Name())); err != nil {
		return out, err
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	store, err := artifact.NewFilesystem(cas, maxArtifact)
	if err != nil {
		return out, err
	}
	_, rule, err := resolveTemplateRuleProduction(ctx, store, db, selector)
	if err != nil {
		return out, fmt.Errorf("template SQLite/CAS readiness failed: %w", err)
	}
	if expected != "" && rule.Selection.Digest != expected {
		return out, errors.New("template rule digest differs from the pinned request")
	}
	out = localVideoReadiness{
		Status: "ready_for_planning", SourceSHA: sourceSHA, RuleSHA: rule.Selection.Digest,
		AssetCoverage:       "pending_typed_plan_and_approved_sources",
		EditorialAcceptance: "requires_actual_image_and_audio_review",
	}
	if err := verifyReadyAssetInputs(ctx, store, plan, assets, reveal); err != nil {
		var missing *missingEditorialAssets
		if !errors.As(err, &missing) {
			return localVideoReadiness{}, err
		}
		out.AssetCoverage = "known_inputs_pending_verified_sources"
	}
	return out, nil
}

func writeLocalVideoReadiness(out localVideoReadiness) error {
	return json.NewEncoder(os.Stdout).Encode(out)
}

// Check already supplied assets here. The paragraph/asset stage separately
// proves full coverage against the actual approved caption clock.
func verifyReadyAssetInputs(ctx context.Context, store artifact.Store, plan *paragraphVisualPlan, assets *fineAssetConfig, reveal assetRevealApproval) error {
	if assets == nil || assets.Library == (artifact.Ref{}) {
		var missing []int
		if plan != nil {
			for _, b := range plan.Beats {
				for _, slot := range b.ImageSlots {
					if slot.Use == "document_compare" {
						missing = append(missing, slot.Cue)
					}
				}
			}
		}
		if len(missing) != 0 {
			return &missingEditorialAssets{missing}
		}
		return nil
	}
	lib, err := readPrivateCarryJSON[fineassets.Library](ctx, store, assets.Library, maxArtifact)
	if err != nil {
		return fmt.Errorf("pinned asset library is unavailable: %w", err)
	}
	if err := lib.Validate(); err != nil {
		return err
	}
	if len(reveal.Images) != 0 && reveal.Library != assets.Library {
		return errors.New("reveal approval names a different asset library")
	}
	byID := make(map[string]fineassets.Asset, len(lib.Assets))
	for _, asset := range lib.Assets {
		byID[asset.ID] = asset
	}
	documentary := make(map[int]assetRevealImage)
	for _, reviewed := range reveal.Images {
		asset, ok := byID[reviewed.ID]
		if !ok || asset.SHA != reviewed.SHA {
			return errors.New("reveal approval asset bytes differ from its supplied library")
		}
		if len(reviewed.Documentary) == 0 {
			continue
		}
		if len(reviewed.Documentary) == 1 {
			if _, _, err := readDocumentaryCrop(ctx, store, reviewed.Documentary[0]); err != nil {
				return fmt.Errorf("invalid documentary source at cue %d: %w", reviewed.Cue, err)
			}
			continue // Never treat one verified crop as a complete comparison.
		}
		composed, err := composeDocumentaryComparison(ctx, store, reviewed.Documentary)
		if err != nil {
			return fmt.Errorf("documentary source is not ready at cue %d: %w", reviewed.Cue, err)
		}
		if _, seen := documentary[reviewed.Cue]; seen || asset.Synthetic || reviewed.Mode != "facts" ||
			fineassets.Digest(composed) != reviewed.SHA {
			return errors.New("documentary asset differs from its approved source crops")
		}
		documentary[reviewed.Cue] = reviewed
	}
	var missing []int
	if plan != nil {
		for _, beat := range plan.Beats {
			for _, slot := range beat.ImageSlots {
				if slot.Use != "document_compare" {
					continue
				}
				reviewed := documentary[slot.Cue]
				if len(reviewed.Documentary) == 0 {
					missing = append(missing, slot.Cue)
					continue
				}
				if len(slot.Fields) != 2 || slot.Fields[0] != reviewed.Documentary[0].Field || slot.Fields[1] != reviewed.Documentary[1].Field {
					return fmt.Errorf("documentary evidence names the wrong approved field at cue %d", slot.Cue)
				}
			}
		}
	}
	if len(missing) != 0 {
		return &missingEditorialAssets{missing}
	}
	return nil
}
