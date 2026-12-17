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

func TestMeasureSquareValidatesDocumentReferenceAndPixels(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg unavailable")
	}
	var buf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 600, 600))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{220, 175, 150, 255}), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(10, 30, 250, 280), image.NewUniform(color.RGBA{35, 80, 220, 255}), image.Point{}, draw.Src)
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	data := buf.Bytes()
	sha := Digest(data)
	if !ValidChapterDocumentJPEG(sha, data) || ValidImage(sha, data) {
		t.Fatal("document validator loosened ordinary photo requirements")
	}
	d := t.TempDir()
	jpg, video := filepath.Join(d, "paper.jpg"), filepath.Join(d, "video.mp4")
	if err := os.WriteFile(jpg, data, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if b, err := exec.CommandContext(ctx, ffmpeg, "-v", "error", "-threads", "1", "-i", jpg, "-vf",
		"pad=720:1280:58:250:black", "-pix_fmt", "yuv420p", "-c:v", "mpeg4", "-threads", "1", video).CombinedOutput(); err != nil {
		t.Fatalf("fixture render: %v %s", err, b)
	}
	p := Placement{Query: Query{Start: 0, End: 1}, ID: "document", SHA: sha, JPEG: data}
	got, err := MeasureRect(ctx, ffmpeg, video, []Placement{p}, 58, 250, 600, 600)
	if err != nil || len(got) != 1 || !got[0].Passed {
		t.Fatalf("correct square crop: %+v %v", got, err)
	}
	got, err = MeasureRect(ctx, ffmpeg, video, []Placement{p}, 58, 640, 600, 600)
	if err != nil || len(got) != 1 || got[0].Passed {
		t.Fatalf("wrong square crop: %+v %v", got, err)
	}
	if _, err := MeasureRect(ctx, ffmpeg, video, []Placement{p}, 72, 300, 576, 300); err == nil {
		t.Fatal("accepted square JPEG through ordinary photo validation")
	}
}
