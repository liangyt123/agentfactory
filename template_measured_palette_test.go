package main

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"testing"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestReviewedGraphicPaletteRequiresAgreementAndVerifiedScope(t *testing.T) {
	ctx := context.Background()
	cas, err := artifact.NewFilesystem(t.TempDir(), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	put := func(bg, fg uint8, offset int) artifact.Ref {
		im := image.NewRGBA(image.Rect(0, 0, 144, 240))
		draw.Draw(im, im.Bounds(), image.NewUniform(color.Gray{Y: bg}), image.Point{}, draw.Src)
		draw.Draw(im, image.Rect(45, 42+offset, 96, 70+offset), image.NewUniform(color.Gray{Y: fg}), image.Point{}, draw.Src)
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, im, nil); err != nil {
			t.Fatal(err)
		}
		ref, err := cas.Put(ctx, &buf, "image/jpeg")
		if err != nil {
			t.Fatal(err)
		}
		return ref
	}
	a, b, c := put(26, 238, 0), put(25, 242, 20), put(230, 28, 0)
	s := templateVisualStudy{Stills: []templateStill{{Frame: 12, Image: a}, {Frame: 52, Image: b}, {Frame: 62, Image: c}},
		Findings: []visualFinding{{Samples: []int{0, 1}, Status: "reviewed", Applicability: []string{"full-screen-graphic"}}}}
	style, err := projectReviewedGraphicPalette(ctx, cas, s)
	if err != nil || style.Palette == nil || style.Palette.Background != "#101722" || !style.Palette.Safe() || style.Palette.Still != 0 || style.Asset != nil || style.Continuity != nil {
		t.Fatalf("unexpected bounded style: %#v, %v", style, err)
	}
	// An unrelated light-first template uses the same evidence contract,
	// but must not inherit the prior template's dark contrast.
	light := s
	light.Stills = []templateStill{{Frame: 31, Image: c}, {Frame: 78, Image: put(231, 29, 24)}}
	style, err = projectReviewedGraphicPalette(ctx, cas, light)
	if err != nil || style.Palette == nil || style.Palette.Background != "#F3FAF8" || !style.Palette.Safe() {
		t.Fatalf("light template collapsed into the dark template: %#v, %v", style, err)
	}
	for _, sub := range []struct {
		name, status, scope string
		samples             []int
	}{
		{"disagree", "reviewed", "full-screen-graphic", []int{0, 2}},
		{"not-reviewed", "uncertain", "full-screen-graphic", []int{0, 1}},
		{"speaker-only", "reviewed", "presenter-led", []int{0, 1}},
		{"same-still", "reviewed", "full-screen-graphic", []int{0, 0}},
	} {
		t.Run(sub.name, func(t *testing.T) {
			x := s
			x.Findings = []visualFinding{{Samples: sub.samples, Status: sub.status, Applicability: []string{sub.scope}}}
			if _, err := projectReviewedGraphicPalette(ctx, cas, x); err == nil {
				t.Fatal("admitted unbound or inconsistent contrast")
			}
		})
	}
}
