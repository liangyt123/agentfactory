package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestAttachReviewRejectsChangedScreenshot(t *testing.T) {
	dir := t.TempDir()
	report := `{"checks":[{"name":"models","status":"passed"},{"name":"interface","status":"passed"}],"visual_review":"pending","overall":"incomplete"}`
	if err := os.WriteFile(filepath.Join(dir, "report.json"), []byte(report), 0600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("original"))
	review := visualReview{Reviewer: "test"}
	for _, name := range screenNames() {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("original"), 0600); err != nil {
			t.Fatal(err)
		}
		review.Screens = append(review.Screens, visualScreen{Screenshot: name, SHA256: hex.EncodeToString(sum[:]), Verdict: "pass", Observation: "reviewed"})
	}
	path := filepath.Join(dir, "input.json")
	data, _ := json.Marshal(review)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "mobile-hud.png"), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := attachReview(dir, path); err == nil {
		t.Fatal("accepted stale visual review")
	}
	got, err := os.ReadFile(filepath.Join(dir, "report.json"))
	if err != nil || string(got) != report {
		t.Fatal("changed report after rejected review", err)
	}
}

func TestProductFindingRequiresReviewedEvidence(t *testing.T) {
	dir := t.TempDir()
	original := []byte("original")
	sum := sha256.Sum256(original)
	review := visualReview{Reviewer: "test"}
	for _, name := range screenNames() {
		if err := os.WriteFile(filepath.Join(dir, name), original, 0600); err != nil {
			t.Fatal(err)
		}
		review.Screens = append(review.Screens, visualScreen{Screenshot: name, SHA256: hex.EncodeToString(sum[:]), Verdict: "pass", Observation: "reviewed"})
	}
	review.ProductFindings = []productFinding{{Dimension: "map", Observation: "sparse", Evidence: []string{"unknown.png"}, PlayerImpact: "less direction", Recommendation: "add landmarks", Uncertainty: "limited view"}}
	data, err := json.Marshal(review)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "review.json")
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err = attachReview(dir, path); err == nil {
		t.Fatal("accepted an unreviewed screenshot as evidence")
	}
}

func TestUncertainVisualReviewStaysIncomplete(t *testing.T) {
	dir := t.TempDir()
	png := []byte("\x89PNG\r\n\x1a\nexample")
	sum := sha256.Sum256(png)
	report := runReport{Checks: []result{{Name: "static", Status: "passed"}, {Name: "models", Status: "passed"}, {Name: "interface", Status: "passed"}, {Name: "combat", Status: "passed"}, {Name: "experience", Status: "passed"}, {Name: "journey", Status: "passed"}}, VisualReview: "pending", CodeReview: "", Overall: "incomplete"}
	raw, _ := json.Marshal(report)
	if err := os.WriteFile(filepath.Join(dir, "report.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	review := visualReview{Reviewer: "test"}
	for i, name := range screenNames() {
		if err := os.WriteFile(filepath.Join(dir, name), png, 0600); err != nil {
			t.Fatal(err)
		}
		verdict := "pass"
		if i == 0 {
			verdict = "uncertain"
		}
		review.Screens = append(review.Screens, visualScreen{Screenshot: name, SHA256: hex.EncodeToString(sum[:]), Verdict: verdict, Observation: "requires further evidence"})
	}
	raw, _ = json.Marshal(review)
	input := filepath.Join(dir, "input.json")
	if err := os.WriteFile(input, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err := attachReview(dir, input); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "report.json"))
	if err != nil {
		t.Fatal(err)
	}
	var result runReport
	if err = json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	if result.VisualReview != "uncertain" || result.Overall != "incomplete" {
		t.Fatalf("unexpected status: %+v", result)
	}
}
