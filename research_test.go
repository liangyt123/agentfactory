package main

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestResearchPlanAndBudget(t *testing.T) {
	ctx := context.Background()
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	put := func(v any) artifact.Ref {
		t.Helper()
		ref, err := saveJSON(ctx, store, v)
		if err != nil {
			t.Fatal(err)
		}
		return ref
	}
	inventory := put(Inventory{Objects: []Object{{ID: "a", Text: "original private text"}, {ID: "b", Text: "other"}}})
	child := put(reconciliationReceipt{Status: "unresolved", Output: &reconciliationOutput{Gaps: []knowledgeGap{{"missing_method", "How is this implemented?", []string{"a"}}}}})
	parent := put(reconciliationReceipt{Status: "unresolved", Children: []artifact.Ref{child}, Output: &reconciliationOutput{Gaps: []knowledgeGap{{"missing_method", "How is this implemented?", []string{"b"}}, {"missing_asset", "Where is the asset?", nil}}}})
	ref := put(learningReport{Status: "unresolved", Inventory: inventory, Reconciliations: []artifact.Ref{parent, child}})
	plan, err := collectResearchPlan(ctx, store, ref)
	if err != nil || len(plan.Items) != 2 || len(plan.Items[0].Receipts) != 2 || len(plan.Items[0].Gap.Objects) != 2 || len(plan.LocalReview) != 2 {
		t.Fatalf("unexpected plan: %+v %v", plan, err)
	}
	calls := 0
	query := func(_ context.Context, question string) (json.RawMessage, error) {
		calls++
		if question != "How is this implemented?" {
			t.Fatalf("unexpected outbound data %q", question)
		}
		return json.RawMessage(`{"answer":"unverified"}`), nil
	}
	if _, err := executeResearch(ctx, store, plan, "test", "search", "query", 0, query); err == nil || calls != 0 {
		t.Fatal("invalid budget made calls")
	}
	out, err := executeResearch(ctx, store, plan, "test", "search", "query", 1, query)
	if err != nil || calls != 1 || out.Pending != 1 || len(out.Results) != 1 || out.Results[0].Status != "external_unverified" || out.Results[0].Response == nil {
		t.Fatalf("unexpected research report: %+v %v", out, err)
	}
	if _, err := artifact.ReadJSON[map[string]string](ctx, store, *out.Results[0].Response, maxResearchResult); err != nil {
		t.Fatal(err)
	}
	out, err = executeResearch(ctx, store, plan, "test", "search", "query", 1, func(context.Context, string) (json.RawMessage, error) {
		return nil, errors.New("failed")
	})
	if err != nil || out.Results[0].Status != "failed" || out.Results[0].Response != nil {
		t.Fatalf("failure treated as evidence: %+v %v", out, err)
	}
	bad := put(reconciliationReceipt{Status: "unresolved", Output: &reconciliationOutput{Gaps: []knowledgeGap{{"missing_method", "How?", []string{"invented"}}}}})
	ref = put(learningReport{Status: "unresolved", Inventory: inventory, Reconciliations: []artifact.Ref{bad}})
	if _, err := collectResearchPlan(ctx, store, ref); err == nil {
		t.Fatal("accepted fabricated evidence reference")
	}
}
