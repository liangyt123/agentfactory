package videoingest

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/agentfactory/templaterules"
)

func TestPhotographicRoutePinnedSourcesAndActualEncode(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg unavailable")
	}
	ctx := context.Background()
	jpg := func(w, h int, c color.RGBA) []byte {
		t.Helper()
		m := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.Draw(m, m.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
		var b bytes.Buffer
		if err := jpeg.Encode(&b, m, &jpeg.Options{Quality: 92}); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	ref := func(r []byte) NativeRoutePhotoFile {
		return NativeRoutePhotoFile{SHA256: fineassets.Digest(r), Size: int64(len(r)), MediaType: "image/jpeg"}
	}
	// Synthetic fixture only: this tests binding/rendering, not image quality or a real license review.
	macro := jpg(360, 360, color.RGBA{R: 123, G: 96, B: 53, A: 255})
	room := jpg(370, 360, color.RGBA{R: 77, G: 72, B: 62, A: 255})
	base := jpg(720, 1280, color.RGBA{R: 57, G: 46, B: 38, A: 255})
	oldSource := func(raw []byte, author, use string) NativeRoutePhotoSource {
		return NativeRoutePhotoSource{Original: ref(raw), Page: "https://example.test/reviewer-checked-synthetic-fixture",
			Title: "Photo fixture", Author: author, ShortCredit: author, License: "CC-BY-3.0",
			LicenseURL: "https://creativecommons.org/licenses/by/3.0/", Changes: "Cropped and composed for the test",
			Crop: [4]int{0, 0, 360, 330}, Use: use}
	}
	d := NativeRouteDiagram{
		Spec: NativeRouteSpec{
			Schema: nativeRouteSchema, Roughcut: strings.Repeat("a", 64), Family: "explanatory-route",
			Section: "供给观测", Inputs: [2]string{"光学元件", "传感元件"}, Disclaimer: "讲者观点示意 · 非实测供需数据",
			Before:  NativeRouteLabel{ImageSHA: strings.Repeat("b", 64), Heading: "集中供给", Focus: "需求增多", Note: "需求端解释"},
			After:   NativeRouteLabel{ImageSHA: strings.Repeat("c", 64), Heading: "本地承接", Focus: "地区协同", Note: "仅示意方向"},
			Texture: PhotographicExhibitTexture(),
			Photos: NativeRoutePhotos{Hero: oldSource(macro, "Gold", "real_macro_illustration"),
				Context: oldSource(room, "Room", "generic_context_not_the_claimed_facility"), Projection: ref(base)},
		},
		Start: 2, Switch: 10, End: 42, Entry: 4,
		Palette:   templaterules.Palette{Background: "#101722", Primary: "#FFFFFF", Body: "#E5EEF4", Accent: "#8EE8D4"},
		PhotoJPEG: base64.StdEncoding.EncodeToString(base),
	}
	p := EditingPlan{Frames: 45, SourceSHA256: d.Spec.Roughcut}
	if err := d.valid(p); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []func(*NativeRouteDiagram){
		func(x *NativeRouteDiagram) { x.Spec.Photos.Hero.License = "CC-BY-NC-3.0" },
		func(x *NativeRouteDiagram) { x.Spec.Photos.Context.Use = "actual_supplier" },
		func(x *NativeRouteDiagram) { x.PhotoJPEG = base64.StdEncoding.EncodeToString(room) },
		func(x *NativeRouteDiagram) { x.Spec.Photos.Context.Original = x.Spec.Photos.Hero.Original },
	} {
		v := d
		bad(&v)
		if v.valid(p) == nil {
			t.Fatal("invalid use, rights or different photographic bytes passed")
		}
	}
	if d.Spec.Photos.Hero.ValidateOriginal(macro) != nil || d.Spec.Photos.Hero.ValidateOriginal(room) == nil {
		t.Fatal("photo original accepted a different source")
	}
	cropped := d.Spec.Photos.Hero
	cropped.Crop = [4]int{100, 0, 360, 330}
	if cropped.ValidateOriginal(macro) == nil {
		t.Fatal("off-image crop was accepted")
	}

	raster := func(s string) image.Image {
		t.Helper()
		raw, err := (TableState{SVG: s}).ReferenceJPEG(ctx, ff)
		if err != nil {
			t.Fatal(err)
		}
		im, err := jpeg.Decode(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		return im
	}
	bg, err := jpeg.Decode(bytes.NewReader(base))
	if err != nil {
		t.Fatal(err)
	}
	paint := func(overlay image.Image, real bool) []byte {
		f := image.NewRGBA(image.Rect(0, 0, 720, 1280))
		draw.Draw(f, f.Bounds(), image.NewUniform(color.RGBA{B: 164, A: 255}), image.Point{}, draw.Src)
		if real {
			draw.Draw(f, f.Bounds(), bg, image.Point{}, draw.Src)
		}
		if overlay != nil {
			b := routePhotoOverlay
			draw.Draw(f, image.Rect(b.X, b.Y, b.X+b.W, b.Y+b.H), overlay, image.Point{}, draw.Src)
		}
		var b bytes.Buffer
		b.Grow(720 * 1280 * 3)
		for i := 0; i < len(f.Pix); i += 4 {
			b.Write(f.Pix[i : i+3])
		}
		return b.Bytes()
	}
	beforeSVG := raster(d.photoOverlaySVG(false, 0, true))
	before := paint(beforeSVG, true)
	undersized := strings.Replace(d.photoOverlaySVG(false, 0, true), `x="390" y="249" font-size="24" font-weight="650"`,
		`x="390" y="249" font-size="18" font-weight="470"`, 1)
	smallCredits := paint(raster(undersized), true)
	noPhoto := paint(beforeSVG, false)
	clear := paint(nil, false)
	var after [][]byte
	for i := int64(0); i <= d.Entry; i++ {
		after = append(after, paint(raster(d.photoOverlaySVG(true, i, true)), true))
	}

	for _, tc := range []struct {
		name      string
		failFrame int64
		bad       []byte
		fail      string
	}{
		{"correct licensed photo and route", -1, nil, ""},
		{"correct route with the macro replaced", d.Start, noPhoto, "approved real macro"},
		{"credit glyphs lost in phone raster despite correct route", d.Start, smallCredits, "illustrative-only credit"},
		{"future quote before the earned word", d.Switch - 1, after[len(after)-1], "missing or mis-timed"},
		{"photo with old frame outlasting clean cut", d.End, after[len(after)-1], "outlasts"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var raw []io.Reader
			for n := int64(0); n < p.Frames; n++ {
				v := clear
				if n >= d.Start && n < d.Switch {
					v = before
				} else if n >= d.Switch && n < d.End {
					v = after[min(n-d.Switch, d.Entry)]
				}
				if n == tc.failFrame {
					v = tc.bad
				}
				raw = append(raw, bytes.NewReader(v))
			}
			fp := filepath.Join(t.TempDir(), "synthetic-real-photo-proof.mp4")
			args := []string{"-nostdin", "-v", "error", "-f", "rawvideo", "-pix_fmt", "rgb24", "-s", "720x1280", "-r", "30",
				"-i", "pipe:0", "-c:v", "libx264", "-preset", "ultrafast", "-threads", "2", "-pix_fmt", "yuv420p", fp}
			enc := exec.CommandContext(ctx, ff, args...)
			enc.Stdin = io.MultiReader(raw...)
			if b, err := enc.CombinedOutput(); err != nil {
				t.Fatalf("actual synthetic encode: %v %s", err, b)
			}
			err := verifyPhotographicRoutePixels(ctx, ff, fp, d)
			if tc.fail == "" && err != nil || tc.fail != "" && (err == nil || !strings.Contains(err.Error(), tc.fail)) {
				t.Fatalf("wanted decoded failure %q, got %v", tc.fail, err)
			}
		})
	}
}
