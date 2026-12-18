package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLocalPullTerminalSkillHook(t *testing.T) {
	root := t.TempDir()
	p, err := newDecisionProvider("external", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	p.agentPull = true
	if err := p.bind(root); err != nil {
		t.Fatal(err)
	}
	r := testSkillFailureRun()
	writeRejectedSkillGate(t, root, "editorial-diagram-author", "diagram line too short")
	const original = "original Skill stays untouched"
	if err := videoSkillFailureHook(root, &r, original, errors.New("quality rejected")); err != nil {
		t.Fatal(err)
	}
	if err := saveVideoSkillBaseline(root, original); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	for i := 0; i < 2; i++ {
		if err := publishLocalSkillTriage(root, start.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := nextAgentPullDecision(root, start); err != nil || n.Status != "waiting" {
		t.Fatalf("triage appeared before the run ended: %+v %v", n, err)
	}
	r.Status, r.Failure = "incomplete", "quality rejected"
	if err := writeDecision(filepath.Join(root, "run.json"), r); err != nil {
		t.Fatal(err)
	}
	n, err := nextAgentPullDecision(root, start)
	if err != nil || n.Status != "ready" || n.Request.Purpose != localSkillTriagePurpose ||
		strings.Contains(n.Request.Prompt, "PRIVATE NARRATION") {
		t.Fatalf("expected bounded triage: %+v %v", n, err)
	}
	failure, err := localSkillFailure(root)
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"-request", n.Path, "-request-sha256", n.RequestSHA, "-reviewer", "local-test"}
	marshal := func(ev string) string {
		raw, err := json.Marshal(localSkillTriage{Cases: []localSkillTriageCase{{
			EvidenceSHA: ev, Route: "skill_candidate", Reason: "The recorded validation failure needs a measured example.",
		}}})
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	if err := runDecisionSubmit(args, strings.NewReader(marshal(strings.Repeat("1", 64)))); err == nil {
		t.Fatal("unbound result accepted")
	}
	for i := 0; i < 2; i++ {
		if err := runDecisionSubmit(args, strings.NewReader(marshal(failure.Cases[0].EvidenceSHA))); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := nextAgentPullDecision(root, start); err != nil || n.Status != "ended" || n.RunStatus != "incomplete" {
		t.Fatalf("triage altered the failed run status: %+v %v", n, err)
	}
	got, err := os.ReadFile(filepath.Join(root, videoSkillBaselineFile))
	if err != nil || string(got) != original {
		t.Fatal("triage replaced the baseline")
	}
}
