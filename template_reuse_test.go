package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/finevisual"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestExactTemplateReuseRejectsStaleKeyAndEvidence(t *testing.T) {
	ctx := context.Background()
	storeRoot := t.TempDir()
	store, err := artifact.NewFilesystem(storeRoot, maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	put := func(text, mt string) artifact.Ref {
		r, e := store.Put(ctx, strings.NewReader(text), mt)
		if e != nil {
			t.Fatal(e)
		}
		return r
	}
	image := put("synthetic study still", "image/jpeg")
	sheet := put("synthetic contact sheet", "image/jpeg")
	audio := put("synthetic audio evidence", "audio/wav")
	sha := strings.Repeat("e", 64)
	count := 18
	p := templateReference{Rhythm: finevisual.Rhythm{SourceSHA: sha, Samples: 6}, Cuts: videoingest.HyperFramesMeasurement{SourceSHA256: sha, Observation: json.RawMessage(`{"ok":true}`)}, ShotFrames: 100, WikiStatus: "not_configured", Visual: &templateVisualStudy{SourceSHA: sha, ReviewProtocol: "template-finding-review/v1"}, Motion: &templateMotionStudy{SourceSHA: sha, AudioStatus: "reviewed", ReviewProtocol: "template-finding-review/v1"}}
	var covered []int
	for i := range count {
		p.Visual.Stills = append(p.Visual.Stills, templateStill{int64(i * 20), image})
		covered = append(covered, i)
	}
	p.Visual.Findings = []visualFinding{{Samples: covered, Observation: "Speaker remains visible", Transfer: "Preserve presenter presence", Status: "reviewed"}}
	proof := func(i int) templateFindingReview {
		return templateFindingReview{Round: 1, Finding: i, Status: "reviewed", DecisionID: "000007-template-review", RequestSHA256: strings.Repeat("1", 64), ResponseSHA256: strings.Repeat("2", 64), Reviewer: "test-host", ConclusionVerdict: "adequate", UncertaintyVerdict: "not_applicable", Reason: "Valid synthetic review receipt."}
	}
	p.Visual.ReviewHistory = []templateFindingReview{proof(0)}
	for i := range 6 {
		start := int64(i * 120)
		f := make([]int64, 16)
		for j := range f {
			f[j] = start + int64(j)*120/16
		}
		p.Motion.Clips = append(p.Motion.Clips, motionClip{StartFrame: start, EndFrame: start + 120, SampleFrames: f, FrameSheet: sheet, Audio: audio})
		p.Motion.Findings = append(p.Motion.Findings, motionFinding{Sample: i, Motion: "No measured change at these sampled times", Sound: "Speech remains audible", Status: "reviewed"})
		p.Motion.ReviewHistory = append(p.Motion.ReviewHistory, proof(i))
	}
	cache := t.TempDir()
	key := templateReuseContext{Template: sha, Revision: "test-revision", Agent: "agent-digest", Renderer: "renderer-digest", Route: "mcp/video", BridgeConfig: strings.Repeat("a", 64)}
	if err := saveReusableTemplate(ctx, store, cache, key, p); err != nil {
		t.Fatal(err)
	}
	hit, ok, err := loadReusableTemplate(ctx, store, cache, key)
	if err != nil || !ok || hit.WikiStatus != "" || len(hit.Motion.Clips) != 6 {
		t.Fatal("valid cache not hit or copied order state", ok, err)
	}
	altered := key
	altered.BridgeConfig = strings.Repeat("b", 64)
	for _, v := range []templateReuseContext{altered,
		{Template: sha, Revision: "changed", Agent: key.Agent, Renderer: key.Renderer, Route: key.Route, BridgeConfig: key.BridgeConfig},
		{Template: sha, Revision: key.Revision, Agent: key.Agent, Renderer: "different", Route: key.Route, BridgeConfig: key.BridgeConfig},
	} {
		if _, ok, err := loadReusableTemplate(ctx, store, cache, v); err != nil || ok {
			t.Fatal("cache key ignored dependency", err)
		}
	}
	if err := os.WriteFile(filepath.Join(storeRoot, audio.SHA256), []byte("tampered data"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := loadReusableTemplate(ctx, store, cache, key); err == nil || ok {
		t.Fatal("wrong evidence reused")
	}
}
