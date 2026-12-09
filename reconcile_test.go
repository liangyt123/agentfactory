package main

import "testing"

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
	claim := Claim{"c", "eight directions", "source", []Evidence{{"a", "eight directions"}}}
	input := reconciliationInput{Objects: []Object{obj}, Claims: []priorClaim{{ID: 1, Claim: claim}, {ID: 2, Claim: claim}}}
	out := reconciliationOutput{
		Candidate: Candidate{Claims: []Claim{claim}, Coverage: []Disposition{{"a", "extracted", ""}}},
		Decisions: []claimDecision{{1, "retained", []string{"c"}, "source"}, {2, "merged", []string{"c"}, "same claim"}},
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
