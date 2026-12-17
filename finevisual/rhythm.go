package finevisual

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"sort"
)

// Rhythm is a full-duration, low-resolution decoded change observation.
// It deliberately does not assert that motion is meaningful or aesthetically good.
type Rhythm struct {
	SourceSHA    string         `json:"source_sha256"`
	Samples      int            `json:"samples"`
	MedianDelta  int            `json:"median_delta_x100"`
	P90Delta     int            `json:"p90_delta_x100"`
	LowPermille  int            `json:"low_change_permille"`
	LongestLowMS int            `json:"longest_low_ms"`
	Windows      []RhythmWindow `json:"windows,omitempty"`
}

type RhythmWindow struct {
	StartMS     int `json:"start_ms"`
	EndMS       int `json:"end_ms"`
	LowPermille int `json:"low_change_permille"`
}

// Identical 4Hz sampling and normalized crop on reference and candidate.
// Low means mean absolute 8-bit luminance change below 3, not a shot boundary.
func MeasureRhythm(ctx context.Context, path string) (Rhythm, error) {
	var out Rhythm
	before, err := fileHash(path)
	if err != nil {
		return out, err
	}
	cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-xerror", "-nostdin", "-protocol_whitelist", "file,pipe",
		"-threads", "1", "-i", path, "-map", "0:v:0", "-an", "-sn", "-dn", "-filter_threads", "1",
		"-vf", "fps=4,scale=90:160,crop=90:116:0:8,format=gray", "-frames:v", "7201", "-threads", "1", "-f", "rawvideo", "pipe:1")
	errLog := &capped{limit: 64 << 10}
	cmd.Stderr = errLog
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return out, err
	}
	if err := cmd.Start(); err != nil {
		return out, err
	}
	const size = 90 * 116
	prev, cur := make([]byte, size), make([]byte, size)
	var deltas []int
	low, run, longest := 0, 0, 0
	windowLow, windowCount := 0, 0
	var windows []RhythmWindow
	var readErr error
	for n := 0; ; n++ {
		_, e := io.ReadFull(pipe, cur)
		if e == io.EOF {
			break
		}
		if e != nil || n >= 7200 {
			readErr = errors.New("incomplete or over-budget rhythm decode")
			_ = pipe.Close()
			break
		}
		if n > 0 {
			sum := 0
			for i, a := range cur {
				d := int(a) - int(prev[i])
				if d < 0 {
					d = -d
				}
				sum += d
			}
			delta := sum * 100 / size
			deltas = append(deltas, delta)
			windowCount++
			if delta < 300 {
				windowLow++
				low++
				run++
				longest = max(longest, run)
			} else {
				run = 0
			}
			if windowCount == 20 {
				windows = append(windows, RhythmWindow{StartMS: (n - 20) * 250, EndMS: n * 250, LowPermille: windowLow * 1000 / 20})
				windowLow, windowCount = 0, 0
			}
		}
		prev, cur = cur, prev
	}
	if err := errors.Join(readErr, cmd.Wait()); err != nil {
		return out, fmt.Errorf("rhythm decode: %w", err)
	}
	after, err := fileHash(path)
	if err != nil || before != after || len(deltas) < 3 {
		return out, errors.New("rhythm observation missing or source changed")
	}
	if windowCount > 0 {
		windows = append(windows, RhythmWindow{StartMS: (len(deltas) - windowCount) * 250, EndMS: len(deltas) * 250, LowPermille: windowLow * 1000 / windowCount})
	}
	sort.Ints(deltas)
	return Rhythm{SourceSHA: before, Samples: len(deltas) + 1, MedianDelta: deltas[len(deltas)/2],
		P90Delta: deltas[(len(deltas)-1)*9/10], LowPermille: low * 1000 / len(deltas), LongestLowMS: longest * 250, Windows: windows}, nil
}

// Screening only. A similar change distribution can still be irrelevant,
// unreadable or noisy. Never use this as a positive aesthetic certificate.
func RhythmScreen(reference, candidate Rhythm) bool {
	return reference.Samples >= 4 && candidate.Samples >= 4 &&
		candidate.LowPermille <= min(1000, reference.LowPermille+200) &&
		candidate.LongestLowMS <= max(3000, reference.LongestLowMS+1000)
}
