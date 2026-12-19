package videoingest

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/fineassets"
)

func openingShelfFixture(t *testing.T) EditingPlan {
	t.Helper()
	r := openingLedgerPropBox
	im := image.NewNRGBA(image.Rect(0, 0, r.W, r.H))
	for _, b := range []image.Rectangle{image.Rect(17, 64, 169, 105), image.Rect(70, 47, 130, 68)} {
		draw.Draw(im, b, image.NewUniform(color.NRGBA{187, 149, 76, 255}), image.Point{}, draw.Src)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, im); err != nil {
		t.Fatal(err)
	}
	source, rule := strings.Repeat("a", 64), strings.Repeat("b", 64)
	return EditingPlan{
		SourceSHA256: source, Frames: 48, SceneImagesOnly: true, LedgerContinuity: true, Layout: "full",
		SceneProgram: &SceneProgram{Scenes: []Scene{{StartFrame: 0, EndFrame: 48, Presenter: FullScenePresenter()}}},
		SourceTables: []SourceTable{{Open: 5, Rows: []SourceTableRow{{Asset: 1, Reveal: 12, Until: 31}}}},
		OpeningLedgerExhibit: &OpeningLedgerExhibit{
			Spec: OpeningLedgerSpec{
				Schema: OpeningLedgerExhibitSchema, Roughcut: source, Rule: rule, Placement: "right_room_shelf",
				Photo: NativeRoutePhotoSource{
					Original: NativeRoutePhotoFile{SHA256: strings.Repeat("c", 64), Size: 12345, MediaType: "image/jpeg"},
					Page:     "https://example.com/source", Title: "Synthetic exhibit fixture", Author: "Fixture",
					License: "CC0-1.0", LicenseURL: "https://creativecommons.org/publicdomain/zero/1.0/",
					Changes: "Independently constructed shape", Crop: [4]int{0, 0, 220, 200}, Use: "generic_illustration_not_supplier",
				},
				Projection: NativeRoutePhotoFile{SHA256: fineassets.Digest(buf.Bytes()), Size: int64(buf.Len()), MediaType: "image/png"},
			},
			PNG: buf.Bytes(),
		},
	}
}

func TestOpeningShelfPlanKeepsItsSourceAndOnlyFirstTable(t *testing.T) {
	p := openingShelfFixture(t)
	e := p.OpeningLedgerExhibit
	if err := e.validate(p); err != nil {
		t.Fatal(err)
	}
	var markup strings.Builder
	compileOpeningLedgerExhibit(&markup, p)
	if html := markup.String(); !strings.Contains(html, `duration="1.033333"`) || strings.Contains(html, "<video") || strings.Contains(html, "presenter") {
		t.Fatalf("opening shelf created a second clock or moved the horizon: %s", html)
	}
	q := p
	q.SourceSHA256 = strings.Repeat("f", 64)
	if e.validate(q) == nil {
		t.Fatal("wrong roughcut accepted")
	}
	q = p
	q.SourceTables = []SourceTable{{Open: 5, Rows: []SourceTableRow{{Asset: 1, Reveal: 12, Until: 151}}}}
	q.Frames = 180
	if e.validate(q) == nil {
		t.Fatal("later unlocked window accepted")
	}
	q = p
	q.SceneProgram = &SceneProgram{Scenes: []Scene{{StartFrame: 0, EndFrame: 48, Presenter: SceneBox{X: 50, Y: 4, W: 600, H: 800}}}}
	if e.validate(q) == nil {
		t.Fatal("reframed or split presenter accepted")
	}
	bad := *e
	bad.PNG = bytes.Clone(e.PNG)
	bad.PNG[len(bad.PNG)/2] ^= 1
	if bad.validate(p) == nil {
		t.Fatal("tampered bytes accepted")
	}
	bad = *e
	bad.Spec.Photo.Use = "named_supplier"
	if bad.validate(p) == nil {
		t.Fatal("unapproved supplier role accepted")
	}
}

func TestOpeningShelfProductionVerifierDecodesTheFirstTable(t *testing.T) {
	p := openingShelfFixture(t)
	d := t.TempDir()
	if err := p.OpeningLedgerExhibit.stage(d, false); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	f := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(ctx, "ffmpeg", append([]string{"-v", "error", "-nostdin", "-filter_complex_threads", "1", "-threads", "1"}, args...)...)
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("render independent fixture: %v: %s", err, b)
		}
	}
	input := filepath.Join(d, "flat-source.mp4")
	f("-f", "lavfi", "-i", "color=c=0x203040:s=720x1280:r=30:d=1.6",
		"-frames:v", "48", "-c:v", "libx264", "-pix_fmt", "yuv420p", input)
	for _, c := range []struct {
		name, enable, effect string
		ok                   bool
	}{
		{name: "continuous_prop", enable: "lt(n,31)", ok: true},
		{name: "missing_prop", enable: "0"},
		{name: "stale_prop_after_clear", enable: "lte(n,31)"},
		{name: "changed_speaker", enable: "lt(n,31)", effect: ",drawbox=x=172:y=416:w=324:h=356:color=white:t=fill"},
	} {
		t.Run(c.name, func(t *testing.T) {
			out := filepath.Join(d, c.name+".mp4")
			box := openingLedgerPropBox
			filter := fmt.Sprintf("[0:v][1:v]overlay=%d:%d:enable='%s'%s", box.X, box.Y, c.enable, c.effect)
			f("-i", input, "-i", filepath.Join(d, openingLedgerExhibitFilename), "-filter_complex", filter,
				"-frames:v", "48", "-c:v", "libx264", "-pix_fmt", "yuv420p", out)
			if err := verifyOpeningLedgerExhibit(ctx, "ffmpeg", out, input, p); (err == nil) != c.ok {
				t.Fatalf("wrong decoded privacy candidate verdict: %v", err)
			}
		})
	}
}
