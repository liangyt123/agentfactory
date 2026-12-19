package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/liangyt123/agentfactory/internal/frameproof"
	"github.com/liangyt123/agentfactory/internal/strictyaml"
)

// Independently specified specimen, not generated from the verifier, its masks, or director output.
func renderFrameSpecimen(t *testing.T, ctx context.Context, kind string) string {
	t.Helper()
	return renderDecodedFrameSpecimen(t, ctx, kind, 90, func(n int, fill func(image.Rectangle, color.Color)) {
		if kind == "lingering" || n < 10 {
			fill(image.Rect(4, 4, 16, 16), color.RGBA{255, 255, 0, 255})
		}
		if n >= 20 && n < 50 && (kind != "flash" || n < 22) {
			fill(image.Rect(44, 58, 64, 70), color.RGBA{0, 0, 255, 255})
		}
		if n >= 52 && n <= 66 {
			x := 80 + 2*(n-52)
			if kind == "static" {
				x = 80
			}
			if kind == "cut" {
				x = 80
				if n >= 60 {
					x = 108
				}
			}
			fill(image.Rect(x, 100, x+10, 112), color.RGBA{255, 0, 0, 255})
		}
	})
}

func renderDecodedFrameSpecimen(t *testing.T, ctx context.Context, kind string, frames int, paint func(int, func(image.Rectangle, color.Color))) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), kind+".mp4")
	cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-nostdin", "-f", "rawvideo", "-pixel_format", "rgba", "-video_size", "180x320", "-framerate", "30", "-i", "pipe:0", "-an", "-threads", "1", "-filter_threads", "1", "-c:v", "libx264", "-preset", "ultrafast", "-crf", "12", "-pix_fmt", "yuv420p", p)
	w, e := cmd.StdinPipe()
	if e != nil {
		t.Fatal(e)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if e = cmd.Start(); e != nil {
		t.Fatal(e)
	}
	im := image.NewRGBA(image.Rect(0, 0, 180, 320))
	fill := func(r image.Rectangle, c color.Color) { draw.Draw(im, r, image.NewUniform(c), image.Point{}, draw.Src) }
	for n := 0; n < frames; n++ {
		fill(im.Bounds(), color.Black)
		paint(n, fill)
		if _, e = w.Write(im.Pix); e != nil {
			t.Fatalf("%v: %s", e, stderr.String())
		}
	}
	if e = w.Close(); e != nil {
		t.Fatal(e)
	}
	if e = cmd.Wait(); e != nil {
		t.Fatalf("%v: %s", e, stderr.String())
	}
	return p
}
func TestPrelockedFilmDelivery(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	dir := "testdata/frame-behavior"
	spec := filepath.Join(dir, "contract.yaml")
	pb, e := os.ReadFile(filepath.Join(dir, "contract.sha256"))
	if e != nil {
		t.Fatal(e)
	}
	pin := strings.TrimSpace(string(pb))
	source, rule := strings.Repeat("1", 64), strings.Repeat("a", 64)
	l, e := frameproof.Lock(spec, pin, source, rule)
	if e != nil {
		t.Fatal(e)
	}
	if _, e := frameproof.Lock(spec, pin, rule, source); e == nil {
		t.Fatal("wrong identities passed")
	}
	if _, e := frameproof.Lock(spec, source, source, rule); e == nil {
		t.Fatal("bad pin passed")
	}
	for _, c := range []struct{ kind, bad string }{{"good", ""}, {"lingering", "title_clears"}, {"flash", "data_readable"}, {"static", "state_animates"}, {"cut", "state_animates"}} {
		t.Run(c.kind, func(t *testing.T) {
			p := renderFrameSpecimen(t, ctx, c.kind)
			b, e := os.ReadFile(p)
			if e != nil {
				t.Fatal(e)
			}
			sha := fmt.Sprintf("%x", sha256.Sum256(b))
			r, e := proveDelivery(ctx, l, p, sha)
			if (e == nil) != (c.bad == "") || r.Schema == "" || r.Video != sha || r.Frames != 90 || r.Contract != pin {
				t.Fatalf("verdict=%+v err=%v", r, e)
			}
			var fails []string
			for _, o := range r.Cases {
				if !o.Passed {
					fails = append(fails, o.ID)
				}
			}
			if len(r.Cases) != 4 || strings.Join(fails, ",") != c.bad {
				t.Fatalf("unexpected failed set: %+v", r)
			}
			if c.kind == "good" {
				// Same encoded frames, delayed by one second. Frame index alone cannot detect this drift.
				offset := filepath.Join(t.TempDir(), "late.mp4")
				if b, err := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-i", p, "-map", "0:v:0", "-c", "copy", "-output_ts_offset", "1", offset).CombinedOutput(); err != nil {
					t.Fatalf("offset fixture: %v: %s", err, b)
				}
				if _, err := l.Verify(ctx, offset); err == nil || !strings.Contains(err.Error(), "timeline origin") {
					t.Fatalf("delayed video accepted or unrelated error: %v", err)
				}
				if _, e := proveDelivery(ctx, nil, p, sha); e == nil {
					t.Fatal("missing gate accepted")
				}
				if _, e := proveDelivery(ctx, l, p, rule); e == nil {
					t.Fatal("candidate rebinding accepted")
				}
			}
			var out bytes.Buffer
			e = runFrameProof([]string{"-spec", spec, "-spec-sha256", pin, "-source-sha256", source, "-rule-sha256", rule, "-video", p}, &out)
			if (e == nil) != (c.bad == "") {
				t.Fatalf("wrong CLI error %v", e)
			}
			var receipt frameproof.Report
			if e = strictyaml.Decode(out.Bytes(), 1<<16, &receipt); e != nil || receipt.Video != sha || receipt.Passed != (c.bad == "") {
				t.Fatalf("CLI receipt %s err=%v", out.Bytes(), e)
			}
		})
	}
}
