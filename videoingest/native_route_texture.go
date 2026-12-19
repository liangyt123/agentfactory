package videoingest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"os/exec"
	"strings"
)

// Native route texture proof is a named geometry check, not an aesthetic
// score. It independently verifies the practical grounding and occlusion that
// are outside the measured labels and moving path (a flat board can otherwise
// pass all checks of timing and factual text).
type routeTextureProbe struct {
	name string
	box  SceneBox
}

var routeTextureProbes = []routeTextureProbe{
	{"open ledge and material contact edge", SceneBox{X: 144, Y: 820, W: 452, H: 36}},
	{"soft near foreground occlusion", SceneBox{X: 4, Y: 924, W: 184, H: 68}},
	{"overhead light and distant wall", SceneBox{X: 100, Y: 88, W: 392, H: 190}},
	{"unframed space above the independent hero", SceneBox{X: 44, Y: 393, W: 628, H: 26}},
}

const textureW, textureH = 180, 320

func textureRectMatches(p, ref []byte, r SceneBox) bool {
	delta, n := 0, 0
	for y := r.Y / 4; y < (r.Y+r.H)/4; y++ {
		for x := r.X / 4; x < (r.X+r.W)/4; x++ {
			i := (y*textureW + x) * 3
			for k := range 3 {
				d := int(p[i+k]) - int(ref[i+k])
				delta += max(d, -d)
				n++
			}
		}
	}
	return n > 0 && delta <= 13*n
}

func verifyRouteTexture(ctx context.Context, ffmpeg, path string, d NativeRouteDiagram) error {
	raw, err := (TableState{SVG: d.stageSVG()}).ReferenceJPEG(ctx, ffmpeg)
	if err != nil {
		return err
	}
	im, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil || im.Bounds().Dx() != textureW*4 || im.Bounds().Dy() != textureH*4 {
		return errors.New("native exhibit texture reference is not the physical stage viewport")
	}
	ref := make([]byte, textureW*textureH*3)
	for y := range textureH {
		for x := range textureW {
			var rr, gg, bb uint32
			for dy := range 4 {
				for dx := range 4 {
					r, g, b, _ := im.At(x*4+dx, y*4+dy).RGBA()
					rr, gg, bb = rr+r, gg+g, bb+b
				}
			}
			i := (y*textureW + x) * 3
			ref[i], ref[i+1], ref[i+2] = byte(rr>>12), byte(gg>>12), byte(bb>>12)
		}
	}
	frames := []int64{d.Start - 1, d.Start, d.Switch - 1, d.Switch, d.Switch + d.Entry, d.End - 1, d.End}
	sel := make([]string, len(frames))
	for i, frame := range frames {
		sel[i] = fmt.Sprintf("eq(n,%d)", frame)
	}
	// Deliberately acquire a real phone raster before measuring the small
	// material witness regions. This catches texture or beams lost to encode.
	filter := fmt.Sprintf("select='%s',scale=360:640:flags=area,scale=%d:%d:flags=area,format=rgb24", strings.Join(sel, "+"), textureW, textureH)
	cmd := exec.CommandContext(ctx, ffmpeg, "-nostdin", "-v", "error", "-xerror", "-threads", "2", "-protocol_whitelist", "file,pipe", "-i", path,
		"-map", "0:v:0", "-an", "-filter_threads", "1", "-vf", filter, "-fps_mode", "passthrough", "-threads", "1", "-f", "rawvideo", "pipe:1")
	p, err := cmd.Output()
	if err != nil {
		return err
	}
	size := textureW * textureH * 3
	if len(p) != size*len(frames) {
		return io.ErrUnexpectedEOF
	}
	for i, frame := range frames {
		b := p[i*size : (i+1)*size]
		if frame < d.Start || frame >= d.End {
			if textureRectMatches(b, ref, routeTextureProbes[0].box) && textureRectMatches(b, ref, routeTextureProbes[1].box) {
				return fmt.Errorf("native physical stage appears before its cue or outlasts its exit on frame %d", frame)
			}
			continue
		}
		for j, probe := range routeTextureProbes {
			// The later face inset intentionally occludes the far wall. Its
			// presence is not a loss of the foreground or grounding deck.
			if j == 2 && frame != d.Start {
				continue
			}
			if !textureRectMatches(b, ref, probe.box) {
				return fmt.Errorf("native exhibit is missing %s in the decoded phone frame %d", probe.name, frame)
			}
		}
	}
	return nil
}
