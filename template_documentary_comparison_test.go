package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestDocumentaryComparisonRejectsUnboundPixelsAndFields(t *testing.T) {
	cas := t.TempDir()
	store, err := artifact.NewFilesystem(cas, maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	edit := videoingest.EditingPlan{Captions: []videoingest.EditingCaption{
		{Text: "First cited document: 10 units", StartFrame: 0, EndFrame: 60},
		{Text: "Second cited document: 20 units", StartFrame: 60, EndFrame: 120},
		{Text: "Compare the published figures", StartFrame: 120, EndFrame: 240},
		{Text: "New estimate: 30 units", StartFrame: 240, EndFrame: 300},
	}}
	slot := paragraphImageSlot{Cue: 2, Use: "document_compare", Purpose: "Compare the two approved source fields", MinHold: 48,
		Fields: []documentaryField{{0, "10 units"}, {1, "20 units"}}}
	panels := make([]documentaryPanel, 2)
	for i, c := range []color.RGBA{{R: 210, G: 210, A: 255}, {G: 140, B: 200, A: 255}} {
		img := image.NewRGBA(image.Rect(0, 0, 512, 400))
		draw.Draw(img, img.Bounds(), &image.Uniform{C: c}, image.Point{}, draw.Src)
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			t.Fatal(err)
		}
		src, err := store.Put(ctx, bytes.NewReader(b.Bytes()), "image/png")
		if err != nil {
			t.Fatal(err)
		}
		panels[i] = documentaryPanel{Field: slot.Fields[i], Source: src, Location: "approved report page one", Crop: [4]int{20, 20, 460, 224}}
	}
	jpg, err := composeDocumentaryComparison(ctx, store, panels)
	if err != nil {
		t.Fatal(err)
	}
	hash := fineassets.Digest(jpg)
	copyJPG, err := composeDocumentaryComparison(ctx, store, panels)
	if err != nil || !bytes.Equal(jpg, copyJPG) {
		t.Fatal("documentary rendering was not deterministic")
	}
	reveal := assetRevealApproval{Images: []assetRevealImage{{
		ID: "compared-docs", SHA: hash, Mode: "facts", Cue: slot.Cue, Documentary: panels,
	}}}
	approved := fineassets.Placement{ID: "compared-docs", SHA: hash, JPEG: jpg, Query: fineassets.Query{Start: 120, End: 240}}
	edit.Assets = []fineassets.Placement{approved}
	paragraph := &paragraphVisualPlan{Beats: []paragraphVisualBeat{{ImageSlots: []paragraphImageSlot{slot}}}}
	approvalRef, err := saveJSON(ctx, store, reveal)
	if err != nil {
		t.Fatal(err)
	}
	verified, err := verifyDocumentaryComparisons(ctx, store, paragraph, edit, &approvalRef)
	if err != nil || len(verified) != 1 || verified[1].SHA256 == hash {
		t.Fatalf("approved proof failed to yield the distinct phone view: %v", err)
	}
	phone, err := jpeg.Decode(bytes.NewReader(verified[1].JPEG))
	if err != nil || phone.Bounds().Size() != image.Pt(600, 600) {
		t.Fatalf("comparison geometry: %v", err)
	}
	// Sample near both outer edges independently, at 360px presentation scale.
	for _, x := range []int{25 * 2, 275 * 2} {
		r, g, b, _ := phone.At(x, 150).RGBA()
		if r>>8 < 195 || g>>8 < 195 || b>>8 > 20 {
			t.Fatal("first source no longer fills the upper phone-width row")
		}
		r, g, b, _ = phone.At(x, 450).RGBA()
		if r>>8 > 20 || g>>8 < 125 || b>>8 < 185 {
			t.Fatal("second source no longer fills the lower phone-width row")
		}
	}

	generic, err := fineassets.DrawEditorialDiagram([]fineassets.DiagramShape{
		{Kind: "box", Color: "light", X: 12, Y: 10, U: 38, V: 41},
		{Kind: "box", Color: "light", X: 57, Y: 10, U: 85, V: 41},
		{Kind: "line", Color: "support", X: 18, Y: 26, U: 32, V: 26},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		change func(*paragraphImageSlot, *videoingest.EditingPlan, *assetRevealApproval)
	}{
		{"invented figure", func(s *paragraphImageSlot, _ *videoingest.EditingPlan, _ *assetRevealApproval) {
			s.Fields[0].Excerpt = "19 units"
		}},
		{"future quote", func(s *paragraphImageSlot, _ *videoingest.EditingPlan, _ *assetRevealApproval) {
			s.Fields[1] = documentaryField{3, "30 units"}
		}},
		{"generic card", func(_ *paragraphImageSlot, e *videoingest.EditingPlan, r *assetRevealApproval) {
			e.Assets[0].JPEG = generic
			e.Assets[0].SHA = fineassets.Digest(generic)
			r.Images[0].SHA = e.Assets[0].SHA
		}},
		{"synthetic evidence", func(_ *paragraphImageSlot, e *videoingest.EditingPlan, _ *assetRevealApproval) {
			e.Assets[0].Synthetic = true
		}},
		{"missing approved source crop", func(_ *paragraphImageSlot, _ *videoingest.EditingPlan, r *assetRevealApproval) {
			r.Images[0].Documentary = nil
		}},
		{"altered crop", func(_ *paragraphImageSlot, _ *videoingest.EditingPlan, r *assetRevealApproval) {
			r.Images[0].Documentary[0].Crop[2] = 80
		}},
		{"unavailable source bytes", func(_ *paragraphImageSlot, _ *videoingest.EditingPlan, r *assetRevealApproval) {
			r.Images[0].Documentary[0].Source.SHA256 = strings.Repeat("f", 64)
		}},
		{"duplicate original", func(_ *paragraphImageSlot, _ *videoingest.EditingPlan, r *assetRevealApproval) {
			r.Images[0].Documentary[1].Source = r.Images[0].Documentary[0].Source
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, e, r := slot, edit, reveal
			s.Fields = append([]documentaryField(nil), slot.Fields...)
			e.Assets = append([]fineassets.Placement(nil), edit.Assets...)
			r.Images = append([]assetRevealImage(nil), reveal.Images...)
			r.Images[0].Documentary = append([]documentaryPanel(nil), panels...)
			tc.change(&s, &e, &r)
			if _, err := verifyDocumentaryComparison(ctx, store, s, e, r); err == nil {
				t.Fatal("invalid documentary comparison passed")
			}
		})
	}
	plan := &paragraphVisualPlan{Beats: []paragraphVisualBeat{{ImageSlots: []paragraphImageSlot{slot}}}}
	if _, err := supplyEditorialDiagrams(ctx, store, hfPlanRecord{}, productionResources{}, plan); err == nil ||
		!strings.Contains(err.Error(), "cannot use model-authored artwork") {
		t.Fatalf("documentary comparison called the generative fallback: %v", err)
	}
	if err := validateDocumentaryFields(paragraphImageSlot{Cue: 2, Purpose: "Put two generic file icons together"}, edit.Captions); err == nil {
		t.Fatal("old unclassified icon contract passed")
	}
	manifestPath := filepath.Join(t.TempDir(), "manifest.json")
	if err := writeDecision(manifestPath, map[string]any{"schema": "agentfactory.document-comparison/v1", "asset_id": "compared-docs", "panels": panels}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := runDocumentaryComparisonStage([]string{"-artifacts", cas, "-manifest", manifestPath}, &out); err != nil {
		t.Fatal(err)
	}
	var ref artifact.Ref
	if err := json.Unmarshal(out.Bytes(), &ref); err != nil {
		t.Fatal(err)
	}
	lib, err := readPrivateCarryJSON[fineassets.Library](ctx, store, ref, maxArtifact)
	if err != nil || len(lib.Assets) != 1 || lib.Assets[0].SHA != hash {
		t.Fatalf("staging did not preserve deterministic pixels: %+v %v", lib, err)
	}
}
