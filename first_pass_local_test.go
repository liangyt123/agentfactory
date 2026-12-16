package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestPrivateFirstPassActualWindow(t *testing.T) {
	out := os.Getenv("AF_P0_OUT")
	if out == "" {
		t.Skip("private diagnostic inputs")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cas := os.Getenv("AF_P0_CAS")
	src := os.Getenv("AF_P0_ROUGH")
	store, err := artifact.NewFilesystem(cas, maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	var priorRef artifact.Ref
	b, err := os.ReadFile(os.Getenv("AF_P0_PLAN"))
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(b, &priorRef); err != nil {
		t.Fatal(err)
	}
	prior, err := artifact.ReadJSON[hfPlanRecord](ctx, store, priorRef, maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	if err = verifyHFPlanForRender(ctx, store, prior, src); err != nil {
		t.Fatal("old evidence", err)
	}
	base, err := compileHFPlan(ctx, store, src, prior.Transcript, prior.Media, prior.Plan.Title, prior.Plan.Layout)
	if err != nil {
		t.Fatal(err)
	}
	base, err = replayCaptionDecision(ctx, store, base, *prior.CaptionEvidence)
	if err != nil {
		t.Fatal(err)
	}
	if prior.AssetEvidence != nil {
		base, err = replayFineAssets(ctx, store, base, *prior.AssetEvidence)
		if err != nil {
			t.Fatal(err)
		}
	}
	e, err := artifact.ReadJSON[templateSceneEvidence](ctx, store, *prior.SceneEvidence, maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	migrated, err := refreshFixedAudienceLayout(ctx, store, base, prior, e, *prior.TemplateRule)
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := artifact.ReadJSON[hfPlanRecord](ctx, store, migrated, maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	if err = verifyHFPlanForRender(ctx, store, fresh, src); err != nil {
		t.Fatal("same renderer entrance", err)
	}
	if err = os.Mkdir(out, 0700); err != nil {
		t.Fatal(err)
	}
	if err = writeLocalVideoJSON(filepath.Join(out, "verified-upgraded-plan-ref.json"), migrated); err != nil {
		t.Fatal(err)
	}
	clock, err := loadDirectorClock(ctx, store, fresh)
	if err != nil {
		t.Fatal(err)
	}
	episodes := clock.packagingEpisodes()
	if len(episodes) != 1 {
		t.Fatal("expected one source mechanism")
	}
	a, z := int64(0), int64(0)
	ep := episodes[0]
	for _, s := range fresh.Plan.SceneProgram.Scenes {
		if s.StartFrame <= ep.Intro.First && ep.Intro.First < s.EndFrame {
			a = s.StartFrame - 17
		}
		if s.StartFrame < ep.Stack.Until && ep.Stack.Until <= s.EndFrame {
			z = s.EndFrame + 28
		}
	}
	if a < 0 || z-a < 60 || z-a > 420 {
		t.Fatalf("invalid preview [%d,%d)", a, z)
	}
	visual := fresh.Plan
	visual.Captions = nil
	visual.CaptionTailJoins = nil
	visual.StoryboardCarries = nil
	visual.Assets = nil
	visual.SceneProgram = &videoingest.SceneProgram{}
	visual.Frames = z - a
	for _, c := range fresh.Plan.Captions {
		if c.StartFrame < z && c.EndFrame > a {
			c.StartFrame = max(a, c.StartFrame) - a
			c.EndFrame = min(z, c.EndFrame) - a
			visual.Captions = append(visual.Captions, c)
		}
	}
	for _, s := range fresh.Plan.SceneProgram.Scenes {
		if s.StartFrame >= z || s.EndFrame <= a {
			continue
		}
		x, j := max(a, s.StartFrame), min(z, s.EndFrame)
		if (x != s.StartFrame || j != s.EndFrame) && (len(s.Layers)+len(s.PresenterMotion) != 0) {
			t.Fatal("preview would truncate an active diagram")
		}
		s.StartFrame = x - a
		s.EndFrame = j - a
		visual.SceneProgram.Scenes = append(visual.SceneProgram.Scenes, s)
	}
	preview := filepath.Join(out, "source.mp4")
	vf := fmt.Sprintf("trim=start_frame=%d:end_frame=%d,setpts=N/(30*TB)", a, z)
	af := fmt.Sprintf("atrim=start=%.9f:end=%.9f,asetpts=PTS-STARTPTS", float64(a)/30, float64(z)/30)
	cmd := exec.CommandContext(ctx, "ffmpeg", "-loglevel", "error", "-nostdin", "-threads", "2", "-i", src, "-vf", vf, "-af", af, "-t", fmt.Sprintf("%.9f", float64(z-a)/30), "-c:v", "libx264", "-threads", "2", "-bf", "0", "-r", "30", "-fps_mode", "cfr", "-video_track_timescale", "30000", "-pix_fmt", "yuv420p", "-c:a", "aac", "-ar", "48000", preview)
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("preview export %v: %s", err, data)
	}
	id, frames, err := videoingest.InspectEditingSource(ctx, preview, videoingest.FFmpegToolchain{})
	if err != nil || frames != z-a {
		t.Fatalf("media preflight %d: %v", frames, err)
	}
	visual.SourceSHA256 = id.SHA256
	visual.SourceDurationMS = id.DurationMS
	program := visual.SceneProgram
	visual.SceneProgram = nil
	var names []string
	for _, c := range visual.Captions {
		names = append(names, c.Text)
	}
	visual, err = videoingest.ApplyCaptionText(visual, names)
	if err != nil {
		t.Fatal(err)
	}
	visual.SceneProgram = program
	start := time.Now()
	receipt, err := videoingest.RenderHyperFrames(ctx, videoingest.HyperFrames{Executable: os.Getenv("AF_P0_NODE"), Entry: os.Getenv("AF_P0_HF")}, videoingest.FFmpegToolchain{}, visual, preview, filepath.Join(out, "project"))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("new render: source [%d,%d), %d frames, output %s, elapsed %s, migrated plan %s", a, z, frames, receipt.VideoSHA256, time.Since(start), migrated.SHA256)
}
