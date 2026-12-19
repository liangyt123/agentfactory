package main

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/internal/strictyaml"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestPinnedOpeningExhibitRejectsProjectionSwapOnReceiptReplay(t *testing.T) {
	ctx := context.Background()
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	put := func(b bytes.Buffer, kind string) videoingest.NativeRoutePhotoFile {
		t.Helper()
		ref, err := store.Put(ctx, &b, kind)
		if err != nil {
			t.Fatal(err)
		}
		return videoingest.NativeRoutePhotoFile{SHA256: ref.SHA256, Size: ref.Size, MediaType: ref.MediaType}
	}
	var input, present bytes.Buffer
	if err := jpeg.Encode(&input, image.NewGray(image.Rect(0, 0, 225, 225)), nil); err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(&present, image.NewNRGBA(image.Rect(0, 0, 204, 172))); err != nil {
		t.Fatal(err)
	}
	source, rule := strings.Repeat("4", 64), strings.Repeat("5", 64)
	spec := videoingest.OpeningLedgerSpec{
		Schema: videoingest.OpeningLedgerExhibitSchema, Roughcut: source, Rule: rule, Placement: "right_room_shelf",
		Photo: videoingest.NativeRoutePhotoSource{
			Original: put(input, "image/jpeg"),
			Page:     "https://example.com/fixture", Title: "Synthetic source", Author: "Fixture",
			License: "CC0-1.0", LicenseURL: "https://creativecommons.org/publicdomain/zero/1.0/",
			Changes: "Composition fixture", Crop: [4]int{1, 1, 200, 200}, Use: "generic_illustration_not_supplier",
		},
		Projection: put(present, "image/png"),
	}
	raw, err := strictyaml.Encode(spec)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := store.Put(ctx, bytes.NewReader(raw), "application/yaml")
	if err != nil {
		t.Fatal(err)
	}
	v := &videoingest.OpeningLedgerExhibit{Spec: spec, PNG: bytes.Clone(present.Bytes())}
	p := videoingest.EditingPlan{SourceSHA256: source, OpeningLedgerExhibit: v}
	if err := verifyPinnedOpeningExhibit(ctx, store, ref, p, rule); err != nil {
		t.Fatal(err)
	}
	v.PNG[9] ^= 1
	if err := verifyPinnedOpeningExhibit(ctx, store, ref, p, rule); err == nil {
		t.Fatal("receipt replay accepted a swapped projection under the same ref")
	}
	v.PNG[9] ^= 1
	v.Spec.Photo.Author = "Changed author"
	if err := verifyPinnedOpeningExhibit(ctx, store, ref, p, rule); err == nil {
		t.Fatal("receipt replay accepted different provenance under the same ref")
	}
}
