package productioncycle

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

// DevelopmentFailures deliberately excludes all holdout results. An actual
// failing receipt is evidence for a future improvement, not admission.
type DevelopmentFailure struct {
	Case    string       `json:"case"`
	Receipt artifact.Ref `json:"receipt"`
}

func DevelopmentFailures(report Report) ([]DevelopmentFailure, error) {
	if report.SchemaVersion != "agentfactory.production-cycle/v1" || len(report.Attempts) > MaxRepairs+1 ||
		report.Development.Validate() != nil || report.Holdout.Validate() != nil || report.Development == report.Holdout {
		return nil, errors.New("invalid development experience report")
	}
	out := []DevelopmentFailure{}
	for _, v := range report.Attempts {
		if v.Suite != report.Development || v.Receipt.Validate() != nil || v.Candidate.Validate() != nil || len(v.Cases) == 0 || len(v.Cases) > 256 {
			return nil, errors.New("invalid development experience attempt")
		}
		seen := map[string]bool{}
		for _, c := range v.Cases {
			if c.ID == "" || len(c.ID) > 128 || seen[c.ID] {
				return nil, errors.New("invalid development case")
			}
			seen[c.ID] = true
			if !c.Passed {
				out = append(out, DevelopmentFailure{Case: c.ID, Receipt: v.Receipt})
			}
		}
	}
	return out, nil
}

// RecallDevelopmentFailures dereferences immutable prior cycle reports from
// the operator's artifact store. The domain owns compatibility and evidence
// replay; this helper never imports a skill or uses a holdout to optimize.
func RecallDevelopmentFailures(ctx context.Context, store artifact.Store, refs []artifact.Ref, maxBytes int64) ([]DevelopmentFailure, error) {
	if len(refs) > 16 {
		return nil, errors.New("experience recall budget exceeded")
	}
	seen := map[string]bool{}
	out := []DevelopmentFailure{}
	for _, ref := range refs {
		if seen[ref.SHA256] {
			return nil, errors.New("duplicate prior cycle report")
		}
		seen[ref.SHA256] = true
		report, err := artifact.ReadJSON[Report](ctx, store, ref, maxBytes)
		if err != nil {
			return nil, err
		}
		failures, err := DevelopmentFailures(report)
		if err != nil {
			return nil, fmt.Errorf("development report %s: %w", ref.SHA256, err)
		}
		out = append(out, failures...)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Case < out[j].Case })
	return out, nil
}
