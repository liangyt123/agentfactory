package main

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"strings"
	"testing"
	"time"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestRiskFrameReviewUsesLocalAgentPull(t *testing.T) {
	root := t.TempDir()
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	var still bytes.Buffer
	if err := jpeg.Encode(&still, image.NewRGBA(image.Rect(0, 0, 10, 10)), nil); err != nil {
		t.Fatal(err)
	}
	img, err := store.Put(t.Context(), bytes.NewReader(still.Bytes()), "image/jpeg")
	if err != nil {
		t.Fatal(err)
	}
	p, err := newDecisionProvider("external", 4*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	p.agentPull = true
	if err := p.bind(root); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	screen := videoScreen{VideoSHA: strings.Repeat("c", 64),
		Risks:   []videoRisk{{StartMS: 0, EndMS: 100, Kind: "sampled_visual"}},
		Samples: []riskSample{{Risk: 0, Frame: 1, Image: img}}}
	screenRef, err := saveJSON(ctx, store, screen)
	if err != nil {
		t.Fatal(err)
	}
	c := make(chan error, 1)
	go func() {
		ref, err := reviewScreenSamples(ctx, store, p, videoingest.EditingPlan{FPS: 30}, screen, screenRef)
		if err == nil {
			_, err = artifact.ReadJSON[visualScreenReview](ctx, store, ref, maxArtifact)
		}
		c <- err
	}()
	var n nextDecision
	for stop := time.Now().Add(2 * time.Second); time.Now().Before(stop); time.Sleep(10 * time.Millisecond) {
		n, err = nextAgentPullDecision(root, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if n.Request != nil {
			break
		}
	}
	if n.Request == nil || n.Request.Purpose != "risk-frame-review" || len(n.Request.Attachments) != 1 ||
		n.Request.Attachments[0].SHA256 != img.SHA256 {
		t.Fatalf("local screen review did not expose bound evidence: %+v", n)
	}
	if err = runDecisionSubmit([]string{"-request", n.Path, "-request-sha256", n.RequestSHA, "-reviewer", "test"},
		strings.NewReader(`{"items":[{"risk":0,"sample_sha256":["`+img.SHA256+`"],"status":"uncertain","reason":"Test evidence only."}]}`)); err != nil {
		t.Fatal(err)
	}
	if err := <-c; err != nil {
		t.Fatal(err)
	}
}
