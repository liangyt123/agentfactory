package finevisual

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"os/exec"
	"strings"
)

// SampleJPEG returns a decoded still at the same approximate seek clock as
// the pixel observer. It does not assert frame-exact timing for VFR sources.
func SampleJPEG(ctx context.Context, path string, frame int64) ([]byte, error) {
	raw, err := decode(ctx, "", path, frame)
	if err != nil {
		return nil, err
	}
	return encodeSampleJPEG(raw)
}

func encodeSampleJPEG(raw []byte) ([]byte, error) {
	im := image.NewRGBA(image.Rect(0, 0, Width, Height))
	for i, j := 0, 0; i < len(raw); i, j = i+3, j+4 {
		im.Pix[j], im.Pix[j+1], im.Pix[j+2], im.Pix[j+3] = raw[i], raw[i+1], raw[i+2], 255
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, im, &jpeg.Options{Quality: 85}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// OpeningFrameJPEGs uses the exact normalized 30 FPS frame ordinals from a
// bounded opening measurement; a timestamp seek is not an adjacency proof.
func OpeningFrameJPEGs(ctx context.Context, path string, frames []int) (map[int][]byte, error) {
	out := map[int][]byte{}
	if len(frames) < 1 || len(frames) > 40 {
		return nil, errors.New("opening JPEG request out of budget")
	}
	var selects []string
	last := -1
	for _, f := range frames {
		if f <= last || f >= 750 {
			return nil, errors.New("opening JPEG request must be sorted and within 25 seconds")
		}
		last = f
		selects = append(selects, fmt.Sprintf("eq(n,%d)", f))
	}
	filter := "fps=30,select='" + strings.Join(selects, "+") + "',scale=360:640,format=rgb24"
	cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-xerror", "-nostdin", "-protocol_whitelist", "file,pipe", "-threads", "1", "-i", path, "-map", "0:v:0", "-an", "-sn", "-dn", "-filter_threads", "1", "-vf", filter, "-fps_mode", "passthrough", "-frames:v", fmt.Sprint(len(frames)), "-threads", "1", "-f", "rawvideo", "pipe:1")
	pipe, e := cmd.StdoutPipe()
	if e != nil {
		return nil, e
	}
	if e = cmd.Start(); e != nil {
		return nil, e
	}
	raw := make([]byte, Width*Height*3)
	for _, f := range frames {
		if _, e = io.ReadFull(pipe, raw); e != nil {
			break
		}
		out[f], e = encodeSampleJPEG(raw)
		if e != nil {
			break
		}
	}
	if e != nil {
		_ = pipe.Close()
	}
	if err := errors.Join(e, cmd.Wait()); err != nil {
		return nil, err
	}
	return out, nil
}
