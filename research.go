package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/liangyt123/agentfactory/internal/dagwait"
	"github.com/liangyt123/stepharbor"
	"github.com/liangyt123/stepharbor/plugins/artifact"
	"github.com/liangyt123/stepharbor/plugins/codec/record"
	"github.com/liangyt123/stepharbor/plugins/storage/memory"
	"github.com/liangyt123/stepharbor/plugins/workflow"
	"github.com/liangyt123/stepharbor/src/dag"
	"github.com/liangyt123/stepharbor/src/scheduler"

	unknownpkg "github.com/liangyt123/agentfactory/unknown"
)

const (
	maxResearchReceipts = 15000
	maxResearchItems    = 4096
	maxResearchCalls    = 100
	maxResearchResult   = 1 << 20
)

type researchItem struct {
	ID       string         `json:"id"`
	Gap      knowledgeGap   `json:"gap"`
	Receipts []artifact.Ref `json:"receipts"`
}

type researchPlan struct {
	Learning      artifact.Ref   `json:"learning_report"`
	Items         []researchItem `json:"items"`
	LocalReview   []artifact.Ref `json:"local_review_required"`
	LocalUnknowns []artifact.Ref `json:"local_unknowns"`
}

type researchResult struct {
	ID       string        `json:"id"`
	Status   string        `json:"status"`
	Response *artifact.Ref `json:"response,omitempty"`
}

type researchReport struct {
	Plan      artifact.Ref     `json:"plan"`
	Endpoint  string           `json:"endpoint"`
	Tool      string           `json:"tool"`
	Parameter string           `json:"query_parameter"`
	Results   []researchResult `json:"results"`
	Pending   int              `json:"pending"`
	Status    string           `json:"status"`
}

// Walk every root and child receipt, including unresolved hierarchies. Exact
// duplicate questions of the same kind share one item, without losing origins.
// This is a local artifact traversal, not a model-selected execution plan.
func collectResearchPlan(ctx context.Context, store artifact.Store, ref artifact.Ref) (researchPlan, error) {
	plan := researchPlan{Learning: ref, Items: []researchItem{}, LocalReview: []artifact.Ref{}, LocalUnknowns: []artifact.Ref{}}
	report, err := artifact.ReadJSON[learningReport](ctx, store, ref, maxArtifact)
	if err != nil {
		return plan, err
	}
	if (report.Status != "candidate_only" && report.Status != "unresolved") || len(report.Reconciliations) == 0 {
		return plan, errors.New("completed learning report with reconciliation receipts required")
	}
	inv, err := artifact.ReadJSON[Inventory](ctx, store, report.Inventory, maxArtifact)
	if err != nil {
		return plan, err
	}
	objects := map[string]bool{}
	for _, o := range inv.Objects {
		if o.ID == "" || objects[o.ID] {
			return plan, errors.New("invalid inventory identity")
		}
		objects[o.ID] = true
	}
	if len(objects) == 0 {
		return plan, errors.New("empty research inventory")
	}
	if report.Domain != nil {
		return collectDomainResearchPlan(ctx, store, ref, report, objects)
	}
	visited := map[artifact.Ref]bool{}
	indices := map[string]int{}
	var visit func(artifact.Ref, int) error
	visit = func(r artifact.Ref, depth int) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if visited[r] {
			return nil
		}
		if depth > 16 || len(visited) >= maxResearchReceipts {
			return errors.New("research receipt traversal limit exceeded")
		}
		visited[r] = true
		receipt, err := artifact.ReadJSON[reconciliationReceipt](ctx, store, r, maxArtifact)
		if err != nil {
			return err
		}
		if receipt.Status != "candidate_only" && receipt.Status != "unresolved" {
			return errors.New("invalid reconciliation receipt status")
		}
		if receipt.Status == "unresolved" {
			plan.LocalReview = append(plan.LocalReview, r)
		}
		if receipt.Output != nil {
			for _, gap := range receipt.Output.Gaps {
				if !validLabel(gap.Question) || !validGapKind(gap.Kind) {
					return errors.New("invalid stored knowledge gap")
				}
				for _, id := range gap.Objects {
					if !objects[id] {
						return errors.New("stored gap refers to unknown evidence")
					}
				}
				gap.Question = strings.TrimSpace(gap.Question)
				key := gap.Kind + "\x00" + gap.Question
				i, ok := indices[key]
				if !ok {
					if len(plan.Items) >= maxResearchItems {
						return errors.New("research item limit exceeded")
					}
					i = len(plan.Items)
					indices[key] = i
					plan.Items = append(plan.Items, researchItem{ID: digest([]byte(ref.SHA256 + "\x00" + key)), Gap: knowledgeGap{Kind: gap.Kind, Question: gap.Question}})
				}
				item := &plan.Items[i]
				for _, id := range gap.Objects {
					if !contains(item.Gap.Objects, id) {
						item.Gap.Objects = append(item.Gap.Objects, id)
					}
				}
				if !contains(item.Receipts, r) {
					item.Receipts = append(item.Receipts, r)
				}
			}
		}
		for _, child := range receipt.Children {
			if err := visit(child, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	for _, r := range report.Reconciliations {
		if err := visit(r, 0); err != nil {
			return plan, err
		}
	}
	return plan, nil
}

func requiresLocalReview(kind string) bool {
	switch kind {
	case "review_required", "coverage_unknown", "local_review", "missing_visual_evidence", "audio_transcription", "visual_sampling_incomplete":
		return true
	default:
		return false
	}
}

func validGapKind(kind string) bool {
	switch kind {
	case "missing_requirement", "missing_method", "conflict", "missing_asset", "verification", "dependency",
		"missing_visual_evidence", "blind_review_difference", "local_review", "review_required",
		"missing_evidence", "coverage_unknown", "audio_transcription", "visual_sampling_incomplete", "other":
		return true
	default:
		return false
	}
}

func contains[T comparable](items []T, value T) bool {
	for _, item := range items {
		if item == value {
			return true
		}
	}
	return false
}

type researchQuery func(context.Context, string) (json.RawMessage, error)

type researchInvocation struct {
	Question string `json:"question"`
}

type researchNodeResult struct {
	Status   string        `json:"status"`
	Response *artifact.Ref `json:"response,omitempty"`
}

// executeResearch runs independent gap questions as StepHarbor DAG nodes.
// Only the question string crosses the MCP boundary; large responses are
// persisted as artifacts and the DAG stores only their small references.
func executeResearch(ctx context.Context, store artifact.Store, plan researchPlan, endpoint, tool, parameter string, budget int, query researchQuery) (researchReport, error) {
	out := researchReport{Endpoint: endpoint, Tool: tool, Parameter: parameter, Status: "external_unverified", Results: []researchResult{}}
	planRef, err := saveJSON(ctx, store, plan)
	if err != nil {
		return out, err
	}
	out.Plan = planRef
	if len(plan.Items) == 0 {
		if len(plan.LocalUnknowns) > 0 || len(plan.LocalReview) > 0 {
			out.Status = "local_review_required"
		} else {
			out.Status = "no_researchable_gaps"
		}
		return out, nil
	}
	if budget < 1 || budget > maxResearchCalls || query == nil {
		return out, fmt.Errorf("research budget must be 1..%d", maxResearchCalls)
	}
	selected := plan.Items[:min(budget, len(plan.Items))]

	registry := workflow.NewRegistry()
	inputSchema := json.RawMessage([]byte("{\"type\":\"object\",\"properties\":{\"question\":{\"type\":\"string\"}},\"required\":[\"question\"],\"additionalProperties\":false}"))
	validate := func(raw json.RawMessage) error {
		var input researchInvocation
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil || strings.TrimSpace(input.Question) == "" || len(input.Question) > 8192 {
			return errors.New("invalid research question")
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			return errors.New("trailing research input")
		}
		return nil
	}
	if err := registry.Register(workflow.Capability{
		Name: "external.research", Version: "1",
		Description: "Query one operator-approved read-only external MCP research tool.",
		InputSchema: inputSchema, Validate: validate,
		Execute: func(ctx context.Context, raw json.RawMessage, parents []dag.Parent[workflow.Result]) (json.RawMessage, error) {
			if len(parents) != 0 {
				return nil, errors.New("research nodes cannot consume undeclared parent data")
			}
			if err := validate(raw); err != nil {
				return nil, err
			}
			var input researchInvocation
			if err := json.Unmarshal(raw, &input); err != nil {
				return nil, err
			}
			response, callErr := query(ctx, input.Question)
			if callErr != nil || len(response) == 0 || len(response) > maxResearchResult || !json.Valid(response) {
				return json.Marshal(researchNodeResult{Status: "failed"})
			}
			ref, err := store.Put(ctx, strings.NewReader(string(response)), "application/json")
			if err != nil {
				return nil, err
			}
			return json.Marshal(researchNodeResult{Status: "external_unverified", Response: &ref})
		},
	}); err != nil {
		return out, err
	}

	nodes := make([]workflow.Node, 0, len(selected))
	for i, item := range selected {
		input, err := json.Marshal(researchInvocation{Question: item.Gap.Question})
		if err != nil {
			return out, err
		}
		nodes = append(nodes, workflow.Node{
			ID: fmt.Sprintf("research-%03d", i), Capability: "external.research",
			CapabilityVersion: "1", Input: input,
		})
	}
	parallel := min(4, len(nodes))
	limits := dag.Limits{MaxNodes: len(nodes), MaxParallel: parallel}
	app, completion, err := dagwait.Open(ctx, stepharbor.Config{
		Storage: memory.Storage(), RecordCodec: record.RecordOptions{}, Workers: parallel,
		Resources: scheduler.ResourceConfig{
			CPUSlots: parallel, NetworkSlots: parallel, DatabaseSlots: parallel, LiveSlots: parallel,
		},
	})
	if err != nil {
		return out, err
	}
	defer func() { _ = app.Close() }()
	binding, err := workflow.BindDAG(app, record.RecordOptions{}, "external-research", "1", limits, registry)
	if err != nil {
		return out, err
	}
	compiled, err := binding.Compile(workflow.Definition{
		ID: "external-research", Version: "1",
		Description: "Bounded read-only MCP evidence retrieval",
		Nodes:       nodes,
	})
	if err != nil {
		return out, err
	}
	if err := app.Start(ctx); err != nil {
		return out, err
	}
	result, err := completion.Run(ctx, binding.Handle, "research-run", compiled.Nodes)
	if err != nil {
		return out, err
	}
	for i, item := range selected {
		value, ok := result.Values[nodes[i].ID]
		if !ok || value.Capability != "external.research" {
			return out, errors.New("StepHarbor research DAG omitted a terminal node result")
		}
		var nodeResult researchNodeResult
		if err := json.Unmarshal(value.Output, &nodeResult); err != nil {
			return out, errors.New("invalid StepHarbor research node receipt")
		}
		out.Results = append(out.Results, researchResult{
			ID: item.ID, Status: nodeResult.Status, Response: nodeResult.Response,
		})
	}
	out.Pending = len(plan.Items) - len(out.Results)
	if len(plan.LocalUnknowns) > 0 || len(plan.LocalReview) > 0 {
		out.Status = "external_unverified_with_local_review"
	}
	return out, nil
}

func collectDomainResearchPlan(ctx context.Context, store artifact.Store, learningRef artifact.Ref, report learningReport, objects map[string]bool) (researchPlan, error) {
	plan := researchPlan{Learning: learningRef, Items: []researchItem{}, LocalReview: []artifact.Ref{}, LocalUnknowns: []artifact.Ref{}}
	if report.Domain == nil {
		return plan, errors.New("learning report has no domain snapshot")
	}
	snapshot, err := loadDomainSnapshot(ctx, store, *report.Domain)
	if err != nil {
		return plan, err
	}
	if snapshot.Inventory != report.Inventory {
		return plan, errors.New("domain snapshot belongs to a different source inventory")
	}
	seen := map[string]bool{}
	for _, ref := range snapshot.Unknowns {
		if err := ctx.Err(); err != nil {
			return plan, err
		}
		gap, err := unknownpkg.Load(ctx, store, ref)
		if err != nil {
			return plan, err
		}
		if seen[gap.ID] {
			return plan, errors.New("duplicate unknown identity in domain snapshot")
		}
		seen[gap.ID] = true
		for _, objectID := range gap.SourceObjectIDs {
			if !objects[objectID] {
				return plan, errors.New("unknown ledger references source evidence outside the inventory")
			}
		}
		switch gap.Status {
		case unknownpkg.StatusOpen, unknownpkg.StatusResearching, unknownpkg.StatusPartiallyResolved:
			if requiresLocalReview(gap.Kind) {
				plan.LocalReview = append(plan.LocalReview, gap.Receipts...)
				plan.LocalUnknowns = append(plan.LocalUnknowns, ref)
				continue
			}
			kind := gap.Kind
			if !validGapKind(kind) {
				kind = "verification"
			}
			plan.Items = append(plan.Items, researchItem{
				ID:       gap.ID,
				Gap:      knowledgeGap{Kind: kind, Question: gap.Question, Objects: append([]string(nil), gap.SourceObjectIDs...)},
				Receipts: append([]artifact.Ref(nil), gap.Receipts...),
			})
		case unknownpkg.StatusBlocked:
			plan.LocalReview = append(plan.LocalReview, gap.Receipts...)
			plan.LocalUnknowns = append(plan.LocalUnknowns, ref)
		case unknownpkg.StatusResolved:
			// Resolved gaps remain in the ledger for audit but do not trigger more research.
		default:
			return plan, errors.New("unknown ledger contains an unsupported lifecycle state")
		}
	}
	return plan, nil
}
