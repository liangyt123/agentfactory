package main

import (
	"encoding/json"
	"errors"
	"github.com/liangyt123/agentfactory/internal/videoproduction"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/finevisual"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestVideoSkillFailureHookMakesOneDurableObligationPerFailedRun(t *testing.T) {
	for _, tc := range []struct{ name, purpose, failure, expectation string }{
		{"08", "editorial-diagram-author", "cue 9 has no unique verified audible span with adequate hold", "spoken_anchor_rejected"},
		{"09", "editorial-diagram-author", "diagram line too short", "diagram_geometry_rejected"},
		{"10", "editorial-diagram-review", "continuity rejected after review", "independent_diagram_review_rejected"},
		{"11", "", "", "rhythm_gate_rejected"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			run := testSkillFailureRun()
			if tc.purpose != "" {
				writeRejectedSkillGate(t, root, tc.purpose, tc.failure)
			} else {
				run.Stage = "template_finecut_cycle"
				sha := strings.Repeat("2", 64)
				if err := writeDecision(filepath.Join(root, "candidate-"+sha+".json"), map[string]any{
					"schema": "agentfactory.template-candidate-checkpoint/v1",
					"plan":   run.TemplateRule, "render": artifact.Ref{SHA256: sha, Size: 22, MediaType: "application/json"},
					"video_sha256": strings.Repeat("3", 64), "rhythm_passed": false, "visual_passed": true,
					"status": "candidate_not_editorially_verified",
				}); err != nil {
					t.Fatal(err)
				}
			}
			failure := errors.New("original gate failure")
			for i := 0; i < 2; i++ {
				if err := videoSkillFailureHook(root, &run, "original skill", failure); err != nil {
					t.Fatal(err)
				}
			}
			raw, err := readDecision(filepath.Join(root, videoSkillFailureFile))
			var got videoSkillFailure
			if err != nil || decodeDecision(raw, &got) != nil || got.Skill != digest([]byte("original skill")) ||
				run.SkillFeedbackStatus != "optimization_pending" || len(got.Cases) != 1 ||
				got.Cases[0].Observation != tc.expectation || strings.Contains(string(raw), "PRIVATE NARRATION") {
				t.Fatalf("bad task or privacy boundary: %+v %s %v", got, raw, err)
			}
			if err := videoSkillFailureHook(root, &run, "different skill", failure); err == nil {
				t.Fatal("same task was overwritten with a different Skill")
			}
		})
	}
}

func TestVideoSkillFailureHookDistinguishesSuccessPendingAndTamperedEvidence(t *testing.T) {
	root := t.TempDir()
	run := testSkillFailureRun()
	if err := videoSkillFailureHook(root, &run, "baseline", errors.New("provider timed out")); err != nil || run.SkillFeedbackStatus != "" {
		t.Fatalf("no adjudicated failure to train on: %v", err)
	}
	dir := writeRejectedSkillGate(t, root, "editorial-diagram-author", "diagram line too short")
	if err := videoSkillFailureHook(root, &run, "baseline", nil); err != nil || run.SkillFeedbackStatus != "" {
		t.Fatalf("successful order unexpectedly activated quality optimization: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "response.json"), []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := videoSkillFailureHook(root, &run, "baseline", errors.New("quality failed")); err == nil {
		t.Fatal("optimizer accepted tampered evidence")
	}
}

func testSkillFailureRun() localVideoRun {
	return localVideoRun{State: videoproduction.State{Stage: "template_scene_planning", SourceSHA256: strings.Repeat("a", 64)},
		TemplateRule: &artifact.Ref{SHA256: strings.Repeat("b", 64), Size: 30, MediaType: "application/json"}}
}

func writeRejectedSkillGate(t *testing.T, root, purpose, feedback string) string {
	t.Helper()
	dir := filepath.Join(root, "decisions", "000001-"+purpose)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	request, _ := json.Marshal(decisionRequest{Schema: "agentfactory.external-decision-request/v1", ID: filepath.Base(dir),
		Purpose: purpose, Prompt: "PRIVATE NARRATION"})
	response, _ := json.Marshal(decisionResponse{Schema: "agentfactory.external-decision-response/v1",
		RequestSHA256: digest(request), Reviewer: "test", Result: json.RawMessage(`{}`)})
	for p, data := range map[string][]byte{"request.json": request, "response.json": response} {
		if err := os.WriteFile(filepath.Join(dir, p), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := writeDecision(filepath.Join(dir, "rejected.json"), map[string]string{
		"request_sha256": digest(request), "response_sha256": digest(response),
		"reviewer": "test", "validation_feedback": feedback,
	}); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestVideoSkillFailedOrderCannotResumeButInterruptionCan(t *testing.T) {
	root := t.TempDir()
	if err := blockVideoSkillRetry(root); err != nil {
		t.Fatalf("normal pre-result interruption must remain resumable: %v", err)
	}
	writeRejectedSkillGate(t, root, "editorial-diagram-author", "diagram line too short")
	run := testSkillFailureRun()
	if err := videoSkillFailureHook(root, &run, "original skill", errors.New("quality rejection")); err != nil {
		t.Fatal(err)
	}
	if _, err := selectVideoResume(root, filepath.Join(t.TempDir(), "next")); err == nil || !strings.Contains(err.Error(), "unresolved Skill optimization") {
		t.Fatalf("resume did not block rejected Skill: %v", err)
	}
	blocked := t.TempDir()
	if err := writeLocalVideoJSON(filepath.Join(blocked, "run.json"), localVideoRun{SkillFeedbackStatus: "optimization_evidence_blocked"}); err != nil {
		t.Fatal(err)
	}
	if err := blockVideoSkillRetry(blocked); err == nil {
		t.Fatal("missing optimization evidence allowed a transparent retry")
	}
}

func TestDiagnosticCadenceDoesNotCreateSkillObligationButIndependentRejectionDoes(t *testing.T) {
	root := t.TempDir()
	run := testSkillFailureRun()
	run.Stage = "template_finecut_cycle"
	sha, video := strings.Repeat("2", 64), strings.Repeat("3", 64)
	render := artifact.Ref{SHA256: sha, Size: 22, MediaType: "application/json"}
	receipt := artifact.Ref{SHA256: strings.Repeat("4", 64), Size: 30, MediaType: "application/json"}
	inBand, pixelsOK := false, true
	if err := writeDecision(filepath.Join(root, "candidate-"+sha+".json"), templateCandidateQualityCheckpoint{
		Schema: "agentfactory.template-candidate-checkpoint/v1", Plan: *run.TemplateRule, Render: render, Video: video,
		Rhythm: &inBand, Evidence: &finevisual.Rhythm{SourceSHA: video, Samples: 100, LowPermille: 422}, Cadence: cadenceDiagnostic,
		Visual: &pixelsOK, Status: "candidate_not_editorially_verified",
	}); err != nil {
		t.Fatal(err)
	}
	if err := videoSkillFailureHook(root, &run, "exact skill", errors.New("review temporarily unavailable")); err != nil || run.SkillFeedbackStatus != "" {
		t.Fatalf("cadence mismatch alone created a Skill or retry blocker: %+v, %v", run, err)
	}
	v := cadencePassSceneFixture()
	v.Motion = "uncertain"
	if adjudicatedEditorialRejection([]sceneVisualVerdict{v}) {
		t.Fatal("missing inter-frame evidence isn't observed motion rejection")
	}
	v.Composition = "repair"
	if !adjudicatedEditorialRejection([]sceneVisualVerdict{v}) {
		t.Fatal("observed independent composition failure must remain actionable")
	}
	if err := writeTemplateEditorialRejection(root, "development", *run.TemplateRule, render, video, receipt); err != nil {
		t.Fatal(err)
	}
	if err := videoSkillFailureHook(root, &run, "exact skill", errors.New("review rejected composition")); err != nil {
		t.Fatal(err)
	}
	raw, err := readDecision(filepath.Join(root, videoSkillFailureFile))
	var got videoSkillFailure
	if err != nil || decodeDecision(raw, &got) != nil || len(got.Cases) != 1 || got.Cases[0].Observation != "independent_editorial_rejected" || run.SkillFeedbackStatus != "optimization_pending" {
		t.Fatalf("actual editorial failure disappeared from durable feedback: %+v %v", got, err)
	}
}
