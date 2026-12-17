package videoingest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
)

// ASRAudioInput describes the exact PCM passed to the offline ASR adapter.
// Equal duration and PCM digest allow a transcript to be rebound to a new
// container. Similar waveforms or matching ASR text are not sufficient.
type ASRAudioInput struct {
	MediaSHA256 string `json:"media_sha256"`
	PCMSHA256   string `json:"pcm16_mono_16000_sha256"`
	Samples     int64  `json:"samples"`
	DurationMS  int64  `json:"duration_ms"`
}

func (a ASRAudioInput) EqualAudio(b ASRAudioInput) bool {
	return a.Samples > 0 && a.DurationMS > 0 && len(a.PCMSHA256) == 64 && a.PCMSHA256 == b.PCMSHA256 && a.Samples == b.Samples && a.DurationMS == b.DurationMS
}

// MeasureASRAudioInput mirrors tools/asr/faster_whisper_asr.py: same
// normalized origin, resampling, mono PCM16 and unpadded duration.
func MeasureASRAudioInput(ctx context.Context, path string, tools FFmpegToolchain) (ASRAudioInput, error) {
	var out ASRAudioInput
	before, _, err := hashSource(path, defaultMaxSource)
	if err != nil {
		return out, err
	}
	ff, probe := tools.binaries()
	raw, _, err := runProcess(ctx, probe, []string{"-v", "error", "-protocol_whitelist", "file,pipe", "-show_entries", "format=duration", "-of", "json", path}, maxProbeOutput)
	var info struct {
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if err != nil || json.Unmarshal(raw, &info) != nil {
		return out, errors.New("missing ASR input duration")
	}
	seconds, ok := parseSeconds(info.Format.Duration)
	if !ok || seconds <= 0 || seconds*1000 > float64(roughCutMaxDuration) {
		return out, errors.New("invalid ASR input duration")
	}
	ms := int64(math.Ceil(seconds * 1000))
	pcm, _, err := runProcess(ctx, ff, []string{"-v", "error", "-xerror", "-nostdin", "-protocol_whitelist", "file,pipe", "-copyts", "-start_at_zero", "-i", path, "-map", "0:a:0", "-vn", "-af", "aresample=16000:async=1:first_pts=0", "-ac", "1", "-c:a", "pcm_s16le", "-f", "s16le", "-"}, 64<<20)
	if err != nil || len(pcm) == 0 || len(pcm)%2 != 0 || int64(len(pcm)/2) > (ms+100)*16 {
		return out, errors.New("invalid decoded ASR input")
	}
	after, _, err := hashSource(path, defaultMaxSource)
	if err != nil || after != before {
		return out, errors.New("ASR input changed during measurement")
	}
	h := sha256.Sum256(pcm)
	return ASRAudioInput{MediaSHA256: before, PCMSHA256: hex.EncodeToString(h[:]), Samples: int64(len(pcm) / 2), DurationMS: ms}, nil
}

func roughCutAudioInput(graph *strings.Builder, edl RoughCutEDL) {
	fmt.Fprintf(graph, "[0:a:0]aresample=48000:async=1:first_pts=0,apad,atrim=end_sample=%d,asetpts=PTS-STARTPTS", edl.SourceFrames*samplesPerFrame)
	if len(edl.Keep) > 1 {
		fmt.Fprintf(graph, ",asplit=%d", len(edl.Keep))
	}
	for i := range edl.Keep {
		fmt.Fprintf(graph, "[a%d]", i)
	}
}

func roughCutAudioSpan(graph *strings.Builder, edl RoughCutEDL, i int, span TimelineSpan) error {
	a, b := span.Source.Start*samplesPerFrame, span.Source.End*samplesPerFrame
	if span.AudioSource != nil {
		a, b = span.AudioSource.Start, span.AudioSource.End
	}
	pad := (span.Output.End-span.Output.Start)*samplesPerFrame - (b - a)
	if a < 0 || b <= a || b > edl.SourceFrames*samplesPerFrame || pad < 0 || pad >= samplesPerFrame {
		return errors.New("invalid sample span")
	}
	fmt.Fprintf(graph, ";[a%d]atrim=start_sample=%d:end_sample=%d,asetpts=PTS-STARTPTS", i, a, b)
	if pad > 0 {
		fmt.Fprintf(graph, ",apad=pad_len=%d", pad)
	}
	fmt.Fprintf(graph, "[aout%d]", i)
	return nil
}

// RenderRoughCutAudioPreview generates the same AAC profile and audio trim
// branches as the video renderer. It does not certify a video or change it.
// The caller must independently measure actual rendered audio before reuse.
func RenderRoughCutAudioPreview(ctx context.Context, source, output string, tools FFmpegToolchain, plan RoughCutPlan, ids []string) (ASRAudioInput, error) {
	var out ASRAudioInput
	edl, err := BuildRoughCutEDL(plan, ids)
	if err != nil {
		return out, err
	}
	before, err := RoughCutSource(ctx, source, tools)
	if err != nil || before != plan.Source {
		return out, errors.New("audio preview source mismatch")
	}
	var graph strings.Builder
	roughCutAudioInput(&graph, edl)
	for i, span := range edl.Keep {
		if err := roughCutAudioSpan(&graph, edl, i, span); err != nil {
			return out, err
		}
	}
	graph.WriteString(";")
	for i := range edl.Keep {
		fmt.Fprintf(&graph, "[aout%d]", i)
	}
	fmt.Fprintf(&graph, "concat=n=%d:v=0:a=1[a]", len(edl.Keep))
	ff, _ := tools.binaries()
	// Use the same exact AAC path as the no-edit video renderer. The
	// preview still receives its own ASR; identical verified PCM allows
	// that already-audited recognition to follow the new video container.
	if fullRoughCutKeep(plan, edl, ids) && canRemuxNormalizedRoughCut(ctx, source, tools, before, edl) {
		ledger, err := narrationProbe(ctx, tools, source, true)
		if err != nil || !exactNarrationScope(ledger) {
			return out, errors.New("cannot prove no-edit preview AAC identity")
		}
		args := []string{"-v", "error", "-xerror", "-nostdin", "-n", "-protocol_whitelist", "file,pipe", "-i", source, "-map", "0:a:0", "-c:a", "copy", "-copyts", "-avoid_negative_ts", "disabled", "-movflags", "+faststart", output}
		if _, _, err = runProcess(ctx, ff, args, maxProcessOutput); err != nil {
			return out, err
		}
		if err = verifyRoughCutNarrationCopy(ctx, tools, source, output, ledger); err != nil {
			return out, err
		}
	} else {
		_, _, err = runProcess(ctx, ff, []string{"-v", "error", "-xerror", "-nostdin", "-n", "-protocol_whitelist", "file,pipe", "-copyts", "-start_at_zero", "-i", source, "-filter_complex_threads", "1", "-filter_complex", graph.String(), "-map", "[a]", "-c:a", "aac", "-ar", "48000", "-movflags", "+faststart", output}, maxProcessOutput)
	}
	if err != nil {
		return out, err
	}
	out, err = MeasureASRAudioInput(ctx, output, tools)
	if err != nil || math.Abs(float64(out.DurationMS-frameMS(edl.OutputFrames))) > 100 {
		return ASRAudioInput{}, errors.New("audio preview differs from planned duration")
	}
	after, err := RoughCutSource(ctx, source, tools)
	if err != nil || after != before {
		return ASRAudioInput{}, errors.New("original changed during audio preview")
	}
	return out, nil
}
