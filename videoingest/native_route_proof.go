package videoingest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"os/exec"
	"strconv"

	"github.com/liangyt123/agentfactory/fineassets"
)

const (
	routeLeftW  = 81
	routeRightW = 78
	routeProofH = 100
	routeProofW = routeLeftW + routeRightW
)

type routePlaneRef struct {
	width int
	rgb   []byte
}

func routePlaneReference(ctx context.Context, ffmpeg, svg string, width int) (routePlaneRef, error) {
	r := routePlaneRef{width: width, rgb: make([]byte, width*routeProofH*3)}
	raw, err := (TableState{SVG: svg}).ReferenceJPEG(ctx, ffmpeg)
	if err != nil {
		return r, err
	}
	im, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil || im.Bounds().Dx() != width*4 || im.Bounds().Dy() != routeProofH*4 {
		return r, errors.New("native route reference geometry was not reproduced")
	}
	for y := range routeProofH {
		for x := range width {
			var c0, c1, c2 uint32
			for dy := range 4 {
				for dx := range 4 {
					a, b, c, _ := im.At(x*4+dx, y*4+dy).RGBA()
					c0, c1, c2 = c0+a, c1+b, c2+c
				}
			}
			k := (y*width + x) * 3
			r.rgb[k], r.rgb[k+1], r.rgb[k+2] = byte(c0>>12), byte(c1>>12), byte(c2>>12)
		}
	}
	return r, nil
}

func routeLuma(p []byte) int { return (int(p[0]) + 2*int(p[1]) + int(p[2])) / 4 }

func routePlaneMatches(p []byte, r routePlaneRef, off int, right bool) bool {
	delta, channels := 0, 0
	checkInk := func(y0, y1 int, total bool) bool {
		want, have, both := 0, 0, 0
		for y := y0; y < y1; y++ {
			for x := 3; x < r.width-3; x++ {
				i, j := (y*routeProofW+x+off)*3, (y*r.width+x)*3
				if total {
					for c := range 3 {
						d := int(p[i+c]) - int(r.rgb[j+c])
						delta += max(d, -d)
					}
					channels += 3
				}
				a, b := routeLuma(p[i:i+3]) > 125, routeLuma(r.rgb[j:j+3]) > 125
				if a {
					have++
				}
				if b {
					want++
				}
				if a && b {
					both++
				}
			}
		}
		return want >= 18 && both*100 >= 54*max(want, have)
	}
	matched := checkInk(4, 96, true)
	if right {
		// Right heading and new focus are separate proof bands, so an
		// unchanged diagram with a green accent does not earn a pass.
		matched = matched && checkInk(5, 16, false) && checkInk(67, 79, false)
	}
	return matched && delta <= 12*channels
}

func routeColor(hexColor string) [3]int {
	x, _ := strconv.ParseUint(hexColor[1:], 16, 24)
	return [3]int{int(x >> 16), int(x >> 8 & 255), int(x & 255)}
}

func routePathColumns(p []byte, w, off int, color [3]int) int {
	columns := 0
	for x := 3; x < 67; x++ {
		for y := 28; y < 65; y++ {
			i := (y*w + x + off) * 3
			if matteColorDistance(p[i:i+3], color) <= 47*47 {
				columns++
				break
			}
		}
	}
	return columns
}

type nativeRouteProof struct {
	left, before routePlaneRef
	after        []routePlaneRef
	d            NativeRouteDiagram
}

func newNativeRouteProof(ctx context.Context, ffmpeg string, d NativeRouteDiagram) (nativeRouteProof, error) {
	r := nativeRouteProof{d: d, after: make([]routePlaneRef, d.Entry+1)}
	var err error
	if r.left, err = routePlaneReference(ctx, ffmpeg, d.leftSVG(), routeLeftW); err != nil {
		return r, err
	}
	if r.before, err = routePlaneReference(ctx, ffmpeg, d.rightSVG(false, 0), routeRightW); err != nil {
		return r, err
	}
	for i := range r.after {
		if r.after[i], err = routePlaneReference(ctx, ffmpeg, d.rightSVG(true, int64(i)), routeRightW); err != nil {
			return r, err
		}
	}
	return r, nil
}

func (r nativeRouteProof) frame(p []byte, frame int64) error {
	left := routePlaneMatches(p, r.left, 0, false)
	before := routePlaneMatches(p, r.before, routeLeftW, true)
	last := r.after[len(r.after)-1]
	after := routePlaneMatches(p, last, routeLeftW, true)
	if frame < r.d.Start || frame >= r.d.End {
		if left || before || after {
			return fmt.Errorf("native route is early or remains visible at frame %d", frame)
		}
		return nil
	}
	if !left {
		return fmt.Errorf("native route lost its stable original object hierarchy at frame %d", frame)
	}
	want, accent := r.before, diagramRouteBefore
	if frame >= r.d.Switch {
		want, accent = r.after[min(frame-r.d.Switch, r.d.Entry)], r.d.Palette.Accent
	}
	if !routePlaneMatches(p, want, routeLeftW, true) {
		return fmt.Errorf("native route heading or focal destination has the wrong spoken state at frame %d", frame)
	}
	if frame < r.d.Switch && after {
		return fmt.Errorf("native route states are not distinguishable before frame %d", r.d.Switch)
	}
	q := routeColor(accent)
	n := routePathColumns(p, routeProofW, routeLeftW, q)
	expected := routePathColumns(want.rgb, routeRightW, 0, q)
	if expected < 8 || n < expected-4 || n > expected+4 {
		return fmt.Errorf("native routing does not physically advance to the earned destination at frame %d: got %d columns, want %d", frame, n, expected)
	}
	return nil
}

// VerifyNativeRoutePixels measures the actual exported phone raster at every
// frame, including the unchanged left plane, changing right labels and real
// route geometry, and the first frame on each side of its authorized window.
func VerifyNativeRoutePixels(ctx context.Context, ffmpeg, path string, p EditingPlan) ([]fineassets.Observation, error) {
	if err := validateNativeRouteDiagrams(p); err != nil {
		return nil, err
	}
	var obs []fineassets.Observation
	for i, v := range p.PrivateImageRanges {
		if v.NativeRoute == nil || v.Start != v.NativeRoute.Start {
			continue
		}
		d := *v.NativeRoute
		if d.Spec.hasMotion() {
			if err := verifyMotionRoutePixels(ctx, ffmpeg, path, p, d); err != nil {
				return nil, err
			}
		} else if d.Spec.hasPhotos() {
			if err := verifyPhotographicRoutePixels(ctx, ffmpeg, path, d); err != nil {
				return nil, err
			}
		} else if err := verifySchematicRoutePixels(ctx, ffmpeg, path, d); err != nil {
			return nil, err
		}
		for _, q := range p.PrivateImageRanges[i : i+2] {
			a := p.Assets[q.Asset-1]
			obs = append(obs, fineassets.Observation{ID: a.ID, SHA: a.SHA, Frame: (q.Start + q.End) / 2, Passed: true})
		}
	}
	return obs, nil
}

func verifySchematicRoutePixels(ctx context.Context, ffmpeg, path string, d NativeRouteDiagram) error {
	proof, err := newNativeRouteProof(ctx, ffmpeg, d)
	if err != nil {
		return err
	}
	filter := fmt.Sprintf("select='between(n,%d,%d)',scale=360:640:flags=area,crop=318:200:21:210:exact=1,scale=%d:%d:flags=area,format=rgb24",
		d.Start-1, d.End, routeProofW, routeProofH)
	cmd := exec.CommandContext(ctx, ffmpeg, "-nostdin", "-v", "error", "-xerror", "-protocol_whitelist", "file,pipe", "-threads", "2", "-i", path,
		"-map", "0:v:0", "-an", "-sn", "-dn", "-filter_threads", "1", "-vf", filter, "-fps_mode", "passthrough", "-threads", "1", "-f", "rawvideo", "pipe:1")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		_ = out.Close()
		return err
	}
	pixels := make([]byte, routeProofW*routeProofH*3)
	for n := d.Start - 1; n <= d.End; n++ {
		if _, err = io.ReadFull(out, pixels); err != nil {
			break
		}
		if err = proof.frame(pixels, n); err != nil {
			break
		}
	}
	if err == nil {
		var extra [1]byte
		if n, extraErr := io.ReadFull(out, extra[:]); n != 0 || extraErr != io.EOF {
			err = errors.New("native route decoded frame count does not match its exact range")
		}
	}
	if err != nil {
		_ = cmd.Process.Kill()
	}
	_ = out.Close()
	if waitErr := cmd.Wait(); err != nil || waitErr != nil {
		return errors.Join(err, waitErr)
	}
	if err := verifyRouteTexture(ctx, ffmpeg, path, d); err != nil {
		return err
	}
	return nil
}
