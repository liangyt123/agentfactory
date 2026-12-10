package main

import (
	"context"
	"github.com/liangyt123/stepharbor/plugins/artifact"
	"strings"
	"testing"
)

func TestReconciliationGroups(t *testing.T) {
	plan := semanticPlan{
		Units:  []semanticUnit{{Objects: []string{"a", "b"}}, {Objects: []string{"c"}}},
		Topics: []semanticTopic{{"movement", []int{1}, []int{2}}, {"animation", []int{2}, []int{1}}},
	}
	chunks := []Inventory{{Objects: []Object{{ID: "a"}}}, {Objects: []Object{{ID: "b"}}}, {Objects: []Object{{ID: "c"}}}}
	groups, err := reconciliationGroups(plan, chunks)
	if err != nil || len(groups) != 3 || len(groups[0].Chunks) != 2 || len(groups[2].Chunks) != 3 {
		t.Fatalf("unexpected groups: %+v %v", groups, err)
	}
	chunks[0].Objects = append(chunks[0].Objects, chunks[2].Objects[0])
	if _, err := reconciliationGroups(plan, chunks); err == nil {
		t.Fatal("accepted mixed topic chunk")
	}
}

func TestReconciliationRejectsLostClaims(t *testing.T) {
	obj := Object{ID: "a", Text: "eight directions"}
	claim := Claim{ID: "c", Statement: "eight directions", Origin: "source", Evidence: []Evidence{{"a", "eight directions"}}}
	input := reconciliationInput{Objects: []Object{obj}, Claims: []priorClaim{{ID: 1, Claim: claim}, {ID: 2, Claim: claim}}}
	out := reconciliationOutput{
		Candidate: Candidate{Claims: []Claim{claim}, Coverage: []Disposition{{"a", "extracted", ""}}},
		Decisions: []claimDecision{{1, "retained", []string{"c"}, "source"}, {2, "merged", []string{"c"}, "same claim"}},
		Gaps:      []knowledgeGap{},
	}
	if err := validateReconciliation(input, out); err != nil {
		t.Fatal(err)
	}
	out.Decisions = out.Decisions[:1]
	if validateReconciliation(input, out) == nil {
		t.Fatal("accepted omitted prior claim")
	}
	out.Decisions = append(out.Decisions, claimDecision{2, "merged", []string{"missing"}, "same"})
	if validateReconciliation(input, out) == nil {
		t.Fatal("accepted invented target")
	}
	out.Decisions[1] = claimDecision{2, "unresolved", nil, "uncertain"}
	out.Candidate.Claims[0].Evidence[0].Quote = "five directions"
	if validateReconciliation(input, out) == nil {
		t.Fatal("accepted fabricated quote")
	}
}

func TestKnowledgeGapValidation(t *testing.T) {
	input := reconciliationInput{Objects: []Object{{ID: "a", Text: "movement"}}}
	out := reconciliationOutput{Candidate: Candidate{Coverage: []Disposition{{"a", "unknown", "missing"}}}, Gaps: []knowledgeGap{{"missing_method", "How is movement implemented?", []string{"a"}}}}
	if err := validateReconciliation(input, out); err != nil {
		t.Fatal(err)
	}
	out.Gaps[0].Objects = []string{"invented"}
	if validateReconciliation(input, out) == nil {
		t.Fatal("invented gap reference accepted")
	}
	out.Gaps = nil
	if validateReconciliation(input, out) == nil {
		t.Fatal("missing gap review accepted")
	}
}

func TestHierarchicalReconciliation(t *testing.T) {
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
	receipt := reconciliationReceipt{Group: reconciliationGroup{Topics: []int{1}, Chunks: []int{0, 1}}, Status: "unresolved"}
	for _, id := range []string{"a", "b"} {
		o := Object{ID: id, Text: "original evidence"}
		chunk := put(Inventory{Objects: []Object{o}})
		candidate := put(Candidate{Claims: []Claim{{ID: id, Statement: strings.Repeat("x", 13000), Origin: "source", Evidence: []Evidence{{id, o.Text}}}}, Coverage: []Disposition{{id, "extracted", ""}}})
		receipt.Reviews = append(receipt.Reviews, put(chunkReview{Chunk: chunk, Extraction: candidate, Review: candidate}))
	}
	calls := 0
	model := func(_ context.Context, input reconciliationInput) (reconciliationOutput, error) {
		calls++
		out := reconciliationOutput{Gaps: []knowledgeGap{}}
		for _, o := range input.Objects {
			out.Candidate.Claims = append(out.Candidate.Claims, Claim{ID: o.ID, Statement: o.Text, Origin: "source", Evidence: []Evidence{{o.ID, o.Text}}})
			out.Candidate.Coverage = append(out.Candidate.Coverage, Disposition{o.ID, "extracted", ""})
		}
		for _, c := range input.Claims {
			out.Decisions = append(out.Decisions, claimDecision{c.ID, "merged", []string{c.Claim.Evidence[0].ObjectID}, "fixture"})
		}
		if len(input.Objects) == 1 && input.Objects[0].ID == "a" {
			out.Gaps = append(out.Gaps, knowledgeGap{"missing_method", "How?", []string{"a"}})
		}
		if len(input.Objects) == 2 && len(input.PendingGaps) != 1 {
			t.Fatal("child gap lost")
		}
		return out, nil
	}
	out, err := reconcileTree(ctx, store, receipt, model, func() bool { return true }, 3)
	if err != nil || calls != 3 || len(out.Children) != 2 || out.Output == nil || out.Status != "unresolved" {
		t.Fatalf("hierarchy failed: %+v calls=%d err=%v", out, calls, err)
	}
	child, err := artifact.ReadJSON[reconciliationReceipt](ctx, store, out.Children[0], maxArtifact)
	if err != nil || child.Output == nil || len(child.Output.Gaps) != 1 {
		t.Fatal("child receipt or gap lost", err)
	}
	calls = 0
	out, err = reconcileTree(ctx, store, receipt, model, func() bool { return true }, 1)
	if err != nil || calls != 0 || out.Status != "unresolved" || len(out.Reviews) != 2 {
		t.Fatal("insufficient hierarchy budget lost evidence", err)
	}
}

func TestHierarchyBudget(t *testing.T) {
	for extra := 0; extra < 100; extra++ {
		sum := 0
		for i := 0; i < 3; i++ {
			n := hierarchyBudget(extra, 3, i)
			if n < 1 || n > 15 {
				t.Fatal(n)
			}
			sum += n
		}
		if sum > 3+extra {
			t.Fatal("overcommitted budget")
		}
	}
}
