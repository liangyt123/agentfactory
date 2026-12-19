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
	"net/url"
	"strings"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

// An independently reviewed artifact-and-crop selection, not content the
// director can invent. Target facts are deliberately not in the style rule.
type sourceEvidenceApproval struct {
	VisibleRows [][2]int                        `json:"visible_page_rows,omitempty"`
	Display     videoingest.SourceEvidenceScene `json:"display"`
	Origin      string                          `json:"primary_source_url"`
	Rows        []documentaryPanel              `json:"reviewed_original_rows"`
}

func verifySourceEvidenceScenes(ctx context.Context, store artifact.Store, p *paragraphVisualPlan, plan videoingest.EditingPlan, approval *artifact.Ref) (map[int]*videoingest.SourceEvidenceScene, error) {
	if p == nil || p.EvidenceStudy == nil {
		return nil, nil
	}
	if approval == nil {
		return nil, errors.New("source evidence scenes require independent original-row approval")
	}
	reveal, err := readVerifiedAssetReveals(ctx, store, *approval)
	if err != nil {
		return nil, fmt.Errorf("source evidence approval: %w", err)
	}
	return compileSourceEvidenceScenes(ctx, store, p, plan, reveal)
}

func canCompactEvidencePublisher(d videoingest.SourceEvidenceScene, origin string) bool {
	if !d.CanUsePublisherTitle() {
		return false
	}
	if venue, _, ok := strings.Cut(d.Source, " · "); ok && videoingest.IsHKEXEvidenceVenue(venue) {
		u, err := url.Parse(origin)
		if err != nil || u.Scheme != "https" || u.User != nil {
			return false
		}
		host := strings.ToLower(u.Hostname())
		return host == "hkexnews.hk" || strings.HasSuffix(host, ".hkexnews.hk") ||
			host == "hkex.com.hk" || strings.HasSuffix(host, ".hkex.com.hk")
	}
	return true
}

func compileSourceEvidenceScenes(ctx context.Context, store artifact.Store, p *paragraphVisualPlan, plan videoingest.EditingPlan, reveal assetRevealApproval) (map[int]*videoingest.SourceEvidenceScene, error) {
	out := map[int]*videoingest.SourceEvidenceScene{}
	byCue := map[int]assetRevealImage{}
	for _, approved := range reveal.Images {
		if _, ok := byCue[approved.Cue]; ok {
			return nil, fmt.Errorf("source evidence cue %d repeats an approval", approved.Cue)
		}
		byCue[approved.Cue] = approved
	}
	for _, beat := range p.Beats {
		for _, want := range beat.ImageSlots {
			if want.Use != "source_evidence" {
				continue
			}
			img, ok := byCue[want.Cue]
			if !ok || img.SourceEvidence == nil {
				return nil, fmt.Errorf("source evidence cue %d (%s): missing reviewed primary-source rows and layout", want.Cue, want.EvidenceJob)
			}
			job := img.SourceEvidence
			e := job.Display
			if e.PublisherAsTitle {
				return nil, fmt.Errorf("source evidence cue %d: approval must keep the original unprojected fields", want.Cue)
			}
			if want.PublisherAsTitle {
				if p.LocalDirector != localDirectorPolicy || !canCompactEvidencePublisher(e, job.Origin) {
					return nil, fmt.Errorf("source evidence cue %d: publisher heading loses an approved field", want.Cue)
				}
				e.PublisherAsTitle = true
			}
			if e.Job != want.EvidenceJob {
				return nil, fmt.Errorf("source evidence cue %d: approved job differs from planned %s", want.Cue, want.EvidenceJob)
			}
			u, err := url.Parse(job.Origin)
			if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
				return nil, fmt.Errorf("source evidence cue %d: primary-source identity is absent", want.Cue)
			}
			if err = e.ValidateFields(); err != nil {
				return nil, fmt.Errorf("source evidence cue %d: %w", want.Cue, err)
			}
			two := e.Job == videoingest.EvidenceCompare || e.Job == videoingest.EvidenceForward
			if len(e.Crop) != 0 || e.CropSHA != "" || len(job.Rows) != 1 && !(two && len(job.Rows) == 2) {
				return nil, fmt.Errorf("source evidence cue %d: want reviewed original row proof, not a pre-rendered projection", want.Cue)
			}
			if two && len(job.Rows) == 2 && job.Rows[0].Source == job.Rows[1].Source && job.Rows[0].Crop == job.Rows[1].Crop {
				return nil, fmt.Errorf("source evidence cue %d: the two periods use a duplicate original row", want.Cue)
			}
			e.Crop, err = projectSourceEvidenceRows(ctx, store, job.Rows, job.VisibleRows)
			if err != nil {
				return nil, fmt.Errorf("source evidence cue %d: %w", want.Cue, err)
			}
			e.CropSHA = digest(e.Crop)
			cue := plan.Captions[want.Cue]
			bound := 0
			for i, staged := range plan.Assets {
				if !staged.Synthetic && staged.ID == img.ID && staged.SHA == img.SHA && staged.Start == cue.StartFrame && staged.End == cue.EndFrame && staged.Text == cue.Text {
					if bound != 0 {
						return nil, fmt.Errorf("source evidence cue %d: ambiguous staged asset", want.Cue)
					}
					bound = i + 1
				}
			}
			if bound == 0 {
				return nil, fmt.Errorf("source evidence cue %d: provenance does not match the exact staged asset and caption", want.Cue)
			}
			out[bound] = &e
		}
	}
	return out, nil
}

func projectSourceEvidenceRows(ctx context.Context, store artifact.Store, rows []documentaryPanel, bands [][2]int) ([]byte, error) {
	if len(bands) != 0 && len(bands) != len(rows) {
		return nil, errors.New("visible source bands must cover each approved row")
	}
	dst := image.NewRGBA(image.Rect(0, 0, fineassets.Width, fineassets.Height))
	draw.Draw(dst, dst.Bounds(), &image.Uniform{C: color.RGBA{231, 238, 231, 255}}, image.Point{}, draw.Src)
	const x0, wide = 12, 552
	for i, row := range rows {
		original, crop, err := readDocumentaryCrop(ctx, store, row)
		if err != nil {
			return nil, fmt.Errorf("original row %d: %w", i+1, err)
		}
		height := fineassets.Height / len(rows)
		w, h := wide, wide*crop.Dy()/crop.Dx()
		if h > height-12 {
			h = height - 12
			w = h * crop.Dx() / crop.Dy()
		}
		if w < 300 || h < 35 {
			return nil, fmt.Errorf("original row %d is too small or broad to read on a phone", i+1)
		}
		// Trim adjacent source lines without importing any pixel from outside
		// the verified original crop, changing source scale, or synthesizing text.
		if len(bands) > 0 {
			lo, hi := bands[i][0], bands[i][1]
			if lo < crop.Min.Y || hi > crop.Max.Y || hi-lo < 10 {
				return nil, errors.New("visible source row lies outside the verified crop or is too thin")
			}
			scale := float64(h) / float64(crop.Dy())
			crop.Min.Y, crop.Max.Y = lo, hi
			h = int(float64(hi-lo) * scale)
			if h < 10 {
				return nil, errors.New("visible source row is too small after projection")
			}
		}
		y0 := i*height + (height-h)/2
		x := x0 + (wide-w)/2
		for dy := 0; dy < h; dy++ {
			for dx := 0; dx < w; dx++ {
				dst.Set(x+dx, y0+dy, original.At(crop.Min.X+dx*crop.Dx()/w, crop.Min.Y+dy*crop.Dy()/h))
			}
		}
	}
	for _, quality := range []int{88, 76, 64} {
		var b bytes.Buffer
		if err := jpeg.Encode(&b, dst, &jpeg.Options{Quality: quality}); err != nil {
			return nil, err
		}
		if fineassets.ValidImage(digest(b.Bytes()), b.Bytes()) {
			return b.Bytes(), nil
		}
	}
	return nil, errors.New("original evidence projection exceeds the readable artifact budget")
}
