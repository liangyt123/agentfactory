package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

type resourceProposal struct {
	ID         int    `json:"id"`
	Mechanism  string `json:"mechanism"`
	Parameters struct {
		Detail int `json:"world_detail"`
		Packet int `json:"world_packet_milli"`
	} `json:"parameters"`
}

func resourceID(detail, packet int) int { return detail*10000 + packet }
func validResourceProposal(p resourceProposal) bool {
	return p.ID == resourceID(p.Parameters.Detail, p.Parameters.Packet) && p.ID != 1000 && p.Parameters.Detail >= 0 && p.Parameters.Detail <= 1 && p.Parameters.Packet >= 1000 && p.Parameters.Packet <= 1800 && p.Parameters.Packet%50 == 0 && (p.Mechanism == "depth_and_stack" || p.Mechanism == "persistent_anchor_layers")
}
func resourceWinner(pairs []mechanismPair, fit, regression evolutionObservation) int {
	best, score := 0, fit.Error+regression.Error
	for _, p := range pairs {
		total := p.Fit.Error + p.Regression.Error
		if mechanismSafe(p, fit, regression) && total < score {
			best, score = p.ID, total
		}
	}
	// Require at least 10% total diagnostic improvement before full rendering.
	if best == 0 || score*10 > 9*(fit.Error+regression.Error) {
		return 0
	}
	return best
}
func runResourceExpansion(ctx context.Context, out, prov, py string, fit, regression evolutionObservation, graph func(string, string, []int) ([]json.RawMessage, error)) (map[string]any, error) {
	if !fit.Passed || !regression.Passed {
		return nil, errors.New("invalid resource baseline")
	}
	raw, err := graph("resource_space", "", []int{0})
	if err != nil {
		return nil, err
	}
	var plan struct {
		Schema           string             `json:"schema"`
		Candidates       []resourceProposal `json:"candidates"`
		PromotionAllowed *bool              `json:"promotion_allowed"`
		FitBaselineSHA   string             `json:"fit_baseline_sha256"`
	}
	if len(raw) != 1 || json.Unmarshal(raw[0], &plan) != nil || plan.Schema != "director-resource-space/v1" || plan.PromotionAllowed == nil || *plan.PromotionAllowed || plan.FitBaselineSHA != fit.VideoSHA || len(plan.Candidates) < 1 || len(plan.Candidates) > 2 {
		return nil, errors.New("invalid evidence-derived space")
	}
	ids := make([]int, 0, len(plan.Candidates))
	var detail, particle int
	for _, candidate := range plan.Candidates {
		if !validResourceProposal(candidate) {
			return nil, errors.New("invalid typed research candidate")
		}
		switch candidate.Mechanism {
		case "depth_and_stack":
			if detail != 0 || candidate.Parameters.Detail != 1 || candidate.Parameters.Packet != 1000 {
				return nil, errors.New("invalid geometry proposal")
			}
			detail = candidate.ID
		case "persistent_anchor_layers":
			if particle != 0 || candidate.Parameters.Detail != 0 || candidate.Parameters.Packet <= 1000 {
				return nil, errors.New("invalid particle proposal")
			}
			particle = candidate.ID
		}
		ids = append(ids, candidate.ID)
	}
	var pairs []mechanismPair
	measure := func(ids []int) error {
		rows := make([]mechanismPair, len(ids))
		for _, role := range []string{"fit", "holdout"} {
			observations, e := graph("resource_probe", role, ids)
			if e != nil {
				return e
			}
			if len(observations) != len(ids) {
				return errors.New("incomplete resource experiments")
			}
			for i, v := range observations {
				var x evolutionObservation
				if json.Unmarshal(v, &x) != nil || x.Scale != ids[i] || x.Role != role || x.Error < 0 || x.PromotionAllowed == nil || *x.PromotionAllowed || !directorMonitorHash.MatchString(x.VideoSHA) || !directorContained(out, x.Path) {
					return errors.New("invalid resource probe")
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
	if err = measure(ids); err != nil {
		return nil, err
	}
	next := 0
	if detail != 0 && particle != 0 && len(pairs) == 2 && mechanismSafe(pairs[0], fit, regression) && mechanismSafe(pairs[1], fit, regression) {
		next = resourceID(1, particle)
	}
	if next != 0 {
		if err = measure([]int{next}); err != nil {
			return nil, err
		}
	}
	best := resourceWinner(pairs, fit, regression)
	report := map[string]any{"schema": "director-resource-evolution/v1", "space_sha256": evolutionDigest(raw[0]), "baseline_development": fit, "baseline_regression": regression, "pairs": pairs, "best_id": best, "combined_id": next, "promotion_allowed": false, "production_approved": false, "status": "retain_baseline", "limitations": []string{"Same-topic development and regression, not independent holdout.", "Motion and object checks are not artistic acceptance.", "Full render, if enabled, is a review candidate only."}}
	if best != 0 {
		exp, e := graph("resource_export", "", []int{best})
		if e != nil {
			return nil, e
		}
		if len(exp) != 1 {
			return nil, errors.New("missing resource export")
		}
		report["export"] = exp[0]
		report["status"] = "diagnostic_qualified_review_pending"
		var x struct {
			ProductionState    string `json:"production_state"`
			ProductionStateSHA string `json:"production_state_sha256"`
		}
		if json.Unmarshal(exp[0], &x) != nil {
			return nil, errors.New("invalid export")
		}
		if x.ProductionState != "" {
			if !directorContained(out, x.ProductionState) {
				return nil, errors.New("production state outside run")
			}
			stateBytes, e := os.ReadFile(x.ProductionState)
			if e != nil || evolutionDigest(stateBytes) != x.ProductionStateSHA {
				return nil, errors.New("production seed digest mismatch")
			}
			// Commit a qualified selection before producing. Full run is the existing
			// Director StepHarbor DAG, not a new renderer or an independent scheduler.
			if e = experimentWriteOrMatch(filepath.Join(out, "resource-qualified.json"), evolutionJSON(report)); e != nil {
				return nil, e
			}
			production, e := resourceFullProduction(ctx, out, prov, py, x.ProductionState)
			if e != nil {
				return nil, e
			}
			report["production"] = production
			report["status"] = directorString(production, "status")
		}
	}
	if err = experimentWriteOrMatch(filepath.Join(out, "resource-final.json"), evolutionJSON(report)); err != nil {
		return nil, err
	}
	return report, nil
}
func resourceFullProduction(ctx context.Context, out, prov, py, state string) (map[string]json.RawMessage, error) {
	dir := filepath.Join(out, "full-production")
	final := filepath.Join(dir, "state.json")
	if _, err := os.Stat(final); os.IsNotExist(err) {
		if _, e := os.Stat(dir); !os.IsNotExist(e) {
			return nil, errors.New("partial full production exists; recover completed Director stage before retry")
		}
		binary, e := os.Executable()
		if e != nil {
			return nil, e
		}
		cmd := exec.CommandContext(ctx, binary, "director-cycle", "-state", state, "-output", dir, "-provider", prov, "-python", py)
		cmd.Stderr = os.Stderr
		stdout, e := cmd.Output()
		if e != nil {
			return nil, fmt.Errorf("full candidate production: %w", e)
		}
		persisted, e := os.ReadFile(final)
		if e != nil || !bytes.Equal(bytes.TrimSpace(stdout), bytes.TrimSpace(persisted)) {
			return nil, errors.New("full production receipt mismatch")
		}
	}
	result, e := readDirectorState(final)
	if e != nil {
		return nil, e
	}
	status := directorString(result, "status")
	if (status != "auto_candidate_review_pending" && status != "auto_blocked") || string(result["promotion_allowed"]) != "false" || directorString(result, "output") != dir {
		return nil, errors.New("unexpected production state")
	}
	// Ensure final media and assessment still match the persisted receipt.
	for _, k := range []string{"video", "assessment", "technical", "plan"} {
		path := directorString(result, k)
		if !directorContained(dir, path) {
			return nil, errors.New("production artifact outside run")
		}
		b, e := os.ReadFile(path)
		if e != nil || evolutionDigest(b) != directorString(result, k+"_sha256") {
			return nil, fmt.Errorf("production %s changed", k)
		}
	}
	return result, nil
}
