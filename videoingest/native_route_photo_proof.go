package videoingest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"os/exec"
)

const routePhotoProofW, routePhotoProofH = 180, 320

func routePhotoRGB(raw []byte, w, h int) ([]byte, error) {
	im, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil || im.Bounds().Dx() != w*4 || im.Bounds().Dy() != h*4 {
		return nil, errors.New("real backdrop proof does not match the expected phone crop")
	}
	p := make([]byte, w*h*3)
	for y := range h {
		for x := range w {
			var rr, gg, bb uint32
			for dy := range 4 {
				for dx := range 4 {
					r, g, b, _ := im.At(x*4+dx, y*4+dy).RGBA()
					rr, gg, bb = rr+r, gg+g, bb+b
				}
			}
			i := (y*w + x) * 3
			p[i], p[i+1], p[i+2] = byte(rr>>12), byte(gg>>12), byte(bb>>12)
		}
	}
	return p, nil
}

func photoProofDistance(got, ref []byte, x0, y0, w, h int, tolerance int) bool {
	dist := 0
	for y := y0; y < y0+h; y++ {
		for x := x0; x < x0+w; x++ {
			i := (y*routePhotoProofW + x) * 3
			for k := range 3 {
				d := int(got[i+k]) - int(ref[i+k])
				dist += max(d, -d)
			}
		}
	}
	return dist <= 3*w*h*tolerance
}

func routePhotoInkMatches(got, ref []byte, x0, y0, w, h int) bool {
	known, seen, both := 0, 0, 0
	for y := y0; y < y0+h; y++ {
		for x := x0; x < x0+w; x++ {
			i := (y*routePhotoProofW + x) * 3
			a, b := routeLuma(got[i:i+3]) > 131, routeLuma(ref[i:i+3]) > 131
			if a {
				seen++
			}
			if b {
				known++
			}
			if a && b {
				both++
			}
		}
	}
	return known >= 9 && both*100 >= 54*max(known, seen)
}

func photoPathColumns(p []byte, color [3]int) int {
	total := 0
	for x := 74; x < 157; x++ {
		for y := 16; y < 41; y++ {
			i := (y*routePhotoProofW + x) * 3
			if matteColorDistance(p[i:i+3], color) <= 48*48 {
				total++
				break
			}
		}
	}
	return total
}

func comparePhotographicRoute(got, ref []byte, inkColor string) bool {
	return photoProofDistance(got, ref, 3, 1, 170, 61, 13) &&
		routePhotoInkMatches(got, ref, 8, 0, 102, 8) && // timed heading
		routePhotoInkMatches(got, ref, 95, 37, 68, 11) && // decisive focus
		routePhotoInkMatches(got, ref, 12, 14, 56, 29) && // shared source concepts
		routePhotoInkMatches(got, ref, 8, 48, 83, 15) && // literal illustrative disclosure
		routePhotoInkMatches(got, ref, 95, 55, 78, 9) && // short in-picture credits
		func() bool {
			c := routeColor(inkColor)
			got, want := photoPathColumns(got, c), photoPathColumns(ref, c)
			return want >= 8 && got >= want-5 && got <= want+5
		}()
}

// Verify the actual rebased render against both approved real images and the
// exact changing display, rather than treating a filename or DOM as evidence.
func verifyPhotographicRoutePixels(ctx context.Context, ffmpeg, path string, d NativeRouteDiagram) error {
	jpeg, err := d.photoProjection()
	if err != nil {
		return err
	}
	photo, err := routePhotoRGB(jpeg, routePhotoProofW, routePhotoProofH)
	if err != nil {
		return err
	}
	refs := make([][]byte, d.Entry+2)
	for i := range refs {
		svg := d.photoOverlaySVG(i != 0, int64(max(0, i-1)), true)
		raw, err := (TableState{SVG: svg}).ReferenceJPEG(ctx, ffmpeg)
		if err != nil {
			return err
		}
		refs[i], err = routePhotoRGB(raw, routePhotoProofW, routePhotoOverlay.H/4)
		if err != nil {
			return err
		}
	}
	filter := fmt.Sprintf("select='between(n,%d,%d)',scale=360:640:flags=area,scale=%d:%d:flags=area,format=rgb24",
		d.Start-1, d.End, routePhotoProofW, routePhotoProofH)
	cmd := exec.CommandContext(ctx, ffmpeg, "-nostdin", "-v", "error", "-xerror", "-threads", "2", "-protocol_whitelist", "file,pipe", "-i", path,
		"-map", "0:v:0", "-an", "-sn", "-dn", "-filter_threads", "1", "-vf", filter, "-fps_mode", "passthrough", "-threads", "1", "-f", "rawvideo", "pipe:1")
	stream, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		_ = stream.Close()
		return err
	}
	pixels := make([]byte, routePhotoProofW*routePhotoProofH*3)
	for n := d.Start - 1; n <= d.End; n++ {
		if _, err = io.ReadFull(stream, pixels); err != nil {
			break
		}
		if err = checkPhotographicRouteFrame(n, d, pixels, photo, refs); err != nil {
			break
		}
	}
	if err == nil {
		var extra [1]byte
		if n, readErr := io.ReadFull(stream, extra[:]); n != 0 || readErr != io.EOF {
			err = errors.New("real exhibit decoded frame count differs from approved window")
		}
	}
	if err != nil {
		_ = cmd.Process.Kill()
	}
	_ = stream.Close()
	return errors.Join(err, cmd.Wait())
}

func checkPhotographicRouteFrame(n int64, d NativeRouteDiagram, got, photo []byte, refs [][]byte) error {
	hero := photoProofDistance(got, photo, 10, 115, 160, 51, 12)
	context := photoProofDistance(got, photo, 7, 32, 33, 50, 12)
	i := routePhotoOverlay.Y / 4 * routePhotoProofW * 3
	band := got[i : i+routePhotoOverlay.H/4*routePhotoProofW*3]
	if n < d.Start || n >= d.End {
		if (hero && context) || comparePhotographicRoute(band, refs[0], diagramRouteBefore) ||
			comparePhotographicRoute(band, refs[len(refs)-1], d.Palette.Accent) {
			return fmt.Errorf("real photo or conceptual diagram outlasts its authorized window at frame %d", n)
		}
		return nil
	}
	if !hero || !context {
		return fmt.Errorf("approved real macro or secondary setting was lost in the decoded phone frame %d", n)
	}
	j, color := 0, diagramRouteBefore
	if n >= d.Switch {
		j, color = int(min(n-d.Switch, d.Entry))+1, d.Palette.Accent
	}
	if !comparePhotographicRoute(band, refs[j], color) {
		return fmt.Errorf("real photo route, reading or illustrative-only credit is missing or mis-timed at phone frame %d", n)
	}
	return nil
}
