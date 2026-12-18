package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png"
	"io"
	"strings"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

type documentaryPanel struct {
	Field    documentaryField `json:"field"`
	Source   artifact.Ref     `json:"reviewed_source_image"`
	Location string           `json:"source_location"`
	Crop     [4]int           `json:"crop_xywh"`
}

func validateDocumentaryFields(slot paragraphImageSlot, captions []videoingest.EditingCaption) error {
	if (slot.Use == "explanation" || slot.Use == "source_evidence" || slot.Use == standaloneDiagramUse || slot.Use == licensedPhoto) && len(slot.Fields) == 0 {
		return nil
	}
	if slot.Use != "document_compare" || len(slot.Fields) != 2 || slot.Cue < 0 || slot.Cue >= len(captions) {
		return errors.New("choose explanation or a documentary comparison with two verified fields")
	}
	last := -1
	for _, f := range slot.Fields {
		if f.Cue <= last || f.Cue < 0 || f.Cue >= slot.Cue || f.Cue >= len(captions) ||
			captions[f.Cue].EndFrame > captions[slot.Cue].StartFrame || !editorialReason(f.Excerpt, 28) ||
			!strings.Contains(captions[f.Cue].Text, f.Excerpt) {
			return errors.New("documentary fields must quote two different already spoken approved cues")
		}
		last = f.Cue
	}
	return nil
}

func needsDocumentaryComparison(plan *paragraphVisualPlan) bool {
	if plan != nil {
		for _, b := range plan.Beats {
			for _, s := range b.ImageSlots {
				if s.Use == "document_compare" {
					return true
				}
			}
		}
	}
	return false
}

func verifyDocumentaryComparisons(ctx context.Context, store artifact.Store, p *paragraphVisualPlan, edit videoingest.EditingPlan, approval *artifact.Ref) (map[int]*videoingest.PrivateChapterDocument, error) {
	if !needsDocumentaryComparison(p) {
		return nil, nil
	}
	if approval == nil {
		return nil, errors.New("documentary comparison lacks an independent reveal approval")
	}
	reveal, err := readPrivateCarryJSON[assetRevealApproval](ctx, store, *approval, 32<<10)
	if err != nil {
		return nil, err
	}
	out := map[int]*videoingest.PrivateChapterDocument{}
	for _, beat := range p.Beats {
		for _, slot := range beat.ImageSlots {
			if slot.Use != "document_compare" {
				continue
			}
			index, err := verifyDocumentaryComparison(ctx, store, slot, edit, reveal)
			if err != nil {
				return nil, fmt.Errorf("documentary comparison at cue %d: %w", slot.Cue, err)
			}
			for _, reviewed := range reveal.Images {
				if reviewed.Cue == slot.Cue {
					phone, err := composeDocumentaryPhoneView(ctx, store, reviewed.Documentary)
					if err != nil {
						return nil, fmt.Errorf("documentary phone view at cue %d: %w", slot.Cue, err)
					}
					out[index] = phone
					break
				}
			}
		}
	}
	return out, nil
}

func verifyDocumentaryComparison(ctx context.Context, store artifact.Store, slot paragraphImageSlot, edit videoingest.EditingPlan, reveal assetRevealApproval) (int, error) {
	if slot.Use != "document_compare" {
		return 0, errors.New("expected a documentary comparison")
	}
	if err := validateDocumentaryFields(slot, edit.Captions); err != nil {
		return 0, err
	}
	var approved *assetRevealImage
	for _, img := range reveal.Images {
		if img.Cue == slot.Cue {
			if approved != nil {
				return 0, errors.New("ambiguous comparison approval")
			}
			approved = &img
		}
	}
	if approved == nil || approved.Mode != "facts" || len(approved.Documentary) > 2 {
		return 0, errors.New("needs two source crops explicitly pinned by the independent image approval")
	}
	if len(approved.Documentary) < 2 {
		// A partial delivery can be retained in CAS, but validates only its
		// actual crops; it is never a documentary image approval.
		for i, panel := range approved.Documentary {
			if panel.Field != slot.Fields[i] {
				return 0, errors.New("source crop does not bind the planned field")
			}
			if _, _, err := readDocumentaryCrop(ctx, store, panel); err != nil {
				return 0, err
			}
		}
		return 0, &missingEditorialAssets{[]int{slot.Cue}}
	}
	for i, panel := range approved.Documentary {
		if panel.Field != slot.Fields[i] {
			return 0, errors.New("source crop does not bind the planned field")
		}
	}
	card, err := composeDocumentaryComparison(ctx, store, approved.Documentary)
	if err != nil {
		return 0, err
	}
	if fineassets.Digest(card) != approved.SHA {
		return 0, errors.New("approved image is not the deterministic composition of the two source crops")
	}
	cue := edit.Captions[slot.Cue]
	for i, asset := range edit.Assets {
		if asset.ID == approved.ID && asset.SHA == approved.SHA && asset.Start == cue.StartFrame &&
			asset.End == cue.EndFrame && !asset.Synthetic && bytes.Equal(asset.JPEG, card) {
			return i + 1, nil
		}
	}
	return 0, errors.New("the staged pixels do not match the approved documentary composition")
}

// Only crops already reviewed pixels. It never paints titles, numbers,
// logos, or replacement text. The reviewer must pin a legible crop on each source.
func composeDocumentaryComparison(ctx context.Context, store artifact.Store, panels []documentaryPanel) ([]byte, error) {
	if len(panels) != 2 || panels[0].Source.SHA256 == panels[1].Source.SHA256 {
		return nil, errors.New("comparison requires two distinct reviewed source images")
	}
	dst := image.NewRGBA(image.Rect(0, 0, fineassets.Width, fineassets.Height))
	draw.Draw(dst, dst.Bounds(), &image.Uniform{C: color.RGBA{16, 23, 34, 255}}, image.Point{}, draw.Src)
	for i, p := range panels {
		original, crop, err := readDocumentaryCrop(ctx, store, p)
		if err != nil {
			return nil, err
		}
		const width, height = 270, 280
		w, h := width, crop.Dy()*width/crop.Dx()
		if h > height {
			w, h = crop.Dx()*height/crop.Dy(), height
		}
		if w < 100 || h < 64 {
			return nil, errors.New("reviewed crop is too narrow or shallow for the comparison layout")
		}
		x0, y0 := 12+i*282+(width-w)/2, (fineassets.Height-h)/2
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.Set(x0+x, y0+y, original.At(crop.Min.X+x*crop.Dx()/w, crop.Min.Y+y*crop.Dy()/h))
			}
		}
	}
	for _, quality := range []int{86, 75, 65} {
		var out bytes.Buffer
		if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: quality}); err != nil {
			return nil, err
		}
		if fineassets.ValidImage(fineassets.Digest(out.Bytes()), out.Bytes()) {
			return out.Bytes(), nil
		}
	}
	return nil, errors.New("documentary comparison image exceeds asset budget")
}

// Produce the display projection from the original, already verified crops,
// not by upscaling the legacy two-column asset. Never synthesize text or data.
func composeDocumentaryPhoneView(ctx context.Context, store artifact.Store, panels []documentaryPanel) (*videoingest.PrivateChapterDocument, error) {
	if len(panels) != 2 || panels[0].Source.SHA256 == panels[1].Source.SHA256 {
		return nil, errors.New("phone view requires two distinct reviewed source images")
	}
	dst := image.NewRGBA(image.Rect(0, 0, 600, 600))
	draw.Draw(dst, dst.Bounds(), &image.Uniform{C: color.RGBA{16, 23, 34, 255}}, image.Point{}, draw.Src)
	for i, p := range panels {
		original, crop, err := readDocumentaryCrop(ctx, store, p)
		if err != nil {
			return nil, err
		}
		const areaW, areaH = 576, 288
		w, h := areaW, crop.Dy()*areaW/crop.Dx()
		if h > areaH {
			w, h = crop.Dx()*areaH/crop.Dy(), areaH
		}
		if w < 300 || h < 100 {
			return nil, errors.New("source crop cannot fill the phone comparison row without cutting reviewed pixels")
		}
		x0, y0 := (600-w)/2, 6+i*300+(areaH-h)/2
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.Set(x0+x, y0+y, original.At(crop.Min.X+x*crop.Dx()/w, crop.Min.Y+y*crop.Dy()/h))
			}
		}
	}
	for _, quality := range []int{86, 75, 65} {
		var out bytes.Buffer
		if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: quality}); err != nil {
			return nil, err
		}
		if sha := digest(out.Bytes()); fineassets.ValidChapterDocumentJPEG(sha, out.Bytes()) {
			return &videoingest.PrivateChapterDocument{SHA256: sha, JPEG: out.Bytes()}, nil
		}
	}
	return nil, errors.New("phone comparison image exceeds the source projection budget")
}

func readDocumentaryCrop(ctx context.Context, store artifact.Store, a documentaryPanel) (image.Image, image.Rectangle, error) {
	var empty image.Rectangle
	const maxDocumentImage = 8 << 20
	ref := a.Source
	if ref.Validate() != nil || ref.Size > maxDocumentImage || !editorialReason(a.Location, 120) ||
		(ref.MediaType != "image/jpeg" && ref.MediaType != "image/png") {
		return nil, empty, errors.New("invalid reviewed document source or location")
	}
	r, err := store.Open(ctx, ref)
	if err != nil {
		return nil, empty, err
	}
	raw, readErr := io.ReadAll(io.LimitReader(r, ref.Size+1))
	err = errors.Join(readErr, r.Close())
	if err != nil || int64(len(raw)) != ref.Size || digest(raw) != ref.SHA256 {
		return nil, empty, errors.New("reviewed document bytes differ from their source digest")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || "image/"+format != ref.MediaType || cfg.Width < 1 || cfg.Height < 1 ||
		cfg.Width > 4096 || cfg.Height > 4096 || cfg.Width*cfg.Height > 12_000_000 {
		return nil, empty, errors.New("reviewed document image exceeds bounds")
	}
	x, y, w, h := a.Crop[0], a.Crop[1], a.Crop[2], a.Crop[3]
	if x < 0 || y < 0 || w < 100 || h < 64 || x > cfg.Width || y > cfg.Height || w > cfg.Width-x || h > cfg.Height-y {
		return nil, empty, errors.New("reviewed document crop is outside the source page")
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	return img, image.Rect(x, y, x+w, y+h), err
}
