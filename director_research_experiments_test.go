package main

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"
)

func TestDirectorExperimentProposal(t *testing.T) {
	allowed := map[string]bool{"gap": true}
	good := directorExperiment{GapID: "gap", Operation: "crop_fraction", Parameter: 100, Hypothesis: "full frame reveals target"}
	if err := validateDirectorExperiments(directorExperimentProposal{[]directorExperiment{good}}, allowed); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []directorExperiment{{GapID: "other", Operation: "crop_fraction", Parameter: 100, Hypothesis: "x"}, {GapID: "gap", Operation: "shell", Parameter: 1, Hypothesis: "x"}, {GapID: "gap", Operation: "crop_fraction", Parameter: 101, Hypothesis: "x"}, {GapID: "gap", Operation: "temporal_offset", Parameter: 0, Hypothesis: "x"}} {
		if validateDirectorExperiments(directorExperimentProposal{[]directorExperiment{bad}}, allowed) == nil {
			t.Fatal("bad proposal accepted", bad)
		}
	}
	if validateDirectorExperiments(directorExperimentProposal{[]directorExperiment{good, good}}, allowed) == nil {
		t.Fatal("duplicate admitted")
	}
	var p directorExperimentProposal
	if decodeDecision([]byte(`{"experiments":[{"gap_id":"gap","operation":"crop_fraction","parameter":100,"hypothesis":"x","command":"evil"}]}`), &p) == nil {
		t.Fatal("unknown field accepted")
	}
}

func TestDirectorExperimentRealParallelDAG(t *testing.T) {
	var active, peak, done atomic.Int32
	// Every probe must observe another concurrent probe before it can finish.
	// A serial scheduler fails rather than pretending parallelism was exercised.
	ready := make(chan struct{})
	var started atomic.Int32
	p, h := directorExperimentGraph(2, func(ctx context.Context, i int, raw json.RawMessage) (json.RawMessage, error) {
		n := active.Add(1)
		defer active.Add(-1)
		for old := peak.Load(); n > old && !peak.CompareAndSwap(old, n); old = peak.Load() {
		}
		if started.Add(1) == 2 {
			close(ready)
		}
		select {
		case <-ready:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		done.Add(1)
		return json.Marshal(map[string]any{"experiment": map[string]any{"gap_id": "gap"}, "observation": map[string]any{"status": "measured", "observation": "threshold_not_observed", "promotion_allowed": false}})
	})
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	out, _, err := executeBoundProductionParallel(ctx, p, "director", productionValues{"state": json.RawMessage(`{"test":true}`)}, h, 5*time.Second, 2)
	if err != nil {
		t.Fatal(err)
	}
	if peak.Load() != 2 || done.Load() != 2 {
		t.Fatal("parallel branch execution not observed", peak.Load(), done.Load())
	}
	var r struct {
		Observations     []json.RawMessage `json:"observations"`
		PromotionAllowed bool              `json:"promotion_allowed"`
	}
	if json.Unmarshal(out["experiment-join"]["report"], &r) != nil || len(r.Observations) != 2 || r.PromotionAllowed {
		t.Fatal("join incomplete")
	}
}

func TestDirectorExperimentObservationRejectsInvalidEvidence(t *testing.T) {
	s := map[string]json.RawMessage{}
	evidence := map[string]string{}
	for _, k := range []string{"assessment", "audit", "plan", "video", "technical", "research_requests", "diagnostics"} {
		evidence[k] = k
		directorSet(s, k+"_sha256", k)
	}
	b := directorExperiment{GapID: "gap", Operation: "temporal_offset", Parameter: 2, Hypothesis: "signal"}
	obs := map[string]any{"status": "measured", "sample_frame": 47, "target_keypoints": 20, "matches": 10, "inliers": 8, "threshold": 8, "observation": "threshold_observed", "evidence": evidence, "promotion_allowed": false}
	check := func() error { raw, _ := json.Marshal(obs); return checkDirectorExperimentObservation(raw, s, b, 45) }
	if e := check(); e != nil {
		t.Fatal(e)
	}
	obs["promotion_allowed"] = true
	if check() == nil {
		t.Fatal("promotion flag admitted")
	}
	obs["promotion_allowed"] = false
	obs["sample_frame"] = 45
	if check() == nil {
		t.Fatal("wrong frame admitted")
	}
	obs["sample_frame"] = 47
	obs["inliers"] = 4
	if check() == nil {
		t.Fatal("wrong classification admitted")
	}
	obs["inliers"] = 8
	evidence["video"] = "changed"
	if check() == nil {
		t.Fatal("wrong video identity admitted")
	}
}
