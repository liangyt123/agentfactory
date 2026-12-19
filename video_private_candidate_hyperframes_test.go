package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/videoingest"
)

func TestPrivateCandidateArtifactFromActualSyntheticHyperFrames(t *testing.T) {
	node, entry := os.Getenv("AF_HF_NODE"), os.Getenv("AF_HF_ENTRY")
	if node == "" || entry == "" {
		t.Skip("pinned HyperFrames runtime not provided")
	}
	dir := t.TempDir()
	source := filepath.Join(dir, "source.mp4")
	ff := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=360x640:r=30",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000", "-t", "4", "-c:v", "libx264", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-ar", "48000", "-threads", "1", source)
	if raw, err := ff.CombinedOutput(); err != nil {
		t.Fatal(err, string(raw))
	}
	tools := videoingest.FFmpegToolchain{}
	identity, frames, err := videoingest.InspectEditingSource(t.Context(), source, tools)
	if err != nil || frames != 120 {
		t.Fatal(identity, frames, err)
	}
	plan := videoingest.EditingPlan{SchemaVersion: videoingest.EditingPlanSchema, SourceSHA256: identity.SHA256, SourceDurationMS: identity.DurationMS, Frames: frames,
		FPS: 30, Width: 720, Height: 1280, Layout: "full", Captions: []videoingest.EditingCaption{{StartFrame: 0, EndFrame: frames, Text: "Private test only"}}}
	plan.SceneProgram = &videoingest.SceneProgram{Scenes: []videoingest.Scene{
		{StartFrame: 0, EndFrame: 60, Background: "#102030", Presenter: videoingest.FullScenePresenter()},
		{StartFrame: 60, EndFrame: 120, Background: "#243B53", Presenter: videoingest.FullScenePresenter()},
	}}
	project := filepath.Join(dir, "project")
	receipt, err := videoingest.RenderHyperFrames(t.Context(), videoingest.HyperFrames{Executable: node, Entry: entry}, tools, plan, source, project)
	if err != nil {
		t.Fatal(err)
	}
	if receipt.VideoSHA256 == identity.SHA256 || receipt.VideoFrames != 120 {
		t.Fatal("no new structurally verified output")
	}
	r := privateCandidateRender{Schema: "agentfactory.private-candidate-render/v1", PlanSHA: strings.Repeat("a", 64), VideoSHA: receipt.VideoSHA256, Frames: frames}
	first, second := t.TempDir(), t.TempDir()
	if err := archivePrivateCandidateMedia(t.Context(), first, filepath.Join(project, "final.mp4"), r); err != nil {
		t.Fatal(err)
	}
	if err := archivePrivateCandidateMedia(t.Context(), second, filepath.Join(first, privateCandidateMediaFile), r); err != nil {
		t.Fatal(err)
	}
	if err := checkMediaDigest(filepath.Join(second, privateCandidateMediaFile), receipt.VideoSHA256); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(second, "final.mp4")); !os.IsNotExist(err) {
		t.Fatal("private archive or reopen wrote a release")
	}
}
