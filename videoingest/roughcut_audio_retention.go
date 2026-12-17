package videoingest

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
)

// RetainedAudioReview measures every retained sample block against the original
// source clock, independently of ASR spelling. It is not a semantic or lip-sync
// judgment. Thresholds are conservative engineering bounds for this AAC profile.
type RetainedAudioReview struct {
	SourceSHA256   string  `json:"source_sha256"`
	VideoSHA256    string  `json:"video_sha256"`
	Channels       int     `json:"channels"`
	SpeechBlocks   int     `json:"voiced_blocks"`
	QuietBlocks    int     `json:"quiet_blocks"`
	PaddingBlocks  int     `json:"padding_blocks"`
	FailedBlocks   int     `json:"failed_blocks"`
	MinCorrelation float64 `json:"min_voiced_correlation"`
	MinGain        float64 `json:"min_voiced_gain"`
	MaxGain        float64 `json:"max_voiced_gain"`
	MaxQuietError  float64 `json:"max_quiet_error_pcm16"`
	Passed         bool    `json:"passed"`
}

func retentionChannels(ctx context.Context, tools FFmpegToolchain, path string) (int, error) {
	_, probe := tools.binaries()
	raw, _, err := runProcess(ctx, probe, []string{"-v", "error", "-protocol_whitelist", "file,pipe", "-select_streams", "a:0", "-show_entries", "stream=channels,channel_layout", "-of", "json", path}, maxProbeOutput)
	var p struct {
		Streams []struct {
			Channels int    `json:"channels"`
			Layout   string `json:"channel_layout"`
		} `json:"streams"`
	}
	if err != nil || json.Unmarshal(raw, &p) != nil || len(p.Streams) != 1 {
		return 0, errors.New("missing audio channel evidence")
	}
	s := p.Streams[0]
	if (s.Channels != 1 || s.Layout != "mono") && (s.Channels != 2 || s.Layout != "stereo") {
		return 0, errors.New("retained audio check supports mono or stereo only")
	}
	return s.Channels, nil
}

// Decode to bounded, private temporary files rather than allocating the full
// 30-minute PCM timeline in RAM. Only the source uses the renderer's tail pad.
func retentionPCM(ctx context.Context, tools FFmpegToolchain, path, dest string, frames int64, channels int, pad bool) (*os.File, error) {
	if frames < 1 || frames > frameCeil(roughCutMaxDuration) || channels < 1 || channels > 2 {
		return nil, errors.New("invalid retention PCM bounds")
	}
	ff, _ := tools.binaries()
	filter := "aresample=48000:async=1:first_pts=0,"
	if pad {
		filter += "apad,"
	}
	filter += fmt.Sprintf("atrim=end_sample=%d", frames*samplesPerFrame)
	_, _, err := runProcess(ctx, ff, []string{"-v", "error", "-xerror", "-nostdin", "-n", "-protocol_whitelist", "file,pipe", "-copyts", "-start_at_zero", "-i", path, "-map", "0:a:0", "-vn", "-af", filter, "-ac", fmt.Sprint(channels), "-c:a", "pcm_s16le", "-f", "s16le", dest}, maxProcessOutput)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(dest)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil || info.Size() != frames*samplesPerFrame*int64(channels)*2 {
		f.Close()
		return nil, errors.New("decoded audio sample count differs from clock")
	}
	return f, nil
}

func (r *RetainedAudioReview) compareBlock(a, b []byte, channels, channel int, pad bool) {
	var xx, yy, xy, delta float64
	step := channels * 2
	n := len(b) / step
	for i := 0; i < n; i++ {
		off := i*step + channel*2
		var x float64
		if !pad {
			x = float64(int16(binary.LittleEndian.Uint16(a[off : off+2])))
		}
		y := float64(int16(binary.LittleEndian.Uint16(b[off : off+2])))
		xx += x * x
		yy += y * y
		xy += x * y
		delta += (x - y) * (x - y)
	}
	if pad || math.Sqrt(xx/float64(n)) < 100 {
		err := math.Sqrt(delta / float64(n))
		r.MaxQuietError = max(r.MaxQuietError, err)
		if pad {
			r.PaddingBlocks++
		} else {
			r.QuietBlocks++
		}
		// Low energy source or codec ringing: reject injected audible content.
		if err > 100 {
			r.FailedBlocks++
		}
		return
	}
	r.SpeechBlocks++
	corr, gain := 0.0, math.Sqrt(yy/xx)
	if yy > 0 {
		corr = xy / math.Sqrt(xx*yy)
	}
	r.MinCorrelation = min(r.MinCorrelation, corr)
	r.MinGain = min(r.MinGain, gain)
	r.MaxGain = max(r.MaxGain, gain)
	if corr < .85 || gain < .85 || gain > 1.15 {
		r.FailedBlocks++
	}
}

func measureRetainedPCM(ctx context.Context, original, rendered *os.File, channels int, edl RoughCutEDL) (RetainedAudioReview, error) {
	r := RetainedAudioReview{Channels: channels, MinCorrelation: 1, MinGain: 1}
	const block int64 = 2400 // 50 ms at the actual 48 kHz audio clock
	step := int64(channels) * 2
	a, b := make([]byte, block*step), make([]byte, block*step)
	var cursor, sourceCursor int64
	for _, sp := range edl.Keep {
		x, y := sp.Source.Start*samplesPerFrame, sp.Source.End*samplesPerFrame
		if sp.AudioSource != nil {
			x, y = sp.AudioSource.Start, sp.AudioSource.End
		}
		o, end := sp.Output.Start*samplesPerFrame, sp.Output.End*samplesPerFrame
		pad := end - o - (y - x)
		if x < sourceCursor || y <= x || y > edl.SourceFrames*samplesPerFrame || o != cursor || pad < 0 || pad >= samplesPerFrame || end > edl.OutputFrames*samplesPerFrame {
			return r, errors.New("invalid retained audio map")
		}
		for pos := int64(0); pos < y-x; pos += block {
			if err := ctx.Err(); err != nil {
				return r, err
			}
			n := min(block, y-x-pos) * step
			if _, err := original.ReadAt(a[:n], (x+pos)*step); err != nil {
				return r, err
			}
			if _, err := rendered.ReadAt(b[:n], (o+pos)*step); err != nil {
				return r, err
			}
			for ch := 0; ch < channels; ch++ {
				r.compareBlock(a[:n], b[:n], channels, ch, false)
			}
		}
		if pad > 0 {
			n := pad * step
			if _, err := rendered.ReadAt(b[:n], (end-pad)*step); err != nil {
				return r, err
			}
			for ch := 0; ch < channels; ch++ {
				r.compareBlock(nil, b[:n], channels, ch, true)
			}
		}
		cursor, sourceCursor = end, y
	}
	if cursor != edl.OutputFrames*samplesPerFrame {
		return r, errors.New("incomplete retained audio coverage")
	}
	r.Passed = r.SpeechBlocks > 0 && r.FailedBlocks == 0
	return r, nil
}

// VerifyRetainedAudio independently checks the actual rendered file against
// all retained original PCM spans. Reconstruct the EDL and bind both media
// hashes before and after measurement. Never infer semantics from correlation.
func VerifyRetainedAudio(ctx context.Context, source, video string, tools FFmpegToolchain, plan RoughCutPlan, ids []string, receipt RoughCutReceipt) (RetainedAudioReview, error) {
	var out RetainedAudioReview
	edl, err := BuildRoughCutEDL(plan, ids)
	if err != nil || !reflect.DeepEqual(edl, receipt.EDL) || receipt.Status != "structural_checks_passed_not_semantically_verified" {
		return out, errors.New("unbound retention receipt")
	}
	before, err := RoughCutSource(ctx, source, tools)
	if err != nil || before != plan.Source {
		return out, errors.New("retention original source mismatch")
	}
	actual, err := RoughCutSource(ctx, video, tools)
	if err != nil || actual.SHA256 != receipt.VideoSHA256 || actual.SHA256 == before.SHA256 {
		return out, errors.New("retention output source mismatch")
	}
	channels, err := retentionChannels(ctx, tools, source)
	if err != nil {
		return out, err
	}
	ch, err := retentionChannels(ctx, tools, video)
	if err != nil || ch != channels {
		return out, errors.New("retention output channels differ")
	}
	dir, err := os.MkdirTemp("", "af-retention-")
	if err != nil {
		return out, err
	}
	defer os.RemoveAll(dir)
	a, err := retentionPCM(ctx, tools, source, filepath.Join(dir, "original.pcm"), edl.SourceFrames, channels, true)
	if err != nil {
		return out, err
	}
	defer a.Close()
	b, err := retentionPCM(ctx, tools, video, filepath.Join(dir, "rendered.pcm"), edl.OutputFrames, channels, false)
	if err != nil {
		return out, err
	}
	defer b.Close()
	out, err = measureRetainedPCM(ctx, a, b, channels, edl)
	if err != nil {
		return out, err
	}
	s1, _, err := hashSource(source, defaultMaxSource)
	if err != nil || s1 != before.SHA256 {
		return out, errors.New("original changed during retained audio check")
	}
	s2, _, err := hashSource(video, defaultMaxSource)
	if err != nil || s2 != actual.SHA256 {
		return out, errors.New("render changed during retained audio check")
	}
	out.SourceSHA256, out.VideoSHA256 = s1, s2
	return out, nil
}
