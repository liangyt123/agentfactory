package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCandidateSkillReplacesOnlyTheBoundPlanningPrefix(t *testing.T) {
	p, err := newDecisionProvider("external", 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err = p.bind(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	p.paragraphSkill = "Candidate guidance for explainable facts.\n"
	done := make(chan error, 1)
	dir := filepath.Join(p.root, "000001-paragraph-visual-plan")
	go func() {
		path := filepath.Join(dir, "request.json")
		raw, e := waitDecisionSubmitRequest(path)
		if e != nil {
			done <- e
			return
		}
		var q decisionRequest
		if e = decodeDecision(raw, &q); e != nil {
			done <- e
			return
		}
		expected := p.paragraphSkill + strings.TrimPrefix(paragraphDecisionPrompt(), paragraphPlanningSkill) + "{}"
		if !strings.HasPrefix(q.Prompt, expected) || strings.Contains(q.Prompt, paragraphPlanningSkill) {
			done <- fmt.Errorf("candidate missing or original Skill left in prompt")
			return
		}
		done <- runDecisionSubmit([]string{"-request", path, "-request-sha256", digest(raw), "-reviewer", "test"},
			strings.NewReader(`{"ok":true}`))
	}()
	_, err = decideJSON(context.Background(), p, "paragraph-visual-plan", paragraphDecisionPrompt()+"{}",
		func(v struct {
			OK bool `json:"ok"`
		}) error {
			if !v.OK {
				return fmt.Errorf("invalid decision")
			}
			return nil
		})
	if e := <-done; e != nil {
		t.Fatal(e)
	}
	if err != nil || !p.paragraphSkillAccepted.Load() {
		t.Fatalf("no validated candidate decision: %v", err)
	}
}
