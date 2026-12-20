package main

import (
	"bytes"
	"context"
	"image/jpeg"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
)

// Decode real, lossy phone videos. These three independent timing mutations
// represent a late visual, a fixed highlight that never draws, and stale copy.
func TestPhoneFilmVerifiesWhenBothLabelsAndTheChangeAreVisible(t *testing.T) {
	f := videoingest.SemanticFocus{
		Before: "冬季", After: "夏季", Start: 2, Enter: 3, Hold: 3,
		Palette: templaterules.Palette{Background: "#FAF8F2", Primary: "#1B2428", Body: "#283044", Accent: "#47327C"},
	}
	phoneFilmFocusFixture(t, f)
}

func TestPhoneMaterialEmphasisDistinguishesARealMeterFromTheBrightNextScene(t *testing.T) {
	f := videoingest.SemanticFocus{Start: 2, Enter: 3, Hold: 3, MaterialOnly: true,
		Palette: templaterules.Palette{Background: "#101722", Primary: "#FFFFFF", Body: "#E9F0F4", Accent: "#8FECD0"}}
	phoneFilmFocusFixture(t, f)
}

func phoneFilmFocusFixture(t *testing.T, f videoingest.SemanticFocus) {
	t.Helper()
	ctx := context.Background()
	r := videoingest.PrivateImageRange{Asset: 2, Start: 1, End: 10, Focus: &f}
	p := videoingest.EditingPlan{Frames: 12, PrivateImageRanges: []videoingest.PrivateImageRange{r}}
	box := r.FocusBox()
	const width, height = 360, 640
	var patch [][]byte
	for step := int64(0); step <= f.Enter; step++ {
		b, err := (videoingest.TableState{SVG: f.SVG(step)}).ReferenceJPEG(ctx, "ffmpeg")
		if err != nil {
			t.Fatal(err)
		}
		im, err := jpeg.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		row := make([]byte, focusW*focusH*3)
		for y := range focusH {
			for x := range focusW {
				a, b, c, _ := im.At(2*x, 2*y).RGBA()
				k := (y*focusW + x) * 3
				row[k], row[k+1], row[k+2] = byte(a>>8), byte(b>>8), byte(c>>8)
			}
		}
		patch = append(patch, row)
	}
	cases := []string{"correct", "late", "static", "stale"}
	if f.WitnessedAccent {
		cases = append(cases, "wrong-blue-green")
	}
	for _, name := range cases {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "film.mp4")
			var frames bytes.Buffer
			for n := int64(0); n < p.Frames; n++ {
				data := make([]byte, width*height*3)
				if f.MaterialOnly {
					// A bright plain presenter frame had matched a relative color
					// test, despite there being no actual green marker or housing.
					for i := range data {
						data[i] = 239
					}
				}
				start, end := f.Start, r.End
				if name == "late" {
					start++
				}
				if name == "stale" {
					end++
				}
				if n >= start && n < end {
					step := min(n-start, f.Enter)
					if name == "static" {
						step = f.Enter
					}
					for y := range focusH {
						at := ((box.Y/2+y)*width + box.X/2) * 3
						copy(data[at:at+3*focusW], patch[step][y*3*focusW:(y+1)*3*focusW])
						if name == "wrong-blue-green" && y >= 60 && y <= 65 {
							for i := at; i < at+3*focusW; i += 3 {
								if data[i] > 100 && int(data[i]) > int(data[i+2])+50 {
									copy(data[i:], []byte{42, 200, 196})
								}
							}
						}

					}
				}
				frames.Write(data)
			}
			cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-f", "rawvideo", "-pix_fmt", "rgb24", "-s", "360x640", "-r", "30", "-i", "pipe:0", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-threads", "1", path)
			cmd.Stdin = &frames
			if b, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("building real film: %s: %v", b, err)
			}
			err := verifyRenderedFocus(ctx, path, p)
			if (err == nil) != (name == "correct") {
				t.Fatalf("unexpected phone playback result for %s: %v", name, err)
			}
		})
	}
}

func TestIntegratedFocusReadsTheHousingOutsideTheChromaFringe(t *testing.T) {
	f := videoingest.SemanticFocus{MaterialOnly: true, Integrated: true, Start: 10, Enter: 4,
		Palette: templaterules.Palette{Background: "#101722", Primary: "#FFFFFF", Body: "#E5EEF4", Accent: "#8EE8D4"}}
	raster := make([]byte, focusW*focusH*3)
	for i := 0; i < len(raster); i += 3 {
		copy(raster[i:], []byte{16, 23, 34})
	}
	for x := 5; x < 79; x++ {
		mark := (63*focusW + x) * 3
		copy(raster[mark:], []byte{142, 232, 212})
		fringe := (59*focusW + x) * 3
		copy(raster[fringe:], []byte{47, 62, 66})
	}
	if !focusFrameMatches(raster, raster, f, 14) {
		t.Fatal("valid integrated color stroke failed on the adjacent chroma fringe")
	}
	for x := 10; x < 74; x++ {
		housing := (58*focusW + x) * 3
		copy(raster[housing:], []byte{47, 62, 66})
	}
	if focusFrameMatches(raster, raster, f, 14) {
		t.Fatal("a visible line without its physical upper housing passed")
	}
}
