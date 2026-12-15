package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/liangyt123/agentfactory/finevisual"
	"github.com/liangyt123/agentfactory/unknown"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestLiveTemplateResearchLoop(t *testing.T) {
	template := os.Getenv("AF_LIVE_TEMPLATE")
	if template == "" {
		t.Skip("set AF_LIVE_TEMPLATE to run the live template loop with an external reviewer")
	}
	if !filepath.IsAbs(template) {
		t.Fatal("AF_LIVE_TEMPLATE must be an absolute path")
	}
	ctx := context.Background()
	root, err := os.MkdirTemp("", "agentfactory-template-live-")
	if err != nil {
		t.Fatal(err)
	}
	fmt.Println("TEMPLATE_LIVE_RUN_ROOT=" + root)
	p, err := newDecisionProvider("external", 3*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.bind(root); err != nil {
		t.Fatal(err)
	}
	store, err := artifact.NewFilesystem(filepath.Join(root, "artifacts"), 64<<20)
	if err != nil {
		t.Fatal(err)
	}
	source, err := videoingest.RoughCutSource(ctx, template, videoingest.FFmpegToolchain{})
	if err != nil {
		t.Fatal(err)
	}
	visual, err := studyTemplateVisual(ctx, store, p, template, source.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	motion, err := studyTemplateMotion(ctx, store, p, template, source.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	profile := templateReference{Rhythm: finevisual.Rhythm{SourceSHA: source.SHA256, Samples: 4},
		Cuts:   videoingest.HyperFramesMeasurement{SourceSHA256: source.SHA256, Observation: json.RawMessage(`{"ok":true}`)},
		Visual: visual, Motion: motion}
	profile.Evidence, err = registerTemplateEvidence(ctx, store, profile)
	if err != nil {
		t.Fatal(err)
	}
	profile.KnowledgeFacts, err = registerTemplateKnowledgeFacts(ctx, store, profile, nil)
	if err != nil {
		t.Fatal(err)
	}
	profile.Unknowns, err = registerTemplateUnknowns(ctx, store, profile, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateTemplateEvidenceRefs(ctx, store, source.SHA256, profile.Evidence); err != nil {
		t.Fatal(err)
	}
	if err := validateTemplateUnknownRefs(ctx, store, source.SHA256, profile.Evidence, profile.KnowledgeFacts, profile.Unknowns); err != nil {
		t.Fatal(err)
	}
	open := 0
	for _, ref := range profile.Unknowns {
		gap, err := unknown.Load(ctx, store, ref)
		if err != nil {
			t.Fatal(err)
		}
		if gap.Status == unknown.StatusOpen {
			open++
		}
	}
	fmt.Printf("TEMPLATE_LIVE_RESULT sha256=%s visual_findings=%d visual_rounds=%d motion_findings=%d motion_rounds=%d evidence=%d candidate_facts=%d unknowns=%d open_unknowns=%d audio_status=%s\n",
		source.SHA256, len(visual.Findings), len(visual.ReviewHistory), len(motion.Findings), len(motion.ReviewHistory),
		len(profile.Evidence), len(profile.KnowledgeFacts), len(profile.Unknowns), open, motion.AudioStatus)
	if len(profile.Visual.Findings) == 0 || len(profile.Motion.Findings) != 6 || open == 0 {
		t.Fatal("template research loop returned incomplete evidence")
	}
}
