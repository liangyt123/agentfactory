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
	uncertain := false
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
		failed = failed || screen.Verdict == "fail"
		uncertain = uncertain || screen.Verdict == "uncertain"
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
	if report.Overall == "passed" {
		report.VisualReview = "pending"
		report.Overall = "incomplete"
		if err = writeRunReport(dir, report); err != nil {
			return err
		}
	}
	report.VisualReview = "reviewed"
	if failed {
		report.VisualReview = "failed"
	} else if uncertain {
		report.VisualReview = "uncertain"
	}
	dirty := false
	if report.CodeReview != "" {
		meta, _, contextErr := loadCodeContext(dir)
		if contextErr != nil {
			return contextErr
		}
		dirty = meta.DirtyTracked || meta.UntrackedSources
	}
	revalidateJourney(dir, &report)
	report.Overall = overallStatus(report, dirty)
	data, err := json.MarshalIndent(review, "", "  ")
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(dir, "visual-review.json"), append(data, '\n'), 0644); err != nil {
		return err
	}
	if err = writeRunReport(dir, report); err != nil {
		return err
	}
	if report.Overall == "failed" {
		return errReviewFailed
	}
	return nil
}

// Old reports used "reviewed" for both passing and failing visual reviews.
// Recheck the stored, hash-bound evidence before allowing a passing gate.
func validatedVisualStatus(dir string) string {
	raw, err := os.ReadFile(filepath.Join(dir, "visual-review.json"))
	if err != nil || len(raw) > 1<<20 {
		return "pending"
	}
	var review visualReview
	if json.Unmarshal(raw, &review) != nil || strings.TrimSpace(review.Reviewer) == "" {
		return "pending"
	}
	required := make(map[string]bool)
	for _, name := range screenNames() {
		required[name] = false
	}
	failed, uncertain := false, false
	for _, item := range review.Screens {
		seen, ok := required[item.Screenshot]
		if !ok || seen || strings.TrimSpace(item.Observation) == "" {
			return "pending"
		}
		_, hash, err := screenshot(dir, item.Screenshot)
		if err != nil || hash != item.SHA256 {
			return "pending"
		}
		switch item.Verdict {
		case "pass":
		case "fail":
			failed = true
		case "uncertain":
			uncertain = true
		default:
			return "pending"
		}
		required[item.Screenshot] = true
	}
	for _, seen := range required {
		if !seen {
			return "pending"
		}
	}
	if failed {
		return "failed"
	}
	if uncertain {
		return "uncertain"
	}
	return "reviewed"
}
