package main

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func productionTestFixture(t *testing.T) (productionModelInput, Recipe, productionProposal) {
	t.Helper()
	request := []byte("# Product\nBuild a browser game.\n")
	inv, err := inventory(nil, nil, request)
	if err != nil {
		t.Fatal(err)
	}
	requestRef := artifact.Ref{}
	requestFact := productionRequestFact(inv, requestRef, request)
	learnedFact := recipeFact{
		ID: "fact-learned-1234567890", Origin: "source_candidate", Status: "candidate_only",
		Text:     "The tutorial targets browser games.",
		Evidence: []recipeCitation{{Kind: "tutorial", ObjectID: "tutorial-object", Quote: "browser games"}},
	}
	learnedGap := recipeGap{
		ID: "gap-learned-1234567890", Kind: "missing_method",
		Question: "How should assets be validated?", Status: "not_researched",
	}
	learnedCapability := recipeCapability{
		ID: "game_design", Name: "Game design", Purpose: "Interpret product requirements.",
		Owner: "agentfactory_ai", Status: "unverified",
		FactIDs: []string{learnedFact.ID}, Rationale: "The tutorial describes the product domain.",
	}
	learnedRequirement := recipeRequirement{
		ID: "browser_target", Statement: "The product runs in a browser.",
		Priority: "must", Basis: "source", FactIDs: []string{learnedFact.ID},
		Rationale: "The tutorial explicitly targets browser games.",
	}
	recipe := Recipe{
		ID: "recipe-1234567890abcdef", Version: 1, Status: "candidate_only",
		Validation: "structural_only", Execution: "not_executable",
		Title: "Browser game production", Goal: "Produce a browser game.", Platform: "HTML JavaScript Phaser",
		Facts: []recipeFact{learnedFact}, Gaps: []recipeGap{learnedGap},
		Requirements: []recipeRequirement{learnedRequirement},
		Capabilities: []recipeCapability{learnedCapability},
	}
	input := productionModelInput{
		RequestText: string(request), RequestRef: requestRef,
		RequestInventory: inv, RequestFact: requestFact, Recipe: productionContext(recipe),
	}
	proposal := productionProposal{
		Proposal: recipeProposal{
			Title: "Browser game production plan", Goal: "Build a browser game.",
			Platform: "HTML JavaScript Phaser", GoalFactIDs: []string{requestFact.ID},
			Inputs: []recipeField{{Name: "product_request", Type: "string", Required: true, Description: "The new product request."}},
			Requirements: []recipeRequirement{{
				ID: "build_game", Statement: "Build a browser game.", Priority: "must",
				Basis: "source", FactIDs: []string{requestFact.ID}, Rationale: "Directly requested by the user.",
			}},
			Capabilities: []recipeCapability{{
				ID: "game_design", Name: "Game design", Purpose: "Interpret product requirements.",
				Owner: "agentfactory_ai", Status: "unverified",
				FactIDs: []string{requestFact.ID}, Rationale: "AI performs product planning.",
			}},
			Steps: []recipeStep{{
				ID: "plan", Name: "Plan the game", Purpose: "Translate the request into a game plan.",
				Owner: "agentfactory_ai", Execution: "ai", CapabilityID: "game_design",
				Inputs:   []recipeField{{Name: "product_request", Type: "string", Required: true, Description: "The request."}},
				Bindings: []recipeBinding{{Input: "product_request", Source: "request", Output: "product_request"}},
				Outputs:  []recipeField{{Name: "plan", Type: "object", Required: true, Description: "Structured game plan."}},
				Basis:    "source", FactIDs: []string{requestFact.ID}, Rationale: "The request requires product planning.",
				AcceptanceCriteria: []string{"The plan preserves the browser target."},
			}},
			Verification: []recipeVerification{
				{ID: "automated", Kind: "automated_test", Targets: []string{"plan"}, Criteria: "The generated plan satisfies its structural contract.", Basis: "inferred", FactIDs: []string{learnedFact.ID}, Rationale: "Structural validation is repeatable."},
				{ID: "manual", Kind: "manual_review", Targets: []string{"plan"}, Criteria: "A human accepts product scope and fidelity.", Basis: "inferred", GapIDs: []string{learnedGap.ID}, Rationale: "Product intent requires human acceptance."},
			},
		},
		SourceCoverage: []productionSourceCoverage{
			{ObjectID: inv.Objects[0].ID, Disposition: "context", Reason: "Section heading only."},
			{ObjectID: inv.Objects[1].ID, Disposition: "requirement", RequirementIDs: []string{"build_game"}},
		},
		RequirementCoverage: []productionRequirementCoverage{{
			RequirementID: "build_game", Status: "covered",
			RecipeRequirementIDs: []string{"browser_target"}, Rationale: "The learned Recipe covers the browser target.",
		}},
		StepCoverage: []productionStepCoverage{{StepID: "plan", RequirementIDs: []string{"build_game"}}},
		NewGaps:      []recipeGap{},
	}
	return input, recipe, proposal
}

func TestProductionProposalFullCoverage(t *testing.T) {
	input, recipe, proposal := productionTestFixture(t)
	if err := validateProductionProposal(input, recipe, proposal); err != nil {
		t.Fatal(err)
	}
	if blockers := productionBlockers(proposal); len(blockers) != 0 {
		t.Fatalf("unexpected blockers: %v", blockers)
	}
}

func TestProductionProposalPartialAndNoCoverageAreExplicit(t *testing.T) {
	for _, status := range []string{"partial", "uncovered"} {
		t.Run(status, func(t *testing.T) {
			input, recipe, proposal := productionTestFixture(t)
			gap := recipeGap{
				ID: "gap-new-1234567890", Kind: "missing_method",
				Question: "How should the new feature be implemented?",
				Status:   "not_researched", Reason: "The learned Recipe does not teach this feature.",
			}
			proposal.NewGaps = []recipeGap{gap}
			coverage := &proposal.RequirementCoverage[0]
			coverage.Status = status
			coverage.GapIDs = []string{gap.ID}
			if status == "uncovered" {
				coverage.RecipeRequirementIDs = nil
			}
			if err := validateProductionProposal(input, recipe, proposal); err != nil {
				t.Fatal(err)
			}
			if blockers := productionBlockers(proposal); len(blockers) == 0 {
				t.Fatal("must requirement without full learned coverage was not blocked")
			}
		})
	}
}

func TestProductionProposalRequiresCompleteSourceCoverage(t *testing.T) {
	input, recipe, proposal := productionTestFixture(t)
	proposal.SourceCoverage = proposal.SourceCoverage[:1]
	if err := validateProductionProposal(input, recipe, proposal); err == nil {
		t.Fatal("accepted a request with an unaccounted source object")
	}
}

func TestProductionProposalRejectsFabricatedBindings(t *testing.T) {
	input, recipe, proposal := productionTestFixture(t)
	proposal.Proposal.Steps[0].Bindings[0].Output = "invented_request_field"
	if err := validateProductionProposal(input, recipe, proposal); err == nil {
		t.Fatal("accepted a fabricated request binding")
	}
	input, recipe, proposal = productionTestFixture(t)
	proposal.Proposal.Steps[0].Inputs[0].Type = "object"
	if err := validateProductionProposal(input, recipe, proposal); err == nil {
		t.Fatal("accepted a request binding with a mismatched type")
	}
}

func TestProductionPlanBlocksUnregisteredPluginForMustRequirement(t *testing.T) {
	input, recipe, proposal := productionTestFixture(t)
	recipe.Capabilities[0].Owner = "plugin"
	recipe.Capabilities[0].Status = "requires_registration"
	proposal.Proposal.Capabilities[0].Owner = "plugin"
	proposal.Proposal.Capabilities[0].Status = "requires_registration"
	proposal.Proposal.Steps[0].Owner = "plugin"
	proposal.Proposal.Steps[0].Execution = "tool"
	if err := validateProductionProposal(input, recipe, proposal); err != nil {
		t.Fatal(err)
	}
	if blockers := productionBlockers(proposal); len(blockers) == 0 {
		t.Fatal("unregistered plugin was treated as ready for a must requirement")
	}
}

func TestProductionPlanRejectsRewrittenLearnedCapability(t *testing.T) {
	input, recipe, proposal := productionTestFixture(t)
	proposal.Proposal.Capabilities[0].Purpose = "A different capability."
	if err := validateProductionProposal(input, recipe, proposal); err == nil {
		t.Fatal("accepted a rewritten learned capability contract")
	}
}

func TestProductionPlanCanonicalizationIsDeterministic(t *testing.T) {
	_, _, first := productionTestFixture(t)
	prepare := recipeStep{
		ID: "prepare", Name: "Prepare", Purpose: "Prepare planning context.",
		Owner: "agentfactory_ai", Execution: "ai", CapabilityID: "game_design",
		Inputs:   []recipeField{{Name: "product_request", Type: "string", Required: true, Description: "The request."}},
		Bindings: []recipeBinding{{Input: "product_request", Source: "request", Output: "product_request"}},
		Outputs:  []recipeField{{Name: "context", Type: "object", Required: true, Description: "Prepared context."}},
		Basis:    "source", FactIDs: []string{"fact-request-placeholder"},
		Rationale: "A preceding preparation step.", AcceptanceCriteria: []string{"Context is prepared."},
	}
	first.Proposal.Steps[0].DependsOn = []string{"prepare"}
	first.Proposal.Steps = append(first.Proposal.Steps, prepare)
	first.StepCoverage = append(first.StepCoverage, productionStepCoverage{StepID: "prepare", RequirementIDs: []string{"build_game"}})
	raw, err := json.Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	var second productionProposal
	if err := json.Unmarshal(raw, &second); err != nil {
		t.Fatal(err)
	}
	second.Proposal.Steps[0], second.Proposal.Steps[1] = second.Proposal.Steps[1], second.Proposal.Steps[0]
	a, err := json.Marshal(canonicalizeProductionProposal(first))
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(canonicalizeProductionProposal(second))
	if err != nil {
		t.Fatal(err)
	}
	if string(a) != string(b) {
		t.Fatal("canonical production plan depends on model step ordering")
	}
}

func TestDecisionDecoderRejectsUnknownAndTrailingProductionProposalFields(t *testing.T) {
	var proposal productionProposal
	if err := decodeDecision([]byte("{\"proposal\":{},\"unexpected\":true}"), &proposal); err == nil {
		t.Fatal("accepted an unknown model output field")
	}
	if err := decodeDecision([]byte("{\"proposal\":{}} {}"), &proposal); err == nil {
		t.Fatal("accepted trailing model output data")
	}
}

func TestProductionProposalRejectsOrphanGapAndFabricatedRequestEvidence(t *testing.T) {
	input, recipe, proposal := productionTestFixture(t)
	proposal.NewGaps = []recipeGap{{
		ID: "gap-orphan-1234567890", Kind: "missing_method",
		Question: "How should this be implemented?", Status: "not_researched",
		Reason: "No matching knowledge was found.",
	}}
	if err := validateProductionProposal(input, recipe, proposal); err == nil {
		t.Fatal("accepted an orphan knowledge gap that no request or requirement references")
	}

	input, recipe, proposal = productionTestFixture(t)
	input.RequestFact.Evidence[0].Quote = "fabricated request text"
	if err := validateProductionProposal(input, recipe, proposal); err == nil {
		t.Fatal("accepted fabricated request evidence")
	}
}

func TestProductionPlanBlocksHumanApprovalForMustRequirement(t *testing.T) {
	input, recipe, proposal := productionTestFixture(t)
	recipe.Capabilities[0].Owner = "human"
	recipe.Capabilities[0].Status = "human_required"
	proposal.Proposal.Capabilities[0].Owner = "human"
	proposal.Proposal.Capabilities[0].Status = "human_required"
	proposal.Proposal.Steps[0].Owner = "human"
	proposal.Proposal.Steps[0].Execution = "human"
	if err := validateProductionProposal(input, recipe, proposal); err != nil {
		t.Fatal(err)
	}
	if blockers := productionBlockers(proposal); len(blockers) == 0 {
		t.Fatal("human approval was treated as an automatically executable must requirement")
	}
}

func productionRecipeArtifact(t *testing.T, store artifact.Store) artifact.Ref {
	t.Helper()
	ctx := context.Background()
	inv := Inventory{
		Sources: map[string]string{"document": "source-hash"},
		Objects: []Object{{ID: "object-1", Text: "The game runs in a browser."}},
	}
	invRef, err := saveJSON(ctx, store, inv)
	if err != nil {
		t.Fatal(err)
	}
	chunkRef, err := saveJSON(ctx, store, inv)
	if err != nil {
		t.Fatal(err)
	}
	candidate := Candidate{
		Claims: []Claim{{
			ID: "claim-1", Statement: "The game runs in a browser.", Origin: "source",
			Evidence: []Evidence{{ObjectID: "object-1", Quote: "browser"}},
		}},
		Coverage: []Disposition{{ObjectID: "object-1", Status: "extracted"}},
	}
	candidateRef, err := saveJSON(ctx, store, candidate)
	if err != nil {
		t.Fatal(err)
	}
	pairRef, err := saveJSON(ctx, store, chunkReview{
		Chunk: chunkRef, Extraction: candidateRef, Review: candidateRef,
	})
	if err != nil {
		t.Fatal(err)
	}
	receiptRef, err := saveJSON(ctx, store, reconciliationReceipt{
		Status: "candidate_only",
		Output: &reconciliationOutput{
			Candidate: candidate, Decisions: []claimDecision{},
			Gaps: []knowledgeGap{{Kind: "missing_method", Question: "How are assets loaded?", Objects: []string{"object-1"}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	learningRef, err := saveJSON(ctx, store, learningReport{
		Status: "candidate_only", Inventory: invRef, Model: "fixture",
		ChunkReviews: []artifact.Ref{pairRef}, Reconciliations: []artifact.Ref{receiptRef},
	})
	if err != nil {
		t.Fatal(err)
	}
	recipe, err := compileRecipe(ctx, store, learningRef, nil, nil, "fixture", func(_ context.Context, input recipeCompileInput) (recipeProposal, error) {
		return recipeFixture(input), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	ref, err := saveJSON(ctx, store, recipe)
	if err != nil {
		t.Fatal(err)
	}
	return ref
}

func TestCompileProductionPlanFromImmutableRecipe(t *testing.T) {
	ctx := context.Background()
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	recipeRef := productionRecipeArtifact(t, store)
	request := []byte("# Product\nBuild a browser game.\n")
	called := false
	plan, err := compileProductionPlan(ctx, store, recipeRef, request, "fixture", func(ctx context.Context, input productionModelInput) (productionProposal, error) {
		called = true
		return fixtureProductionPlanner(ctx, input)
	})
	if err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("production planner was not invoked")
	}
	if plan.Status != "candidate_only" || plan.Validation != "structural_only" || plan.Execution != "not_executable" {
		t.Fatalf("unexpected production plan state: %+v", plan)
	}
	if plan.Recipe != recipeRef || plan.RecipeVersion != 1 || plan.RequestSHA256 != digest(request) {
		t.Fatalf("production plan lost immutable source identity: %+v", plan)
	}
	planRef, err := saveJSON(ctx, store, plan)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := artifact.ReadJSON[ProductionPlan](ctx, store, planRef, maxArtifact)
	if err != nil || loaded.ID != plan.ID || loaded.Request != plan.Request {
		t.Fatalf("production plan artifact did not round-trip: %+v %v", loaded, err)
	}
}

func fixtureProductionPlanner(_ context.Context, input productionModelInput) (productionProposal, error) {
	compileInput := recipeCompileInput{
		Facts: append(append([]recipeFact(nil), input.Recipe.Facts...), input.RequestFact),
		Gaps:  input.Recipe.Gaps,
	}
	proposal := recipeFixture(compileInput)
	proposal.GoalFactIDs = []string{input.RequestFact.ID}
	proposal.Requirements[0].FactIDs = []string{input.RequestFact.ID}
	proposal.Capabilities = proposal.Capabilities[:1]
	proposal.Capabilities[0].FactIDs = []string{input.RequestFact.ID}
	proposal.Steps = proposal.Steps[:1]
	proposal.Steps[0].FactIDs = []string{input.RequestFact.ID}
	for i := range proposal.Verification {
		proposal.Verification[i].Targets = []string{"plan"}
	}
	var sourceCoverage []productionSourceCoverage
	for _, object := range input.RequestInventory.Objects {
		if object.Kind == "heading" {
			sourceCoverage = append(sourceCoverage, productionSourceCoverage{
				ObjectID: object.ID, Disposition: "context", Reason: "Section heading.",
			})
		} else {
			sourceCoverage = append(sourceCoverage, productionSourceCoverage{
				ObjectID: object.ID, Disposition: "requirement", RequirementIDs: []string{proposal.Requirements[0].ID},
			})
		}
	}
	return productionProposal{
		Proposal: proposal, SourceCoverage: sourceCoverage,
		RequirementCoverage: []productionRequirementCoverage{{
			RequirementID: proposal.Requirements[0].ID, Status: "covered",
			RecipeRequirementIDs: []string{input.Recipe.Requirements[0].ID},
			Rationale:            "The learned Recipe covers this browser requirement.",
		}},
		StepCoverage: []productionStepCoverage{{
			StepID: proposal.Steps[0].ID, RequirementIDs: []string{proposal.Requirements[0].ID},
		}},
		NewGaps: []recipeGap{},
	}, nil
}
