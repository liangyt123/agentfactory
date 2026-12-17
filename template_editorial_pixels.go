package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const editorialPixelW, editorialPixelH = 144, 75

// Verify every required frame against the same staged image at its exact
// compile/replay-owned crop. Never substitute chapter derivatives for this gate.
func verifyEditorialImagePixels(ctx context.Context, path string, plan videoingest.EditingPlan) error {
	groups, err := editorialPixelChecks(plan)
	if err != nil {
		return err
	}
	for _, g := range groups {
		if len(g.ranges) == 0 {
			continue
		}
		if err := verifyEditorialPixelCrop(ctx, path, g); err != nil {
			return err
		}
	}
	return nil
}

type editorialPixelCheck struct {
	box    videoingest.SceneBox
	ranges []videoingest.PrivateImageRange
	pred   []string
	refs   [][]byte
}

func editorialPixelChecks(plan videoingest.EditingPlan) ([2]editorialPixelCheck, error) {
	var groups [2]editorialPixelCheck
	if len(plan.PrivateImageRanges) > 96 {
		return groups, errors.New("editorial pixel verification exceeds budget")
	}
	groups[0].box, _ = videoingest.PrivateScenePhotoBoxes()
	groups[1].box = videoingest.PrivateFullGraphicBox()
	var priorEnd int64
	for _, r := range plan.PrivateImageRanges {
		if r.Start < priorEnd || r.End <= r.Start || r.End > plan.Frames || r.Asset < 1 || r.Asset > len(plan.Assets) || r.Hero || r.Document != nil {
			return groups, errors.New("required visual has invalid or unsupported pixel bounds")
		}
		priorEnd = r.End
		g := &groups[0]
		if r.FullGraphic {
			g = &groups[1]
		}
		ref, err := editorialReferenceRGB(plan.Assets[r.Asset-1].JPEG)
		if err != nil {
			return groups, err
		}
		g.ranges = append(g.ranges, r)
		g.refs = append(g.refs, ref)
		g.pred = append(g.pred, fmt.Sprintf("between(n,%d,%d)", r.Start, r.End-1))
	}
	return groups, nil
}

func verifyEditorialPixelCrop(ctx context.Context, path string, check editorialPixelCheck) error {
	box := check.box
	filter := fmt.Sprintf("select='%s',crop=%d:%d:%d:%d,scale=%d:%d:flags=area,format=rgb24", strings.Join(check.pred, "+"), box.W, box.H, box.X, box.Y, editorialPixelW, editorialPixelH)
	cmd := exec.CommandContext(ctx, "ffmpeg", "-hide_banner", "-nostdin", "-v", "error", "-xerror", "-protocol_whitelist", "file,pipe", "-threads", "2", "-i", filepath.Clean(path),
		"-map", "0:v:0", "-an", "-sn", "-dn", "-filter_threads", "1", "-vf", filter, "-fps_mode", "passthrough", "-threads", "1", "-f", "rawvideo", "pipe:1")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	defer stdout.Close()
	if err = cmd.Start(); err != nil {
		return err
	}
	err = checkEditorialDecodedFrames(stdout, check.ranges, check.refs)
	if err != nil {
		_ = cmd.Process.Kill()
	}
	wait := cmd.Wait()
	if err != nil {
		return err
	}
	return wait
}

func checkEditorialDecodedFrames(in io.Reader, ranges []videoingest.PrivateImageRange, refs [][]byte) error {
	pixels := make([]byte, editorialPixelW*editorialPixelH*3)
	for i, r := range ranges {
		for frame := r.Start; frame < r.End; frame++ {
			if _, err := io.ReadFull(in, pixels); err != nil {
				return fmt.Errorf("missing rendered frame %d in required image %d: %w", frame, r.Asset, err)
			}
			var delta int
			for j, b := range pixels {
				d := int(b) - int(refs[i][j])
				if d < 0 {
					d = -d
				}
				delta += d
			}
			if delta > 12*len(pixels) {
				return fmt.Errorf("required image %d not visible as approved at rendered frame %d", r.Asset, frame)
			}
		}
	}
	var extra [1]byte
	if n, err := io.ReadFull(in, extra[:]); n != 0 || err != io.EOF {
		return errors.New("decoded image intervals differ from verified frame count")
	}
	return nil
}

func editorialReferenceRGB(raw []byte) ([]byte, error) {
	im, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	r := im.Bounds()
	out := make([]byte, editorialPixelW*editorialPixelH*3)
	for y := 0; y < editorialPixelH; y++ {
		for x := 0; x < editorialPixelW; x++ {
			x1, x2 := x*r.Dx()/editorialPixelW, (x+1)*r.Dx()/editorialPixelW
			y1, y2 := y*r.Dy()/editorialPixelH, (y+1)*r.Dy()/editorialPixelH
			var rr, gg, bb, n uint32
			for yy := y1; yy < max(y1+1, y2); yy++ {
				for xx := x1; xx < max(x1+1, x2); xx++ {
					a, b, c, _ := im.At(r.Min.X+xx, r.Min.Y+yy).RGBA()
					rr += a
					gg += b
					bb += c
					n++
				}
			}
			k := (y*editorialPixelW + x) * 3
			out[k], out[k+1], out[k+2] = byte(rr/n>>8), byte(gg/n>>8), byte(bb/n>>8)
		}
	}
	return out, nil
}

func afterRenderEditorialHook(ctx context.Context, store artifact.Store, record hfPlanRecord, path string) error {
	p, err := editorialPlanForReplay(ctx, store, record)
	if err != nil {
		return err
	}
	if p == nil {
		return nil
	}
	if err := verifyEditorialImagePixels(ctx, path, record.Plan); err != nil {
		return fmt.Errorf("rendered required visuals: %w", err)
	}
	return nil
}
