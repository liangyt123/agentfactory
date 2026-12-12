package main

import (
	"context"
	"strings"
	"testing"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestExperienceOptimizerRejectsUnrelatedAndFabricatedRecords(t *testing.T) {
	ctx := context.Background()
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	base := productionRecipeArtifact(t, store)
	record := skillExperience{SchemaVersion: "agentfactory.skill-experience/v1", SourceKind: "invented", Source: base, Recipe: base}
	ref, err := saveJSON(ctx, store, record)
	if err != nil {
		t.Fatal(err)
	}
	called := false
	optimizer := func(context.Context, Recipe, []skillExperience) (recipeProposal, error) {
		called = true
		return recipeProposal{}, nil
	}
	if _, err := optimizeSkillFromExperience(ctx, store, base, []artifact.Ref{ref}, "fixture", optimizer); err == nil || called {
		t.Fatal("fabricated experience reached optimizer")
	}
	record.Recipe = ref
	unrelated, err := saveJSON(ctx, store, record)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := loadSkillExperiences(ctx, store, base, []artifact.Ref{unrelated}); err == nil {
		t.Fatal("unrelated experience accepted")
	}
}

func TestExperienceFeedbackPreservesRecipeAndExcludesHoldout(t *testing.T) {
	ctx := context.Background()
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	base := productionRecipeArtifact(t, store)
	plan, err := compileProductionPlan(ctx, store, base, []byte("# Product\nBuild a browser game.\n"), "fixture", fixtureProductionPlanner)
	if err != nil {
		t.Fatal(err)
	}
	planRef, err := saveJSON(ctx, store, plan)
	if err != nil {
		t.Fatal(err)
	}
	output := gameGenerationFixture(t)
	candidate, err := generateGameCandidate(ctx, store, planRef, "fixture", func(context.Context, ProductionPlan, Recipe, []byte) (gameGenerationOutput, error) {
		return output, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	candidateRef, err := saveJSON(ctx, store, candidate)
	if err != nil {
		t.Fatal(err)
	}
	dev, holdout := runtimeSuiteFixture(), runtimeSuiteFixture()
	holdout.Cases[0].ID = "secret-holdout"
	holdout.Cases[0].Steps[1].Equals = "secret-answer"
	devRef, err := saveJSON(ctx, store, dev)
	if err != nil {
		t.Fatal(err)
	}
	heldRef, err := saveJSON(ctx, store, holdout)
	if err != nil {
		t.Fatal(err)
	}
	image := "local/verifier@sha256:" + strings.Repeat("a", 64)
	// This is a synthetic receipt fixture for lineage tests, not evidence of
	// an actual browser execution.
	receipt := runtimeReceipt{SchemaVersion: "agentfactory.runtime-receipt/v1", Candidate: candidateRef,
		Suite: devRef, Image: image, HarnessSHA256: digest([]byte(trustedBrowserVerifier)), Status: "failed",
		Results: runtimeOutput{Results: []runtimeCaseResult{{ID: dev.Cases[0].ID, Status: "failed",
			Steps: []runtimeStepResult{{Index: 0, Status: "passed"}, {Index: 1, Status: "failed", Observed: "not moved"}}}}}}
	receiptRef, err := saveJSON(ctx, store, receipt)
	if err != nil {
		t.Fatal(err)
	}
	report := gameCycleReport{SchemaVersion: "agentfactory.game-cycle/v1", Initial: candidateRef, Current: candidateRef,
		Development: devRef, Holdout: heldRef, Image: image, Status: "budget_exhausted",
		Attempts: []gameCycleAttempt{{Candidate: candidateRef, Receipt: receiptRef}}}
	source, err := saveJSON(ctx, store, report)
	if err != nil {
		t.Fatal(err)
	}
	experience, err := deriveSkillExperience(ctx, store, "game-cycle", source)
	if err != nil {
		t.Fatal(err)
	}
	if experience.Recipe != base || len(experience.Observations) != 1 ||
		experience.Observations[0].Outcome != "failed" ||
		!strings.Contains(experience.Observations[0].Detail, "not moved") ||
		strings.Contains(experience.Observations[0].Detail, "secret-answer") {
		t.Fatalf("unexpected experience: %+v", experience)
	}
	expRef, err := saveJSON(ctx, store, experience)
	if err != nil {
		t.Fatal(err)
	}
	optimizer := func(_ context.Context, baseline Recipe, notes []skillExperience) (recipeProposal, error) {
		if len(notes) != 1 || notes[0].Source != source {
			t.Fatal("missing experience")
		}
		c := productionContext(baseline)
		return recipeProposal{Title: baseline.Title + " revised", Goal: c.Goal, Platform: c.Platform,
			GoalFactIDs: baseline.GoalFactIDs, Inputs: baseline.Inputs, Requirements: c.Requirements,
			Capabilities: c.Capabilities, Steps: c.Steps, Verification: c.Verification}, nil
	}
	result, err := optimizeSkillFromExperience(ctx, store, base, []artifact.Ref{expRef}, "fixture", optimizer)
	if err != nil {
		t.Fatal(err)
	}
	child, err := artifact.ReadJSON[Recipe](ctx, store, result.Candidate, maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "candidate_only" || child.Version != 2 || child.Parent == nil || *child.Parent != base {
		t.Fatalf("optimization lost immutable ancestry: %+v", result)
	}
	if err := validateRecipeLineage(ctx, store, result.Candidate, child); err != nil {
		t.Fatal(err)
	}
	experience.Observations[0].Outcome = "passed"
	tampered, err := saveJSON(ctx, store, experience)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := loadSkillExperiences(ctx, store, base, []artifact.Ref{tampered}); err == nil {
		t.Fatal("modified observation accepted")
	}
	if _, err := loadSkillExperiences(ctx, store, base, []artifact.Ref{expRef, expRef}); err == nil {
		t.Fatal("duplicate experience accepted")
	}
}
