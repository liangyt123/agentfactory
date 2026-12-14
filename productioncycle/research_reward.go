package productioncycle

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
)

// ResearchRewardScale is chosen by the trusted task adapter before execution.
// It maps a task's native metric to the internal higher-is-better score;
// native rewards must remain archived separately for official reporting.
type ResearchRewardScale struct {
	Metric        string
	Min, Max      float64
	LowerIsBetter bool
}

// DecodeResearchReward reads the Harbor reward.json numeric mapping. The
// caller must authenticate the trial, task version, frozen score definition,
// completion and required audit; a reward file alone proves none of these.
func DecodeResearchReward(raw []byte, scale ResearchRewardScale) (int, error) {
	if len(raw) == 0 || len(raw) > 1<<20 || scale.Metric == "" || math.IsNaN(scale.Min) || math.IsNaN(scale.Max) || math.IsInf(scale.Min, 0) || math.IsInf(scale.Max, 0) || scale.Min >= scale.Max || math.IsInf(scale.Max-scale.Min, 0) {
		return 0, fmt.Errorf("invalid reward or scale")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		return 0, fmt.Errorf("expected reward mapping")
	}
	seen := map[string]bool{}
	var score float64
	for d.More() {
		k, err := d.Token()
		key, ok := k.(string)
		if err != nil || !ok || key == "" || seen[key] {
			return 0, fmt.Errorf("invalid or duplicate reward key")
		}
		seen[key] = true
		var v any
		if err := d.Decode(&v); err != nil {
			return 0, err
		}
		n, ok := v.(json.Number)
		if !ok {
			return 0, fmt.Errorf("non-numeric reward")
		}
		value, err := n.Float64()
		if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
			return 0, fmt.Errorf("invalid numeric reward")
		}
		if key == scale.Metric {
			score = value
		}
	}
	if tok, err := d.Token(); err != nil || tok != json.Delim('}') {
		return 0, fmt.Errorf("invalid reward mapping")
	}
	if _, err := d.Token(); err != io.EOF || !seen[scale.Metric] || score < scale.Min || score > scale.Max {
		return 0, fmt.Errorf("missing, trailing or out-of-range reward")
	}
	normalized := (score - scale.Min) / (scale.Max - scale.Min)
	if scale.LowerIsBetter {
		normalized = 1 - normalized
	}
	return int(math.Round(normalized * 1000000)), nil
}
