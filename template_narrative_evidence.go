package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const narrativeManifestSchema = "agentfactory.reference-opening/v1"

type narrativeReferenceManifest struct {
	Schema         string                   `json:"schema"`
	TemplateSHA256 string                   `json:"template_sha256"`
	Opening        []narrativeReferenceBeat `json:"opening"`
}
type narrativeReferenceBeat struct {
	Role       string            `json:"role"`
	FrameSheet templaterules.Ref `json:"frame_sheet"`
}

func readNarrativeFile(path string, limit int64, out any) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > limit {
		return errors.New("narrative input must be a bounded regular JSON file")
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(data)) != info.Size() {
		return errors.New("narrative input changed while reading")
	}
	return decodeNarrative(data, out)
}
func decodeNarrative(data []byte, out any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(out); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("trailing narrative input")
	}
	return nil
}
func narrativeArtifact(r templaterules.Ref) artifact.Ref {
	return artifact.Ref{SHA256: r.SHA256, Size: r.Size, MediaType: r.MediaType}
}
func narrativeRuleRef(r artifact.Ref) templaterules.Ref {
	return templaterules.Ref{SHA256: r.SHA256, Size: r.Size, MediaType: r.MediaType}
}
func verifyNarrativeManifest(ctx context.Context, store artifact.Store, m narrativeReferenceManifest, template string) error {
	bounds := templaterules.OpeningSteps()
	if m.Schema != narrativeManifestSchema || m.TemplateSHA256 != template || len(m.Opening) != len(bounds) {
		return errors.New("opening evidence does not bind the exact template and roles")
	}
	for i, s := range m.Opening {
		if s.Role != bounds[i].Role || s.FrameSheet.Size < 1 || s.FrameSheet.Size > 2<<20 || s.FrameSheet.MediaType != "image/jpeg" && s.FrameSheet.MediaType != "image/png" {
			return errors.New("opening evidence must cite ordered reviewed image sheets")
		}
		r := narrativeArtifact(s.FrameSheet)
		raw, err := readProductionBlob(ctx, store, r, 2<<20)
		if err != nil || digest(raw) != r.SHA256 {
			return errors.New("opening evidence image absent or changed")
		}
		cfg, kind, err := image.DecodeConfig(bytes.NewReader(raw))
		if err != nil || r.MediaType != "image/"+kind || cfg.Width < 32 || cfg.Height < 32 || cfg.Width > 4096 || cfg.Height > 4096 {
			return errors.New("opening evidence image invalid")
		}
	}
	return nil
}
func buildNarrativeGroup(ctx context.Context, store artifact.Store, ref artifact.Ref, template string) (*templaterules.NarrativeGroup, error) {
	raw, err := readProductionBlob(ctx, store, ref, 16<<10)
	if err != nil || digest(raw) != ref.SHA256 {
		return nil, errors.New("narrative manifest absent or changed")
	}
	var m narrativeReferenceManifest
	if err = decodeNarrative(raw, &m); err != nil {
		return nil, err
	}
	if err = verifyNarrativeManifest(ctx, store, m, template); err != nil {
		return nil, err
	}
	return &templaterules.NarrativeGroup{Policy: templaterules.NarrativeOpening, Evidence: narrativeRuleRef(ref), Steps: templaterules.OpeningSteps(), Unrecorded: []string{"subsequent_groups", "empirical_transition_timing"}}, nil
}

// Optional directory for offline content-addressed import. The manifest may
// identify only hash-named images, not arbitrary paths or external URLs.
func registerNarrativeManifest(ctx context.Context, store artifact.Store, path, images, template string) (*templaterules.NarrativeGroup, error) {
	var m narrativeReferenceManifest
	if err := readNarrativeFile(path, 16<<10, &m); err != nil {
		return nil, err
	}
	if m.TemplateSHA256 != template || m.Schema != narrativeManifestSchema || len(m.Opening) != 4 {
		return nil, errors.New("opening manifest does not match the registered profile")
	}
	if images != "" {
		for _, s := range m.Opening {
			r := narrativeArtifact(s.FrameSheet)
			if r.Validate() != nil || len(r.SHA256) != 64 || r.Size < 1 || r.Size > 2<<20 {
				return nil, errors.New("invalid opening image identity")
			}
			for _, c := range r.SHA256 {
				if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
					return nil, errors.New("invalid opening image identity")
				}
			}
			f := filepath.Join(images, r.SHA256)
			st, err := os.Lstat(f)
			if err != nil || !st.Mode().IsRegular() || st.Size() != r.Size {
				return nil, errors.New("opening image missing or does not match declared size")
			}
			data, err := os.ReadFile(f)
			if err != nil || int64(len(data)) != r.Size || digest(data) != r.SHA256 {
				return nil, errors.New("opening image digest differs")
			}
			if _, err = store.Put(ctx, bytes.NewReader(data), r.MediaType); err != nil {
				return nil, err
			}
		}
	}
	if err := verifyNarrativeManifest(ctx, store, m, template); err != nil {
		return nil, err
	}
	ref, err := saveJSON(ctx, store, m)
	if err != nil {
		return nil, err
	}
	return buildNarrativeGroup(ctx, store, ref, template)
}
