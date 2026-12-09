package main

import (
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

func TestDecodeProductionProposalRejectsUnknownAndTrailingFields(t *testing.T) {
	if _, err := decodeProductionProposal([]byte("{\"proposal\":{},\"unexpected\":true}")); err == nil {
		t.Fatal("accepted an unknown model output field")
	}
	if _, err := decodeProductionProposal([]byte("{\"proposal\":{}} {}")); err == nil {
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
