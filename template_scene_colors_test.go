package main

import (
	"bytes"
	"context"
	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"strconv"
	"testing"
)

func TestSceneColorsFromReviewedRegions(t *testing.T) {
	for _, tc := range []struct {
		name             string
		reveal, evidence color.RGBA
	}{
		{"warm reveal and cold data", color.RGBA{205, 44, 20, 255}, color.RGBA{31, 170, 210, 255}},
		{"cold reveal and amber data", color.RGBA{76, 55, 210, 255}, color.RGBA{192, 116, 15, 255}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			st, e := artifact.NewFilesystem(t.TempDir(), maxArtifact)
			if e != nil {
				t.Fatal(e)
			}
			p := templateVisualStudy{}
			add := func(role string, c color.RGBA, uniform bool) {
				i := len(p.Stills)
				im := image.NewRGBA(image.Rect(0, 0, 360, 640))
				dark := color.RGBA{38, 40, 42, 255}
				if uniform {
					dark = c
				}
				draw.Draw(im, im.Bounds(), &image.Uniform{dark}, image.Point{}, draw.Src)
				draw.Draw(im, image.Rect(110+i, 150, 180+i, 205), &image.Uniform{c}, image.Point{}, draw.Src)
				im.Set(5, 5, color.RGBA{uint8(60 + 4*i), 140, 90, 255})
				var b bytes.Buffer
				if e := jpeg.Encode(&b, im, &jpeg.Options{Quality: 95}); e != nil {
					t.Fatal(e)
				}
				s, e := st.Put(ctx, &b, "image/jpeg")
				if e != nil {
					t.Fatal(e)
				}
				p.Stills = append(p.Stills, templateStill{Frame: int64(44 * i), Image: s})
				p.Findings = append(p.Findings, visualFinding{Status: "reviewed", Samples: []int{i}, Applicability: []string{"presenter-with-graphics"}, ColorProbes: []sceneColorProbe{{Role: role, Sample: i, Ink: [4]int{330, 253, 120, 48}, Control: [4]int{540, 253, 120, 48}}}})
			}
			add(templaterules.RevealAccent, tc.reveal, false)
			add(templaterules.RevealAccent, tc.reveal, false)
			add(templaterules.EvidenceMain, tc.evidence, false)
			add(templaterules.EvidenceMain, tc.evidence, false)
			add(templaterules.PresenterEnvironment, color.RGBA{225, 135, 58, 255}, true)
			add(templaterules.PresenterEnvironment, color.RGBA{225, 135, 58, 255}, true)
			c, e := measuredSceneColors(ctx, st, p)
			if e != nil {
				t.Fatal(e)
			}
			close := func(hex string, w color.RGBA) bool {
				if len(hex) != 7 {
					return false
				}
				n, e := strconv.ParseUint(hex[1:], 16, 24)
				if e != nil {
					return false
				}
				a := [3]int{int(n >> 16), int(n>>8) & 255, int(n) & 255}
				for i, v := range []byte{w.R, w.G, w.B} {
					d := a[i] - int(v)
					if max(d, -d) > 3 {
						return false
					}
				}
				return true
			}
			if !close(c.Reveal, tc.reveal) || !close(c.Evidence, tc.evidence) || c.Environment != "" {
				t.Fatalf("bad role selection: %+v", c)
			}
			s := &templaterules.Style{SceneColors: c}
			for _, k := range []string{templaterules.RevealAccent, templaterules.EvidenceMain} {
				if v := s.PaletteFor(k); v == nil || !v.Safe() {
					t.Fatal(k, v)
				}
			}
			add(templaterules.RevealAccent, color.RGBA{22, 178, 128, 255}, false)
			c, e = measuredSceneColors(ctx, st, p)
			if e != nil || c.Reveal != "" {
				t.Fatalf("accepted conflicting hue: %+v %v", c, e)
			}
		})
	}
}
func TestWitnessedWarmRevealRejectsBlueGreenOnPhone(t *testing.T) {
	s := &templaterules.Style{SceneColors: &templaterules.SceneColors{Reveal: "#DC5528"}}
	phoneFilmFocusFixture(t, videoingest.SemanticFocus{Before: "旧答案", After: "新答案", Start: 2, Enter: 3, Hold: 3, WitnessedAccent: true, Palette: *s.PaletteFor(templaterules.RevealAccent)})
}
