package videoingest

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/liangyt123/agentfactory/fineassets"
)

func TestPhotoMatteDecodedRequiresBothExactSubjectAndNewExterior(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg unavailable")
	}
	ctx := context.Background()
	m := PhotoMatte{OriginalSHA: "approved-original", Contour: [][2]int{
		{60, 51}, {489, 51}, {505, 72}, {505, 223}, {479, 251}, {61, 251}, {48, 230}, {48, 73},
	}}
	photo := LicensedPhoto{OriginalSHA: m.OriginalSHA}
	sourceJPEG := image.NewRGBA(image.Rect(0, 0, 576, 300))
	draw.Draw(sourceJPEG, sourceJPEG.Bounds(), image.NewUniform(color.RGBA{235, 235, 232, 255}), image.Point{}, draw.Src)
	for y := range 300 {
		for x := range 576 {
			if m.contains(x, y) {
				sourceJPEG.SetRGBA(x, y, color.RGBA{uint8(80 + x/5), uint8(60 + y/4), 94, 255})
			}
		}
	}
	var raw bytes.Buffer
	if err := jpeg.Encode(&raw, sourceJPEG, &jpeg.Options{Quality: 97}); err != nil {
		t.Fatal(err)
	}
	m.ImageSHA = fineassets.Digest(raw.Bytes())
	a := fineassets.Placement{ID: "approved-test-material", SHA: m.ImageSHA, JPEG: raw.Bytes()}
	if err := m.Validate(a, photo); err != nil {
		t.Fatal(err)
	}
	bad := m
	bad.OriginalSHA = "other-original"
	if bad.Validate(a, photo) == nil {
		t.Fatal("matte detached from the original licensed photo")
	}
	stage := &PhotoStage{Physical: true, Spatial: true, Treatment: "circle_and_subject"}
	box, _ := stage.Boxes()
	p := EditingPlan{Frames: 6, Assets: []fineassets.Placement{a},
		PrivateImageRanges: []PrivateImageRange{{Asset: 1, Start: 1, End: 5, Photo: &photo, Stage: stage, Matte: &m}}}
	fixtures := readNativeVisualSkillFixtures(t)
	if len(fixtures.Materials) != 3 {
		t.Fatal("declared matte acceptance and both negative fixtures are required")
	}
	for _, tc := range fixtures.Materials {
		t.Run(tc.ID, func(t *testing.T) {
			canvas := image.NewRGBA(image.Rect(0, 0, 720, 1280))
			draw.Draw(canvas, canvas.Bounds(), image.NewUniform(color.RGBA{12, 26, 34, 255}), image.Point{}, draw.Src)
			draw.Draw(canvas, image.Rect(97, 466, 623, 474), image.NewUniform(color.RGBA{73, 109, 114, 255}), image.Point{}, draw.Src)
			for y := range 300 {
				for x := range 576 {
					if tc.Subject == "unchanged" && (m.contains(x, y) || tc.Exterior == "raw_stock_background") {
						canvas.Set(x+box.X, y+box.Y, sourceJPEG.At(x, y))
					}
				}
			}
			dir := t.TempDir()
			path := filepath.Join(dir, "frame.png")
			f, err := os.Create(path)
			if err != nil {
				t.Fatal(err)
			}
			err = png.Encode(f, canvas)
			closeErr := f.Close()
			if err != nil || closeErr != nil {
				t.Fatal(err, closeErr)
			}
			mp4 := filepath.Join(dir, "film.mp4")
			cmd := exec.CommandContext(ctx, ff, "-v", "error", "-loop", "1", "-framerate", "30", "-i", path, "-frames:v", "6", "-c:v", "libx264", "-threads", "1", "-pix_fmt", "yuv420p", mp4)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("encode %v: %s", err, out)
			}
			got, err := VerifySpatialPhotoPixels(ctx, ff, mp4, p)
			if tc.Accept {
				if err != nil || len(got) != 1 || !got[0].Passed {
					t.Fatalf("exact real composition rejected: %v %v", got, err)
				}
			} else if err == nil {
				t.Fatal("wrong foreground or exterior passed")
			}
		})
	}
}
