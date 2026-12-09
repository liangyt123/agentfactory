package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/liangyt123/stepharbor/plugins/artifact"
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
	Learning    artifact.Ref   `json:"learning_report"`
	Items       []researchItem `json:"items"`
	LocalReview []artifact.Ref `json:"local_review_required"`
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
	plan := researchPlan{Learning: ref, Items: []researchItem{}, LocalReview: []artifact.Ref{}}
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

func validGapKind(kind string) bool {
	switch kind {
	case "missing_requirement", "missing_method", "conflict", "missing_asset", "verification", "dependency":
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

// The only outbound data is the gap question. No original object, credential,
// model-selected tool, or executable command is supplied by this layer.
func executeResearch(ctx context.Context, store artifact.Store, plan researchPlan, endpoint, tool, parameter string, budget int, query researchQuery) (researchReport, error) {
	out := researchReport{Endpoint: endpoint, Tool: tool, Parameter: parameter, Status: "external_unverified", Results: []researchResult{}}
	if budget < 1 || budget > maxResearchCalls || query == nil {
		return out, fmt.Errorf("research budget must be 1..%d", maxResearchCalls)
	}
	var err error
	out.Plan, err = saveJSON(ctx, store, plan)
	if err != nil {
		return out, err
	}
	for _, item := range plan.Items[:min(budget, len(plan.Items))] {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		result := researchResult{ID: item.ID, Status: "failed"}
		raw, e := query(ctx, item.Gap.Question)
		if e == nil && len(raw) > 0 && len(raw) <= maxResearchResult && json.Valid(raw) {
			ref, e := store.Put(ctx, strings.NewReader(string(raw)), "application/json")
			if e != nil {
				return out, e
			}
			result.Status = "external_unverified"
			result.Response = &ref
		}
		out.Results = append(out.Results, result)
	}
	out.Pending = len(plan.Items) - len(out.Results)
	return out, nil
}
