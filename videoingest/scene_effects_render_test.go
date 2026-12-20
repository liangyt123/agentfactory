package videoingest

import (
	"context"
	"encoding/binary"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Opt-in real renderer regression, with only generated public test media.
// Both the typed compiler and production renderer are exercised; no hand
// authored HTML or final video modification is involved.
func TestSceneEffectsActualHyperFrames(t *testing.T) {
	node, entry := os.Getenv("AF_HF_NODE"), os.Getenv("AF_HF_ENTRY")
	if node == "" || entry == "" {
		t.Skip("pinned HyperFrames runtime not provided")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	root := t.TempDir()
	source := filepath.Join(root, "source.mp4")
	cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=c=0x243b53:s=360x640:r=30",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000", "-t", "4", "-c:v", "libx264", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-ar", "48000", "-threads", "1", source)
	if raw, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(raw))
	}
	identity, frames, err := InspectEditingSource(ctx, source, FFmpegToolchain{})
	if err != nil || frames != 120 {
		t.Fatal(identity, frames, err)
	}
	keys := []SceneKey{{At: 0, Scale: 100, Opacity: 100, Ease: "none"}, {At: 15, Scale: 100, Opacity: 100, Ease: "none"}, {At: 75, X: 300, Scale: 100, Opacity: 100, Ease: "none"}, {At: 110, X: 300, Scale: 100, Opacity: 100, Ease: "none"}}
	flip := []SceneKey{{At: 0, RotateY: -45, Scale: 80, Opacity: 0, Ease: "none"}, {At: 15, Scale: 100, Opacity: 100, Ease: "power2.out"}, {At: 95, RotateX: 20, Scale: 110, Opacity: 100, Ease: "none"}}
	plan := EditingPlan{SchemaVersion: EditingPlanSchema, SourceSHA256: identity.SHA256, SourceDurationMS: identity.DurationMS, Frames: frames,
		FPS: 30, Width: 720, Height: 1280, Layout: "full", Captions: []EditingCaption{{StartFrame: 0, EndFrame: frames, Text: "Mechanism explained"}}}
	plan.SceneProgram = &SceneProgram{Scenes: []Scene{{StartFrame: 0, EndFrame: frames, Background: "#102030", BackdropBlur: 8, FlashFrames: 6,
		Presenter: SceneBox{X: 210, Y: 650, W: 300, H: 300, Radius: 150},
		Layers: []SceneLayer{
			{Kind: "shape", Color: "#ff0000", Box: SceneBox{X: 40, Y: 110, W: 140, H: 100}, Keyframes: keys, Depth: 4},
			{Kind: "plate", Color: "#7ba6a7", Box: SceneBox{X: 80, Y: 320, W: 320, H: 125}, Keyframes: flip, Shadow: true},
			{Kind: "document", Color: "#102030", Text: "Mechanism", Box: SceneBox{X: 450, Y: 480, W: 230, H: 160}, Delay: 30},
			{Kind: "infographic", Color: "#17212B", Box: SceneBox{X: 40, Y: 720, W: 640, H: 260}, Graphic: &SceneGraphic{Elements: []SceneGraphicElement{
				{Kind: "rect", X: 30, Y: 100, Width: 300, Height: 300, Color: "#1D6973"},
				{Kind: "text", X: 40, Y: 160, Width: 280, Height: 160, Color: "#FFFFFF", FontSize: 48, Text: "Mechanism"},
				{Kind: "arrow", X: 390, Y: 250, Width: 160, Color: "#E7B85C", StrokeWidth: 20},
			}}},
		}}}}
	project := filepath.Join(root, "project")
	receipt, err := RenderHyperFrames(ctx, HyperFrames{Executable: node, Entry: entry}, FFmpegToolchain{}, plan, source, project)
	if err != nil {
		for _, name := range []string{"lint.json", "check.json", "lint-failed.stdout", "lint-failed.stderr", "check-failed.stdout", "check-failed.stderr", "render-failed.stdout", "render-failed.stderr", "version-failed.stdout", "version-failed.stderr"} {
			if b, e := os.ReadFile(filepath.Join(project, name)); e == nil {
				t.Log(name, string(b))
			}
		}
		t.Fatal(err)
	}
	if receipt.VideoFrames != frames {
		t.Fatal(receipt.VideoFrames)
	}
	page, err := os.ReadFile(filepath.Join(project, "index.html"))
	if err != nil || !strings.Contains(string(page), `marker-end="url(#scene-arrow)"`) || !strings.Contains(string(page), "Mechanism</text>") {
		t.Fatal("typed infographic did not reach the pinned HyperFrames project", err)
	}
	final := filepath.Join(project, "final.mp4")
	pixel := func(film, sec, crop string) []byte {
		t.Helper()
		cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-ss", sec, "-i", film, "-frames:v", "1", "-vf", crop+",scale=1:1,format=rgb24", "-threads", "1", "-f", "rawvideo", "pipe:1")
		raw, err := cmd.Output()
		if err != nil || len(raw) != 3 {
			t.Fatal(raw, err)
		}
		return raw
	}
	red := func(b []byte) bool { return b[0] > 180 && b[1] < 90 && b[2] < 90 }
	checkMotion := func(film string) bool {
		return red(pixel(film, "0.3", "crop=4:4:108:158")) &&
			red(pixel(film, "3.1", "crop=4:4:408:158")) && !red(pixel(film, "3.1", "crop=4:4:108:158"))
	}
	if !checkMotion(final) {
		t.Fatal("actual independently animated object did not move as compiled")
	}
	// Compile and really encode the same synthetic input with the required
	// motion omitted. Movie validity and sound alone do not satisfy the
	// predeclared pixel witness. This is not an aesthetic or LLM verdict.
	plan.SceneProgram.Scenes[0].Layers[0].Keyframes = nil
	missing := filepath.Join(root, "missing-motion")
	missingReceipt, err := RenderHyperFrames(ctx, HyperFrames{Executable: node, Entry: entry}, FFmpegToolchain{}, plan, source, missing)
	if err != nil || missingReceipt.VideoFrames != frames {
		t.Fatalf("missing-motion control did not render: %v", err)
	}
	if checkMotion(filepath.Join(missing, "final.mp4")) {
		t.Fatal("missing required [9,94) frame motion escaped the decoded witness")
	}
	rms := func(path string) float64 {
		t.Helper()
		cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-ss", "0.5", "-i", path, "-t", "3", "-map", "0:a:0", "-ac", "1", "-ar", "16000", "-f", "s16le", "pipe:1")
		raw, err := cmd.Output()
		if err != nil || len(raw) < 32000 || len(raw)%2 != 0 {
			t.Fatal("missing audio", err)
		}
		var sum float64
		for i := 0; i < len(raw); i += 2 {
			v := float64(int16(binary.LittleEndian.Uint16(raw[i : i+2])))
			sum += v * v
		}
		return math.Sqrt(sum / float64(len(raw)/2))
	}
	ratio := rms(final) / rms(source)
	if ratio < 0.85 || ratio > 1.15 {
		t.Fatal("muted backdrop altered speech-track level", ratio)
	}
}
