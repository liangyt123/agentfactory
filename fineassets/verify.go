package fineassets

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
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

const MaxChapterDocumentJPEG = 256 << 10

// ValidChapterDocumentJPEG checks only the pixels and identity of a host-only
// derivative; it never validates or approves the source asset placement.
func ValidChapterDocumentJPEG(sha string, raw []byte) bool {
	_, ok := decodeChapterDocument(sha, raw)
	return ok
}

func decodeChapterDocument(sha string, raw []byte) (image.Image, bool) {
	if !hashPattern.MatchString(sha) || len(raw) == 0 || len(raw) > MaxChapterDocumentJPEG || Digest(raw) != sha {
		return nil, false
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width != 600 || cfg.Height != 600 {
		return nil, false
	}
	img, err := jpeg.Decode(bytes.NewReader(raw))
	return img, err == nil
}

func inspectAt(p Placement, rgb []byte, stage MotionStage) (Observation, error) {
	return inspectAssetCrop(p, rgb, stage, false)
}

func inspectAssetCrop(p Placement, rgb []byte, stage MotionStage, square bool) (Observation, error) {
	o := Observation{ID: p.ID, SHA: p.SHA, Frame: (stage.Start + stage.End) / 2}
	if p.Motion {
		o.Opacity = stage.Opacity
	}
	w, h := 48, 25
	var img image.Image
	if square {
		w, h = 50, 50
		var ok bool
		if img, ok = decodeChapterDocument(p.SHA, p.JPEG); !ok || p.Motion {
			return o, errors.New("invalid chapter document pixel evidence")
		}
	} else {
		if !ValidImage(p.SHA, p.JPEG) {
			return o, errors.New("invalid asset frame evidence")
		}
		var err error
		img, err = jpeg.Decode(bytes.NewReader(p.JPEG))
		if err != nil {
			return o, err
		}
	}
	if len(rgb) != w*h*3 {
		return o, errors.New("invalid asset frame evidence")
	}
	var total int
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var r, g, b uint32
			for dy := 0; dy < 12; dy++ {
				for dx := 0; dx < 12; dx++ {
					rr, gg, bb, _ := img.At(x*12+dx, y*12+dy).RGBA()
					r += rr >> 8
					g += gg >> 8
					b += bb >> 8
				}
			}
			i := (y*w + x) * 3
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
	return MeasureRect(ctx, ffmpeg, video, placements, x, y, 576, 300)
}

// MeasureRect checks a host-selected crop against the complete staged JPEG.
// Matching aspect ratios ensure this is an appearance comparison, not a
// deformed crop which could hide an unmeasured portion of the source image.
func MeasureRect(ctx context.Context, ffmpeg, video string, placements []Placement, x, y, w, h int) ([]Observation, error) {
	square := w == h
	if w < 1 || w > 720 || h < 1 || h > 1280 || (!square && w*25 != h*48) || x < 0 || x > 720-w || y < 0 || y > 1280-h {
		return nil, errors.New("invalid asset measurement geometry")
	}
	if len(placements) > MaxPlacements {
		return nil, errors.New("asset measurement budget exceeded")
	}
	sw, sh := 48, 25
	if square {
		sw, sh = 50, 50
	}
	out := []Observation{}
	for _, p := range placements {
		for _, stage := range motionSamples(p) {
			frame := (stage.Start + stage.End) / 2
			cmd := exec.CommandContext(ctx, ffmpeg, "-v", "error", "-nostdin", "-protocol_whitelist", "file,pipe", "-threads", "1", "-ss", fmt.Sprintf("%.9f", float64(frame)/30), "-i", video, "-map", "0:v:0", "-vf", fmt.Sprintf("crop=%d:%d:%d:%d:exact=1,scale=%d:%d:flags=area", w, h, x, y, sw, sh), "-frames:v", "1", "-threads", "1", "-f", "rawvideo", "-pix_fmt", "rgb24", "pipe:1")
			rgb, err := cmd.Output()
			if err != nil {
				return nil, fmt.Errorf("asset frame decode: %w", err)
			}
			o, err := inspectAssetCrop(p, rgb, stage, square)
			if err != nil {
				return nil, err
			}
			out = append(out, o)
		}
	}
	return out, nil
}
