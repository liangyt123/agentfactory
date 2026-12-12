package main

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestEvidenceReviewPreservesLocalOnlyGapsWithoutModelCalls(t *testing.T) {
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
	inventoryRef := put(Inventory{Objects: []Object{{ID: "source", Text: "audio stream present"}}})
	root := put(reconciliationReceipt{Status: "unresolved"})
	learningRef := put(learningReport{Status: "unresolved", Inventory: inventoryRef, Reconciliations: []artifact.Ref{root}})
	plan, err := collectResearchPlan(ctx, store, learningRef)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Items) != 0 || len(plan.LocalReview) != 1 {
		t.Fatalf("fixture should contain only local review work: %+v", plan)
	}
	research, err := executeResearch(ctx, store, plan, "", "", "", 0, nil)
	if err != nil || research.Status != "local_review_required" {
		t.Fatalf("local-only research report is invalid: %+v %v", research, err)
	}
	ref := put(research)
	review, err := reviewResearch(ctx, store, ref, "", 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if review.Status != "local_review_required" || review.Calls != 0 ||
		len(review.Items) != 0 || len(review.LocalReview) != 1 {
		t.Fatalf("local-only review must preserve local work without a model: %+v", review)
	}
}

func TestEvidenceReview(t *testing.T) {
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
	inv := put(Inventory{Objects: []Object{{ID: "a", Text: "eight directions"}}})
	root := put(reconciliationReceipt{Status: "unresolved", Output: &reconciliationOutput{Gaps: []knowledgeGap{{"missing_method", "How?", []string{"a"}}, {"missing_asset", "Which asset?", nil}}}})
	learning := put(learningReport{Status: "unresolved", Inventory: inv, Reconciliations: []artifact.Ref{root}})
	plan, err := collectResearchPlan(ctx, store, learning)
	if err != nil {
		t.Fatal(err)
	}
	report, err := executeResearch(ctx, store, plan, "test", "search", "query", 1, func(context.Context, string) (json.RawMessage, error) {
		return json.RawMessage(`{"content":[{"type":"text","text":"Use mirroring"}]}`), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	ref := put(report)
	model := func(_ context.Context, role string, input evidenceReviewInput) (evidenceAssessment, error) {
		if len(input.Original) != 1 || input.Original[0].Text != "eight directions" || len(input.External) != 1 {
			t.Fatal("original or external evidence lost")
		}
		return evidenceAssessment{Status: "supports_candidate", Answer: "Use mirroring", Reason: role, External: []externalCitation{{1, "Use mirroring"}}}, nil
	}
	out, err := reviewResearch(ctx, store, ref, "fixture", 2, model)
	if err != nil || out.Calls != 2 || out.Status != "unverified_with_local_review" || len(out.LocalReview) != 1 || len(out.Items) != 2 || out.Items[0].Status != "candidate_only" || out.Items[1].Status != "research_pending" {
		t.Fatalf("unexpected review: %+v %v", out, err)
	}
	out, err = reviewResearch(ctx, store, ref, "fixture", 2, func(ctx context.Context, role string, input evidenceReviewInput) (evidenceAssessment, error) {
		a, err := model(ctx, role, input)
		if role == "challenge" {
			a.Status, a.Answer = "conflict", ""
		}
		return a, err
	})
	if err != nil || out.Items[0].Status != "conflict" {
		t.Fatal("challenge did not prevent candidate agreement", err)
	}
	out, err = reviewResearch(ctx, store, ref, "fixture", 2, func(ctx context.Context, role string, input evidenceReviewInput) (evidenceAssessment, error) {
		a, err := model(ctx, role, input)
		a.External[0].Quote = "invented quotation"
		return a, err
	})
	if err != nil || out.Items[0].Status != "review_failed" || out.Calls != 1 {
		t.Fatal("fabricated quote accepted", err)
	}
	stored := plan
	stored.Items[0].Gap.Question = "changed question"
	report.Plan = put(stored)
	if _, err := reviewResearch(ctx, store, put(report), "fixture", 2, model); err == nil {
		t.Fatal("modified research plan accepted")
	}
}
