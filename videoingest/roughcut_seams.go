package videoingest

import (
	"context"
	"encoding/binary"
	"errors"
	"math"
)

type SeamObservation struct {
	OutputFrame int64   `json:"output_frame"`
	PeakJump    float64 `json:"peak_jump"`
	NeighborRMS float64 `json:"neighbor_rms"`
	Passed      bool    `json:"passed"`
}

// Independent acoustic check of the rendered audio, not the source EDL
// alone. It detects large discontinuities near splice points, not semantics.
func CheckRoughCutSeams(ctx context.Context, video string, tools FFmpegToolchain, receipt RoughCutReceipt) ([]SeamObservation, error) {
	ffmpeg, _ := tools.binaries()
	identity, _, err := hashSource(video, 512<<20)
	if err != nil || identity != receipt.VideoSHA256 {
		return nil, errors.New("seam check source identity mismatch")
	}
	raw, _, err := runProcess(ctx, ffmpeg, []string{"-v", "error", "-nostdin", "-protocol_whitelist", "file,pipe",
		"-i", video, "-map", "0:a:0", "-vn", "-ac", "1", "-ar", "16000", "-c:a", "pcm_s16le", "-f", "s16le", "-"}, 64<<20)
	if err != nil {
		return nil, err
	}
	result, err := measureSeams(raw, receipt.EDL)
	if err != nil {
		return nil, err
	}
	after, _, err := hashSource(video, 512<<20)
	if err != nil || after != identity {
		return nil, errors.New("rendered video changed during seam check")
	}
	return result, nil
}

func measureSeams(raw []byte, edl RoughCutEDL) ([]SeamObservation, error) {
	out := []SeamObservation{}
	if edl.FPS != roughCutFPS || len(raw)%2 != 0 || len(raw) < 2 || len(edl.Keep) == 0 {
		return out, errors.New("invalid splice measurement input")
	}
	sample := func(i int64) float64 {
		return float64(int16(binary.LittleEndian.Uint16(raw[i*2:i*2+2]))) / 32768
	}
	n := int64(len(raw) / 2)
	centers := []int64{}
	for i, span := range edl.Keep[1:] {
		center := (span.Output.Start*16000 + 15) / 30
		previous := edl.Keep[i]
		if previous.AudioSource != nil {
			pad := (previous.Output.End-previous.Output.Start)*samplesPerFrame - (previous.AudioSource.End - previous.AudioSource.Start)
			if pad < 0 || pad >= samplesPerFrame {
				return nil, errors.New("invalid splice padding")
			}
			if pad > 0 {
				centers = append(centers, center-(pad+1)/3)
			}
		}
		centers = append(centers, center)
	}
	for _, center := range centers {
		if center < 320 || center+320 >= n {
			return out, errors.New("insufficient audio around splice")
		}
		var sum, jump float64
		for i := center - 320; i < center+320; i++ {
			x := sample(i)
			sum += x * x
			if i >= center-80 && i <= center+80 {
				jump = max(jump, math.Abs(x-sample(i-1)))
			}
		}
		rms := math.Sqrt(sum / 640)
		// Initial fixed engineering guard, not a perceptual quality score.
		out = append(out, SeamObservation{OutputFrame: (center*30 + 8000) / 16000, PeakJump: jump,
			NeighborRMS: rms, Passed: jump <= max(0.15, 4*rms)})
	}
	return out, nil
}
