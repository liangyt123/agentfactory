package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestPrivateCheckpointPinsContentAndNeverEmitsRelease(t *testing.T) {
	root := t.TempDir()
	c := privateCandidatePlan{Schema: "agentfactory.private-candidate-plan/v1", Source: strings.Repeat("a", 64)}
	pin, err := savePrivateCandidatePlan(root, c)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := readPrivateCandidatePlan(root, pin); err != nil {
		t.Fatal(err)
	}
	if _, err := readPrivateCandidatePlan(root, strings.Repeat("b", 64)); err == nil {
		t.Fatal("accepted changed checkpoint")
	}
	if _, err := newPrivateCandidatePlan(t.Context(), artifact.Ref{}, localVideoRun{}, nil); err == nil {
		t.Fatal("accepted unverified source, captions, and asset handoff")
	}
	r := privateCandidateRender{Schema: "agentfactory.private-candidate-render/v1", PlanSHA: pin, VideoSHA: strings.Repeat("c", 64), Frames: 1809}
	if err := writeDecision(filepath.Join(root, privateCandidateRenderFile), r); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := emitPrivateCandidate(&out, r, root); err != nil {
		t.Fatal(err)
	}
	var envelope map[string]any
	if err := json.Unmarshal(out.Bytes(), &envelope); err != nil || envelope["release_receipt"] != false || envelope["final"] != nil ||
		envelope["status"] != "private_candidate_not_for_delivery" || filepath.Base(envelope["candidate"].(string)) != privateCandidateMediaFile {
		t.Fatalf("private result masquerades as a release: %s", &out)
	}
	if _, err := os.Stat(filepath.Join(root, "final.mp4")); !os.IsNotExist(err) {
		t.Fatal("private result created a public final")
	}
}

func TestVerifiedPrivateProjectNeverWaitsForUnplannedHumanChoices(t *testing.T) {
	root := t.TempDir()
	p, err := newDecisionProvider("external", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	p.noNewDecisions = true
	if err := p.bind(root); err != nil {
		t.Fatal(err)
	}
	_, err = externalDecision(t.Context(), p, "scene-visual-plan", "needs exact placement", func(_ string) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "scene-visual-plan; no manual handoff") {
		t.Fatalf("unexpected unresolved-scene decision result: %v", err)
	}
	files, err := os.ReadDir(filepath.Join(root, "decisions"))
	if err != nil || len(files) != 0 {
		t.Fatalf("unplanned provider created a manual pending request: %v", err)
	}
}

func TestPrivateCandidateRecoveryDoesNotSwitchSourceOrScope(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	state := privateCandidateStart{Schema: "agentfactory.private-candidate-start/v1", Source: strings.Repeat("a", 64), Pin: strings.Repeat("b", 64), Selection: "example@v1"}
	if resumed, err := rememberPrivateCandidateStart(src, "", state); resumed || err != nil {
		t.Fatalf("initial private scope error: %v", err)
	}
	if resumed, err := rememberPrivateCandidateStart(dst, src, state); !resumed || err != nil {
		t.Fatalf("exact scope not resumed: %v", err)
	}
	state.Selection = "another@v1"
	if resumed, err := rememberPrivateCandidateStart(t.TempDir(), src, state); resumed || err == nil {
		t.Fatal("different template incorrectly reused private journal")
	}
}

func TestPrivateOutputArchiveUsesRealMP4AndDeniesTampering(t *testing.T) {
	path := filepath.Join(t.TempDir(), "source.mp4")
	cmd := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=144x256:r=30",
		"-f", "lavfi", "-i", "sine=frequency=360:sample_rate=48000", "-t", "2", "-threads", "1", "-c:v", "libx264", "-c:a", "aac", path)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("encode complete synthetic test source: %v %s", err, b)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	r := privateCandidateRender{Schema: "agentfactory.private-candidate-render/v1", PlanSHA: strings.Repeat("a", 64), VideoSHA: digest(b), Frames: 60}
	var before string
	for range 2 {
		root := t.TempDir()
		if err := archivePrivateCandidateMedia(t.Context(), root, path, r); err != nil {
			t.Fatal(err)
		}
		candidate := filepath.Join(root, privateCandidateMediaFile)
		if err := checkMediaDigest(candidate, r.VideoSHA); err != nil {
			t.Fatal(err)
		}
		raw, err := readVideoResumeFile(filepath.Join(root, privateCandidateRenderFile))
		if err != nil || before != "" && before != digest(raw) {
			t.Fatal("restored output changed the original structural evidence")
		}
		before, path = digest(raw), candidate
		if _, err := os.Stat(filepath.Join(root, "final.mp4")); !os.IsNotExist(err) {
			t.Fatal("private archive wrote a formal filename")
		}
	}
	r.Frames--
	if err := archivePrivateCandidateMedia(t.Context(), t.TempDir(), path, r); err == nil {
		t.Fatal("private archive adopted a partial frame clock")
	}
}
