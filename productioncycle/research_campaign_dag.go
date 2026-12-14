package productioncycle

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/liangyt123/agentfactory/internal/dagwait"
	"github.com/liangyt123/stepharbor"
	"github.com/liangyt123/stepharbor/plugins/codec/record"
	"github.com/liangyt123/stepharbor/plugins/storage/memory"
	"github.com/liangyt123/stepharbor/plugins/workflow"
	"github.com/liangyt123/stepharbor/src/dag"
	"github.com/liangyt123/stepharbor/src/worker"
)

// RunResearchCampaign executes a bounded Tier-1 campaign using StepHarbor.
// root must not exist. A failed/ambiguous campaign is not resumed or replayed;
// its private receipts and debits are retained for operator reconciliation.
func RunResearchCampaign(ctx context.Context, root string, spec ResearchCampaignSpec, adapter ResearchCampaignAdapter) (ResearchCampaignReport, error) {
	state := ResearchCampaignReport{Status: "prepared"}
	budgetSpec, err := spec.budget()
	if err != nil {
		return state, err
	}
	if root == "" || adapter == nil || !time.Now().Before(spec.Deadline) {
		return state, fmt.Errorf("invalid campaign execution")
	}
	// Detach slice backing arrays from caller-owned configuration.
	spec.Suites.Source = append([]ResearchTrialSpec(nil), spec.Suites.Source...)
	spec.Suites.Transfer = append([]ResearchTrialSpec(nil), spec.Suites.Transfer...)
	state.BaselineSHA, _ = spec.Baseline.Digest()
	if err := os.Mkdir(root, 0700); err != nil {
		return state, err
	}
	if err := writeExclusive(filepath.Join(root, "spec.json"), spec); err != nil {
		return state, err
	}
	budget, err := OpenResearchBudget(filepath.Join(root, "budget"), budgetSpec)
	if err != nil {
		return state, err
	}
	defer budget.Close()
	ctx, cancel := context.WithDeadline(ctx, spec.Deadline)
	defer cancel()
	phases := []string{"source", "evolve", "transfer"}
	registry := workflow.NewRegistry()
	decode := func(raw json.RawMessage) (int, error) {
		var in struct {
			Index *int `json:"index"`
		}
		if err := json.Unmarshal(raw, &in); err != nil || in.Index == nil || *in.Index < 0 || *in.Index >= len(phases) {
			return 0, fmt.Errorf("invalid campaign phase")
		}
		return *in.Index, nil
	}
	var mu sync.Mutex
	next := 0
	if err := registry.Register(workflow.Capability{
		Name: "agentfactory.research-campaign", Version: "1", Description: "Bounded source, evolution and independent transfer phases.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"index":{"type":"integer"}},"required":["index"],"additionalProperties":false}`),
		Validate:    func(raw json.RawMessage) error { _, err := decode(raw); return err },
		Execute: func(ctx context.Context, raw json.RawMessage, parents []dag.Parent[workflow.Result]) (json.RawMessage, error) {
			mu.Lock()
			defer mu.Unlock()
			i, err := decode(raw)
			if err != nil || i != next || (i == 0 && len(parents) != 0) || (i > 0 && len(parents) != 1) {
				return nil, fmt.Errorf("invalid or repeated campaign phase")
			}
			next++
			current := state
			if i > 0 {
				if err := json.Unmarshal(parents[0].Value.Output, &current); err != nil {
					return nil, err
				}
			}
			if current.Status == "incomplete" {
				return json.Marshal(current)
			}
			prefix := filepath.Join(root, phases[i])
			if err := writeExclusive(prefix+".started.json", budgetSpec.RunSHA); err != nil {
				return nil, err
			}
			current, _ = campaignPhase(ctx, spec, adapter, budget, current, phases[i])
			if err := writeExclusive(prefix+".result.json", current); err != nil {
				return nil, err
			}
			return json.Marshal(current)
		},
	}); err != nil {
		return state, err
	}
	var nodes []workflow.Node
	for i, phase := range phases {
		raw, _ := json.Marshal(map[string]int{"index": i})
		node := workflow.Node{ID: phase, Capability: "agentfactory.research-campaign", CapabilityVersion: "1", Input: raw}
		if i > 0 {
			node.DependsOn = []string{phases[i-1]}
		}
		nodes = append(nodes, node)
	}
	app, completion, err := dagwait.Open(ctx, stepharbor.Config{Storage: memory.Storage(), RecordCodec: record.RecordOptions{}, Workers: 1,
		ConfigureWorker: func(_ stepharbor.WorkerInfo, cfg *worker.Config) error {
			cfg.Timeout = time.Until(spec.Deadline)
			return nil
		},
	})
	if err != nil {
		return state, err
	}
	defer app.Close()
	binding, err := workflow.BindDAG(app, record.RecordOptions{}, "research-campaign", "1", dag.Limits{MaxNodes: len(nodes), MaxParallel: 1}, registry)
	if err != nil {
		return state, err
	}
	compiled, err := binding.Compile(workflow.Definition{ID: "research-campaign", Version: "1", Nodes: nodes})
	if err != nil {
		return state, err
	}
	if err := app.Start(ctx); err != nil {
		return state, err
	}
	graph, err := completion.Run(ctx, binding.Handle, "research-campaign-run", compiled.Nodes)
	if err != nil {
		return state, err
	}
	value, ok := graph.Values["transfer"]
	if !ok || value.Capability != "agentfactory.research-campaign" {
		return state, fmt.Errorf("missing campaign terminal receipt")
	}
	if err := json.Unmarshal(value.Output, &state); err != nil {
		return state, err
	}
	if state.Status != "comparison_complete" {
		return state, fmt.Errorf("research campaign incomplete: %s", state.Failure)
	}
	return state, nil
}
