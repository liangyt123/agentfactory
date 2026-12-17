package videoingest

import (
	"context"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestRoughCutAcousticEvidenceAndWordSafety(t *testing.T) {
	policy := DefaultRoughCutPolicy()
	pcm := make([]byte, 32000*4)
	for i := 0; i < len(pcm); i += 2 {
		if i < 32000 || i >= 32000*3 {
			binary.LittleEndian.PutUint16(pcm[i:i+2], 8192)
		}
	}
	silence, err := MeasureSilences(pcm, policy)
	if err != nil || len(silence) != 1 || silence[0] != (CutRange{1000, 3000}) {
		t.Fatalf("unexpected measured silence: %v %v", silence, err)
	}
	tokens := []CutToken{{Index: 0, Segment: 0, StartMS: 200, EndMS: 800, Text: "hello"},
		{Index: 1, Segment: 1, StartMS: 3200, EndMS: 3800, Text: "world"}}
	candidates, err := RoughCutCandidates(tokens, silence, policy, 6000)
	if err != nil || len(candidates) != 1 || candidates[0].Kind != "pause" {
		t.Fatalf("unexpected candidates: %v %v", candidates, err)
	}
	plan := RoughCutPlan{SchemaVersion: roughCutSchema, Source: Source{DurationMS: 8000}, Tokens: tokens, Candidates: candidates}
	edl, err := BuildRoughCutEDL(plan, []string{candidates[0].ID})
	if err != nil || len(edl.DeletedWords) != 0 || len(edl.Keep) != 2 {
		t.Fatalf("unexpected EDL: %+v %v", edl, err)
	}
	srt, err := RoughCutSubtitles(plan, edl)
	if err != nil || !strings.Contains(srt, "hello") || !strings.Contains(srt, "world") {
		t.Fatalf("unexpected subtitles: %s %v", srt, err)
	}
	plan.Candidates[0].Range.StartMS = 300
	if _, err := BuildRoughCutEDL(plan, []string{candidates[0].ID}); err == nil {
		t.Fatal("retained word was clipped")
	}
}

func TestRoughCutRetakeIsReviewOnly(t *testing.T) {
	p := DefaultRoughCutPolicy()
	tokens := []CutToken{{Index: 0, Segment: 0, Text: "今天讲美债", StartMS: 200, EndMS: 1100},
		{Index: 1, Segment: 1, Text: "今天讲美债上涨", StartMS: 2000, EndMS: 3400}}
	candidates, err := RoughCutCandidates(tokens, nil, p, 8000)
	if err != nil || len(candidates) != 1 || candidates[0].Kind != "retake" {
		t.Fatalf("expected retake: %v %v", candidates, err)
	}
	plan := RoughCutPlan{SchemaVersion: roughCutSchema, Source: Source{DurationMS: 8000}, Tokens: tokens, Candidates: candidates}
	edl, err := BuildRoughCutEDL(plan, []string{})
	if err != nil || len(edl.Delete) != 0 {
		t.Fatal("unapproved retake deleted")
	}
	edl, err = BuildRoughCutEDL(plan, []string{candidates[0].ID})
	if err != nil || len(edl.DeletedWords) != 1 || edl.DeletedWords[0] != 0 {
		t.Fatalf("expected approved retake removal: %+v %v", edl, err)
	}
	srt, err := RoughCutSubtitles(plan, edl)
	if err != nil || strings.Count(srt, "今天讲美债") != 1 {
		t.Fatalf("subtitle did not preserve one take: %s %v", srt, err)
	}
}

func TestRoughCutRealFFmpeg(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("FFmpeg not installed")
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("FFprobe not installed")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	dir := t.TempDir()
	source := filepath.Join(dir, "source.mp4")
	cmd := exec.CommandContext(ctx, ffmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=160x90:rate=30:duration=8",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000:duration=8", "-af", "volume='if(between(t,2,4),0,1)':eval=frame",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", source)
	if raw, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fixture encoding: %s %v", raw, err)
	}
	tools := FFmpegToolchain{FFmpeg: ffmpeg, FFprobe: ffprobe}
	identity, err := RoughCutSource(ctx, source, tools)
	if err != nil {
		t.Fatal(err)
	}
	// Synthetic token ledger for a tone fixture; no claim that it is speech.
	speech := Speech{SchemaVersion: "agentfactory.asr/v1", SourceSHA256: identity.SHA256, DurationMS: identity.DurationMS,
		Provider: "fixture", Model: "fixture", Language: "en", Segments: []SpeechSegment{
			{Start: 0.5, End: 1.5, Text: "first", Words: []SpeechWord{{Start: 0.5, End: 1.5, Text: "first", Probability: 1}}},
			{Start: 4.2, End: 5.5, Text: "second", Words: []SpeechWord{{Start: 4.2, End: 5.5, Text: "second", Probability: 1}}},
		}}
	store, err := artifact.NewFilesystem(filepath.Join(dir, "artifacts"), 8<<20)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := saveMediaJSON(ctx, store, speech)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := PlanRoughCut(ctx, source, tools, speech, ref, DefaultRoughCutPolicy())
	if err != nil || len(plan.Candidates) != 1 {
		t.Fatalf("fixture planning failed: %v %v", plan.Candidates, err)
	}
	keepDirectory := filepath.Join(dir, "keep-render")
	keep, err := RenderRoughCut(ctx, source, keepDirectory, tools, plan, nil)
	if err != nil || keep.VideoSHA256 == identity.SHA256 ||
		!strings.Contains(strings.Join(keep.Limitations, " "), "Normalized no-edit remux") {
		t.Fatalf("expected independently verified stream-copy artifact, got: %+v, %v", keep, err)
	}
	candidate := filepath.Join(keepDirectory, "roughcut.mp4")
	preview, err := RenderRoughCutAudioPreview(ctx, source, filepath.Join(dir, "exact-preview.m4a"), tools, plan, nil)
	if err != nil {
		t.Fatal(err)
	}
	measured, err := MeasureASRAudioInput(ctx, candidate, tools)
	if err != nil || !preview.EqualAudio(measured) {
		t.Fatalf("preview→video ASR samples differ for exact no-edit: %v", err)
	}
	audio, err := VerifyRetainedAudio(ctx, source, candidate, tools, plan, nil, keep)
	if err != nil || !audio.Passed || audio.FailedBlocks != 0 {
		t.Fatalf("original audio did not survive a no-edit roughcut: %+v, %v", audio, err)
	}
	dest := filepath.Join(dir, "output")
	out, err := RenderRoughCut(ctx, source, dest, tools, plan, []string{plan.Candidates[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	if out.VideoFrames != out.EDL.OutputFrames || out.VideoMS >= 8000 || out.Status != "structural_checks_passed_not_semantically_verified" {
		t.Fatalf("unexpected render receipt: %+v", out)
	}
	raw, err := os.ReadFile(filepath.Join(dest, "roughcut.srt"))
	if err != nil || !strings.Contains(string(raw), "first") || !strings.Contains(string(raw), "second") {
		t.Fatal("missing output subtitles", err)
	}
}
