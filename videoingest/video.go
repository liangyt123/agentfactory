// Package videoingest extracts bounded, timestamped frame evidence from a
// local video without changing or embedding the original media.
package videoingest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/liangyt123/stepharbor/plugins/artifact"

	evidencepkg "github.com/liangyt123/agentfactory/evidence"
	unknownpkg "github.com/liangyt123/agentfactory/unknown"
)

const (
	SchemaVersion      = "agentfactory.video-ingest/v1"
	defaultIntervalMS  = int64(2500)
	defaultMaxFrames   = 120
	maxAllowedFrames   = 120
	defaultMaxSource   = int64(512 << 20)
	maxFrameBytes      = 4 << 20
	maxTotalFrameBytes = 64 << 20
	maxProbeOutput     = 2 << 20
	maxProcessOutput   = 64 << 10
)

type MediaInfo struct {
	Duration  time.Duration
	Width     int
	Height    int
	FrameRate float64
	RateText  string
	Format    string
	HasAudio  bool
}

// Toolchain is injectable so the evidence contract can be tested without
// installing or executing media decoders in unit tests.
type Toolchain interface {
	Probe(context.Context, string) (MediaInfo, error)
	Versions(context.Context) (ffmpeg, ffprobe string, err error)
	ExtractFrames(context.Context, string, string, time.Duration, int) error
}

type Config struct {
	FFmpeg         string
	FFprobe        string
	IntervalMS     int64
	MaxFrames      int
	MaxSourceBytes int64
	Timeout        time.Duration
	Toolchain      Toolchain
}

type Source struct {
	URI        string  `json:"uri"`
	SHA256     string  `json:"sha256"`
	SizeBytes  int64   `json:"size_bytes"`
	DurationMS int64   `json:"duration_ms"`
	Width      int     `json:"width"`
	Height     int     `json:"height"`
	FrameRate  float64 `json:"frame_rate,omitempty"`
	RateText   string  `json:"frame_rate_text,omitempty"`
	Format     string  `json:"format,omitempty"`
	HasAudio   bool    `json:"has_audio"`
}

type ToolVersions struct {
	FFmpeg  string `json:"ffmpeg"`
	FFprobe string `json:"ffprobe"`
}

type Frame struct {
	TimestampMS int64        `json:"timestamp_ms"`
	SHA256      string       `json:"sha256"`
	Artifact    artifact.Ref `json:"artifact"`
	Evidence    artifact.Ref `json:"evidence"`
}

type Report struct {
	Analysis         *artifact.Ref  `json:"analysis,omitempty"`
	SchemaVersion    string         `json:"schema_version"`
	Source           Source         `json:"source"`
	IntervalMS       int64          `json:"interval_ms"`
	MaxFrames        int            `json:"max_frames"`
	ToolVersions     ToolVersions   `json:"tool_versions"`
	MetadataArtifact artifact.Ref   `json:"metadata_artifact"`
	MetadataEvidence artifact.Ref   `json:"metadata_evidence"`
	Frames           []Frame        `json:"frames"`
	PendingUnknowns  []artifact.Ref `json:"pending_unknowns,omitempty"`
	Limitations      []string       `json:"limitations"`
	CreatedAt        time.Time      `json:"created_at"`
}

type FFmpegToolchain struct {
	FFmpeg  string
	FFprobe string
}

type cappedBuffer struct {
	buffer   bytes.Buffer
	limit    int
	overflow bool
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	remaining := b.limit - b.buffer.Len()
	if remaining <= 0 {
		b.overflow = true
		return 0, errors.New("process output limit exceeded")
	}
	if len(p) > remaining {
		b.overflow = true
		n, _ := b.buffer.Write(p[:remaining])
		return n, errors.New("process output limit exceeded")
	}
	return b.buffer.Write(p)
}

func runProcess(ctx context.Context, binary string, args []string, outputLimit int) ([]byte, string, error) {
	if strings.TrimSpace(binary) == "" {
		return nil, "", errors.New("videoingest: media tool executable is empty")
	}
	cmd := exec.CommandContext(ctx, binary, args...)
	var stdout, stderr cappedBuffer
	stdout.limit, stderr.limit = outputLimit, maxProcessOutput
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if stdout.overflow || stderr.overflow {
		return nil, "", errors.New("videoingest: media tool output exceeded its safety limit")
	}
	detail := strings.TrimSpace(stderr.buffer.String())
	if err != nil {
		if ctx.Err() != nil {
			return nil, detail, ctx.Err()
		}
		if len(detail) > 2048 {
			detail = detail[:2048]
		}
		if detail != "" {
			return nil, detail, fmt.Errorf("videoingest: media tool failed: %w: %s", err, detail)
		}
		return nil, detail, fmt.Errorf("videoingest: media tool failed: %w", err)
	}
	return stdout.buffer.Bytes(), detail, nil
}

func (f FFmpegToolchain) binaries() (string, string) {
	ffmpeg, ffprobe := f.FFmpeg, f.FFprobe
	if ffmpeg == "" {
		ffmpeg = "ffmpeg"
	}
	if ffprobe == "" {
		ffprobe = "ffprobe"
	}
	return ffmpeg, ffprobe
}

func (f FFmpegToolchain) Versions(ctx context.Context) (string, string, error) {
	ffmpeg, ffprobe := f.binaries()
	a, _, err := runProcess(ctx, ffmpeg, []string{"-version"}, maxProcessOutput)
	if err != nil {
		return "", "", err
	}
	b, _, err := runProcess(ctx, ffprobe, []string{"-version"}, maxProcessOutput)
	if err != nil {
		return "", "", err
	}
	return firstLine(string(a)), firstLine(string(b)), nil
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

func (f FFmpegToolchain) Probe(ctx context.Context, path string) (MediaInfo, error) {
	_, ffprobe := f.binaries()
	raw, detail, err := runProcess(ctx, ffprobe, []string{
		"-protocol_whitelist", "file,pipe",
		"-v", "error",
		"-show_entries", "format=format_name,duration:stream=codec_type,width,height,avg_frame_rate,r_frame_rate,duration",
		"-of", "json", path,
	}, maxProbeOutput)
	if err != nil {
		if detail != "" {
			return MediaInfo{}, fmt.Errorf("videoingest: ffprobe failed: %s", detail)
		}
		return MediaInfo{}, err
	}
	var decoded struct {
		Streams []struct {
			CodecType    string `json:"codec_type"`
			Width        int    `json:"width"`
			Height       int    `json:"height"`
			AvgFrameRate string `json:"avg_frame_rate"`
			FrameRate    string `json:"r_frame_rate"`
			Duration     string `json:"duration"`
		} `json:"streams"`
		Format struct {
			FormatName string `json:"format_name"`
			Duration   string `json:"duration"`
		} `json:"format"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return MediaInfo{}, errors.New("videoingest: ffprobe returned invalid JSON")
	}
	var video *struct {
		CodecType    string `json:"codec_type"`
		Width        int    `json:"width"`
		Height       int    `json:"height"`
		AvgFrameRate string `json:"avg_frame_rate"`
		FrameRate    string `json:"r_frame_rate"`
		Duration     string `json:"duration"`
	}
	audio := false
	for i := range decoded.Streams {
		stream := &decoded.Streams[i]
		if stream.CodecType == "audio" {
			audio = true
		}
		if stream.CodecType == "video" && video == nil {
			video = stream
		}
	}
	if video == nil || video.Width < 1 || video.Height < 1 || video.Width > 16384 || video.Height > 16384 {
		return MediaInfo{}, errors.New("videoingest: source has no supported video stream")
	}
	seconds, ok := parseSeconds(decoded.Format.Duration)
	if !ok {
		seconds, ok = parseSeconds(video.Duration)
	}
	if !ok || seconds <= 0 || seconds > 24*60*60 {
		return MediaInfo{}, errors.New("videoingest: invalid or unsupported video duration")
	}
	rateText := video.AvgFrameRate
	if rateText == "" || rateText == "0/0" || rateText == "N/A" {
		rateText = video.FrameRate
	}
	return MediaInfo{
		Duration: time.Duration(seconds * float64(time.Second)),
		Width:    video.Width, Height: video.Height,
		FrameRate: parseRate(rateText), RateText: rateText,
		Format: decoded.Format.FormatName, HasAudio: audio,
	}, nil
}

func parseSeconds(value string) (float64, bool) {
	seconds, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	return seconds, err == nil && !math.IsNaN(seconds) && !math.IsInf(seconds, 0)
}

func parseRate(value string) float64 {
	parts := strings.Split(value, "/")
	if len(parts) != 2 {
		return 0
	}
	numerator, err1 := strconv.ParseFloat(parts[0], 64)
	denominator, err2 := strconv.ParseFloat(parts[1], 64)
	if err1 != nil || err2 != nil || denominator == 0 || math.IsNaN(numerator) || math.IsNaN(denominator) {
		return 0
	}
	rate := numerator / denominator
	if rate <= 0 || math.IsInf(rate, 0) {
		return 0
	}
	return rate
}

func (f FFmpegToolchain) ExtractFrames(ctx context.Context, path, outputPattern string, interval time.Duration, maxFrames int) error {
	ffmpeg, _ := f.binaries()
	filter := fmt.Sprintf("fps=1/%.6f,scale=w='min(1280,iw)':h=-2", interval.Seconds())
	_, detail, err := runProcess(ctx, ffmpeg, []string{
		"-protocol_whitelist", "file,pipe",
		"-hide_banner", "-loglevel", "error", "-nostdin",
		"-i", path, "-map", "0:v:0",
		"-vf", filter,
		"-frames:v", strconv.Itoa(maxFrames),
		"-q:v", "3", "-start_number", "0",
		"-f", "image2", outputPattern,
	}, maxProcessOutput)
	if err != nil {
		if detail != "" {
			return fmt.Errorf("videoingest: ffmpeg frame extraction failed: %s", detail)
		}
		return err
	}
	return nil
}

func hashSource(path string, maxBytes int64) (string, int64, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxBytes {
		return "", 0, errors.New("videoingest: source must be a nonempty regular file within the configured size limit")
	}
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(file, maxBytes+1))
	if err != nil || n != info.Size() || n > maxBytes {
		return "", 0, errors.New("videoingest: could not hash the complete source within the configured size limit")
	}
	return hex.EncodeToString(hash.Sum(nil)), n, nil
}

func normalizeConfig(cfg Config) (Config, error) {
	if cfg.IntervalMS == 0 {
		cfg.IntervalMS = defaultIntervalMS
	}
	if cfg.MaxFrames == 0 {
		cfg.MaxFrames = defaultMaxFrames
	}
	if cfg.MaxSourceBytes == 0 {
		cfg.MaxSourceBytes = defaultMaxSource
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 10 * time.Minute
	}
	if cfg.IntervalMS < 250 || cfg.IntervalMS > 60000 ||
		cfg.MaxFrames < 1 || cfg.MaxFrames > maxAllowedFrames ||
		cfg.MaxSourceBytes < 1 || cfg.MaxSourceBytes > 2<<30 ||
		cfg.Timeout < time.Second || cfg.Timeout > 30*time.Minute {
		return cfg, errors.New("videoingest: invalid interval, frame count, source size or timeout")
	}
	if cfg.Toolchain == nil {
		cfg.Toolchain = FFmpegToolchain{FFmpeg: cfg.FFmpeg, FFprobe: cfg.FFprobe}
	}
	return cfg, nil
}

func Ingest(ctx context.Context, path string, store artifact.Store, cfg Config) (Report, error) {
	var report Report
	if ctx == nil || store == nil || strings.TrimSpace(path) == "" {
		return report, errors.New("videoingest: context, local source path and artifact store are required")
	}
	cfg, err := normalizeConfig(cfg)
	if err != nil {
		return report, err
	}
	ctx, cancel := context.WithTimeout(ctx, cfg.Timeout)
	defer cancel()

	sourceHash, sourceSize, err := hashSource(path, cfg.MaxSourceBytes)
	if err != nil {
		return report, err
	}
	info, err := cfg.Toolchain.Probe(ctx, path)
	if err != nil {
		return report, err
	}
	if info.Duration <= 0 || info.Duration > 24*time.Hour || info.Width < 1 || info.Width > 16384 ||
		info.Height < 1 || info.Height > 16384 || math.IsNaN(info.FrameRate) || math.IsInf(info.FrameRate, 0) || info.FrameRate < 0 ||
		len(info.RateText) > 32 || len(info.Format) > 128 {
		return report, errors.New("videoingest: media probe returned invalid metadata")
	}
	ffmpegVersion, ffprobeVersion, err := cfg.Toolchain.Versions(ctx)
	if err != nil {
		return report, err
	}
	if strings.TrimSpace(ffmpegVersion) == "" || len(ffmpegVersion) > 256 || strings.TrimSpace(ffprobeVersion) == "" || len(ffprobeVersion) > 256 {
		return report, errors.New("videoingest: media tool versions are missing or oversized")
	}

	tempDir, err := os.MkdirTemp("", "agentfactory-video-")
	if err != nil {
		return report, err
	}
	defer os.RemoveAll(tempDir)
	pattern := filepath.Join(tempDir, "frame-%04d.jpg")
	interval := time.Duration(cfg.IntervalMS) * time.Millisecond
	if err := cfg.Toolchain.ExtractFrames(ctx, path, pattern, interval, cfg.MaxFrames); err != nil {
		return report, err
	}
	paths, err := filepath.Glob(filepath.Join(tempDir, "frame-*.jpg"))
	if err != nil {
		return report, err
	}
	sort.Strings(paths)
	expectedFrames := int((info.Duration + interval - 1) / interval)
	if expectedFrames > cfg.MaxFrames {
		expectedFrames = cfg.MaxFrames
	}
	if expectedFrames < 1 || len(paths) != expectedFrames {
		return report, errors.New("videoingest: extracted frame count does not match the requested timestamp sampling schedule")
	}

	created := time.Now().UTC()
	sourceURI := "source://video/" + sourceHash
	report = Report{
		SchemaVersion: SchemaVersion,
		Source: Source{
			URI: sourceURI, SHA256: sourceHash, SizeBytes: sourceSize,
			DurationMS: int64(math.Ceil(float64(info.Duration) / float64(time.Millisecond))), Width: info.Width, Height: info.Height,
			FrameRate: info.FrameRate, RateText: info.RateText, Format: info.Format, HasAudio: info.HasAudio,
		},
		IntervalMS: cfg.IntervalMS, MaxFrames: cfg.MaxFrames,
		ToolVersions: ToolVersions{FFmpeg: ffmpegVersion, FFprobe: ffprobeVersion},
		Frames:       []Frame{},
		Limitations: []string{
			"Frames are periodic samples, not a continuous recording; motion and unsampled operations are not established by a single frame.",
			"Container metadata and successful decoding do not establish the semantic meaning of the video or the behavior of the depicted game.",
			"The original media is identified by its SHA-256 and logical URI but is not embedded in the portable Evidence Bundle.",
		},
		CreatedAt: created,
	}

	metadataRaw, err := json.Marshal(struct {
		Source       Source       `json:"source"`
		ToolVersions ToolVersions `json:"tool_versions"`
		IntervalMS   int64        `json:"frame_interval_ms"`
		MaxFrames    int          `json:"max_frames"`
	}{
		Source: report.Source, ToolVersions: report.ToolVersions, IntervalMS: report.IntervalMS, MaxFrames: report.MaxFrames,
	})
	if err != nil {
		return Report{}, err
	}
	metadataRef, err := store.Put(ctx, bytes.NewReader(metadataRaw), "application/json")
	if err != nil {
		return Report{}, err
	}
	metadataEvidence, err := evidencepkg.NewRecord(evidencepkg.Record{
		Kind: evidencepkg.KindDerivation, Subject: "video_metadata",
		Claim: "Local video container and stream metadata was extracted by the recorded ffprobe toolchain.",
		Source: evidencepkg.Source{
			Kind: evidencepkg.SourceVideo, URI: sourceURI, SHA256: sourceHash,
			Location: evidencepkg.Location{Locator: "container and stream metadata"},
		},
		NormalizedArtifact: &metadataRef,
		Coverage:           []string{"container format, duration, first video stream dimensions and frame rate, audio presence"},
		Limitations:        []string{"metadata extraction does not establish visual content or runtime behavior"},
		CreatedAt:          created,
	})
	if err != nil {
		return Report{}, err
	}
	metadataEvidenceRef, err := evidencepkg.Save(ctx, store, metadataEvidence)
	if err != nil {
		return Report{}, err
	}
	report.MetadataArtifact, report.MetadataEvidence = metadataRef, metadataEvidenceRef

	var totalFrameBytes int64
	for index, framePath := range paths {
		timestampMS := int64(index) * cfg.IntervalMS
		if timestampMS >= report.Source.DurationMS {
			return Report{}, errors.New("videoingest: sampled frame timestamp falls outside the source duration")
		}
		raw, err := os.ReadFile(framePath)
		if err != nil {
			return Report{}, err
		}
		if len(raw) == 0 || len(raw) > maxFrameBytes {
			return Report{}, errors.New("videoingest: extracted frame is empty or oversized")
		}
		totalFrameBytes += int64(len(raw))
		if totalFrameBytes > maxTotalFrameBytes {
			return Report{}, errors.New("videoingest: extracted frames exceed the aggregate size limit")
		}
		if _, err := jpeg.DecodeConfig(bytes.NewReader(raw)); err != nil {
			return Report{}, errors.New("videoingest: ffmpeg output is not a valid JPEG frame")
		}
		frameHash := sha256.Sum256(raw)
		frameSHA := hex.EncodeToString(frameHash[:])
		frameRef, err := store.Put(ctx, bytes.NewReader(raw), "image/jpeg")
		if err != nil {
			return Report{}, err
		}
		locator := fmt.Sprintf("%dms", timestampMS)
		record, err := evidencepkg.NewRecord(evidencepkg.Record{
			Kind: evidencepkg.KindObservation, Subject: "video_frame",
			Claim: fmt.Sprintf("A frame sample was decoded at %d milliseconds.", timestampMS),
			Source: evidencepkg.Source{
				Kind: evidencepkg.SourceVideoFrame, URI: sourceURI, SHA256: sourceHash,
				Location: evidencepkg.Location{Locator: locator, StartMS: timestampMS, EndMS: timestampMS + 1},
			},
			NormalizedArtifact: &frameRef,
			Coverage:           []string{fmt.Sprintf("one decoded visual sample at %dms", timestampMS)},
			Limitations:        []string{"one sampled frame does not establish motion, hidden state or behavior between samples"},
			CreatedAt:          created,
		})
		if err != nil {
			return Report{}, err
		}
		evidenceRef, err := evidencepkg.Save(ctx, store, record)
		if err != nil {
			return Report{}, err
		}
		report.Frames = append(report.Frames, Frame{
			TimestampMS: timestampMS, SHA256: frameSHA, Artifact: frameRef, Evidence: evidenceRef,
		})
	}
	if len(report.Frames) == 0 {
		return Report{}, errors.New("videoingest: no frame samples fall within the source duration")
	}

	savePendingGap := func(kind, question, reason string) error {
		gap, err := unknownpkg.NewGap(unknownpkg.Gap{
			ScopeID: sourceHash, Kind: kind, Question: question,
			Status:      unknownpkg.StatusOpen,
			EvidenceIDs: []string{metadataEvidence.ID},
			Reason:      reason, CreatedAt: created, UpdatedAt: created,
		})
		if err != nil {
			return err
		}
		gapRef, err := unknownpkg.Save(ctx, store, gap)
		if err != nil {
			return err
		}
		report.PendingUnknowns = append(report.PendingUnknowns, gapRef)
		return nil
	}
	if info.HasAudio {
		report.Limitations = append(report.Limitations, "An audio stream is present, but speech recognition was not run; a timestamped transcript remains an explicit Unknown.")
		if err := savePendingGap(
			"audio_transcription",
			"Produce and review a timestamped transcript for the audio in this video source.",
			"An audio stream was detected; this ingestion stage does not perform speech recognition.",
		); err != nil {
			return Report{}, err
		}
	}
	fullSampleCount := int((info.Duration + interval - 1) / interval)
	if fullSampleCount > cfg.MaxFrames {
		lastSampleMS := int64(cfg.MaxFrames-1) * cfg.IntervalMS
		report.Limitations = append(report.Limitations, "The configured frame limit was reached; the remaining video tail was not sampled.")
		if err := savePendingGap(
			"visual_sampling_incomplete",
			fmt.Sprintf("Review the unsampled video tail after %d milliseconds.", lastSampleMS),
			"Periodic frame extraction reached the configured maximum frame count.",
		); err != nil {
			return Report{}, err
		}
	}

	currentHash, currentSize, err := hashSource(path, cfg.MaxSourceBytes)
	if err != nil || currentHash != sourceHash || currentSize != sourceSize {
		return Report{}, errors.New("videoingest: source changed while it was being ingested")
	}
	if err := report.Validate(); err != nil {
		return Report{}, err
	}
	return report, nil
}

func validDigest(value string) bool {
	raw, err := hex.DecodeString(value)
	return err == nil && len(raw) == sha256.Size && hex.EncodeToString(raw) == value
}

func (r Report) Validate() error {
	if r.Analysis != nil && r.Analysis.Validate() != nil {
		return errors.New("invalid video analysis reference")
	}
	if r.SchemaVersion != SchemaVersion || !validDigest(r.Source.SHA256) ||
		r.Source.URI != "source://video/"+r.Source.SHA256 ||
		r.Source.SizeBytes <= 0 || r.Source.DurationMS <= 0 || r.Source.DurationMS > int64((24*time.Hour)/time.Millisecond) ||
		r.Source.Width <= 0 || r.Source.Width > 16384 || r.Source.Height <= 0 || r.Source.Height > 16384 ||
		math.IsNaN(r.Source.FrameRate) || math.IsInf(r.Source.FrameRate, 0) || r.Source.FrameRate < 0 ||
		len(r.Source.RateText) > 32 || len(r.Source.Format) > 128 ||
		r.IntervalMS < 250 || r.IntervalMS > 60000 || r.MaxFrames < 1 || r.MaxFrames > maxAllowedFrames ||
		r.MetadataArtifact.Validate() != nil || r.MetadataArtifact.MediaType != "application/json" || r.MetadataEvidence.Validate() != nil ||
		r.CreatedAt.IsZero() || len(r.Frames) == 0 || len(r.Frames) > maxAllowedFrames ||
		strings.TrimSpace(r.ToolVersions.FFmpeg) == "" || len(r.ToolVersions.FFmpeg) > 256 ||
		strings.TrimSpace(r.ToolVersions.FFprobe) == "" || len(r.ToolVersions.FFprobe) > 256 {
		return errors.New("videoingest: invalid report header")
	}
	expectedFrames := int((r.Source.DurationMS + r.IntervalMS - 1) / r.IntervalMS)
	if expectedFrames > r.MaxFrames {
		expectedFrames = r.MaxFrames
	}
	if len(r.Frames) != expectedFrames {
		return errors.New("videoingest: report frame count does not cover its declared sampling schedule")
	}
	for index, frame := range r.Frames {
		expectedTimestamp := int64(index) * r.IntervalMS
		if frame.TimestampMS != expectedTimestamp || frame.TimestampMS < 0 || frame.TimestampMS >= r.Source.DurationMS ||
			!validDigest(frame.SHA256) || frame.Artifact.Validate() != nil || frame.Artifact.MediaType != "image/jpeg" || frame.Artifact.SHA256 != frame.SHA256 ||
			frame.Artifact.Size <= 0 || frame.Artifact.Size > maxFrameBytes || frame.Evidence.Validate() != nil {
			return errors.New("videoingest: invalid frame entry")
		}
	}
	seenUnknowns := map[string]bool{}
	for _, ref := range r.PendingUnknowns {
		if ref.Validate() != nil || seenUnknowns[ref.SHA256] {
			return errors.New("videoingest: invalid or duplicate pending Unknown reference")
		}
		seenUnknowns[ref.SHA256] = true
	}
	for _, limitation := range r.Limitations {
		if strings.TrimSpace(limitation) == "" || len(limitation) > 512 {
			return errors.New("videoingest: invalid limitation")
		}
	}
	return nil
}
