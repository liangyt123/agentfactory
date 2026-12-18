package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestFullStoryPlaybackUsesRealLocalPullContract(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg unavailable")
	}
	folder := t.TempDir()
	path := filepath.Join(folder, "verified-test-candidate.mp4")
	fixture := exec.CommandContext(t.Context(), ff, "-nostdin", "-v", "error", "-f", "lavfi", "-i", "color=c=teal:s=144x256:r=30", "-f", "lavfi", "-i", "sine=frequency=300:sample_rate=48000", "-t", "2", "-c:v", "libx264", "-threads", "1", "-c:a", "aac", "-f", "mp4", path)
	if output, err := fixture.CombinedOutput(); err != nil {
		t.Fatalf("make fixture: %v %s", err, output)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	hash := digest(raw)
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	p, err := newDecisionProvider("external", 8*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	p.agentPull = true
	if err := p.bind(folder); err != nil {
		t.Fatal(err)
	}
	plan := videoingest.EditingPlan{FPS: 30, Frames: 60, Captions: []videoingest.EditingCaption{{StartFrame: 0, EndFrame: 30, Text: "first"}, {StartFrame: 30, EndFrame: 60, Text: "second"}}}
	editorial := paragraphVisualPlan{Beats: []paragraphVisualBeat{{FirstCue: 0, LastCue: 0}, {FirstCue: 1, LastCue: 1}}}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	type result struct {
		verdict storyPlaybackVerdict
		err     error
	}
	c := make(chan result, 1)
	go func() {
		v, e := reviewSpokenStory(ctx, store, p, plan, path, hash, false, &editorial)
		c <- result{v, e}
	}()
	var n nextDecision
	for stop := time.Now().Add(5 * time.Second); time.Now().Before(stop); time.Sleep(10 * time.Millisecond) {
		n, err = nextAgentPullDecision(folder, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if n.Request != nil {
			break
		}
		select {
		case reply := <-c:
			t.Fatalf("full-story predispatch failed: %v", reply.err)
		default:
		}
	}
	if n.Request == nil || n.Request.Purpose != "scene-visual-full-story" || len(n.Request.Attachments) != 1 {
		t.Fatalf("missing live pull request: %+v", n)
	}
	r := n.Request
	a := r.Attachments[0]
	if a.Type != "video/mp4" || !strings.Contains(a.Role, "[0,60)") || checkDecisionMedia(filepath.Dir(n.Path), r.Attachments) != nil {
		t.Fatalf("unbound full MP4: %+v", a)
	}
	contract := r.Context.DomainContract
	if contract == nil || validateDecisionSpecification(*contract) != nil || len(contract.RequiredInputFields) != 4 || !strings.Contains(r.Prompt, a.SHA256) || !strings.Contains(r.Prompt, hash) {
		t.Fatalf("actual pull packet lost validated constraints or hash identities: %+v", contract)
	}
	if err = runDecisionSubmit([]string{"-request", n.Path, "-request-sha256", n.RequestSHA, "-reviewer", "test-no-playback"},
		strings.NewReader(`{"access":"unavailable","status":"uncertain","played_clip_sha256":[],"reason":"Fixture reviewer did not play the attached movie."}`)); err != nil {
		t.Fatal(err)
	}
	reply := <-c
	if reply.err != nil || reply.verdict.Status != "uncertain" || reply.verdict.Receipt == nil {
		t.Fatalf("unavailable playback must store a blocking result, not fail transport or pass: %+v", reply)
	}
	items := unpassedSpokenStory([]videoingest.Scene{{StartFrame: 0, EndFrame: 60}}, reply.verdict)
	if len(items) != 1 || items[0].passed() || items[0].StoryStatus != "uncertain" || items[0].Story == nil {
		t.Fatalf("suppressed unresolved review: %+v", items)
	}
}
