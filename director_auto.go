package main

import (
	"encoding/json"
	"errors"
	"fmt"
)

// Only StepHarbor schedules stages. The provider returns a typed next state;
// a terminal decision makes remaining bounded nodes no-ops. Checkpoints are
// resumable from the exact next phase, without replaying successful stages.
func directorAutoStages(s map[string]json.RawMessage) ([]string, error) {
	var round, budget int
	if json.Unmarshal(s["round"], &round) != nil || json.Unmarshal(s["max_rounds"], &budget) != nil || round < 1 || budget < round || budget > 3 {
		return nil, errors.New("automatic director requires round and max_rounds in 1..3")
	}
	status := directorString(s, "status")
	// A terminal assessment checkpoint can be resumed for research export only.
	if status == "auto_candidate_review_pending" || status == "auto_blocked" {
		if directorString(s, "assessment") == "" {
			return nil, errors.New("terminal checkpoint missing assessment")
		}
		return []string{fmt.Sprintf("auto-gaps-%d", round), fmt.Sprintf("auto-experiment-%d", round)}, nil
	}
	phases := []string{"research", "compose", "render", "assess", "repair"}
	start := -1
	for i, phase := range phases {
		if status == "auto_"+phase+"_pending" {
			start = i
		}
	}
	if start < 0 || (round > 1 && start < 2) {
		return nil, errors.New("invalid automatic director checkpoint")
	}
	var stages []string
	if start == 4 {
		if round == budget {
			return nil, errors.New("repair exceeds budget")
		}
		stages = append(stages, fmt.Sprintf("auto-gaps-%d", round), fmt.Sprintf("auto-experiment-%d", round))
	}
	for r := round; r <= budget; r++ {
		for i, phase := range phases {
			if r == round && i < start || r > round && i < 2 || r == budget && phase == "repair" {
				continue
			}
			stages = append(stages, fmt.Sprintf("auto-%s-%d", phase, r))
			if phase == "assess" {
				stages = append(stages, fmt.Sprintf("auto-gaps-%d", r), fmt.Sprintf("auto-experiment-%d", r))
			}
		}
	}
	if len(stages) == 0 {
		return nil, errors.New("empty automatic director workflow")
	}
	return stages, nil
}
