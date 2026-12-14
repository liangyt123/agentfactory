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
	if strings.Contains(page, "<script") || strings.Contains(page, "https://") {
		t.Fatal("compiler generated executable or remote content")
	}
	p.Captions[0].EndFrame = 121
	if _, err := CompileHyperFrames(p); err == nil {
		t.Fatal("out of range caption accepted")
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
