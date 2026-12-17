package videoingest

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHyperFramesCompileEscapesTextAndUsesFrameGrid(t *testing.T) {
	source := Source{SHA256: strings.Repeat("a", 64), DurationMS: 4000}
	speech := Speech{SchemaVersion: "agentfactory.asr/v1", SourceSHA256: source.SHA256, DurationMS: 4000,
		Provider: "fixture", Model: "fixture", Language: "zh",
		Segments: []SpeechSegment{{Start: 0.5, End: 1.5, Text: "测试", Words: []SpeechWord{{Start: 0.5, End: 1.5, Text: "测试", Probability: 1}}}}}
	p, err := BuildEditingPlan(source, speech, 120, "<script>", "panel")
	if err != nil {
		t.Fatal(err)
	}
	page, err := CompileHyperFrames(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{"&lt;script&gt;", "data-no-timeline=\"true\"", "data-has-audio=\"true\"", "data-start=\"0.500000\"", "data-duration=\"1.000000\"", "assets/presenter.mp4", "测试"} {
		if !strings.Contains(page, required) {
			t.Fatal("missing compiler output", required)
		}
	}
	// Timeline-free output permits only the repository-owned, byte-exact
	// caption formatter. Title and caption inputs still cannot create scripts.
	trustedCaptionFormatter := "<script>" + captionWrapJS + "</script>"
	if strings.Count(page, trustedCaptionFormatter) != 1 || strings.Contains(page, "https://") ||
		strings.Contains(strings.Replace(page, trustedCaptionFormatter, "", 1), "<script") {
		t.Fatal("compiler emitted content beyond the trusted local formatter")
	}
	p.Captions[0].EndFrame = 121
	if _, err := CompileHyperFrames(p); err == nil {
		t.Fatal("out of range caption accepted")
	}
}

func TestBuildEditingPlanUsesMeasuredSegmentWhenWordTimingFallbackIsExplicit(t *testing.T) {
	source := Source{SHA256: strings.Repeat("b", 64), DurationMS: 4000}
	speech := Speech{SchemaVersion: "agentfactory.asr/v1", SourceSHA256: source.SHA256, DurationMS: 4000,
		Provider: "fixture", Model: "fixture", Language: "zh",
		Segments: []SpeechSegment{{Start: 0.4, End: 1.1, Text: "AA案算力", WordTimingFallback: true}}}
	plan, err := BuildEditingPlan(source, speech, 120, "title", "explain-semantic")
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Captions) != 1 || plan.Captions[0].Text != "AA案算力" ||
		plan.Captions[0].StartFrame != 12 || plan.Captions[0].EndFrame != 33 {
		t.Fatalf("segment fallback did not preserve measured text and bounds: %+v", plan.Captions)
	}
	speech.Segments[0].Words = []SpeechWord{{Start: 0.4, End: 1.1, Text: "AA案算力", Probability: 1}}
	if err := ValidateSpeech(speech, source); err == nil {
		t.Fatal("word timing fallback accepted fabricated word intervals")
	}
}

func TestCompiledCaptionBalancesWrappingWithoutChangingText(t *testing.T) {
	p := EditingPlan{SchemaVersion: EditingPlanSchema, SourceSHA256: strings.Repeat("a", 64), SourceDurationMS: 3000, Frames: 90, FPS: 30, Width: 720, Height: 1280, Layout: "full", Captions: []EditingCaption{{StartFrame: 0, EndFrame: 90, Text: "测试字幕需要保留原来的换行内容"}}}
	page, err := CompileHyperFrames(p)
	if err != nil || !strings.Contains(page, "text-wrap:balance;overflow-wrap:anywhere") || !strings.Contains(page, p.Captions[0].Text) {
		t.Fatal("timed caption lost its display policy or original text", err)
	}
}

func TestHyperFramesChecksRequireActualBrowserPass(t *testing.T) {
	lint := []byte(`{"errorCount":0}`)
	if err := validHyperFramesChecks(lint, []byte(`{"ok":true,"browserSkipped":false}`)); err != nil {
		t.Fatal(err)
	}
	for _, check := range []string{`{}`, `{"ok":true}`, `{"ok":true,"browserSkipped":true}`, `{"ok":false,"browserSkipped":false}`} {
		if validHyperFramesChecks(lint, []byte(check)) == nil {
			t.Fatal("invalid browser result accepted", check)
		}
	}
	if validHyperFramesChecks([]byte(`{}`), []byte(`{"ok":true,"browserSkipped":false}`)) == nil {
		t.Fatal("missing lint evidence accepted")
	}
}

func TestHyperFramesRenderUsesHardwareWithoutLowMemoryOverride(t *testing.T) {
	args := hyperFramesRenderArgs("/tmp/final.mp4")
	has := func(want string) bool {
		for _, arg := range args {
			if arg == want {
				return true
			}
		}
		return false
	}
	if !has("--browser-gpu") || !has("--gpu") || !has("--no-low-memory-mode") {
		t.Fatalf("render must request available browser/encoder GPU paths and avoid forcing software mode: %v", args)
	}
	if has("--low-memory-mode") {
		t.Fatalf("render still forces the software low-memory path: %v", args)
	}
	if has("--workers") {
		t.Fatalf("render must use HyperFrames' resource-aware auto worker sizing: %v", args)
	}
	for i := range args {
		if args[i] == "--output" && (i+1 >= len(args) || args[i+1] != "final.mp4") {
			t.Fatalf("render output must be project-relative for native Windows Node: %v", args)
		}
	}
	t.Setenv("HYPERFRAMES_EXTRACT_CACHE_DIR", `E:\\agentfactory\\frames`)
	args = hyperFramesRenderArgs("/tmp/final.mp4")
	cacheForwarded := false
	for i := range args {
		if args[i] == "--frames-cache-dir" && i+1 < len(args) && args[i+1] == `E:\\agentfactory\\frames` {
			cacheForwarded = true
		}
	}
	if !cacheForwarded {
		t.Fatalf("explicit frames cache directory not passed to HyperFrames: %v", args)
	}
}

func TestHyperFramesRuntimeEvidenceDistinguishesRequestFromObservation(t *testing.T) {
	raw := []byte("GPU: encoder GPU + browser GPU (forced)\n   BeginFrame capture · hardware gpu · capture 00:12 · encode 00:04\n")
	evidence := hyperFramesRuntimeEvidence(raw, "Lavc62.1.100 h264_nvenc")
	if evidence.CaptureMode != "beginframe" || evidence.BrowserGPUMode != "hardware" || !evidence.HardwareEncoder || evidence.VideoEncoder != "Lavc62.1.100 h264_nvenc" {
		t.Fatalf("unexpected runtime evidence: %+v", evidence)
	}
	software := hyperFramesRuntimeEvidence([]byte("[hyperframes] browserGpuMode=hardware was requested, but the WebGL probe found no hardware GPU\n[hyperframes] browserGpuMode probe → software\n"), "Lavc62.1.100 libx264")
	if !software.BrowserGPUProbeWarn || software.HardwareEncoder || software.VideoEncoder != "Lavc62.1.100 libx264" {
		t.Fatalf("software fallback not identified: %+v", software)
	}
	requestedOnly := hyperFramesRuntimeEvidence([]byte("GPU: encoder GPU + browser GPU (forced)\n"), "")
	if requestedOnly.BrowserGPUMode != "" || requestedOnly.VideoEncoder != "" || requestedOnly.HardwareEncoder {
		t.Fatalf("requested flags were mistaken for runtime evidence: %+v", requestedOnly)
	}
}

func TestHyperFramesVideoEncoderReadsStreamEvidence(t *testing.T) {
	dir := t.TempDir()
	ffprobe := filepath.Join(dir, "ffprobe.sh")
	if err := os.WriteFile(ffprobe, []byte("#!/bin/sh\nprintf '{\"streams\":[{\"tags\":{\"encoder\":\"Lavc62.1.100 h264_nvenc\"}}]}'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	got, err := hyperFramesVideoEncoder(context.Background(), FFmpegToolchain{FFprobe: ffprobe}, filepath.Join(dir, "final.mp4"))
	if err != nil || got != "Lavc62.1.100 h264_nvenc" {
		t.Fatalf("encoder evidence was not extracted: got=%q err=%v", got, err)
	}
}

func TestHyperFramesForwardsExplicitBrowserPath(t *testing.T) {
	dir := t.TempDir()
	executable := filepath.Join(dir, "provider.sh")
	script := "#!/bin/sh\nprintf '%s|%s' \"$HYPERFRAMES_BROWSER_PATH\" \"$HYPERFRAMES_FFMPEG_PATH\"\n"
	if err := os.WriteFile(executable, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	browser := filepath.Join(dir, "chrome-headless-shell")
	ffmpeg := filepath.Join(dir, "ffmpeg")
	t.Setenv("HYPERFRAMES_BROWSER_PATH", browser)
	t.Setenv("HYPERFRAMES_FFMPEG_PATH", ffmpeg)
	raw, err := (HyperFrames{Executable: executable}).run(context.Background(), dir)
	if err != nil || string(raw) != browser+"|"+ffmpeg {
		t.Fatalf("explicit native runtime paths were not forwarded: output=%q err=%v", raw, err)
	}
}

func TestHyperFramesForwardsHardwareModeAndLongerBrowserStartupTimeout(t *testing.T) {
	dir := t.TempDir()
	executable := filepath.Join(dir, "provider.sh")
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh unavailable for environment forwarding fixture")
	}
	script := "#!/bin/sh\nprintf '%s|%s|%s' \"$PRODUCER_BROWSER_GPU_MODE\" \"$PRODUCER_PUPPETEER_LAUNCH_TIMEOUT_MS\" \"$PRODUCER_PUPPETEER_PROTOCOL_TIMEOUT_MS\"\n"
	if err := os.WriteFile(executable, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PRODUCER_BROWSER_GPU_MODE", "hardware")
	t.Setenv("PRODUCER_PUPPETEER_LAUNCH_TIMEOUT_MS", "600000")
	t.Setenv("PRODUCER_PUPPETEER_PROTOCOL_TIMEOUT_MS", "900000")
	raw, err := (HyperFrames{Executable: executable}).run(context.Background(), dir)
	if err != nil || string(raw) != "hardware|600000|900000" {
		t.Fatalf("hardware GPU settings were not forwarded: output=%q err=%v", raw, err)
	}
}

func TestHyperFramesForwardsExtractCacheDirectory(t *testing.T) {
	dir := t.TempDir()
	executable := filepath.Join(dir, "provider.sh")
	if err := os.WriteFile(executable, []byte("#!/bin/sh\nprintf '%s' \"$HYPERFRAMES_EXTRACT_CACHE_DIR\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dir, "frames")
	t.Setenv("HYPERFRAMES_EXTRACT_CACHE_DIR", want)
	raw, err := (HyperFrames{Executable: executable}).run(context.Background(), dir)
	if err != nil || string(raw) != want {
		t.Fatalf("extract cache path was not forwarded: output=%q err=%v", raw, err)
	}
}

func TestHyperFramesPersistsSuccessfulRenderDiagnostics(t *testing.T) {
	dir := t.TempDir()
	executable := filepath.Join(dir, "provider.sh")
	script := "#!/bin/sh\nprintf 'BeginFrame capture · hardware gpu\\n'\nprintf '[gpuEncoder] h264_nvenc did not open; encoding with libx264\\n' >&2\n"
	if err := os.WriteFile(executable, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := (HyperFrames{Executable: executable}).run(context.Background(), dir, "render", "--output", "final.mp4"); err != nil {
		t.Fatal(err)
	}
	stdout, err := os.ReadFile(filepath.Join(dir, "render.stdout"))
	if err != nil || !strings.Contains(string(stdout), "BeginFrame capture") {
		t.Fatalf("successful render stdout not persisted: %q %v", stdout, err)
	}
	stderr, err := os.ReadFile(filepath.Join(dir, "render.stderr"))
	if err != nil || !strings.Contains(string(stderr), "encoding with libx264") {
		t.Fatalf("successful render stderr not persisted: %q %v", stderr, err)
	}
}

func TestHyperFramesRejectsWrongTranscriptSource(t *testing.T) {
	source := Source{SHA256: strings.Repeat("a", 64), DurationMS: 4000}
	speech := Speech{SchemaVersion: "agentfactory.asr/v1", SourceSHA256: strings.Repeat("b", 64), DurationMS: 4000,
		Provider: "fixture", Model: "fixture", Language: "zh",
		Segments: []SpeechSegment{{Start: 0.5, End: 1.5, Text: "测试", Words: []SpeechWord{{Start: 0.5, End: 1.5, Text: "测试", Probability: 1}}}}}
	if _, err := BuildEditingPlan(source, speech, 120, "", "full"); err == nil {
		t.Fatal("unrelated transcript accepted")
	}
}

// The real provider test is opt-in; normal CI never installs a package or
// launches a browser for this adapter. The tone fixture is not actual speech.
func TestHyperFramesRealProvider(t *testing.T) {
	executable := os.Getenv("AF_HYPERFRAMES_TEST_EXE")
	if executable == "" {
		t.Skip("set AF_HYPERFRAMES_TEST_EXE to an installed pinned CLI or Node executable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	dir := t.TempDir()
	input := filepath.Join(dir, "source.mp4")
	cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=360x640:rate=30:duration=3",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000:duration=3", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", input)
	if raw, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("create synthetic fixture: %s %v", raw, err)
	}
	tools := FFmpegToolchain{}
	source, frames, err := InspectEditingSource(ctx, input, tools)
	if err != nil {
		t.Fatal(err)
	}
	speech := Speech{SchemaVersion: "agentfactory.asr/v1", SourceSHA256: source.SHA256, DurationMS: source.DurationMS,
		Provider: "fixture", Model: "fixture", Language: "en",
		Segments: []SpeechSegment{{Start: 0.5, End: 1.5, Text: "Fixture", Words: []SpeechWord{{Start: 0.5, End: 1.5, Text: "Fixture", Probability: 1}}}}}
	p, err := BuildEditingPlan(source, speech, frames, "Render test", "panel")
	if err != nil {
		t.Fatal(err)
	}
	h := HyperFrames{Executable: executable, Entry: os.Getenv("AF_HYPERFRAMES_TEST_ENTRY")}
	out, err := RenderHyperFrames(ctx, h, tools, p, input, filepath.Join(dir, "project"))
	if err != nil {
		t.Fatal(err)
	}
	if out.VideoFrames != frames || out.Status != "rendered_structural_checks_passed" {
		t.Fatal(out)
	}
	if _, err := MeasureHyperFrames(ctx, h, input, "probe"); err != nil {
		t.Fatal(err)
	}
}

func TestExplainLayoutUsesOnlyVerbatimExcerpts(t *testing.T) {
	source := Source{SHA256: strings.Repeat("a", 64), DurationMS: 10000}
	speech := Speech{SchemaVersion: "agentfactory.asr/v1", SourceSHA256: source.SHA256, DurationMS: 10000,
		Provider: "fixture", Model: "fixture", Language: "zh",
		Segments: []SpeechSegment{{Start: 1, End: 3, Text: "原始口播", Words: []SpeechWord{{Start: 1, End: 3, Text: "原始口播", Probability: 1}}}}}
	p, err := BuildEditingPlan(source, speech, 300, "测试", "explain")
	if err != nil || len(p.Cards) != 1 || p.Cards[0].Text != "原始口播" {
		t.Fatal(p, err)
	}
	page, err := CompileHyperFrames(p)
	if err != nil || !strings.Contains(page, "border-radius:50%") || !strings.Contains(page, "data-track-index=\"3\"") {
		t.Fatal("missing presentation card", err)
	}
	p.Cards[0].Text = "fabricated"
	if _, err := CompileHyperFrames(p); err == nil {
		t.Fatal("card text not present in transcript accepted")
	}
}

func TestTemplateSceneProgramDoesNotRenderDuplicateQuoteCard(t *testing.T) {
	source := Source{SHA256: strings.Repeat("a", 64), DurationMS: 10000}
	speech := Speech{SchemaVersion: "agentfactory.asr/v1", SourceSHA256: source.SHA256, DurationMS: 10000,
		Provider: "fixture", Model: "fixture", Language: "zh",
		Segments: []SpeechSegment{{Start: 1, End: 3, Text: "原始口播", Words: []SpeechWord{{Start: 1, End: 3, Text: "原始口播", Probability: 1}}}}}
	p, err := BuildEditingPlan(source, speech, 300, "测试", "explain")
	if err != nil || len(p.Cards) != 1 {
		t.Fatal(p, err)
	}
	if len(p.RenderedQuoteCards()) != len(p.Cards) {
		t.Fatal("legacy quote lane was suppressed")
	}
	p.SceneProgram = &SceneProgram{Scenes: []Scene{{StartFrame: 0, EndFrame: p.Frames, Background: "#102030", Presenter: SceneBox{W: 720, H: 1280}}}}
	if len(p.RenderedQuoteCards()) != 0 {
		t.Fatal("pixel checker would sample quote cards absent from scene output")
	}
	page, err := CompileHyperFrames(p)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(page, `id="quote-0001"`) || strings.Count(page, "原始口播") != 1 {
		t.Fatal("template scene mode rendered the full caption in both card and subtitle tracks")
	}
}

func TestLongEditingPlanBounds(t *testing.T) {
	p := EditingPlan{SchemaVersion: EditingPlanSchema, SourceSHA256: strings.Repeat("a", 64),
		SourceDurationMS: 600000, Frames: 18000, FPS: 30, Width: 720, Height: 1280, Layout: "panel",
		Captions: []EditingCaption{{StartFrame: 30, EndFrame: 60, Text: "测试"}}}
	if _, err := CompileHyperFrames(p); err != nil {
		t.Fatal(err)
	}
	p.Frames = editingMaxFrames + 1
	if _, err := CompileHyperFrames(p); err == nil {
		t.Fatal("unbounded render accepted")
	}
}
