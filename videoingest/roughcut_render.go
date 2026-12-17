package videoingest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type RoughCutReceipt struct {
	SchemaVersion  string      `json:"schema_version"`
	Status         string      `json:"status"`
	EDL            RoughCutEDL `json:"edl"`
	VideoSHA256    string      `json:"video_sha256"`
	SubtitleSHA256 string      `json:"subtitle_sha256"`
	VideoFrames    int64       `json:"video_frames"`
	VideoMS        int64       `json:"video_ms"`
	AudioMS        int64       `json:"audio_ms"`
	ResidualQuiet  []CutRange  `json:"residual_quiet,omitempty"`
	Limitations    []string    `json:"limitations"`
}

type streamTiming struct {
	CodecType string `json:"codec_type"`
	Start     string `json:"start_time"`
	Duration  string `json:"duration"`
	Frames    string `json:"nb_frames"`
}

func mediaTimings(ctx context.Context, path string, tools FFmpegToolchain) (streamTiming, streamTiming, error) {
	_, probe := tools.binaries()
	var empty streamTiming
	raw, _, err := runProcess(ctx, probe, []string{"-v", "error", "-protocol_whitelist", "file,pipe",
		"-show_entries", "stream=codec_type,start_time,duration,nb_frames", "-of", "json", path}, maxProbeOutput)
	if err != nil {
		return empty, empty, err
	}
	var data struct {
		Streams []streamTiming `json:"streams"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		return empty, empty, err
	}
	var v, a streamTiming
	for _, stream := range data.Streams {
		switch stream.CodecType {
		case "video":
			if v.CodecType == "" {
				v = stream
			}
		case "audio":
			if a.CodecType == "" {
				a = stream
			}
		}
	}
	for _, s := range []streamTiming{v, a} {
		start, ok := parseSeconds(s.Start)
		duration, good := parseSeconds(s.Duration)
		if s.CodecType == "" || !ok || !good || math.Abs(start) > 0.05 || duration <= 0 {
			return empty, empty, errors.New("rough cut requires near-zero stream origins and explicit stream durations")
		}
	}
	return v, a, nil
}

func frameMS(frame int64) int64 { return (frame*1000 + roughCutFPS/2) / roughCutFPS }

func subtitleTime(ms int64) string {
	return fmt.Sprintf("%02d:%02d:%02d,%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}

// Keep token text in order and map the original timestamps onto the exact
// normalized frame grid. Do not ask a model to rewrite the retained text.
func RoughCutSubtitles(plan RoughCutPlan, edl RoughCutEDL) (string, error) {
	deleted := map[int]bool{}
	for _, i := range edl.DeletedWords {
		deleted[i] = true
	}
	var out strings.Builder
	type cue struct {
		segment int
		span    int
		start   int64
		end     int64
		text    string
	}
	var cues []cue
	j := 0
	for i, token := range plan.Tokens {
		if deleted[i] {
			continue
		}
		var start, end int64
		found := false
		for j < len(edl.Keep) {
			start, end, found = edl.Keep[j].MapSourceRange(token.StartMS, token.EndMS)
			if found {
				break
			}
			j++
		}
		if !found {
			return "", errors.New("retained token crosses removed audio interval")
		}
		span := edl.Keep[j]
		if start < frameMS(span.Output.Start) || end > frameMS(span.Output.End) || end <= start {
			return "", errors.New("invalid mapped subtitle timestamp")
		}
		if len(cues) > 0 && cues[len(cues)-1].segment == token.Segment && cues[len(cues)-1].span == j {
			last := &cues[len(cues)-1]
			last.end = end
			last.text += token.Text
		} else {
			cues = append(cues, cue{token.Segment, j, start, end, token.Text})
		}
	}
	for i, c := range cues {
		text := strings.Join(strings.Fields(c.text), " ")
		if text == "" || (i > 0 && c.start < cues[i-1].end) {
			return "", errors.New("empty or overlapping output subtitle")
		}
		fmt.Fprintf(&out, "%d\n%s --> %s\n%s\n\n", i+1, subtitleTime(c.start), subtitleTime(c.end), text)
	}
	return out.String(), nil
}

// Render normalizes once to 30fps and 48kHz. Both streams are trimmed on
// identical frame boundaries (1600 samples/frame) before one final encode.
// The map is a rational planned clock, not measured per-cut packet timing.
func RoughCutFilter(edl RoughCutEDL) (string, error) {
	if edl.FPS != roughCutFPS || len(edl.Keep) == 0 || len(edl.Keep) > 129 {
		return "", errors.New("invalid render graph")
	}
	var graph strings.Builder
	n := len(edl.Keep)
	fmt.Fprintf(&graph, "[0:v:0]fps=30:start_time=0,scale=trunc(iw/2)*2:trunc(ih/2)*2,tpad=stop_mode=clone:stop_duration=0.15,trim=end_frame=%d,setpts=PTS-STARTPTS", edl.SourceFrames)
	if n > 1 {
		fmt.Fprintf(&graph, ",split=%d", n)
	}
	for i := 0; i < n; i++ {
		fmt.Fprintf(&graph, "[v%d]", i)
	}
	graph.WriteString(";")
	roughCutAudioInput(&graph, edl)
	for i, span := range edl.Keep {
		fmt.Fprintf(&graph, ";[v%d]trim=start_frame=%d:end_frame=%d,setpts=PTS-STARTPTS[vout%d]", i, span.Source.Start, span.Source.End, i)
		if err := roughCutAudioSpan(&graph, edl, i, span); err != nil {
			return "", err
		}
	}
	graph.WriteString(";")
	for i := range edl.Keep {
		fmt.Fprintf(&graph, "[vout%d][aout%d]", i, i)
	}
	fmt.Fprintf(&graph, "concat=n=%d:v=1:a=1[v][a]", n)
	return graph.String(), nil
}

func RenderRoughCut(ctx context.Context, source, outputDir string, tools FFmpegToolchain, plan RoughCutPlan, ids []string) (RoughCutReceipt, error) {
	return renderRoughCut(ctx, source, outputDir, tools, plan, ids, false)
}

// PreserveNormalizedKeepRoughCut is only for a separately requested
// no-edit experiment on an already-normalized 30fps source with one AAC
// track. It never falls back to encoding or accepts a genuine cut.
func PreserveNormalizedKeepRoughCut(ctx context.Context, source, outputDir string, tools FFmpegToolchain, plan RoughCutPlan, ids []string) (RoughCutReceipt, error) {
	return renderRoughCut(ctx, source, outputDir, tools, plan, ids, true)
}
func renderRoughCut(ctx context.Context, source, outputDir string, tools FFmpegToolchain, plan RoughCutPlan, ids []string, copySource bool) (RoughCutReceipt, error) {

	var out RoughCutReceipt
	edl, err := BuildRoughCutEDL(plan, ids)
	if err != nil {
		return out, err
	}
	identity, err := RoughCutSource(ctx, source, tools)
	if err != nil || identity != plan.Source {
		return out, errors.New("render source identity mismatch")
	}
	remuxSource := !copySource && fullRoughCutKeep(plan, edl, ids) && canRemuxNormalizedRoughCut(ctx, source, tools, identity, edl)
	if copySource {
		if !fullRoughCutKeep(plan, edl, ids) {
			return out, errors.New("exact source retention is allowed only for an empty no-edit EDL")
		}
		_, frames, e := InspectEditingSource(ctx, source, tools)
		if e != nil || frames != edl.SourceFrames {
			return out, errors.New("exact source retention requires a normalized 30fps source")
		}
		ledger, e := narrationProbe(ctx, tools, source, true)
		if e != nil || !exactNarrationScope(ledger) {
			return out, errors.New("exact source retention requires one original AAC narration track")
		}
	}

	// Plans are untrusted inputs even when this API is called directly.
	selected := map[string]bool{}
	for _, id := range ids {
		selected[id] = true
	}
	var repairs []CutCandidate
	for _, c := range plan.Candidates {
		if selected[c.ID] && c.AcousticFrames != nil {
			repairs = append(repairs, c)
		}
	}
	if len(repairs) != 0 {
		ff, _ := tools.binaries()
		pcm, _, err := runProcess(ctx, ff, []string{"-protocol_whitelist", "file,pipe", "-hide_banner", "-loglevel", "error", "-nostdin",
			"-copyts", "-start_at_zero", "-i", source, "-map", "0:a:0", "-vn", "-af", "aresample=16000:async=1:first_pts=0",
			"-ac", "1", "-c:a", "pcm_s16le", "-f", "s16le", "-"}, 64<<20)
		if err != nil {
			return out, err
		}
		for _, c := range repairs {
			f, ok := deriveRetakeRepair(pcm, c, plan.Tokens, edl.SourceFrames)
			if !ok || f != *c.AcousticFrames {
				return out, errors.New("acoustic retake repair differs from source")
			}
		}
	}
	v, a, err := mediaTimings(ctx, source, tools)
	if err != nil {
		return out, err
	}
	for _, stream := range []streamTiming{v, a} {
		d, _ := parseSeconds(stream.Duration)
		if math.Abs(d*1000-float64(identity.DurationMS)) > 100 {
			return out, errors.New("source streams differ in duration; explicit clock normalization required")
		}
	}
	srt, err := RoughCutSubtitles(plan, edl)
	if err != nil {
		return out, err
	}
	filter, err := RoughCutFilter(edl)
	if err != nil {
		return out, err
	}
	if outputDir == "" {
		return out, errors.New("new output directory required")
	}
	// Exclusive creation prevents overwriting existing outputs or originals.
	if err := os.Mkdir(outputDir, 0700); err != nil {
		return out, err
	}
	success := false
	defer func() {
		if !success {
			_ = os.RemoveAll(outputDir)
		}
	}()
	video := filepath.Join(outputDir, "roughcut.mp4")
	ffmpeg, _ := tools.binaries()
	if copySource {
		var in *os.File
		var f *os.File
		in, err = os.Open(source)
		if err == nil {
			f, err = os.OpenFile(video, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if err == nil {
				var n int64
				n, err = io.Copy(f, io.LimitReader(in, defaultMaxSource+1))
				err = errors.Join(err, f.Close())
				if err == nil && n != identity.SizeBytes {
					err = errors.New("retained source bytes changed during copy")
				}
			}
			err = errors.Join(err, in.Close())
		}
	} else if remuxSource {
		err = remuxNormalizedRoughCut(ctx, source, video, tools)
	} else {
		_, _, err = runProcess(ctx, ffmpeg, []string{"-protocol_whitelist", "file,pipe", "-hide_banner", "-loglevel", "error", "-nostdin", "-n",
			"-copyts", "-start_at_zero", "-i", source, "-filter_complex_threads", "1", "-filter_complex", filter,
			"-map", "[v]", "-map", "[a]", "-r", "30", "-fps_mode", "cfr", "-c:v", "libx264", "-preset", "veryfast", "-pix_fmt", "yuv420p",
			"-c:a", "aac", "-ar", "48000", "-movflags", "+faststart", video}, maxProcessOutput)
	}

	if err != nil {
		return out, err
	}
	// Decode the actual product, not just the edit decision list.
	if _, _, err := runProcess(ctx, ffmpeg, []string{"-v", "error", "-xerror", "-nostdin", "-protocol_whitelist", "file,pipe", "-i", video,
		"-map", "0:v:0", "-map", "0:a:0", "-f", "null", "-"}, maxProcessOutput); err != nil {
		return out, err
	}
	v, a, err = mediaTimings(ctx, video, tools)
	if err != nil {
		return out, err
	}
	frames, err := strconv.ParseInt(v.Frames, 10, 64)
	vsec, _ := parseSeconds(v.Duration)
	asec, _ := parseSeconds(a.Duration)
	expected := float64(edl.OutputFrames) / 30
	if err != nil || frames != edl.OutputFrames || math.Abs(vsec-expected) > 0.04 ||
		math.Abs(asec-expected) > 0.1 || math.Abs(vsec-asec) > 0.1 {
		return out, errors.New("export frame count or stream duration does not reconcile with normalized timeline")
	}
	raw, _, err := runProcess(ctx, ffmpeg, []string{"-v", "error", "-nostdin", "-protocol_whitelist", "file,pipe", "-i", video,
		"-map", "0:a:0", "-vn", "-ac", "1", "-ar", "16000", "-c:a", "pcm_s16le", "-f", "s16le", "-"}, 64<<20)
	if err != nil {
		return out, err
	}
	quiet, err := MeasureSilences(raw, plan.Policy)
	if err != nil {
		return out, err
	}
	var residual []CutRange
	for _, q := range quiet {
		if q.StartMS > 0 && q.EndMS < frameMS(edl.OutputFrames)-100 && q.EndMS-q.StartMS > 1500 {
			residual = append(residual, q)
		}
	}
	subtitle := filepath.Join(outputDir, "roughcut.srt")
	if err := os.WriteFile(subtitle, []byte(srt), 0600); err != nil {
		return out, err
	}
	videoHash, _, err := hashSource(video, 2<<30)
	if err != nil {
		return out, err
	}
	if copySource && videoHash != identity.SHA256 {
		return out, errors.New("retained source file changed; packet and PCM identity are not proven")
	}

	subtitleHash, _, err := hashSource(subtitle, 8<<20)
	if err != nil {
		return out, err
	}
	after, err := RoughCutSource(ctx, source, tools)
	if err != nil || after != identity {
		return out, errors.New("source changed during render")
	}
	out = RoughCutReceipt{SchemaVersion: "agentfactory.roughcut-receipt/v1", Status: "structural_checks_passed_not_semantically_verified",
		EDL: edl, VideoSHA256: videoHash, SubtitleSHA256: subtitleHash, VideoFrames: frames,
		VideoMS: int64(math.Round(vsec * 1000)), AudioMS: int64(math.Round(asec * 1000)), ResidualQuiet: residual,
		Limitations: []string{"Frame and stream checks do not prove local lip synchronization or transcript accuracy.",
			"Residual quiet is advisory and may be intentional. Re-ASR and semantic seam review remain required for final acceptance."}}
	if copySource {
		out.Limitations = append(out.Limitations, "Exact no-edit retention: complete file bytes matched the original normalized input; narration AAC and PCM are unchanged.")
	}
	if remuxSource {
		out.Limitations = append(out.Limitations, "Normalized no-edit remux: AAC packet payloads, timing and decoded narration were independently matched to the source.")
	}

	raw, err = json.MarshalIndent(out, "", "  ")
	if err != nil {
		return out, err
	}
	if err := os.WriteFile(filepath.Join(outputDir, "receipt.json"), raw, 0600); err != nil {
		return out, err
	}
	success = true
	return out, nil
}
