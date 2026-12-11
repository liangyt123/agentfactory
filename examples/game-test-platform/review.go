package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type visualScreen struct {
	ReviewedBy  string `json:"reviewed_by,omitempty"`
	Screenshot  string `json:"screenshot"`
	SHA256      string `json:"sha256"`
	Verdict     string `json:"verdict"`
	Observation string `json:"observation"`
}
type productFinding struct {
	Dimension      string   `json:"dimension"`
	Observation    string   `json:"observation"`
	Evidence       []string `json:"evidence"`
	PlayerImpact   string   `json:"player_impact"`
	Recommendation string   `json:"recommendation"`
	Uncertainty    string   `json:"uncertainty"`
}

const reviewPolicy = "game-visual-product-v1"

type visualReview struct {
	Policy          string           `json:"policy,omitempty"`
	ProductFindings []productFinding `json:"product_findings,omitempty"`
	Reviewer        string           `json:"reviewer"`
	Screens         []visualScreen   `json:"screens"`
}

var errReviewFailed = errors.New("visual review or automated checks require attention")

func attachReview(dir, reviewPath string) error {
	file, err := os.Open(reviewPath)
	if err != nil {
		return err
	}
	defer file.Close()
	dec := json.NewDecoder(io.LimitReader(file, 1<<20))
	dec.DisallowUnknownFields()
	var review visualReview
	if err = dec.Decode(&review); err != nil {
		return err
	}
	if err = dec.Decode(new(any)); err != io.EOF {
		return errors.New("review contains trailing data")
	}
	if strings.TrimSpace(review.Reviewer) == "" {
		return errors.New("reviewer is required")
	}
	required := map[string]bool{}
	for _, name := range screenNames() {
		required[name] = false
	}
	failed := false
	for _, screen := range review.Screens {
		seen, ok := required[screen.Screenshot]
		if !ok || seen {
			return fmt.Errorf("unexpected or duplicate screenshot %q", screen.Screenshot)
		}
		if strings.TrimSpace(screen.Observation) == "" || (screen.Verdict != "pass" && screen.Verdict != "fail" && screen.Verdict != "uncertain") {
			return fmt.Errorf("invalid review for %s", screen.Screenshot)
		}
		b, err := os.ReadFile(filepath.Join(dir, screen.Screenshot))
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		if screen.SHA256 != hex.EncodeToString(sum[:]) {
			return fmt.Errorf("screenshot hash mismatch: %s", screen.Screenshot)
		}
		required[screen.Screenshot] = true
		failed = failed || screen.Verdict != "pass"
	}
	for name, seen := range required {
		if !seen {
			return fmt.Errorf("missing screenshot review: %s", name)
		}
	}
	for _, finding := range review.ProductFindings {
		if strings.TrimSpace(finding.Dimension) == "" || strings.TrimSpace(finding.Observation) == "" || strings.TrimSpace(finding.PlayerImpact) == "" || strings.TrimSpace(finding.Recommendation) == "" || strings.TrimSpace(finding.Uncertainty) == "" || len(finding.Evidence) == 0 {
			return errors.New("product finding requires dimension, observation, evidence, player impact, recommendation and uncertainty")
		}
		for _, name := range finding.Evidence {
			if !required[name] {
				return fmt.Errorf("product finding references unknown screenshot: %s", name)
			}
		}
	}
	reportPath := filepath.Join(dir, "report.json")
	raw, err := os.ReadFile(reportPath)
	if err != nil {
		return err
	}
	var report runReport
	if err = json.Unmarshal(raw, &report); err != nil {
		return err
	}
	if len(report.Checks) == 0 {
		return errors.New("invalid check report")
	}
	for _, check := range report.Checks {
		if check.Status != "passed" {
			failed = true
		}
	}
	report.VisualReview = "reviewed"
	if failed {
		report.VisualReview = "failed"
	}
	report.Overall = "passed"
	if failed || report.CodeReview == "fail" {
		report.Overall = "failed"
	} else if report.CodeReview == "pending" || report.CodeReview == "uncertain" {
		report.Overall = "incomplete"
	}
	if report.CodeReview != "" && report.Overall == "passed" {
		meta, _, contextErr := loadCodeContext(dir)
		if contextErr != nil {
			return contextErr
		}
		if meta.DirtyTracked || meta.UntrackedSources {
			report.Overall = "incomplete"
		}
	}
	data, err := json.MarshalIndent(review, "", "  ")
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(dir, "visual-review.json"), append(data, '\n'), 0644); err != nil {
		return err
	}
	data, err = json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, ".report-*.json")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if _, err = temp.Write(append(data, '\n')); err != nil {
		temp.Close()
		return err
	}
	if err = temp.Close(); err != nil {
		return err
	}
	if err = os.Rename(tempPath, reportPath); err != nil {
		return err
	}
	if failed {
		return errReviewFailed
	}
	return nil
}
