package videoingest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
)

const (
	routeMotionWidth      = 180
	routeMotionHeight     = 320
	routeMotionFrameBytes = routeMotionWidth * routeMotionHeight * 3
)

type routeMotionDecoder struct {
	cmd *exec.Cmd
	out io.ReadCloser
}

func startRouteMotionDecode(ctx context.Context, ffmpeg, path, filter string) (*routeMotionDecoder, error) {
	cmd := exec.CommandContext(ctx, ffmpeg, "-nostdin", "-v", "error", "-xerror", "-protocol_whitelist", "file,pipe", "-threads", "2", "-i", path,
		"-map", "0:v:0", "-an", "-sn", "-dn", "-filter_threads", "1", "-vf", filter+",scale=180:320:flags=area,format=rgb24",
		"-fps_mode", "passthrough", "-threads", "1", "-f", "rawvideo", "pipe:1")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		out.Close()
		return nil, err
	}
	return &routeMotionDecoder{cmd, out}, nil
}

func (d *routeMotionDecoder) stop() {
	d.out.Close()
	_ = d.cmd.Wait()
}

func (d *routeMotionDecoder) done() error {
	var x [1]byte
	if _, err := d.out.Read(x[:]); err != io.EOF {
		return errors.New("motion proof got extra data after the declared frame count")
	}
	if err := d.cmd.Wait(); err != nil {
		return fmt.Errorf("motion proof decoder did not finish cleanly: %w", err)
	}
	return nil
}

type routeMotionStream struct {
	Type   string `json:"codec_type"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Clock  string `json:"avg_frame_rate"`
	Frames string `json:"nb_frames"`
}

func verifyRouteMotionStreams(ctx context.Context, ffmpeg, path string, frames int64) error {
	probe := "ffprobe"
	if dir := filepath.Dir(ffmpeg); dir != "." {
		probe = filepath.Join(dir, probe)
	}
	raw, err := exec.CommandContext(ctx, probe, "-v", "error", "-protocol_whitelist", "file,pipe",
		"-show_entries", "stream=codec_type,width,height,avg_frame_rate,nb_frames", "-of", "json", path).Output()
	if err != nil {
		return fmt.Errorf("probe licensed motion projection: %w", err)
	}
	var r struct {
		Streams []routeMotionStream `json:"streams"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return err
	}
	if len(r.Streams) != 1 || r.Streams[0] != (routeMotionStream{"video", 720, 1280, "30/1", fmt.Sprint(frames)}) {
		return errors.New("reviewed motion projection must have exactly one muted 720x1280 30fps stream at the pinned duration")
	}
	return nil
}

func routeMotionDistance(a, b []byte) float64 {
	sum := 0
	// The broad crop lies below the presenter inset and above the graphics.
	// No title, indicator, digital pan or subtitle can earn motion credit.
	for y := 104; y < 164; y++ {
		for x := 21 * 3; x < 160*3; x++ {
			i := y*routeMotionWidth*3 + x
			d := int(a[i]) - int(b[i])
			sum += max(d, -d)
		}
	}
	return float64(sum) / (60 * 139 * 3)
}

// Compare stock scenery only, outside the presenter circle, diagram and text.
func questionExteriorDistance(a, b []byte) float64 {
	sum, n := 0, 0
	for y := 109; y < 162; y++ {
		for x := 8; x < 173; x++ {
			if x >= 34 && x < 146 {
				continue
			}
			i := (y*routeMotionWidth + x) * 3
			for k := 0; k < 3; k++ {
				v := int(a[i+k]) - int(b[i+k])
				sum += max(v, -v)
				n++
			}
		}
	}
	return float64(sum) / float64(n)
}

func motionRouteReference(ctx context.Context, ffmpeg string, d NativeRouteDiagram, after bool, step int64) ([]byte, error) {
	raw, err := (TableState{SVG: d.motionOverlaySVG(after, step)}).ReferenceJPEG(ctx, ffmpeg)
	if err != nil {
		return nil, err
	}
	return routePhotoRGB(raw, motionRouteOverlay.W/4, motionRouteOverlay.H/4)
}

func motionRouteInk(actual, reference []byte, x0, x1, y0, y1 int) bool {
	hit, found := 0, 0
	y0, y1 = (y0-motionRouteOverlay.Y)/4, (y1-motionRouteOverlay.Y)/4
	for y := y0; y < y1; y++ {
		for x := x0 / 4; x < x1/4; x++ {
			i := (y*routeMotionWidth + x) * 3
			if routeLuma(reference[i:i+3]) < 150 {
				continue
			}
			found++
			if absMotionLuma(actual[i:i+3], reference[i:i+3]) < 53 {
				hit++
			}
		}
	}
	return found >= 8 && 100*hit >= 50*found
}

func absMotionLuma(a, b []byte) int {
	x := routeLuma(a) - routeLuma(b)
	return max(x, -x)
}

func motionRoutePath(actual, reference []byte, color [3]int) (hit, want int) {
	for x := 28; x < 161; x++ {
		expected, matched := false, false
		for y := (728 - motionRouteOverlay.Y) / 4; y < (887-motionRouteOverlay.Y)/4; y++ {
			i := (y*routeMotionWidth + x) * 3
			if matteColorDistance(reference[i:i+3], color) > 91*91 {
				continue
			}
			expected = true
			if matteColorDistance(actual[i:i+3], color) < 105*105 && routeLuma(actual[i:i+3]) > 101 {
				matched = true
			}
		}
		if expected {
			want++
		}
		if matched {
			hit++
		}
	}
	return
}

func motionRouteLabels(a, ref []byte, after bool) bool {
	by := 804
	if after {
		by = 925
	}
	return motionRouteInk(a, ref, 42, 620, 689, 726) &&
		motionRouteInk(a, ref, 422, 715, by-40, by+4) &&
		motionRouteInk(a, ref, 422, 715, by+10, by+36) &&
		motionRouteInk(a, ref, 40, 385, 908, 932) &&
		motionRouteInk(a, ref, 40, 385, 934, 961)
}

func verifyMotionRoutePixels(ctx context.Context, ffmpeg, path string, p EditingPlan, d NativeRouteDiagram) error {
	media, err := d.motionProjection(p)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "native-route-motion-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	source := filepath.Join(dir, NativeRouteMotionFilename)
	if err := os.WriteFile(source, media, 0600); err != nil {
		return err
	}
	if err := verifyRouteMotionStreams(ctx, ffmpeg, source, d.End-d.Start); err != nil {
		return err
	}
	var questionFirst []byte
	zeroExterior := make([]byte, routeMotionFrameBytes)
	before, err := motionRouteReference(ctx, ffmpeg, d, false, 0)
	if err != nil {
		return err
	}
	after := make([][]byte, d.Entry+1)
	for i := range after {
		after[i], err = motionRouteReference(ctx, ffmpeg, d, true, int64(i))
		if err != nil {
			return err
		}
	}
	render, err := startRouteMotionDecode(ctx, ffmpeg, path, fmt.Sprintf("select='between(n,%d,%d)'", d.Start-1, d.End))
	if err != nil {
		return err
	}
	defer render.stop()
	original, err := startRouteMotionDecode(ctx, ffmpeg, source, "null")
	if err != nil {
		return err
	}
	defer original.stop()
	got, licensed := make([]byte, routeMotionFrameBytes), make([]byte, routeMotionFrameBytes)
	prevGot, prevLicensed := make([]byte, routeMotionFrameBytes), make([]byte, routeMotionFrameBytes)
	lead := make([]byte, routeMotionFrameBytes)
	var exact, moved, optChanged, live int64
	lastLiveSample := int64(-1)
	for n := d.Start - 1; n <= d.End; n++ {
		if _, err := io.ReadFull(render.out, got); err != nil {
			return fmt.Errorf("decode phone raster for motion scene frame %d: %w", n, err)
		}
		if n == d.Start-1 {
			copy(lead, got)
			continue
		}
		band := got[motionRouteOverlay.Y/4*routeMotionWidth*3 : (motionRouteOverlay.Y+motionRouteOverlay.H)/4*routeMotionWidth*3]
		if n == d.End {
			if motionRouteLabels(band, after[d.Entry], true) || routeMotionDistance(got, licensed) < 18 {
				return routeVisualRejection("motion_route_exit", n, fmt.Sprintf("repair motion or explanatory route remains at its exact exit frame %d", n))
			}
			break
		}
		if _, err := io.ReadFull(original.out, licensed); err != nil {
			return fmt.Errorf("decode approved portrait source frame %d: %w", n-d.Start, err)
		}
		isAfter := n >= d.Switch
		ref, other, color, otherColor := before, after[d.Entry], diagramRouteBefore, d.Palette.Accent
		if isAfter {
			ref, other, color, otherColor = after[min(n-d.Switch, d.Entry)], before, d.Palette.Accent, diagramRouteBefore
		}
		if !motionRouteLabels(band, ref, isAfter) {
			return routeVisualRejection("motion_route_readability", n, fmt.Sprintf("motion route wording, credit or focus unreadable at phone frame %d", n))
		}
		hit, full := motionRoutePath(band, ref, routeColor(color))
		oldHit, oldFull := motionRoutePath(band, other, routeColor(otherColor))
		if full < 12 || hit*100 < 48*full || oldHit*100 > 55*oldFull && motionRouteLabels(band, other, !isAfter) {
			return routeVisualRejection("motion_route_timing", n, fmt.Sprintf("motion route timing or path is wrong at phone frame %d (%d/%d; other %d/%d)", n, hit, full, oldHit, oldFull))
		}
		if n == d.Start {
			oldBand := lead[motionRouteOverlay.Y/4*routeMotionWidth*3 : (motionRouteOverlay.Y+motionRouteOverlay.H)/4*routeMotionWidth*3]
			if motionRouteLabels(oldBand, before, false) || routeMotionDistance(lead, licensed) < 18 {
				return routeVisualRejection("motion_route_early", n-1, "licensed motion or explanatory route appears before its approved anchor")
			}
		}
		q := d.Question
		if !q.Empty() && q.From <= n && n < q.Until {
			// The lead crossfades only during verified silence; through the words
			// every exterior frame must remain a quiet existing background,
			// and pass the unchanged line/copy checks just above.
			if n >= q.Onset {
				exteriorLuma := questionExteriorDistance(got, zeroExterior)
				if questionFirst == nil {
					questionFirst = append([]byte(nil), got...)
				}
				motionDelta := questionExteriorDistance(got, questionFirst)
				if exteriorLuma > 58 || motionDelta > 3.4 {
					return routeVisualRejection("motion_route_question_priority", n, fmt.Sprintf("background competes with spoken question at frame %d (exterior light %.2f, movement %.2f)", n, exteriorLuma, motionDelta))
				}
			}
			continue
		}
		live++
		if routeMotionDistance(got, licensed) <= 26 {
			exact++
		}
		if (n-d.Start)%15 == 0 {
			if lastLiveSample == n-15 && routeMotionDistance(prevLicensed, licensed) > 3.5 {
				optChanged++
				if routeMotionDistance(prevGot, got) > 3.5 {
					moved++
				}
			}
			lastLiveSample = n
			copy(prevLicensed, licensed)
			copy(prevGot, got)
		}
	}
	if exact*100 < 87*live || optChanged < 2 || moved*100 < 76*optChanged {
		return fmt.Errorf("rendered motion does not visibly retain the reviewed moving optics: source match %d/%d, actual movement %d/%d", exact, live, moved, optChanged)
	}
	if err := original.done(); err != nil {
		return err
	}
	return render.done()
}
