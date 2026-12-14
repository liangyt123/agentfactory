// Package productioncycle implements the domain-independent acceptance lifecycle.
// StepHarbor owns scheduling; domain adapters own candidates and evidence.
package productioncycle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/liangyt123/agentfactory/internal/dagwait"
	"github.com/liangyt123/stepharbor"
	"github.com/liangyt123/stepharbor/plugins/artifact"
	"github.com/liangyt123/stepharbor/plugins/codec/record"
	"github.com/liangyt123/stepharbor/plugins/storage/memory"
	"github.com/liangyt123/stepharbor/plugins/workflow"
	"github.com/liangyt123/stepharbor/src/dag"
	"github.com/liangyt123/stepharbor/src/worker"
)

const MaxRepairs = 3

type Suite struct {
	Ref     artifact.Ref
	CaseIDs []string
}

type CaseResult struct {
	ID     string `json:"id"`
	Passed bool   `json:"passed"`
}

// Verification is supplied by a trusted domain verifier, not the generator.
// The receipt refers to the actual domain-specific observations.
type Verification struct {
	Candidate artifact.Ref `json:"candidate"`
	Suite     artifact.Ref `json:"suite"`
	Receipt   artifact.Ref `json:"receipt"`
	Cases     []CaseResult `json:"cases"`
}

type Report struct {
	SchemaVersion string         `json:"schema_version"`
	Initial       artifact.Ref   `json:"initial"`
	Current       artifact.Ref   `json:"current"`
	Best          *artifact.Ref  `json:"best,omitempty"`
	Development   artifact.Ref   `json:"development_suite"`
	Holdout       artifact.Ref   `json:"holdout_suite"`
	Attempts      []Verification `json:"attempts"`
	HoldoutResult *Verification  `json:"holdout_result,omitempty"`
	RepairCalls   int            `json:"repair_calls"`
	Status        string         `json:"status"`
	FailureStage  string         `json:"failure_stage,omitempty"`
	FailureReason string         `json:"failure_reason,omitempty"`
}

type Options struct {
	Journal        *Journal
	Initial        artifact.Ref
	Development    Suite
	Holdout        Suite
	MaxRepairs     int
	PhaseTimeout   time.Duration
	CheckCandidate func(context.Context, artifact.Ref) error
	CheckRevision  func(context.Context, artifact.Ref, artifact.Ref) error
	Verify         func(context.Context, artifact.Ref, artifact.Ref) (Verification, error)
	Repair         func(context.Context, artifact.Ref, artifact.Ref, Verification) (artifact.Ref, error)
}

func validateSuite(s Suite) error {
	if s.Ref.Validate() != nil || len(s.CaseIDs) == 0 || len(s.CaseIDs) > 256 {
		return errors.New("invalid production suite")
	}
	seen := map[string]bool{}
	for _, id := range s.CaseIDs {
		if id == "" || len(id) > 128 || seen[id] {
			return errors.New("invalid or duplicate production case ID")
		}
		seen[id] = true
	}
	return nil
}

func validateVerification(candidate artifact.Ref, suite Suite, out Verification) (bool, error) {
	if out.Candidate != candidate || out.Suite != suite.Ref || out.Receipt.Validate() != nil ||
		len(out.Cases) != len(suite.CaseIDs) {
		return false, errors.New("verification does not bind every expected case to the candidate and suite")
	}
	passed := true
	for i, id := range suite.CaseIDs {
		if out.Cases[i].ID != id {
			return false, errors.New("verification case identity mismatch")
		}
		passed = passed && out.Cases[i].Passed
	}
	return passed, nil
}

func HasRegression(previous, current []CaseResult) bool {
	passed := map[string]bool{}
	for _, item := range current {
		passed[item.ID] = item.Passed
	}
	for _, item := range previous {
		if item.Passed && !passed[item.ID] {
			return true
		}
	}
	return false
}

type phaseInput struct {
	Phase string `json:"phase"`
	Index int    `json:"index"`
}

// Run uses StepHarbor for scheduling. An optional local journal resumes
// committed phases without replaying an ambiguous external effect. The adapter
// owns immutable artifacts; the caller saves the final report.
func Run(ctx context.Context, opt Options) (Report, error) {
	state := Report{SchemaVersion: "agentfactory.production-cycle/v1", Initial: opt.Initial, Current: opt.Initial,
		Development: opt.Development.Ref, Holdout: opt.Holdout.Ref,
		Status: "awaiting_development", Attempts: []Verification{}}
	if opt.Initial.Validate() != nil || opt.CheckCandidate == nil || opt.Verify == nil ||
		opt.MaxRepairs < 0 || opt.MaxRepairs > MaxRepairs ||
		opt.PhaseTimeout < 0 || opt.PhaseTimeout > 45*time.Minute ||
		(opt.MaxRepairs > 0 && (opt.Repair == nil || opt.CheckRevision == nil)) {
		return state, errors.New("invalid production cycle configuration")
	}
	if err := validateSuite(opt.Development); err != nil {
		return state, err
	}
	if err := validateSuite(opt.Holdout); err != nil {
		return state, err
	}
	if opt.Development.Ref == opt.Holdout.Ref || opt.Development.Ref.SHA256 == opt.Holdout.Ref.SHA256 {
		return state, errors.New("development and holdout must be separate artifacts")
	}
	if err := opt.CheckCandidate(ctx, opt.Initial); err != nil {
		return state, err
	}
	var calls atomic.Int32
	registry := workflow.NewRegistry()
	decode := func(raw json.RawMessage) (phaseInput, error) {
		var phase phaseInput
		if err := json.Unmarshal(raw, &phase); err != nil {
			return phase, err
		}
		if phase.Index < 0 || phase.Index > 2*opt.MaxRepairs+1 {
			return phase, errors.New("invalid production phase index")
		}
		switch phase.Phase {
		case "development", "repair", "holdout":
			return phase, nil
		}
		return phase, errors.New("unregistered production phase")
	}
	verify := func(ctx context.Context, candidate artifact.Ref, suite Suite) (Verification, bool, error) {
		out, err := opt.Verify(ctx, candidate, suite.Ref)
		if err != nil {
			return out, false, err
		}
		passed, err := validateVerification(candidate, suite, out)
		return out, passed, err
	}
	if err := registry.Register(workflow.Capability{
		Name: "agentfactory.production-cycle", Version: "1",
		Description: "Run a bounded domain-independent production and acceptance phase.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"phase":{"type":"string"},"index":{"type":"integer"}},"required":["phase","index"],"additionalProperties":false}`),
		Validate: func(raw json.RawMessage) error {
			_, err := decode(raw)
			return err
		},
		Execute: func(ctx context.Context, raw json.RawMessage, parents []dag.Parent[workflow.Result]) (json.RawMessage, error) {
			phase, err := decode(raw)
			if err != nil {
				return nil, err
			}
			current := state
			if len(parents) == 1 {
				if err := json.Unmarshal(parents[0].Value.Output, &current); err != nil {
					return nil, err
				}
			} else if len(parents) != 0 || phase.Phase != "development" {
				return nil, errors.New("invalid production cycle dependencies")
			}
			if current.Status == "incomplete" && len(current.FailureStage) >= 8 && current.FailureStage[:8] == "journal_" {
				return json.Marshal(current)
			}
			var before Report
			// Marshal before mutation to avoid aliasing slices shared by the
			// current state and the checkpoint's input digest.
			snapshot, err := json.Marshal(current)
			if err != nil {
				return nil, err
			}
			if err := json.Unmarshal(snapshot, &before); err != nil {
				return nil, err
			}
			cached, err := opt.Journal.begin(phase.Index, before)
			if err != nil {
				current.Status = "incomplete"
				current.FailureStage = "journal_" + phase.Phase
				return json.Marshal(current)
			}
			if cached != nil {
				if cached.RepairCalls < current.RepairCalls || cached.RepairCalls > opt.MaxRepairs ||
					cached.Initial != current.Initial || cached.Development != current.Development || cached.Holdout != current.Holdout {
					return nil, errors.New("invalid journal result identity or repair budget")
				}
				if err := opt.CheckCandidate(ctx, cached.Current); err != nil {
					return nil, err
				}
				calls.Store(int32(cached.RepairCalls))
				return json.Marshal(*cached)
			}
			finish := func() (json.RawMessage, error) {
				if err := opt.Journal.complete(phase.Index, before, current); err != nil {
					current.Status = "incomplete"
					current.FailureStage = "journal_" + phase.Phase
				}
				return json.Marshal(current)
			}
			incomplete := func() (json.RawMessage, error) {
				current.Status = "incomplete"
				current.FailureStage = phase.Phase
				return finish()
			}
			incompleteWithError := func(cause error) (json.RawMessage, error) {
				current.Status = "incomplete"
				current.FailureStage = phase.Phase
				if cause != nil {
					current.FailureReason = cause.Error()
				}
				return finish()
			}
			switch phase.Phase {
			case "development":
				if current.Status != "awaiting_development" {
					break
				}
				out, passed, err := verify(ctx, current.Current, opt.Development)
				if err != nil {
					return incompleteWithError(err)
				}
				prior := current.Attempts
				current.Attempts = append(current.Attempts, out)
				if len(prior) != 0 && HasRegression(prior[len(prior)-1].Cases, out.Cases) {
					current.Status = "regression"
					break
				}
				best := current.Current
				current.Best = &best
				if passed {
					current.Status = "development_passed"
				} else {
					current.Status = "repair_required"
				}
			case "repair":
				if current.Status != "repair_required" {
					break
				}
				if calls.Load() >= int32(opt.MaxRepairs) {
					current.Status = "budget_exhausted"
					break
				}
				n := calls.Add(1)
				if n > int32(opt.MaxRepairs) {
					return incomplete()
				}
				current.RepairCalls = int(n)
				last := current.Attempts[len(current.Attempts)-1]
				next, err := opt.Repair(ctx, current.Current, current.Development, last)
				if err != nil || next.SHA256 == current.Current.SHA256 || next.Validate() != nil {
					return incomplete()
				}
				if err := opt.CheckRevision(ctx, current.Current, next); err != nil {
					return incomplete()
				}
				if err := opt.CheckCandidate(ctx, next); err != nil {
					return incomplete()
				}
				current.Current = next
				current.Status = "awaiting_development"
			case "holdout":
				if current.Status == "repair_required" {
					current.Status = "budget_exhausted"
					break
				}
				if current.Status != "development_passed" {
					break
				}
				out, passed, err := verify(ctx, current.Current, opt.Holdout)
				if err != nil {
					return incompleteWithError(err)
				}
				current.HoldoutResult = &out
				current.Status = "holdout_failed"
				if passed {
					current.Status = "holdout_passed"
				}
			}
			return finish()
		},
	}); err != nil {
		return state, err
	}
	var nodes []workflow.Node
	add := func(phase string) {
		id := fmt.Sprintf("phase-%02d", len(nodes))
		raw, _ := json.Marshal(phaseInput{Phase: phase, Index: len(nodes)})
		node := workflow.Node{ID: id, Capability: "agentfactory.production-cycle", CapabilityVersion: "1", Input: raw}
		if len(nodes) > 0 {
			node.DependsOn = []string{nodes[len(nodes)-1].ID}
		}
		nodes = append(nodes, node)
	}
	add("development")
	for i := 0; i < opt.MaxRepairs; i++ {
		add("repair")
		add("development")
	}
	add("holdout")

	app, completion, err := dagwait.Open(ctx, stepharbor.Config{
		Storage: memory.Storage(), RecordCodec: record.RecordOptions{}, Workers: 1,
		ConfigureWorker: func(_ stepharbor.WorkerInfo, cfg *worker.Config) error {
			cfg.Timeout = 7 * time.Minute
			if opt.PhaseTimeout != 0 {
				cfg.Timeout = opt.PhaseTimeout
			}
			return nil
		},
	})
	if err != nil {
		return state, err
	}
	defer func() { _ = app.Close() }()
	binding, err := workflow.BindDAG(app, record.RecordOptions{}, "production-cycle", "1", dag.Limits{MaxNodes: len(nodes), MaxParallel: 1}, registry)
	if err != nil {
		return state, err
	}
	compiled, err := binding.Compile(workflow.Definition{ID: "production-cycle", Version: "1", Nodes: nodes})
	if err != nil {
		return state, err
	}
	if err := app.Start(ctx); err != nil {
		return state, err
	}
	graph, err := completion.Run(ctx, binding.Handle, "production-cycle-run", compiled.Nodes)
	if err != nil {
		return state, err
	}
	value, ok := graph.Values[nodes[len(nodes)-1].ID]
	if !ok || value.Capability != "agentfactory.production-cycle" {
		return state, errors.New("production cycle has no terminal receipt")
	}
	if err := json.Unmarshal(value.Output, &state); err != nil {
		return state, err
	}
	return state, nil
}
