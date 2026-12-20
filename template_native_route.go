package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
	"go.yaml.in/yaml/v3"
)

func readNativeRouteYAML(raw []byte) (videoingest.NativeRouteSpec, error) {
	var m videoingest.NativeRouteSpec
	if len(raw) == 0 || len(raw) > 12<<10 {
		return m, errors.New("native route YAML exceeds its source evidence budget")
	}
	d := yaml.NewDecoder(bytes.NewReader(raw))
	d.KnownFields(true)
	if err := d.Decode(&m); err != nil {
		return m, err
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return m, errors.New("native route evidence must contain one YAML document")
	}
	return m, m.Validate()
}

func pinPrivateNativeRoute(ctx context.Context, store artifact.Store, path, sha string) (*artifact.Ref, error) {
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, (12<<10)+1))
	if err != nil || len(raw) > 12<<10 || digest(raw) != sha {
		return nil, errors.New("native route YAML differs from its exact approved proof pin")
	}
	if _, err := readNativeRouteYAML(raw); err != nil {
		return nil, err
	}
	ref, err := store.Put(ctx, bytes.NewReader(raw), "application/yaml")
	return &ref, err
}

func bindNativeRouteDiagram(ctx context.Context, store artifact.Store, ref artifact.Ref, plan *videoingest.EditingPlan, ranges []videoingest.PrivateImageRange, privatePhone bool, recovered ...bool) error {
	if !privatePhone || ref.MediaType != "application/yaml" {
		return errors.New("native diagram projection is available only to the fixed private local director")
	}
	raw, err := readProductionBlob(ctx, store, ref, 12<<10)
	if err != nil {
		return err
	}
	m, err := readNativeRouteYAML(raw)
	if err != nil || m.Roughcut != plan.SourceSHA256 {
		return errors.New("native diagram projection is not bound to this approved roughcut")
	}
	indices := []int{}
	for i, w := range ranges {
		if w.ExhibitGroup == m.Family {
			indices = append(indices, i)
		}
	}
	if len(indices) != 2 || indices[0]+1 != indices[1] {
		return errors.New("native diagram needs exactly the two contiguous approved illustrative states")
	}
	first, next := &ranges[indices[0]], &ranges[indices[1]]
	if first.Asset < 1 || first.Asset > len(plan.Assets) || next.Asset < 1 || next.Asset > len(plan.Assets) ||
		!first.CenteredExhibit || !next.CenteredExhibit || first.ExhibitTiming == nil || next.ExhibitTiming != nil ||
		!plan.Assets[first.Asset-1].Synthetic || !plan.Assets[next.Asset-1].Synthetic ||
		plan.Assets[first.Asset-1].SHA != m.Before.ImageSHA || plan.Assets[next.Asset-1].SHA != m.After.ImageSHA ||
		first.End != next.Start || next.Focus == nil || next.Focus.Start != next.Start || !next.Focus.MaterialOnly ||
		next.End-next.Start-next.Focus.Enter < next.Focus.Hold {
		return errors.New("native diagram is detached from its two exact reviewed pictures or earned spoken transition")
	}
	d := &videoingest.NativeRouteDiagram{Spec: m, Start: first.Start, Switch: next.Start, End: next.End,
		Entry: next.Focus.Enter, Palette: next.Focus.Palette}
	if len(recovered) == 1 && recovered[0] && m.Texture == videoingest.MotionExhibitTexture() {
		d.SharedApparatus = true
	}
	if m.Texture == videoingest.PhotographicExhibitTexture() {
		for _, proof := range []videoingest.NativeRoutePhotoSource{m.Photos.Hero, m.Photos.Context} {
			original, err := readProductionBlob(ctx, store, proof.Original.Ref(), videoingest.MaxNativeRoutePhotoOriginal)
			if err != nil {
				return err
			}
			if err := proof.ValidateOriginal(original); err != nil {
				return err
			}
		}
		projection, err := readProductionBlob(ctx, store, m.Photos.Projection.Ref(), videoingest.MaxNativeRoutePhotoProjection)
		if err != nil {
			return err
		}
		d.PhotoJPEG = base64.StdEncoding.EncodeToString(projection)
	}
	if m.Texture == videoingest.MotionExhibitTexture() {
		if _, err := readProductionBlob(ctx, store, m.Motion.Original.Ref(), videoingest.MaxNativeRouteMotionOriginal); err != nil {
			return err
		}
		clip, err := readProductionBlob(ctx, store, m.Motion.Clip.Ref(), videoingest.MaxNativeRouteMotionClip)
		if err != nil {
			return err
		}
		plan.NativeRouteMotionMP4 = base64.StdEncoding.EncodeToString(clip)
	}
	first.NativeRoute, next.NativeRoute = d, d
	next.Focus = nil // Native route itself provides measurable focus, not a decorative second rail.
	return nil
}
