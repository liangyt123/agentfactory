package main

import (
	"bytes"
	"context"
	"errors"
	"image/jpeg"
	"slices"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

// Keep the original projection authoritative whenever it succeeds, so
// previously registered immutable style versions still replay byte for byte.
// For reviewed graphic sequences with no recognized legacy textual cue,
// derive only the contrast class measured in multiple source-bound stills.
// This fallback cannot authorize assets, transitions, or new screen timing.
func projectTemplateStyleWithMeasuredPalette(ctx context.Context, store artifact.Store, p templateReference) (*templaterules.Style, error) {
	s, originalErr := projectTemplateStyle(p)
	if originalErr == nil {
		return s, nil
	}
	if p.Visual == nil || p.Visual.ReviewProtocol != "template-finding-review/v1" ||
		p.Visual.SourceSHA != p.Rhythm.SourceSHA || !validTemplateVisualStudy(p.Visual) {
		return nil, originalErr
	}
	style, err := projectReviewedGraphicPalette(ctx, store, *p.Visual)
	if err != nil {
		return nil, errors.Join(originalErr, err)
	}
	return style, nil
}

func projectReviewedGraphicPalette(ctx context.Context, store artifact.Store, visual templateVisualStudy) (*templaterules.Style, error) {
	for _, f := range visual.Findings {
		if f.Status != "reviewed" || !slices.Contains(f.Applicability, "full-screen-graphic") || len(f.Samples) < 2 {
			continue
		}
		kind, first := 0, -1
		for _, i := range f.Samples {
			if i < 0 || i >= len(visual.Stills) || i >= 18 {
				return nil, errors.New("invalid measured palette still")
			}
			if first == i {
				return nil, errors.New("measured palette requires distinct stills")
			}
			still := visual.Stills[i]
			if still.Image.MediaType != "image/jpeg" {
				return nil, errors.New("invalid measured palette format")
			}
			raw, err := readProductionBlob(ctx, store, still.Image, 640<<10)
			if err != nil {
				return nil, err
			}
			cl, err := graphicContrastClass(raw)
			if err != nil {
				return nil, err
			}
			if cl == 0 || first >= 0 && kind != cl {
				first = -1
				break
			}
			if first < 0 {
				first, kind = i, cl
			}
		}
		if first < 0 {
			continue
		}
		pale := templaterules.Palette{Background: "#F3FAF8", Primary: "#14242D", Body: "#1E3942", Accent: "#005445", Still: first}
		dark := templaterules.Palette{Background: "#101722", Primary: "#FFFFFF", Body: "#E5EEF4", Accent: "#8EE8D4", Still: first}
		if kind < 0 {
			return &templaterules.Style{Palette: &dark}, nil
		}
		return &templaterules.Style{Palette: &pale}, nil
	}
	return nil, errors.New("no reviewed graphic sequence has consistent measured contrast")
}

func graphicContrastClass(raw []byte) (int, error) {
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width < 64 || cfg.Height < 64 || cfg.Width > 1280 || cfg.Height > 1280 {
		return 0, errors.New("invalid measured palette image")
	}
	im, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil {
		return 0, err
	}
	b := im.Bounds()
	// Avoid letterbox/borders and subtitles at the edges. Work in coarse
	// gamma-coded luma bins to classify contrast rather than to infer hues.
	x0, x1 := b.Min.X+b.Dx()/6, b.Max.X-b.Dx()/6
	y0, y1 := b.Min.Y+b.Dy()/8, b.Max.Y-b.Dy()/4
	var dark, light, n int
	for y := y0; y < y1; y += 2 {
		for x := x0; x < x1; x += 2 {
			r, g, bl, _ := im.At(x, y).RGBA()
			l := (2126*r + 7152*g + 722*bl) / 10000
			if l < 19661 {
				dark++
			}
			if l > 45875 {
				light++
			}
			n++
		}
	}
	if 100*dark >= 65*n && 250*light >= n {
		return -1, nil
	}
	if 100*light >= 65*n && 250*dark >= n {
		return 1, nil
	}
	return 0, nil
}
