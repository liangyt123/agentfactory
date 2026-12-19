package main

import (
	"bytes"
	"context"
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
