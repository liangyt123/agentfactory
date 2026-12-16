package fineassets

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/jpeg"
	"os/exec"
)

// Mean color error of a 48x25 downsampled region, measured from the final MP4.
// This is an appearance/placement check, not semantic relevance or OCR.
type Observation struct {
	ID        string `json:"asset_id"`
	SHA       string `json:"sha256"`
	Frame     int64  `json:"frame"`
	MeanError int    `json:"mean_rgb_error"`
	Opacity   int    `json:"opacity_percent,omitempty"`
	Passed    bool   `json:"passed"`
}

func Inspect(p Placement, rgb []byte) (Observation, error) {
	return inspectAt(p, rgb, MotionStage{p.Start, p.End, 100})
}

func inspectAt(p Placement, rgb []byte, stage MotionStage) (Observation, error) {
	o := Observation{ID: p.ID, SHA: p.SHA, Frame: (stage.Start + stage.End) / 2}
	if p.Motion {
		o.Opacity = stage.Opacity
	}
	if !ValidImage(p.SHA, p.JPEG) || len(rgb) != 48*25*3 {
		return o, errors.New("invalid asset frame evidence")
	}
	img, err := jpeg.Decode(bytes.NewReader(p.JPEG))
	if err != nil {
		return o, err
	}
	var total int
	for y := 0; y < 25; y++ {
		for x := 0; x < 48; x++ {
			var r, g, b uint32
			for dy := 0; dy < 12; dy++ {
				for dx := 0; dx < 12; dx++ {
					rr, gg, bb, _ := img.At(x*12+dx, y*12+dy).RGBA()
					r += rr >> 8
					g += gg >> 8
					b += bb >> 8
				}
			}
			i := (y*48 + x) * 3
			for k, v := range []uint32{r, g, b} {
				expected := (int(v/144)*stage.Opacity + []int{16, 23, 34}[k]*(100-stage.Opacity)) / 100
				d := expected - int(rgb[i+k])
				if d < 0 {
					d = -d
				}
				total += d
			}
		}
	}
	o.MeanError = total / len(rgb)
	o.Passed = o.MeanError <= 22
	return o, nil
}
func Measure(ctx context.Context, ffmpeg, video string, placements []Placement) ([]Observation, error) {
	return MeasureAt(ctx, ffmpeg, video, placements, 72, 300)
}

// MeasureAt compares the same 576x300 resolved JPEG in an isolated scene crop.
func MeasureAt(ctx context.Context, ffmpeg, video string, placements []Placement, x, y int) ([]Observation, error) {
	if x < 0 || x+576 > 720 || y < 0 || y+300 > 1280 {
		return nil, errors.New("invalid asset measurement geometry")
	}
	if len(placements) > MaxPlacements {
		return nil, errors.New("asset measurement budget exceeded")
	}
	out := []Observation{}
	for _, p := range placements {
		for _, stage := range motionSamples(p) {
			frame := (stage.Start + stage.End) / 2
			cmd := exec.CommandContext(ctx, ffmpeg, "-v", "error", "-nostdin", "-protocol_whitelist", "file,pipe", "-threads", "1", "-ss", fmt.Sprintf("%.9f", float64(frame)/30), "-i", video, "-map", "0:v:0", "-vf", fmt.Sprintf("crop=576:300:%d:%d,scale=48:25:flags=area", x, y), "-frames:v", "1", "-threads", "1", "-f", "rawvideo", "-pix_fmt", "rgb24", "pipe:1")
			rgb, err := cmd.Output()
			if err != nil {
				return nil, fmt.Errorf("asset frame decode: %w", err)
			}
			o, err := inspectAt(p, rgb, stage)
			if err != nil {
				return nil, err
			}
			out = append(out, o)
		}
	}
	return out, nil
}
