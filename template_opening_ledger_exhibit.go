package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/liangyt123/agentfactory/internal/strictyaml"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const openingExhibitManifestLimit = 12 << 10

func decodePrivateOpeningExhibit(raw []byte) (videoingest.OpeningLedgerSpec, error) {
	var m videoingest.OpeningLedgerSpec
	if err := strictyaml.Decode(raw, openingExhibitManifestLimit, &m); err != nil {
		return m, err
	}
	return m, m.Validate()
}

func pinPrivateOpeningExhibit(ctx context.Context, store artifact.Store, path, pin string) (*artifact.Ref, error) {
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, openingExhibitManifestLimit+1))
	if err != nil || len(raw) > openingExhibitManifestLimit || digest(raw) != pin {
		return nil, errors.New("opening exhibit differs from its independent approval pin")
	}
	if _, err := decodePrivateOpeningExhibit(raw); err != nil {
		return nil, err
	}
	ref, err := store.Put(ctx, bytes.NewReader(raw), "application/yaml")
	return &ref, err
}

func bindPrivateOpeningExhibit(ctx context.Context, store artifact.Store, ref artifact.Ref, source, rule string) (*videoingest.OpeningLedgerExhibit, error) {
	if ref.MediaType != "application/yaml" {
		return nil, errors.New("opening exhibit needs its pinned YAML approval")
	}
	raw, err := readProductionBlob(ctx, store, ref, openingExhibitManifestLimit)
	if err != nil {
		return nil, err
	}
	m, err := decodePrivateOpeningExhibit(raw)
	if err != nil || m.Roughcut != source || m.Rule != rule {
		return nil, errors.New("opening exhibit does not belong to the exact approved roughcut and frozen rule")
	}
	original, err := readProductionBlob(ctx, store, m.Photo.Original.Ref(), videoingest.MaxNativeRoutePhotoOriginal)
	if err != nil {
		return nil, err
	}
	if err := m.Photo.ValidateOriginal(original); err != nil {
		return nil, err
	}
	projection, err := readProductionBlob(ctx, store, m.Projection.Ref(), videoingest.MaxOpeningLedgerProjection)
	if err != nil {
		return nil, err
	}
	return &videoingest.OpeningLedgerExhibit{Spec: m, PNG: projection}, nil
}

func verifyPinnedOpeningExhibit(ctx context.Context, store artifact.Store, ref artifact.Ref, plan videoingest.EditingPlan, rule string) error {
	if plan.OpeningLedgerExhibit == nil || !canonicalEditorialHash(rule) {
		return errors.New("opening exhibit has no exact pinned runtime rule or projection")
	}
	expected, err := bindPrivateOpeningExhibit(ctx, store, ref, plan.SourceSHA256, rule)
	if err != nil {
		return err
	}
	if !sameRecipeJSON(expected, plan.OpeningLedgerExhibit) {
		return errors.New("opening renderer evidence differs from the exact approved original and projection")
	}
	return nil
}

func renderPrivateOpeningSample(ctx context.Context, store artifact.Store, c privateCandidatePlan, roots []string, manifest, pin, root string, h videoingest.HyperFrames, out io.Writer) error {
	record, err := verifyPrivateCandidatePlan(ctx, store, c, roots)
	if err != nil {
		return err
	}
	if c.Audio != "" || record.OpeningExhibit != nil {
		return errors.New("opening sample requires the unchanged narration and an original locked storyboard")
	}
	_, source, _, _, err := loadCompositionMediaFromRoots(ctx, store, roots, *record.Media)
	if err != nil {
		return err
	}
	rule, err := readRuleResolution(ctx, store, c.Rule)
	if err != nil {
		return err
	}
	ref, err := pinPrivateOpeningExhibit(ctx, store, manifest, pin)
	if err != nil {
		return err
	}
	prop, err := bindPrivateOpeningExhibit(ctx, store, *ref, record.Plan.SourceSHA256, rule.Selection.Digest)
	if err != nil {
		return err
	}
	record.Plan.OpeningLedgerExhibit = prop
	receipt, err := videoingest.RenderOpeningLedgerSample(ctx, h, videoingest.FFmpegToolchain{}, record.Plan, source, root)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(map[string]any{
		"status": "private_opening_sample_not_for_delivery", "release_receipt": false,
		"source_sha256": record.Plan.SourceSHA256, "opening_exhibit_sha256": pin,
		"candidate": filepath.Join(root, "project", "final.mp4"), "render": receipt,
	})
}
