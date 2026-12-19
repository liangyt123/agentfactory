package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/liangyt123/agentfactory/internal/storyplayback"
)

const phoneScale = "scale=360:640:flags=area,setsar=1"

// Decode every *delivered* frame, and every audio sample on the same timeline.
// FFmpeg maps exactly two streams and emits their decoded CRC packet timelines.
// A packet hash is evidence of what was decoded, not a likeness score.
func fullPhoneDecode(ctx context.Context, path, expectedSHA string, frames int64) (storyplayback.FullDecode, error) {
	var d storyplayback.FullDecode
	d.MediaSHA = expectedSHA
	if !canonicalEditorialHash(expectedSHA) || frames < 1 || frames > 10800 {
		return d, errors.New("invalid full phone decode request")
	}
	if err := checkMediaDigest(path, expectedSHA); err != nil {
		return d, err
	}
	args := []string{"-v", "error", "-xerror", "-nostdin", "-copyts", "-protocol_whitelist", "file,pipe", "-threads", "2", "-i", path,
		"-map", "0:v:0", "-map", "0:a:0", "-filter_threads", "1", "-vf", phoneScale, "-pix_fmt", "yuv420p", "-fps_mode", "passthrough",
		"-enc_time_base:v", "1:30", "-c:v", "rawvideo", "-threads:v", "1", "-ac", "1", "-ar", "48000", "-c:a", "pcm_s16le", "-f", "framemd5", "pipe:1"}
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return d, err
	}
	defer out.Close()
	if err = cmd.Start(); err != nil {
		return d, err
	}
	d, err = readFullDecode(out, expectedSHA, frames)
	if err != nil {
		_ = cmd.Process.Kill()
	}
	wait := cmd.Wait()
	if err != nil {
		return d, err
	}
	if wait != nil {
		return d, fmt.Errorf("full A/V decode failed: %w", wait)
	}
	if err = checkMediaDigest(path, expectedSHA); err != nil {
		return d, errors.New("media changed during full decode")
	}
	return d, nil
}

func checkMediaDigest(path, expected string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	_, err = io.Copy(h, f)
	if err != nil || hex.EncodeToString(h.Sum(nil)) != expected {
		return errors.New("decoded media does not match the selected bytes")
	}
	return nil
}

func readFullDecode(r io.Reader, sha string, frames int64) (storyplayback.FullDecode, error) {
	d := storyplayback.FullDecode{MediaSHA: sha}
	sum := sha256.New()
	s := bufio.NewScanner(io.TeeReader(io.LimitReader(r, 16<<20), sum))
	videoTB, audioTB := false, false
	var audioEnd int64
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		switch line {
		case "#tb 0: 1/30":
			videoTB = true
		case "#tb 1: 1/48000":
			audioTB = true
		}
		if strings.HasPrefix(line, "#") || line == "" {
			continue
		}
		v := strings.Split(line, ",")
		if len(v) != 6 {
			return d, errors.New("invalid decoded packet receipt")
		}
		n, err := strconv.ParseInt(strings.TrimSpace(v[2]), 10, 64)
		count, e2 := strconv.ParseInt(strings.TrimSpace(v[3]), 10, 64)
		b, e3 := strconv.ParseInt(strings.TrimSpace(v[4]), 10, 64)
		raw, e4 := hex.DecodeString(strings.TrimSpace(v[5]))
		if err != nil || e2 != nil || e3 != nil || e4 != nil || len(raw) != 16 || count <= 0 {
			return d, errors.New("invalid decoded timestamps or digest")
		}
		switch strings.TrimSpace(v[0]) {
		case "0":
			if !videoTB || count != 1 || n != d.Frames || b != 360*640*3/2 || d.Frames >= frames {
				return d, errors.New("phone video timeline has missing, duplicate or non-30fps frames")
			}
			d.Frames++
		case "1":
			if !audioTB || count > 48000 || b != count*2 || n < -1600 || n > frames*1600+5760 || d.PacketCount > 200000 {
				return d, errors.New("invalid decoded PCM audio")
			}
			if d.PacketCount == 0 {
				d.AudioStart = n
				audioEnd = n
			}
			if n != audioEnd {
				return d, errors.New("audio timeline gap or overlapping samples")
			}
			audioEnd += count
			d.AudioSamples += count
			d.PacketCount++
		default:
			return d, errors.New("unexpected streams in A/V decode")
		}
	}
	d.DecodeSHA = hex.EncodeToString(sum.Sum(nil))
	if s.Err() != nil || !d.Valid(sha, frames) {
		return d, errors.New("incomplete audio/video or misaligned endpoints")
	}
	return d, nil
}

func phoneJPEGs(ctx context.Context, media string, local []int64, absoluteOffset int64, dir string) ([]qwenSample, error) {
	if len(local) == 0 || len(local) > 48 {
		return nil, errors.New("visual sample budget exceeded")
	}
	var selectFrames []string
	for i, f := range local {
		if f < 0 || i > 0 && f <= local[i-1] {
			return nil, errors.New("invalid ordered visual sample clock")
		}
		selectFrames = append(selectFrames, fmt.Sprintf("eq(n,%d)", f))
	}
	pattern := filepath.Join(dir, "%03d.jpg")
	filter := "select='" + strings.Join(selectFrames, "+") + "'," + phoneScale
	cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-xerror", "-nostdin", "-protocol_whitelist", "file,pipe", "-threads", "2", "-i", media,
		"-map", "0:v:0", "-an", "-filter_threads", "1", "-vf", filter, "-fps_mode", "passthrough",
		"-frames:v", strconv.Itoa(len(local)), "-c:v", "mjpeg", "-q:v", "3", "-threads:v", "1", pattern)
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("sample actual phone pixels: %w", err)
	}
	samples := make([]qwenSample, 0, len(local))
	for i, f := range local {
		p := fmt.Sprintf(pattern, i+1)
		raw, err := os.ReadFile(p)
		if err != nil || len(raw) < 500 || len(raw) > 1<<20 {
			return nil, errors.New("missing decoded phone sample")
		}
		samples = append(samples, qwenSample{Path: p, PhoneSample: storyplayback.PhoneSample{Frame: f + absoluteOffset, SHA: digest(raw)}})
	}
	return samples, nil
}

func sampleClock(start, end, offset int64) []int64 {
	out := []int64{start}
	for at := start + offset; at < end-1; at += 15 {
		if at > start {
			out = append(out, at)
		}
	}
	if end-1 > start {
		out = append(out, end-1)
	}
	return out
}
