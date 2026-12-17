package videoingest

import (
	"context"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestReviewedSampleCutPreservesSharedFrameWords(t *testing.T) {
	p, _ := repairFixture()
	p.SourceReview = &artifact.Ref{SHA256: strings.Repeat("a", 64), Size: 1, MediaType: "application/json"}
	e, err := BuildRoughCutEDL(p, []string{"retake"})
	if err != nil || !reflect.DeepEqual(e.DeleteAudio, []SampleRange{{2490 * 48, 3800 * 48}}) || !reflect.DeepEqual(e.DeletedWords, []int{1, 2}) {
		t.Fatal(e, err)
	}
	if len(e.Keep) != 2 || e.Keep[0].AudioSource.End != 2490*48 || e.Keep[1].AudioSource.Start != 3800*48 {
		t.Fatal(e.Keep)
	}
	if a, b, ok := e.Keep[1].MapSourceRange(4100, 4300); !ok || a != 2800 || b != 3000 {
		t.Fatal(a, b, ok)
	}
	if _, err := RoughCutSubtitles(p, e); err != nil {
		t.Fatal(err)
	}
	p.Candidates[0].Range.StartMS--
	if _, err := BuildRoughCutEDL(p, []string{"retake"}); err == nil {
		t.Fatal("retained syllable clipped")
	}
}

func TestReviewedSampleCutActualFFmpeg(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("FFmpeg unavailable")
	}
	probe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("FFprobe unavailable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	dir := t.TempDir()
	source := filepath.Join(dir, "source.mp4")
	cmd := exec.CommandContext(ctx, ff, "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=160x90:rate=30:duration=10", "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000:duration=10", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", source)
	if raw, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(raw))
	}
	p, _ := repairFixture()
	tools := FFmpegToolchain{FFmpeg: ff, FFprobe: probe}
	p.Source, err = RoughCutSource(ctx, source, tools)
	if err != nil {
		t.Fatal(err)
	}
	p.SourceReview = &artifact.Ref{SHA256: strings.Repeat("a", 64), Size: 1, MediaType: "application/json"}
	dest := filepath.Join(dir, "out")
	r, err := RenderRoughCut(ctx, source, dest, tools, p, []string{"retake"})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.EDL.DeleteAudio) != 1 || r.VideoFrames != r.EDL.OutputFrames || r.VideoMS != r.AudioMS {
		t.Fatal(r)
	}
	if _, err := CheckRoughCutSeams(ctx, filepath.Join(dest, "roughcut.mp4"), tools, r); err != nil {
		t.Fatal(err)
	}
}
