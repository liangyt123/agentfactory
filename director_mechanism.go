package main

import (
	"encoding/json"
	"errors"
	"path/filepath"
)

// The original holdout has already been observed by the camera research loop.
// Treat both scenes as development/regression evidence, not new holdouts.
type mechanismPair struct {
	ID         int                  `json:"id"`
	Fit        evolutionObservation `json:"development"`
	Regression evolutionObservation `json:"regression"`
}

func mechanismSafe(p mechanismPair, fit, regression evolutionObservation) bool {
	return fit.Passed && regression.Passed && p.Fit.Passed && p.Regression.Passed && p.Fit.Error <= fit.Error && p.Regression.Error <= regression.Error && (p.Fit.Error < fit.Error || p.Regression.Error < regression.Error)
}

// Branches 1 and 2 isolate geometry detail and packet motion respectively.
// A second round follows their measured interaction: combine only if both
// individually pass, otherwise try a lower packet rate with safe geometry.
func mechanismNext(a, b mechanismPair, fit, regression evolutionObservation) int {
	ga, gb := mechanismSafe(a, fit, regression), mechanismSafe(b, fit, regression)
	if ga && gb {
		return 3
	}
	if ga {
		return 5
	}
	return 4
}

func runMechanismExpansion(out string, fit, regression evolutionObservation, previous []byte, graph func(string, string, []int) ([]json.RawMessage, error)) error {
	if !fit.Passed || !regression.Passed {
		return errors.New("mechanism expansion requires valid baseline probes")
	}
	var pairs []mechanismPair
	measure := func(ids []int) error {
		rows := make([]mechanismPair, len(ids))
		for _, role := range []string{"fit", "holdout"} {
			raw, err := graph("mechanism_probe", role, ids)
			if err != nil {
				return err
			}
			if len(raw) != len(ids) {
				return errors.New("incomplete mechanism probe")
			}
			for i, b := range raw {
				var x evolutionObservation
				if json.Unmarshal(b, &x) != nil || x.Scale != ids[i] || x.Role != role || x.Error < 0 || x.PromotionAllowed == nil || *x.PromotionAllowed || !directorMonitorHash.MatchString(x.VideoSHA) || !directorContained(out, x.Path) {
					return errors.New("invalid mechanism receipt")
				}
				rows[i].ID = ids[i]
				if role == "fit" {
					rows[i].Fit = x
				} else {
					rows[i].Regression = x
				}
			}
		}
		pairs = append(pairs, rows...)
		return nil
	}
	if err := measure([]int{1, 2}); err != nil {
		return err
	}
	next := mechanismNext(pairs[0], pairs[1], fit, regression)
	checkpoint := map[string]any{"schema": "director-mechanism-expansion/v1", "camera_report_sha256": evolutionDigest(previous), "pairs": pairs, "next_id": next, "promotion_allowed": false}
	if err := experimentWriteOrMatch(filepath.Join(out, "mechanism-round-01.json"), evolutionJSON(checkpoint)); err != nil {
		return err
	}
	if err := measure([]int{next}); err != nil {
		return err
	}
	best := 0
	score := fit.Error + regression.Error
	for _, p := range pairs {
		if mechanismSafe(p, fit, regression) && p.Fit.Error+p.Regression.Error < score {
			best = p.ID
			score = p.Fit.Error + p.Regression.Error
		}
	}
	status := "retain_baseline"
	if best != 0 {
		status = "mechanism_candidate_research_pending"
	}
	result := map[string]any{"schema": "director-mechanism-expansion/v1", "camera_report_sha256": evolutionDigest(previous), "baseline_development": fit, "baseline_regression": regression, "pairs": pairs, "next_id": next, "best_id": best, "status": status, "stop_reason": "mechanism_round_budget_exhausted", "promotion_allowed": false, "production_approved": false, "limitations": []string{"Two previously inspected same-topic scenes, neither is a fresh independent holdout.", "Motion diagnostic and object visibility only; artistic quality is not certified.", "Registered geometry and packet mechanisms only; no arbitrary code generation."}}
	if err := experimentWriteOrMatch(filepath.Join(out, "mechanism-final.json"), evolutionJSON(result)); err != nil {
		return err
	}
	return nil
}
