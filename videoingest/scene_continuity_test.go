package videoingest

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestSceneContinuityActualHyperFrames(t *testing.T) {
	node, entry := os.Getenv("AF_HF_NODE"), os.Getenv("AF_HF_ENTRY")
	if node == "" || entry == "" {
		t.Skip("pinned renderer not provided")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	root := t.TempDir()
	if dir := os.Getenv("AF_STYLE_TEST_RETAIN"); dir != "" {
		root = dir
	}
	source := filepath.Join(root, "source.mp4")
	b, e := exec.CommandContext(ctx, "ffmpeg", "-y", "-v", "error", "-f", "lavfi", "-i", "color=c=0xf08020:s=360x640:r=30", "-f", "lavfi", "-i", "sine=sample_rate=48000", "-t", "4", "-c:v", "libx264", "-threads", "1", "-c:a", "aac", source).CombinedOutput()
	if e != nil {
		t.Fatalf("%v: %s", e, b)
	}
	id, frames, e := InspectEditingSource(ctx, source, FFmpegToolchain{})
	if e != nil {
		t.Fatal(e)
	}
	full := FullScenePresenter()
	round := SceneBox{X: 150, Y: 40, W: 420, H: 420, Radius: 210}
	p := EditingPlan{SchemaVersion: EditingPlanSchema, SourceSHA256: id.SHA256, SourceDurationMS: id.DurationMS, Frames: frames, FPS: 30, Width: 720, Height: 1280, Layout: "full",
		SceneProgram: &SceneProgram{Scenes: []Scene{
			{StartFrame: 0, EndFrame: 30, Presenter: full, Background: "#101722"},
			{StartFrame: 30, EndFrame: 90, Presenter: round, StylePresenterFit: true, Background: "#101722", PresenterContinuity: &PresenterContinuity{From: full, Frames: 6}},
			{StartFrame: 90, EndFrame: 120, Presenter: full, Background: "#101722", PresenterContinuity: &PresenterContinuity{From: round, Frames: 6}},
		}}}
	p.Captions = []EditingCaption{{StartFrame: 0, EndFrame: 120, Text: "Controlled presenter fixture"}}
	project := filepath.Join(root, "project")
	out, e := RenderHyperFrames(ctx, HyperFrames{Executable: node, Entry: entry}, FFmpegToolchain{}, p, source, project)
	if e != nil {
		for _, n := range []string{"lint-failed.stdout", "check-failed.stdout", "render-failed.stderr"} {
			if b, rr := os.ReadFile(filepath.Join(project, n)); rr == nil {
				t.Log(n, string(b))
			}
		}
		t.Fatal(e)
	}
	if out.VideoFrames != p.Frames {
		t.Fatal(out.VideoFrames)
	}
	orange := func(frame, x, y int) bool {
		t.Helper()
		f := fmt.Sprintf("select=eq(n\\,%d),crop=4:4:%d:%d,scale=1:1,format=rgb24", frame, x, y)
		raw, e := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-i", filepath.Join(project, "final.mp4"), "-vf", f, "-frames:v", "1", "-threads", "1", "-pix_fmt", "rgb24", "-f", "rawvideo", "pipe:1").Output()
		if e != nil || len(raw) != 3 {
			t.Fatalf("frame %d %v %v", frame, raw, e)
		}
		return raw[0] > 150 && raw[0] > raw[2]*2
	}
	for _, n := range []int{28, 29, 30, 35, 36, 89, 90, 93, 95, 96, 97} {
		if !orange(n, 360, 230) {
			t.Fatalf("continuous source disappeared at rendered frame %d", n)
		}
	}
	if !orange(29, 25, 250) || orange(36, 25, 250) || orange(90, 25, 250) || !orange(97, 25, 250) {
		t.Fatal("wrong transition endpoints at rendered boundary")
	}
}
