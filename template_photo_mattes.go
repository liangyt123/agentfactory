package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
	"go.yaml.in/yaml/v3"
)

const photoMatteSchema = "agentfactory.photo-mattes/v1"

type photoMatteManifest struct {
	Schema    string                   `yaml:"schema"`
	Roughcut  string                   `yaml:"roughcut_sha256"`
	Materials []videoingest.PhotoMatte `yaml:"materials"`
}

func decodePhotoMatteManifest(raw []byte) (photoMatteManifest, error) {
	var m photoMatteManifest
	if len(raw) < 1 || len(raw) > 24<<10 {
		return m, errors.New("photo matte YAML is missing or exceeds its evidence budget")
	}
	d := yaml.NewDecoder(bytes.NewReader(raw))
	d.KnownFields(true)
	if err := d.Decode(&m); err != nil {
		return m, fmt.Errorf("invalid photo matte YAML: %w", err)
	}
	var extra any
	if d.Decode(&extra) != io.EOF || m.Schema != photoMatteSchema || !canonicalEditorialHash(m.Roughcut) || len(m.Materials) != 2 {
		return m, errors.New("photo matte requires one exact-source two-state comparison")
	}
	if m.Materials[0].ImageSHA == m.Materials[1].ImageSHA {
		return m, errors.New("photo matte changed or duplicated its comparison states")
	}
	return m, nil
}

func pinPrivatePhotoMattes(ctx context.Context, store artifact.Store, path, sha string) (*artifact.Ref, error) {
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, (24<<10)+1))
	if err != nil || len(raw) > 24<<10 || digest(raw) != sha {
		return nil, errors.New("photo matte YAML differs from its independently pinned bytes")
	}
	if _, err := decodePhotoMatteManifest(raw); err != nil {
		return nil, err
	}
	ref, err := store.Put(ctx, bytes.NewReader(raw), "application/yaml")
	return &ref, err
}

func bindSpatialPhotoMattes(ctx context.Context, store artifact.Store, ref artifact.Ref, plan videoingest.EditingPlan, ranges []videoingest.PrivateImageRange, privatePhone bool) error {
	if !privatePhone || ref.MediaType != "application/yaml" {
		return errors.New("photo matte is a private local authorized composition only")
	}
	raw, err := readProductionBlob(ctx, store, ref, 24<<10)
	if err != nil {
		return err
	}
	m, err := decodePhotoMatteManifest(raw)
	if err != nil || m.Roughcut != plan.SourceSHA256 {
		return errors.New("photo matte differs from the exact approved roughcut")
	}
	pos := make([]int, 0, len(m.Materials))
	for i := range ranges {
		r := &ranges[i]
		if r.Stage == nil {
			continue
		}
		pos = append(pos, i)
	}
	if len(pos) != len(m.Materials) || pos[0]+1 != pos[1] ||
		ranges[pos[0]].End != ranges[pos[1]].Start || ranges[pos[0]].Stage != ranges[pos[1]].Stage {
		return errors.New("photo matte needs one contiguous independently approved physical stage")
	}
	for i, j := range pos {
		r := &ranges[j]
		matte := &m.Materials[i]
		if r.Photo == nil || r.Asset < 1 || r.Asset > len(plan.Assets) || !r.Stage.Spatial ||
			r.Stage.Treatment != "circle_and_subject" || matte.Validate(plan.Assets[r.Asset-1], *r.Photo) != nil {
			return fmt.Errorf("verified original/material contour mismatch in state %d", i+1)
		}
		r.Matte = matte
	}
	ranges[pos[0]].Stage.Physical = true
	return nil
}
