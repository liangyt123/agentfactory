package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

// Bind the editor's private approval to independently re-extracted source bytes.
func bindSourceTailApproval(ctx context.Context, store artifact.Store, p videoingest.RoughCutPlan, source string, tools videoingest.FFmpegToolchain, a videoingest.SourceTailApproval) (videoingest.SourceTailApproval, error) {
	if err := videoingest.ValidateSourceTail(p, a); err != nil {
		return a, err
	}
	ffmpeg := tools.FFmpeg
	if ffmpeg == "" {
		ffmpeg = "ffmpeg"
	}
	prefix := []string{"-v", "error", "-nostdin", "-protocol_whitelist", "file,pipe", "-ss"}
	audio, err := exec.CommandContext(ctx, ffmpeg, append(append([]string{}, prefix...), fmt.Sprintf("%.3f", float64(a.SpeechEndMS-1000)/1000), "-i", source, "-map", "0:a:0", "-t", "12", "-ac", "1", "-ar", "16000", "-c:a", "pcm_s16le", "-f", "wav", "pipe:1")...).Output()
	if err != nil || len(audio) < 1024 || len(audio) > 500000 || digest(audio) != a.AudioSHA256 {
		return a, errors.New("source-tail WAV differs from locally reviewed source evidence")
	}
	jpg, err := exec.CommandContext(ctx, ffmpeg, append(append([]string{}, prefix...), fmt.Sprintf("%.9f", float64(a.CutFrame-1)/30), "-i", source, "-map", "0:v:0", "-frames:v", "1", "-threads", "1", "-c:v", "mjpeg", "-q:v", "3", "-f", "image2pipe", "pipe:1")...).Output()
	if err != nil || len(jpg) < 1024 || len(jpg) > 16<<20 || digest(jpg) != a.FrameSHA256 {
		return a, errors.New("source-tail picture differs from locally reviewed source evidence")
	}
	oldAudio, oldFrame := a.Audio, a.Frame
	a.Audio, err = store.Put(ctx, bytes.NewReader(audio), "audio/wav")
	if err != nil {
		return a, err
	}
	a.Frame, err = store.Put(ctx, bytes.NewReader(jpg), "image/jpeg")
	if err != nil {
		return a, err
	}
	if oldAudio != (artifact.Ref{}) && a.Audio != oldAudio || oldFrame != (artifact.Ref{}) && a.Frame != oldFrame {
		return a, errors.New("source-tail evidence references changed")
	}
	return a, nil
}
