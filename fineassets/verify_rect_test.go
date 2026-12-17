package fineassets

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestMeasureRectVerifiesActualHeroPixels(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg unavailable")
	}
	var src bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 576, 300))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{210, 140, 90, 255}), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(0, 0, 210, 150), image.NewUniform(color.RGBA{85, 165, 230, 255}), image.Point{}, draw.Src)
	if err := jpeg.Encode(&src, img, nil); err != nil {
		t.Fatal(err)
	}
	d := t.TempDir()
	jpg, video := filepath.Join(d, "image.jpg"), filepath.Join(d, "video.mp4")
	if err := os.WriteFile(jpg, src.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if b, err := exec.CommandContext(ctx, ffmpeg, "-v", "error", "-threads", "1", "-i", jpg, "-vf",
		"scale=672:350:flags=area,pad=720:1280:24:84:black", "-pix_fmt", "yuv420p", "-c:v", "mpeg4", "-threads", "1", video).CombinedOutput(); err != nil {
		t.Fatalf("fixture render: %v %s", err, b)
	}
	placements := []Placement{{Query: Query{Start: 0, End: 1}, ID: "hero", SHA: Digest(src.Bytes()), JPEG: src.Bytes()}}
	right, err := MeasureRect(ctx, ffmpeg, video, placements, 24, 84, 672, 350)
	if err != nil || len(right) != 1 || !right[0].Passed {
		t.Fatalf("correct hero crop: %+v %v", right, err)
	}
	wrong, err := MeasureRect(ctx, ffmpeg, video, placements, 72, 650, 576, 300)
	if err != nil || len(wrong) != 1 || wrong[0].Passed {
		t.Fatalf("wrong crop should fail: %+v %v", wrong, err)
	}
	if _, err := MeasureRect(ctx, ffmpeg, video, placements, 24, 84, 672, 300); err == nil {
		t.Fatal("accepted mismatched aspect ratio")
	}
}
