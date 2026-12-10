package main

import (
	"context"
	"strings"
	"testing"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func recipeFixture(input recipeCompileInput) recipeProposal {
	factID, gapID := input.Facts[0].ID, input.Gaps[0].ID
	return recipeProposal{
		Title: "Browser game production", Goal: "Produce a browser game.", Platform: "HTML JavaScript Phaser",
		GoalFactIDs:  []string{factID},
		Inputs:       []recipeField{{Name: "product_request", Type: "string", Required: true, Description: "The user's product request."}},
		Requirements: []recipeRequirement{{ID: "browser_target", Statement: "The game runs in a browser.", Priority: "must", Basis: "source", FactIDs: []string{factID}, Rationale: "Directly stated in source."}},
		Capabilities: []recipeCapability{
			{ID: "game_design", Name: "Game design", Purpose: "Interpret game requirements.", Owner: "agentfactory_ai", Status: "unverified", FactIDs: []string{factID}, Rationale: "Product reasoning is AI-owned."},
			{ID: "asset_tool", Name: "Asset processing", Purpose: "Prepare game assets.", Owner: "plugin", Status: "requires_registration", GapIDs: []string{gapID}, Rationale: "A dedicated plugin must be registered."},
		},
		Steps: []recipeStep{
			{ID: "plan", Name: "Plan game", Purpose: "Convert the product goal into a game plan.", Owner: "agentfactory_ai", Execution: "ai", CapabilityID: "game_design", Inputs: []recipeField{{Name: "product_request", Type: "string", Required: true, Description: "The user's product request."}}, Bindings: []recipeBinding{{Input: "product_request", Source: "request", Output: "product_request"}}, Outputs: []recipeField{{Name: "plan", Type: "object", Required: true, Description: "Structured game plan."}}, Basis: "source", FactIDs: []string{factID}, Rationale: "Grounded in browser game requirement.", AcceptanceCriteria: []string{"Plan includes browser target."}},
			{ID: "assets", Name: "Prepare assets", Purpose: "Prepare assets for the game.", Owner: "plugin", Execution: "tool", CapabilityID: "asset_tool", DependsOn: []string{"plan"}, Inputs: []recipeField{{Name: "plan", Type: "object", Required: true, Description: "Game plan."}}, Bindings: []recipeBinding{{Input: "plan", Source: "step_output", StepID: "plan", Output: "plan"}}, Outputs: []recipeField{{Name: "assets", Type: "array", Required: true, Description: "Prepared assets."}}, Basis: "inferred", GapIDs: []string{gapID}, Rationale: "Asset preparation is necessary but the exact tool is unknown.", AcceptanceCriteria: []string{"Asset outputs are inspectable."}},
		},
		Verification: []recipeVerification{
			{ID: "test", Kind: "automated_test", Targets: []string{"plan", "assets"}, Criteria: "Automated tests validate generated artifacts.", Basis: "inferred", FactIDs: []string{factID}, Rationale: "Required production quality gate."},
			{ID: "review", Kind: "manual_review", Targets: []string{"assets"}, Criteria: "Human reviews asset correctness.", Basis: "inferred", GapIDs: []string{gapID}, Rationale: "Asset fidelity needs human acceptance."},
		},
	}
}

func TestRecipeProposalValidation(t *testing.T) {
	input := recipeCompileInput{
		Facts: []recipeFact{{ID: "fact-1234567890abcdef", Origin: "source_candidate", Status: "candidate_only", Text: "The game runs in a browser.", Evidence: []recipeCitation{{Kind: "tutorial", ObjectID: "object-1", Quote: "browser"}}}},
		Gaps:  []recipeGap{{ID: "gap-1234567890abcdef", Kind: "missing_method", Question: "How are assets loaded?", Status: "not_researched"}},
	}
	proposal := recipeFixture(input)
	if err := validateRecipeProposal(input, proposal); err != nil {
		t.Fatal(err)
	}
	bad := recipeFixture(input)
	bad.Steps[0].Bindings = nil
	if err := validateRecipeProposal(input, bad); err == nil {
		t.Fatal("accepted required input without an explicit request binding")
	}
	bad = recipeFixture(input)
	bad.Steps[1].Bindings[0].Output = "missing"
	if err := validateRecipeProposal(input, bad); err == nil {
		t.Fatal("accepted binding to an unknown upstream output")
	}
	bad = recipeFixture(input)
	bad.Steps[1].Inputs[0].Type = "string"
	if err := validateRecipeProposal(input, bad); err == nil {
		t.Fatal("accepted mismatched input/output types")
	}
	bad = recipeFixture(input)
	bad.Steps[1].DependsOn = nil
	if err := validateRecipeProposal(input, bad); err == nil {
		t.Fatal("accepted data binding without a direct dependency")
	}
	bad = proposal
	bad.Steps = append([]recipeStep(nil), proposal.Steps...)
	bad.Steps[0].DependsOn = []string{"assets"}
	if err := validateRecipeProposal(input, bad); err == nil {
		t.Fatal("accepted cyclic workflow")
	}
	bad = proposal
	bad.Requirements = append([]recipeRequirement(nil), proposal.Requirements...)
	bad.Requirements[0].FactIDs = []string{"fabricated"}
	if err := validateRecipeProposal(input, bad); err == nil {
		t.Fatal("accepted fabricated provenance")
	}
	bad = proposal
	bad.Capabilities = append([]recipeCapability(nil), proposal.Capabilities...)
	bad.Capabilities[1].Status = "registered"
	if err := validateRecipeProposal(input, bad); err == nil {
		t.Fatal("assumed unregistered plugin was available")
	}
	bad = proposal
	bad.Steps = append([]recipeStep(nil), proposal.Steps...)
	bad.Steps[1].Outputs = []recipeField{{Name: "bad", Type: "binary", Description: "unsupported type"}}
	if err := validateRecipeProposal(input, bad); err == nil {
		t.Fatal("accepted invalid output contract")
	}
	bad = proposal
	bad.Verification = []recipeVerification{proposal.Verification[0]}
	if err := validateRecipeProposal(input, bad); err == nil {
		t.Fatal("accepted recipe without manual verification")
	}
}

func TestRecipeVersionChainAndImmutability(t *testing.T) {
	ctx := context.Background()
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	inv := Inventory{Sources: map[string]string{"document": "source-hash"}, Objects: []Object{{ID: "object-1", Text: "The game runs in a browser."}}}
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
			Evidence:         []Evidence{{ObjectID: "object-1", Quote: "browser"}},
			PreservedDetails: []PreservedDetail{{Kind: "parameter", Text: "browser", Evidence: []Evidence{{ObjectID: "object-1", Quote: "browser"}}}},
		}},
		Coverage: []Disposition{{ObjectID: "object-1", Status: "extracted"}},
	}
	candidateRef, err := saveJSON(ctx, store, candidate)
	if err != nil {
		t.Fatal(err)
	}
	pairRef, err := saveJSON(ctx, store, chunkReview{Chunk: chunkRef, Extraction: candidateRef, Review: candidateRef})
	if err != nil {
		t.Fatal(err)
	}
	receiptRef, err := saveJSON(ctx, store, reconciliationReceipt{
		Status: "candidate_only",
		Output: &reconciliationOutput{Candidate: candidate, Decisions: []claimDecision{}, Gaps: []knowledgeGap{{Kind: "missing_method", Question: "How are assets loaded?", Objects: []string{"object-1"}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	learningRef, err := saveJSON(ctx, store, learningReport{
		Status: "candidate_only", Inventory: invRef, Model: "fixture",
		EvidenceLimitations: []string{"Transcript-only: visual settings are not verified."},
		ChunkReviews:        []artifact.Ref{pairRef}, Reconciliations: []artifact.Ref{receiptRef},
	})
	if err != nil {
		t.Fatal(err)
	}
	compiler := func(_ context.Context, input recipeCompileInput) (recipeProposal, error) {
		return recipeFixture(input), nil
	}
	first, err := compileRecipe(ctx, store, learningRef, nil, nil, "fixture", compiler)
	if err != nil {
		t.Fatal(err)
	}
	if first.Version != 1 || first.Parent != nil || first.Execution != "not_executable" || validateRecipe(first) != nil {
		t.Fatalf("invalid first recipe: %+v", first)
	}
	if len(first.Facts[0].PreservedDetails) != 1 || first.Facts[0].PreservedDetails[0].Text != "browser" {
		t.Fatal("recipe compilation dropped exact preserved source details")
	}
	hasVisualGap := false
	for _, gap := range first.Gaps {
		if gap.Kind == "missing_visual_evidence" && gap.Status == "context_unresolved" {
			hasVisualGap = true
		}
	}
	if !hasVisualGap {
		t.Fatal("transcript-only source limitation was not carried into the Recipe gap ledger")
	}
	tampered := first
	tampered.Facts = append([]recipeFact(nil), first.Facts...)
	tampered.Facts[0].Text = "An injected unsupported claim."
	if err := validateRecipeEvidence(ctx, store, tampered); err == nil {
		t.Fatal("accepted Recipe facts detached from immutable learning evidence")
	}
	firstRef, err := saveJSON(ctx, store, first)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateRecipeLineage(ctx, store, firstRef, first); err != nil {
		t.Fatal("valid first version failed lineage validation:", err)
	}
	mismatched := first
	mismatched.Title = "not the referenced immutable Recipe"
	if err := validateRecipeLineage(ctx, store, firstRef, mismatched); err == nil {
		t.Fatal("accepted a Recipe value that differs from its artifact reference")
	}
	second, err := compileRecipe(ctx, store, learningRef, nil, &firstRef, "fixture", compiler)
	if err != nil {
		t.Fatal(err)
	}
	if second.ID != first.ID || second.Version != 2 || second.Parent == nil || *second.Parent != firstRef {
		t.Fatalf("invalid recipe lineage: %+v", second)
	}
	secondRef, err := saveJSON(ctx, store, second)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateRecipeLineage(ctx, store, secondRef, second); err != nil {
		t.Fatal("valid second version failed lineage validation:", err)
	}
	wrongParent := first
	wrongParent.ID = "recipe-unrelated"
	wrongParentRef, err := saveJSON(ctx, store, wrongParent)
	if err != nil {
		t.Fatal(err)
	}
	broken := first
	broken.Version = 2
	broken.Parent = &wrongParentRef
	brokenRef, err := saveJSON(ctx, store, broken)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateRecipeLineage(ctx, store, brokenRef, broken); err == nil {
		t.Fatal("accepted parent with a different Recipe ID")
	}
	loaded, err := artifact.ReadJSON[Recipe](ctx, store, firstRef, maxArtifact)
	if err != nil || loaded.Version != 1 {
		t.Fatal("previous immutable recipe changed", err)
	}
}

func TestRecipeImportsReviewedExternalEvidence(t *testing.T) {
	ctx := context.Background()
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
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
		Claims:   []Claim{{ID: "claim-1", Statement: "The game runs in a browser.", Origin: "source", Evidence: []Evidence{{ObjectID: "object-1", Quote: "browser"}}}},
		Coverage: []Disposition{{ObjectID: "object-1", Status: "extracted"}},
	}
	candidateRef, err := saveJSON(ctx, store, candidate)
	if err != nil {
		t.Fatal(err)
	}
	pairRef, err := saveJSON(ctx, store, chunkReview{Chunk: chunkRef, Extraction: candidateRef, Review: candidateRef})
	if err != nil {
		t.Fatal(err)
	}
	receiptRef, err := saveJSON(ctx, store, reconciliationReceipt{
		Status: "candidate_only",
		Output: &reconciliationOutput{Candidate: candidate, Decisions: []claimDecision{}, Gaps: []knowledgeGap{{Kind: "missing_method", Question: "How are assets loaded?", Objects: []string{"object-1"}}}},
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
	plan, err := collectResearchPlan(ctx, store, learningRef)
	if err != nil || len(plan.Items) != 1 {
		t.Fatalf("unexpected research plan: %+v %v", plan, err)
	}
	planRef, err := saveJSON(ctx, store, plan)
	if err != nil {
		t.Fatal(err)
	}
	raw := `{"content":[{"type":"text","text":"Use tile-based map chunks."}]}`
	responseRef, err := store.Put(ctx, strings.NewReader(raw), "application/json")
	if err != nil {
		t.Fatal(err)
	}
	researchRef, err := saveJSON(ctx, store, researchReport{
		Plan: planRef, Endpoint: "https://research.example/mcp", Tool: "search", Parameter: "query",
		Results: []researchResult{{ID: plan.Items[0].ID, Status: "external_unverified", Response: &responseRef}},
		Pending: 0, Status: "external_unverified",
	})
	if err != nil {
		t.Fatal(err)
	}
	assessment := evidenceAssessment{
		Status: "supports_candidate", Answer: "Tile-based map chunks are a viable approach.",
		Reason:   "The returned text explicitly describes the approach.",
		External: []externalCitation{{Index: 1, Quote: "Use tile-based map chunks."}},
		Original: []Evidence{{ObjectID: "object-1", Quote: "browser"}},
	}
	reviewRef, err := saveJSON(ctx, store, evidenceReviewReport{
		Research: researchRef, Model: "fixture", Calls: 2, Status: "unverified",
		Items: []reviewedGap{{
			ID: plan.Items[0].ID, Status: "candidate_only", Response: &responseRef,
			Assessments: []evidenceAssessment{assessment, assessment},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	input, provenance, err := collectRecipeKnowledge(ctx, store, learningRef, &reviewRef)
	if err != nil {
		t.Fatal(err)
	}
	var externalFound bool
	for _, fact := range input.Facts {
		if fact.Origin == "external_candidate" {
			externalFound = fact.Text == assessment.Answer && len(fact.Evidence) == 4
		}
	}
	if !externalFound || provenance.Review == nil || *provenance.Review != reviewRef || provenance.Research == nil || *provenance.Research != researchRef {
		t.Fatalf("reviewed external evidence was not retained: %+v %+v", input, provenance)
	}
	compiler := func(_ context.Context, input recipeCompileInput) (recipeProposal, error) {
		return recipeFixture(input), nil
	}
	recipe, err := compileRecipe(ctx, store, learningRef, &reviewRef, nil, "fixture", compiler)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateRecipeEvidence(ctx, store, recipe); err != nil {
		t.Fatal(err)
	}
}
