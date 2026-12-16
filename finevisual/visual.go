// Package finevisual measures limited, reproducible pixel-level properties of
// actual decoded video. It does not certify meaning, OCR, aesthetics or lip sync.
package finevisual

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"strconv"
)

const Width, Height = 360, 640
const MaxSamples = 16
const Schema = "agentfactory.finevisual/v2"

type Interval struct{ Start, End int64 }
type Sample struct {
	Frame   int64 `json:"frame"`
	Caption bool  `json:"caption"`
}
type Observation struct {
	Sample
	DarkPermille              int      `json:"dark_permille"`
	LightCaptionPixels        int      `json:"light_caption_pixels"`
	CaptionBackgroundPermille int      `json:"caption_background_permille"`
	Issues                    []string `json:"issues"`
}
type CardObservation struct {
	Frame        int64    `json:"frame"`
	AccentPixels int      `json:"accent_pixels"`
	LightPixels  int      `json:"light_pixels"`
	Issues       []string `json:"issues"`
}
type Report struct {
	Schema       string            `json:"schema"`
	SourceSHA    string            `json:"source_sha256"`
	VideoSHA     string            `json:"video_sha256"`
	Observations []Observation     `json:"observations"`
	Cards        []CardObservation `json:"card_observations"`
	Defects      int               `json:"defects"`
	Passed       bool              `json:"passed"`
}

// Sample up to 12 evenly distributed caption intervals and four timeline
// positions. Never infer that unsampled frames have passed.
func Samples(frames int64, captions []Interval) ([]Sample, error) {
	if frames < 30 || frames > 54000 || len(captions) == 0 || len(captions) > 6000 {
		return nil, errors.New("invalid visual sampling bounds")
	}
	var prev int64
	for _, c := range captions {
		if c.Start < prev || c.End <= c.Start || c.End > frames {
			return nil, errors.New("invalid caption interval")
		}
		prev = c.End
	}
	chosen := map[int64]bool{}
	n := min(12, len(captions))
	for i := 0; i < n; i++ {
		idx := i * len(captions) / n
		if n > 1 {
			idx = i * (len(captions) - 1) / (n - 1)
		}
		c := captions[idx]
		chosen[c.Start+(c.End-c.Start-1)/2] = true
	}
	for i := 0; i < 4; i++ {
		f := int64(2*i+1) * frames / 8
		active := false
		for _, c := range captions {
			if c.Start <= f && f < c.End {
				active = true
				break
			}
		}
		chosen[f] = active || chosen[f]
	}
	out := make([]Sample, 0, len(chosen))
	for f, c := range chosen {
		out = append(out, Sample{f, c})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Frame < out[j].Frame })
	return out, nil
}

func luma(r, g, b byte) int { return (77*int(r) + 150*int(g) + 29*int(b)) / 256 }

// Caption geometry is the pinned HyperFrames compiler's lower panel. A lack
// of bright, neutral pixels in that region is a conservative missing-text
// signal, not an OCR or a positive assertion of legibility.
func Inspect(s Sample, source, rendered []byte) (Observation, error) {
	o := Observation{Sample: s, Issues: []string{}}
	if len(source) != Width*Height*3 || len(rendered) != len(source) {
		return o, errors.New("incomplete decoded frame")
	}
	dark, sourceDark, bg, light := 0, 0, 0, 0
	for i := 0; i < len(rendered); i += 3 {
		if luma(rendered[i], rendered[i+1], rendered[i+2]) < 12 {
			dark++
		}
		if luma(source[i], source[i+1], source[i+2]) < 12 {
			sourceDark++
		}
	}
	o.DarkPermille = dark * 1000 / (Width * Height)
	// The expected box ends at y=570 (140px bottom margin at native size).
	// Use its inner width and enough height for both supported caption profiles.
	const x0, x1, y0, y1 = 46, 314, 490, 568
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			i := (y*Width + x) * 3
			r, g, b := rendered[i], rendered[i+1], rendered[i+2]
			if luma(r, g, b) < 45 {
				bg++
			}
			if r >= 190 && g >= 190 && b >= 190 && max(r, g, b)-min(r, g, b) < 35 {
				light++
			}
		}
	}
	o.LightCaptionPixels = light
	o.CaptionBackgroundPermille = bg * 1000 / ((x1 - x0) * (y1 - y0))
	if o.DarkPermille >= 995 && (sourceDark*1000/(Width*Height) < 900 || s.Caption) {
		o.Issues = append(o.Issues, "unexpected_black_frame")
	}
	if s.Caption && light < 8 {
		o.Issues = append(o.Issues, "caption_light_pixels_missing")
	}
	return o, nil
}

// OpeningMediaHash snapshots the local visual evidence source without requiring audio.
func OpeningMediaHash(path string) (string, error) { return fileHash(path) }

func fileHash(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() > 512<<20 {
		return "", errors.New("invalid visual media file")
	}
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, (512<<20)+1))
	if err != nil || n != st.Size() {
		return "", errors.New("visual media changed while hashing")
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

type capped struct {
	bytes.Buffer
	limit int
}

func (b *capped) Write(p []byte) (int, error) {
	if len(p) > b.limit-b.Len() {
		return 0, errors.New("visual decoder output limit")
	}
	return b.Buffer.Write(p)
}
func decode(ctx context.Context, ffmpeg, path string, frame int64) ([]byte, error) {
	if ffmpeg == "" {
		ffmpeg = "ffmpeg"
	}
	ts := strconv.FormatFloat(max(0, float64(frame)-0.05)/30, 'f', 6, 64)
	cmd := exec.CommandContext(ctx, ffmpeg, "-v", "error", "-xerror", "-nostdin", "-threads", "1", "-ss", ts, "-protocol_whitelist", "file,pipe", "-i", path, "-map", "0:v:0", "-frames:v", "1", "-an", "-sn", "-dn", "-filter_threads", "1", "-vf", "scale=360:640", "-pix_fmt", "rgb24", "-threads", "1", "-f", "rawvideo", "pipe:1")
	out, stderr := &capped{limit: Width * Height * 3}, &capped{limit: 64 << 10}
	cmd.Stdout, cmd.Stderr = out, stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("visual decoder failed: %w", err)
	}
	if out.Len() != Width*Height*3 {
		return nil, errors.New("visual decoder returned incomplete frame")
	}
	return out.Bytes(), nil
}

// Measure binds the exact source and render bytes before and after decoding.
// Tool or I/O errors remain incomplete rather than observed quality failures.
func Measure(ctx context.Context, ffmpeg, source, render, sourceSHA, videoSHA string, frames int64, captions []Interval) (Report, error) {
	return MeasureWithCards(ctx, ffmpeg, source, render, sourceSHA, videoSHA, frames, captions, nil)
}

// InspectCard checks the pinned explanatory layout's teal accent and bright
// text region. It does not establish the actual glyphs or their meaning.
func InspectCard(frame int64, pixels []byte) (CardObservation, error) {
	o := CardObservation{Frame: frame, Issues: []string{}}
	if len(pixels) != Width*Height*3 {
		return o, errors.New("incomplete decoded card frame")
	}
	for y := 152; y < 235; y++ {
		for x := 36; x < 44; x++ {
			i := (y*Width + x) * 3
			r, g, b := pixels[i], pixels[i+1], pixels[i+2]
			if g >= 120 && int(g)-int(r) >= 35 && int(b)-int(r) >= 20 {
				o.AccentPixels++
			}
		}
	}
	for y := 162; y < 300; y++ {
		for x := 54; x < 308; x++ {
			i := (y*Width + x) * 3
			r, g, b := pixels[i], pixels[i+1], pixels[i+2]
			if r >= 190 && g >= 190 && b >= 190 && max(r, g, b)-min(r, g, b) < 35 {
				o.LightPixels++
			}
		}
	}
	if o.AccentPixels < 12 {
		o.Issues = append(o.Issues, "card_accent_missing")
	}
	if o.LightPixels < 8 {
		o.Issues = append(o.Issues, "card_light_pixels_missing")
	}
	return o, nil
}

func CardSamples(frames int64, cards []Interval) ([]int64, error) {
	if len(cards) > 300 {
		return nil, errors.New("card sample budget exceeded")
	}
	var last int64
	for _, c := range cards {
		if c.Start < last || c.End <= c.Start || c.End > frames {
			return nil, errors.New("invalid card interval")
		}
		last = c.End
	}
	out := []int64{}
	n := min(8, len(cards))
	for i := 0; i < n; i++ {
		idx := 0
		if n > 1 {
			idx = i * (len(cards) - 1) / (n - 1)
		}
		c := cards[idx]
		out = append(out, c.Start+(c.End-c.Start-1)/2)
	}
	return out, nil
}

func MeasureWithCards(ctx context.Context, ffmpeg, source, render, sourceSHA, videoSHA string, frames int64, captions, cards []Interval) (Report, error) {
	r := Report{Schema: Schema, SourceSHA: sourceSHA, VideoSHA: videoSHA, Observations: []Observation{}, Cards: []CardObservation{}}
	if sourceSHA == "" || videoSHA == "" {
		return r, errors.New("missing media hashes")
	}
	check := func() error {
		for _, p := range [][2]string{{source, sourceSHA}, {render, videoSHA}} {
			got, err := fileHash(p[0])
			if err != nil || got != p[1] {
				return errors.New("visual media hash mismatch")
			}
		}
		return nil
	}
	if err := check(); err != nil {
		return r, err
	}
	samples, err := Samples(frames, captions)
	if err != nil {
		return r, err
	}
	for _, s := range samples {
		a, err := decode(ctx, ffmpeg, source, s.Frame)
		if err != nil {
			return r, err
		}
		b, err := decode(ctx, ffmpeg, render, s.Frame)
		if err != nil {
			return r, err
		}
		o, err := Inspect(s, a, b)
		if err != nil {
			return r, err
		}
		r.Observations = append(r.Observations, o)
		r.Defects += len(o.Issues)
	}
	cardFrames, err := CardSamples(frames, cards)
	if err != nil {
		return r, err
	}
	for _, f := range cardFrames {
		pixels, err := decode(ctx, ffmpeg, render, f)
		if err != nil {
			return r, err
		}
		o, err := InspectCard(f, pixels)
		if err != nil {
			return r, err
		}
		r.Cards = append(r.Cards, o)
		r.Defects += len(o.Issues)
	}
	if err := check(); err != nil {
		return r, err
	}
	r.Passed = r.Defects == 0
	return r, nil
}
