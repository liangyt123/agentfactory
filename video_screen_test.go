package main

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/finevisual"
	"github.com/liangyt123/agentfactory/videoingest"
)

func TestVideoScreenSilenceAndSourceBinding(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg unavailable")
	}
	path := filepath.Join(t.TempDir(), "silent.mp4")
	cmd := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=size=64x64:rate=30:duration=2", "-f", "lavfi", "-i", "anullsrc=r=16000:cl=mono", "-t", "2", "-c:v", "mpeg4", "-c:a", "aac", path)
	if raw, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v %s", err, raw)
	}
	plan := videoingest.EditingPlan{FPS: 30, Frames: 60}
	visual := finevisual.Report{VideoSHA: "same", Observations: []finevisual.Observation{{Sample: finevisual.Sample{Frame: 30}, Issues: []string{"caption"}}}}
	rhythm := finevisual.Rhythm{SourceSHA: "same"}
	result, err := screenRenderedVideo(context.Background(), path, "same", plan, visual, rhythm)
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]bool{}
	for _, risk := range result.Risks {
		if risk.StartMS < 0 || risk.EndMS > 2000 || risk.EndMS <= risk.StartMS {
			t.Fatal(risk)
		}
		kinds[risk.Kind] = true
	}
	if !kinds["silence"] || !kinds["sampled_visual"] {
		t.Fatalf("missing observations: %+v", result.Risks)
	}
	if _, err = screenRenderedVideo(context.Background(), path, "other", plan, visual, rhythm); err == nil {
		t.Fatal("accepted mismatched video")
	}
}

func TestAudioWindowRiskSignals(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg unavailable")
	}
	path := filepath.Join(t.TempDir(), "levels.wav")
	cmd := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=16000:duration=3", "-af", "volume='if(lt(t,1),0.02,if(lt(t,2),1,20))':eval=frame", "-ac", "2", path)
	if raw, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, raw)
	}
	risks, err := audioWindowRisks(context.Background(), path, 3000)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, r := range risks {
		found[r.Kind] = true
	}
	if !found["clipping"] || !found["level_change"] {
		t.Fatalf("missing audio windows: %+v", risks)
	}
}

func TestCaptionAudioSkipFlagWasRemoved(t *testing.T) {
	cases := [][]string{
		{"-source", "source.mp4", "-model-dir", "model", "-output", "out", "-execute", "-cuts", "pauses", "-template", "ref.mp4", "-skip-caption-audio-review"},
		{"-source", "source.mp4", "-model-dir", "model", "-output", "out", "-execute", "-cuts", "autonomous", "-template", "ref.mp4", "-skip-caption-audio-review", "-caption-audit-only"},
	}
	for _, args := range cases {
		err := runVideoProduce(args)
		if err == nil || !strings.Contains(err.Error(), "flag provided but not defined: -skip-caption-audio-review") {
			t.Fatalf("args %v: %v", args, err)
		}
	}
}

func TestASRExecutionConfig(t *testing.T) {
	cases := []struct {
		name, device, compute, wantDevice, wantCompute string
		wantError                                      bool
	}{
		{name: "default CPU", wantDevice: "cpu", wantCompute: "int8"},
		{name: "CUDA default", device: "cuda", wantDevice: "cuda", wantCompute: "float16"},
		{name: "explicit CUDA compute", device: "cuda", compute: "int8_float16", wantDevice: "cuda", wantCompute: "int8_float16"},
		{name: "invalid device", device: "metal", wantError: true},
		{name: "invalid compute", device: "cpu", compute: "fast", wantError: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("AF_ASR_DEVICE", tc.device)
			t.Setenv("AF_ASR_COMPUTE_TYPE", tc.compute)
			device, compute, err := asrExecutionConfig()
			if (err != nil) != tc.wantError {
				t.Fatalf("device=%s compute=%s err=%v", device, compute, err)
			}
			if err == nil && (device != tc.wantDevice || compute != tc.wantCompute) {
				t.Fatalf("device=%s compute=%s, want %s/%s", device, compute, tc.wantDevice, tc.wantCompute)
			}
		})
	}
}
