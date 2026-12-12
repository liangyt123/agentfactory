package main

import (
	"testing"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestSkillComparisonRejectsRegressionAndIncomplete(t *testing.T) {
	pass := func(id string) skillCaseResult { return skillCaseResult{ID: id, Status: "passed"} }
	fail := func(id string) skillCaseResult { return skillCaseResult{ID: id, Status: "failed"} }
	base := []skillCaseResult{pass("a"), fail("b"), fail("c")}
	for _, tc := range []struct {
		name string
		next []skillCaseResult
		want string
	}{
		{"improvement", []skillCaseResult{pass("a"), pass("b"), fail("c")}, "candidate_preferred_for_planning"},
		{"regression", []skillCaseResult{fail("a"), pass("b"), pass("c")}, "retain_baseline"},
		{"tie", base, "retain_baseline"},
		{"incomplete", []skillCaseResult{pass("a"), pass("b"), {ID: "c", Status: "incomplete"}}, "incomplete"},
		{"mismatched cases", []skillCaseResult{pass("b"), pass("a"), fail("c")}, "incomplete"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := skillComparison{BaselineResults: base, CandidateResults: tc.next}
			decideSkillComparison(&out)
			if out.Decision != tc.want {
				t.Fatalf("got %s, want %s", out.Decision, tc.want)
			}
		})
	}
}

func TestSkillCaseRequiresCoverageAndNoBlockers(t *testing.T) {
	item := skillCase{ID: "case", Requirements: []string{"movement"}}
	plan := ProductionPlan{Status: "candidate_only", RequirementCoverage: []productionRequirementCoverage{
		{Status: "covered", RecipeRequirementIDs: []string{"movement"}},
	}}
	if scoreSkillCase(item, plan).Status != "passed" {
		t.Fatal("covered case should pass planning check")
	}
	plan.Blockers = []string{"missing plugin"}
	if scoreSkillCase(item, plan).Status != "failed" {
		t.Fatal("blocked case must fail")
	}
	plan.Blockers = nil
	plan.RequirementCoverage[0].Status = "partial"
	if scoreSkillCase(item, plan).Status != "failed" {
		t.Fatal("partial coverage must fail")
	}
}

func TestSkillSuiteRejectsDuplicateRequestsAndUnknownIDs(t *testing.T) {
	base := Recipe{Requirements: []recipeRequirement{{ID: "movement"}}}
	suite := skillSuite{Cases: []skillCase{
		{ID: "a", Request: "Move in a valley", Requirements: []string{"movement"}},
		{ID: "b", Request: "Move in a forest", Requirements: []string{"movement"}},
	}}
	if err := validateSkillSuite(suite, base); err != nil {
		t.Fatal(err)
	}
	suite.Cases[1].Request = suite.Cases[0].Request
	if validateSkillSuite(suite, base) == nil {
		t.Fatal("duplicate requests accepted")
	}
	suite.Cases[1].Request = "Move in a forest"
	suite.Cases[1].Requirements = []string{"invented"}
	if validateSkillSuite(suite, base) == nil {
		t.Fatal("unknown requirement accepted")
	}
}

func TestSkillRevisionPreservesEvidenceAndMandatoryRequirements(t *testing.T) {
	ref := artifact.Ref{}
	base := Recipe{ID: "recipe", Version: 1, Goal: "game", Platform: "browser",
		Requirements: []recipeRequirement{{ID: "movement", Priority: "must", Statement: "Move"}},
		Facts:        []recipeFact{{ID: "fact", Text: "original"}},
		Gaps:         []recipeGap{{ID: "gap", Status: "unresolved"}},
	}
	child := base
	child.Version, child.Parent = 2, &ref
	if err := validateSkillRevision(base, child, ref); err != nil {
		t.Fatal(err)
	}
	child.Facts = []recipeFact{{ID: "fact", Text: "changed"}}
	if validateSkillRevision(base, child, ref) == nil {
		t.Fatal("changed source fact accepted")
	}
	child = base
	child.Version, child.Parent = 2, &ref
	child.Requirements = nil
	if validateSkillRevision(base, child, ref) == nil {
		t.Fatal("dropped mandatory requirement accepted")
	}
	child = base
	child.Version, child.Parent = 3, &ref
	if validateSkillRevision(base, child, ref) == nil {
		t.Fatal("non-direct revision accepted")
	}
}
