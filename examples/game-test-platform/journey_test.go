package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestJourneyRequiresEvidenceAndDetectsChanges(t *testing.T) {
	dir := t.TempDir()
	checks := map[string]string{"interface": "passed", "combat": "passed", "experience": "incomplete"}
	if err := os.WriteFile(filepath.Join(dir, "experience.json"), []byte(`{"schema":"shanhai-main-flow-experience/v1","findings":[{"id":"map-connectivity","status":"failed"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	journey, err := journeyArtifact(dir, checks)
	if err != nil {
		t.Fatal(err)
	}
	if journey.Stages[2].Status != "failed" || journey.Stages[4].Status != "incomplete" {
		t.Fatalf("missing and failed coverage: %+v", journey.Stages)
	}
	// A reviewer cannot turn unplayed stages into a pass, even with a valid hash.
	_, hash, err := loadJourney(dir)
	if err != nil {
		t.Fatal(err)
	}
	r := journeyReview{Reviewer: "tester", JourneySHA256: hash}
	for _, s := range journey.Stages {
		r.Stages = append(r.Stages, journeyAssessment{ID: s.ID, Verdict: "pass", Observation: "reviewed", PlayerImpact: "clear", Recommendation: "keep", Evidence: s.Evidence})
	}
	if _, err = assessJourney(dir, r); err == nil {
		t.Fatal("accepted missing or failed evidence as passing")
	}
	// A fully evidenced future run can be approved; this does not fabricate such
	// a run in the real adapter, which never creates the unvisited screenshots.
	for _, req := range journeyRequirements {
		for _, file := range req.files {
			if file == "experience.json" {
				continue
			}
			if err = os.WriteFile(filepath.Join(dir, file), []byte("evidence "+file), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err = os.WriteFile(filepath.Join(dir, "experience.json"), []byte(`{"schema":"shanhai-main-flow-experience/v1","findings":[{"id":"map-connectivity","status":"uncertain"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	journey, err = journeyArtifact(dir, checks)
	if err != nil {
		t.Fatal(err)
	}
	_, hash, err = loadJourney(dir)
	if err != nil {
		t.Fatal(err)
	}
	r.JourneySHA256 = hash
	r.Stages = nil
	for _, s := range journey.Stages {
		r.Stages = append(r.Stages, journeyAssessment{ID: s.ID, Verdict: "pass", Observation: "reviewed", PlayerImpact: "clear", Recommendation: "keep", Evidence: s.Evidence})
	}
	if status, err := assessJourney(dir, r); err != nil || status != "passed" {
		t.Fatalf("valid review: %s %v", status, err)
	}
	raw, _ := json.Marshal(r)
	if err = os.WriteFile(filepath.Join(dir, "journey-review.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	report := runReport{Checks: []result{{Name: "experience", Status: "passed"}, {Name: "journey", Status: "passed"}}}
	if err = os.WriteFile(filepath.Join(dir, "journey-reward.png"), []byte("modified"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = assessJourney(dir, r); err == nil {
		t.Fatal("accepted changed evidence")
	}
	revalidateJourney(dir, &report)
	if report.Checks[0].Status != "incomplete" || report.Checks[1].Status != "incomplete" {
		t.Fatalf("changed evidence left gate passing: %+v", report.Checks)
	}
}

func TestJourneyPartialReviewReusesOnlyMatchingEvidence(t *testing.T) {
	dir := t.TempDir()
	checks := map[string]string{"interface": "passed", "combat": "passed", "experience": "incomplete"}
	for _, req := range journeyRequirements {
		for _, name := range req.files {
			data := []byte("evidence " + name)
			if name == "experience.json" {
				data = []byte(`{"schema":"shanhai-main-flow-experience/v1","findings":[{"id":"map-connectivity","status":"uncertain"}]}`)
			}
			if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	journey, err := journeyArtifact(dir, checks)
	if err != nil {
		t.Fatal(err)
	}
	_, hash, err := loadJourney(dir)
	if err != nil {
		t.Fatal(err)
	}
	// loadCodeContext binds review writes to the captured diff.
	diff := []byte("diff")
	sum := sha256.Sum256(diff)
	meta, _ := json.Marshal(codeContext{DiffSHA256: hex.EncodeToString(sum[:])})
	for name, data := range map[string][]byte{"code-context.json": meta, "code-diff.patch": diff, "report.json": []byte(`{"checks":[{"name":"experience","status":"incomplete"},{"name":"journey","status":"incomplete"}],"visual_review":"pending","code_review":"pending","overall":"incomplete"}`)} {
		if err = os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	makeReview := func(s journeyStage) journeyAssessment {
		return journeyAssessment{ID: s.ID, Verdict: "pass", Observation: "inspected", PlayerImpact: "clear", Recommendation: "keep", Evidence: s.Evidence}
	}
	first := journeyReview{Reviewer: "first", JourneySHA256: hash, Stages: []journeyAssessment{makeReview(journey.Stages[0])}}
	if _, err = submitJourneyReview(dir, first); err != nil {
		t.Fatal(err)
	}
	second := journeyReview{Reviewer: "second", JourneySHA256: hash, Stages: []journeyAssessment{makeReview(journey.Stages[1])}}
	if _, err = submitJourneyReview(dir, second); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "journey-review.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got journeyReview
	if err = json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.Stages[0].Verdict != "pass" || got.Stages[0].ReviewedBy != "first" || got.Stages[1].ReviewedBy != "second" || got.Stages[2].Verdict != "uncertain" {
		t.Fatalf("incorrect incremental review: %+v", got.Stages)
	}
	previous := filepath.Join(t.TempDir(), "previous.json")
	if err = os.WriteFile(previous, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(filepath.Join(dir, "journey-review.json")); err != nil {
		t.Fatal(err)
	}
	if _, err = submitJourneyReview(dir, journeyReview{Reviewer: "third", JourneySHA256: hash}, previous); err != nil {
		t.Fatal(err)
	}
	reused, err := os.ReadFile(filepath.Join(dir, "journey-review.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(reused, &got); err != nil {
		t.Fatal(err)
	}
	if got.Stages[0].ReviewedBy != "first" || got.Stages[1].ReviewedBy != "second" {
		t.Fatalf("lost prior reviewer: %+v", got.Stages)
	}
	if err = os.WriteFile(filepath.Join(dir, "desktop-title.png"), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = submitJourneyReview(dir, second); err == nil {
		t.Fatal("reused a pass after evidence changed")
	}
}
