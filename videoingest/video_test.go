package videoingest

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/liangyt123/stepharbor/plugins/artifact"

	evidencepkg "github.com/liangyt123/agentfactory/evidence"
	unknownpkg "github.com/liangyt123/agentfactory/unknown"
)

type fixtureToolchain struct {
	info      MediaInfo
	mutate    bool
	versions  ToolVersions
}

func (f fixtureToolchain) Probe(context.Context, string) (MediaInfo, error) {
	return f.info, nil
}

func (f fixtureToolchain) Versions(context.Context) (string, string, error) {
	return f.versions.FFmpeg, f.versions.FFprobe, nil
}

func (f fixtureToolchain) ExtractFrames(_ context.Context, source, pattern string, interval time.Duration, maxFrames int) error {
	if interval != 2500*time.Millisecond {
		return os.ErrInvalid
	}
	frameCount := int((f.info.Duration + interval - 1) / interval)
	if frameCount > maxFrames {
		frameCount = maxFrames
	}
	for i := 0; i < frameCount; i++ {
		frame := image.NewRGBA(image.Rect(0, 0, 32, 24))
		frame.Set(i, i, color.White)
		path := filepath.Join(filepath.Dir(pattern), fmtFrame(i))
		file, err := os.Create(path)
		if err != nil {
			return err
		}
		if err := jpeg.Encode(file, frame, &jpeg.Options{Quality: 80}); err != nil {
			_ = file.Close()
			return err
		}
		if err := file.Close(); err != nil {
			return err
		}
	}
	if f.mutate {
		return os.WriteFile(source, []byte("changed source"), 0600)
	}
	return nil
}

func fmtFrame(index int) string {
	return fmt.Sprintf("frame-%04d.jpg", index)
}

func fixtureInfo(audio bool) fixtureToolchain {
	return fixtureToolchain{
		info: MediaInfo{
			Duration: 5 * time.Second, Width: 640, Height: 360,
			FrameRate: 30, RateText: "30/1", Format: "mov,mp4,m4a", HasAudio: audio,
		},
		versions: ToolVersions{FFmpeg: "ffmpeg version fixture", FFprobe: "ffprobe version fixture"},
	}
}

func TestFFmpegToolchainIntegration(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg is not installed")
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe is not installed")
	}
	dir := t.TempDir()
	source := filepath.Join(dir, "generated-fixture.mp4")
	command := exec.Command(ffmpeg,
		"-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc=size=320x240:rate=30",
		"-f", "lavfi", "-i", "sine=frequency=1000:sample_rate=44100",
		"-t", "2", "-c:v", "mpeg4", "-c:a", "aac", "-shortest", source,
	)
	if output, err := command.CombinedOutput(); err != nil {
		t.Skipf("ffmpeg fixture generation is unavailable: %v: %s", err, output)
	}
	store, err := artifact.NewFilesystem(filepath.Join(dir, "artifacts"), 32<<20)
	if err != nil {
		t.Fatal(err)
	}
	report, err := Ingest(context.Background(), source, store, Config{
		FFmpeg: ffmpeg, FFprobe: ffprobe, IntervalMS: 1000, MaxFrames: 4,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Frames) != 2 || !report.Source.HasAudio || len(report.PendingUnknowns) != 1 {
		t.Fatalf("unexpected real FFmpeg ingestion report: %+v", report)
	}
}

func TestIngestCreatesTimestampedEvidenceAndAudioUnknown(t *testing.T) {
	ctx := context.Background()
	source := filepath.Join(t.TempDir(), "tutorial.mp4")
	if err := os.WriteFile(source, []byte("original video bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := artifact.NewFilesystem(t.TempDir(), 32<<20)
	if err != nil {
		t.Fatal(err)
	}
	report, err := Ingest(ctx, source, store, Config{
		IntervalMS: 2500, MaxFrames: 4, Toolchain: fixtureInfo(true),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := report.Validate(); err != nil {
		t.Fatal(err)
	}
	if report.Source.SizeBytes != int64(len("original video bytes")) ||
		report.Source.URI != "source://video/"+report.Source.SHA256 ||
		!report.Source.HasAudio {
		t.Fatalf("source metadata is inconsistent: %+v", report.Source)
	}
	if len(report.Frames) != 2 || report.Frames[0].TimestampMS != 0 || report.Frames[1].TimestampMS != 2500 {
		t.Fatalf("unexpected frame samples: %+v", report.Frames)
	}
	if len(report.PendingUnknowns) != 1 {
		t.Fatalf("audio transcription gap was not created: %+v", report.PendingUnknowns)
	}

	metadata, err := evidencepkg.Load(ctx, store, report.MetadataEvidence)
	if err != nil || metadata.Source.SHA256 != report.Source.SHA256 || metadata.NormalizedArtifact == nil {
		t.Fatalf("metadata evidence failed to load: %+v %v", metadata, err)
	}
	frameEvidence, err := evidencepkg.Load(ctx, store, report.Frames[1].Evidence)
	if err != nil || frameEvidence.Source.Location.StartMS != 2500 || frameEvidence.NormalizedArtifact == nil {
		t.Fatalf("frame evidence lost its timecode: %+v %v", frameEvidence, err)
	}
	gap, err := unknownpkg.Load(ctx, store, report.PendingUnknowns[0])
	if err != nil || gap.Status != unknownpkg.StatusOpen || len(gap.EvidenceIDs) != 1 || gap.EvidenceIDs[0] != metadata.ID {
		t.Fatalf("audio Unknown is not linked to metadata evidence: %+v %v", gap, err)
	}

	bundle, err := evidencepkg.ExportBundle(ctx, store, []artifact.Ref{report.MetadataEvidence, report.Frames[0].Evidence})
	if err != nil {
		t.Fatal(err)
	}
	if len(bundle.Records) != 2 || len(bundle.Blobs) != 2 {
		t.Fatalf("portable bundle should contain metadata and frame artifacts, not original video: records=%d blobs=%d", len(bundle.Records), len(bundle.Blobs))
	}
	original, err := os.ReadFile(source)
	if err != nil || string(original) != "original video bytes" {
		t.Fatalf("original video was modified: %q %v", original, err)
	}
}

func TestIngestRecordsUnsampledTailAsUnknown(t *testing.T) {
	source := filepath.Join(t.TempDir(), "long-tutorial.mp4")
	if err := os.WriteFile(source, []byte("long original video"), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := artifact.NewFilesystem(t.TempDir(), 32<<20)
	if err != nil {
		t.Fatal(err)
	}
	fixture := fixtureInfo(false)
	fixture.info.Duration = 10 * time.Second
	report, err := Ingest(context.Background(), source, store, Config{
		IntervalMS: 2500, MaxFrames: 2, Toolchain: fixture,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Frames) != 2 || len(report.PendingUnknowns) != 1 {
		t.Fatalf("frame limit did not preserve the unsampled tail as an Unknown: %+v", report)
	}
	gap, err := unknownpkg.Load(context.Background(), store, report.PendingUnknowns[0])
	if err != nil || gap.Kind != "visual_sampling_incomplete" || gap.Status != unknownpkg.StatusOpen {
		t.Fatalf("unsampled tail Unknown is invalid: %+v %v", gap, err)
	}
}

func TestIngestRejectsSourceMutationDuringExtraction(t *testing.T) {
	source := filepath.Join(t.TempDir(), "tutorial.mp4")
	if err := os.WriteFile(source, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := artifact.NewFilesystem(t.TempDir(), 32<<20)
	if err != nil {
		t.Fatal(err)
	}
	fixture := fixtureInfo(false)
	fixture.mutate = true
	if _, err := Ingest(context.Background(), source, store, Config{
		IntervalMS: 2500, MaxFrames: 4, Toolchain: fixture,
	}); err == nil {
		t.Fatal("source mutation during extraction was accepted")
	}
}

func TestNormalizeConfigRejectsUnboundedSampling(t *testing.T) {
	for _, cfg := range []Config{
		{IntervalMS: 1},
		{IntervalMS: 2500, MaxFrames: maxAllowedFrames + 1},
		{IntervalMS: 2500, MaxFrames: 4, MaxSourceBytes: 3 << 30},
	} {
		if _, err := normalizeConfig(cfg); err == nil {
			t.Fatalf("unsafe configuration accepted: %+v", cfg)
		}
	}
}

func TestParseRateAndProbeSeconds(t *testing.T) {
	if got := parseRate("30000/1001"); got < 29.9 || got > 30.0 {
		t.Fatalf("unexpected NTSC frame rate: %v", got)
	}
	if got := parseRate("0/0"); got != 0 {
		t.Fatalf("invalid frame rate should be unknown, got %v", got)
	}
	if seconds, ok := parseSeconds("12.5"); !ok || seconds != 12.5 {
		t.Fatalf("valid duration not parsed: %v %v", seconds, ok)
	}
	if _, ok := parseSeconds("NaN"); ok {
		t.Fatal("NaN duration accepted")
	}
}
