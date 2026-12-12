package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const (
	productionSchemaVersion = "agentfactory.production-plan/v1"
	maxProductionRequest    = 64 << 10
	maxProductionObjects    = 256
	maxProductionInput      = 1 << 20
)

type productionRecipeContext struct {
	ID           string               `json:"recipe_id"`
	Version      int                  `json:"version"`
	Title        string               `json:"title"`
	Goal         string               `json:"product_goal"`
	Platform     string               `json:"platform"`
	Facts        []recipeFact         `json:"candidate_facts"`
	Gaps         []recipeGap          `json:"knowledge_gaps"`
	Requirements []recipeRequirement  `json:"requirements"`
	Capabilities []recipeCapability   `json:"product_capabilities"`
	Steps        []recipeStep         `json:"workflow_templates"`
	Verification []recipeVerification `json:"verification_templates"`
}

type productionModelInput struct {
	RequestText      string                  `json:"request_text"`
	RequestRef       artifact.Ref            `json:"request_artifact"`
	RequestInventory Inventory               `json:"request_inventory"`
	RequestFact      recipeFact              `json:"request_fact"`
	Recipe           productionRecipeContext `json:"learned_recipe"`
}

type productionSourceCoverage struct {
	ObjectID       string   `json:"object_id" schema:"required"`
	Disposition    string   `json:"disposition" schema:"required"`
	RequirementIDs []string `json:"requirement_ids"`
	GapIDs         []string `json:"gap_ids"`
	Reason         string   `json:"reason"`
}

type productionRequirementCoverage struct {
	RequirementID        string   `json:"requirement_id" schema:"required"`
	Status               string   `json:"status" schema:"required"`
	RecipeRequirementIDs []string `json:"reused_recipe_requirement_ids"`
	GapIDs               []string `json:"gap_ids"`
	Rationale            string   `json:"rationale" schema:"required"`
}

type productionStepCoverage struct {
	StepID         string   `json:"step_id" schema:"required"`
	RequirementIDs []string `json:"requirement_ids" schema:"required"`
}

type productionProposal struct {
	Proposal            recipeProposal                  `json:"proposal" schema:"required"`
	SourceCoverage      []productionSourceCoverage      `json:"source_coverage" schema:"required"`
	RequirementCoverage []productionRequirementCoverage `json:"requirement_coverage" schema:"required"`
	StepCoverage        []productionStepCoverage        `json:"step_coverage" schema:"required"`
	NewGaps             []recipeGap                     `json:"new_knowledge_gaps" schema:"required"`
}

type ProductionPlan struct {
	SchemaVersion       string                          `json:"schema_version"`
	ID                  string                          `json:"production_plan_id"`
	Status              string                          `json:"status"`
	Validation          string                          `json:"validation"`
	Execution           string                          `json:"execution_status"`
	Recipe              artifact.Ref                    `json:"recipe"`
	RecipeID            string                          `json:"recipe_id"`
	RecipeVersion       int                             `json:"recipe_version"`
	Request             artifact.Ref                    `json:"request"`
	RequestSHA256       string                          `json:"request_sha256"`
	Model               string                          `json:"model"`
	SourceCoverage      []productionSourceCoverage      `json:"source_coverage"`
	RequirementCoverage []productionRequirementCoverage `json:"requirement_coverage"`
	StepCoverage        []productionStepCoverage        `json:"step_coverage"`
	NewGaps             []recipeGap                     `json:"new_knowledge_gaps"`
	Proposal            recipeProposal                  `json:"proposal"`
	Blockers            []string                        `json:"blockers"`
}

type productionPlanner func(context.Context, productionModelInput) (productionProposal, error)

func productionContext(recipe Recipe) productionRecipeContext {
	capabilities := make([]recipeCapability, 0, len(recipe.Capabilities))
	for _, capability := range recipe.Capabilities {
		// StepHarbor is a fixed orchestration boundary, never an AI-generated product capability.
		if capability.Owner == "stepharbor" || capability.ID == "stepharbor.workflow.dag" {
			continue
		}
		capabilities = append(capabilities, capability)
	}
	return productionRecipeContext{
		ID: recipe.ID, Version: recipe.Version, Title: recipe.Title, Goal: recipe.Goal,
		Platform: recipe.Platform, Facts: recipe.Facts, Gaps: recipe.Gaps,
		Requirements: recipe.Requirements, Capabilities: capabilities,
		Steps: recipe.Steps, Verification: recipe.Verification,
	}
}

func productionRequestFact(inv Inventory, ref artifact.Ref, request []byte) recipeFact {
	fact := recipeFact{
		ID: "fact-request-" + digest(request)[:16], Origin: "request_candidate",
		Status: "candidate_only", Text: string(request), Receipt: ref,
	}
	for _, object := range inv.Objects {
		fact.Evidence = append(fact.Evidence, recipeCitation{
			Kind: "request", ObjectID: object.ID, Quote: object.Text,
		})
	}
	return fact
}

func validateProductionGap(gap recipeGap, known map[string]bool) error {
	if !recipeIdentifier.MatchString(gap.ID) || known[gap.ID] ||
		!validLabel(gap.Kind) || strings.TrimSpace(gap.Question) == "" ||
		len(gap.Question) > 2048 || strings.TrimSpace(gap.Reason) == "" ||
		len(gap.Reason) > 1024 {
		return errors.New("invalid, duplicate or unsupported production knowledge gap")
	}
	if gap.Status != "not_researched" && gap.Status != "unresolved" {
		return errors.New("production knowledge gaps must remain unresolved")
	}
	if len(gap.Receipts) != 0 || len(gap.Objects) != 0 {
		return errors.New("new production gaps cannot invent source receipts or object references")
	}
	return nil
}

func validateProductionProposal(input productionModelInput, recipe Recipe, out productionProposal) error {
	if len(input.RequestInventory.Objects) == 0 || len(input.RequestInventory.Objects) > maxProductionObjects {
		return errors.New("production request inventory is empty or exceeds its object limit")
	}
	if input.RequestFact.Origin != "request_candidate" || input.RequestFact.Status != "candidate_only" ||
		input.RequestFact.Text != input.RequestText || input.RequestFact.Receipt != input.RequestRef ||
		len(input.RequestFact.Evidence) != len(input.RequestInventory.Objects) {
		return errors.New("production request fact does not match its immutable request artifact")
	}
	requestObjects := make(map[string]Object, len(input.RequestInventory.Objects))
	for _, object := range input.RequestInventory.Objects {
		if object.ID == "" || requestObjects[object.ID].ID != "" {
			return errors.New("invalid or duplicate production request object")
		}
		requestObjects[object.ID] = object
	}
	seenRequestEvidence := map[string]bool{}
	for _, evidence := range input.RequestFact.Evidence {
		object, ok := requestObjects[evidence.ObjectID]
		if !ok || seenRequestEvidence[evidence.ObjectID] || evidence.Kind != "request" || evidence.Quote != object.Text ||
			!strings.Contains(input.RequestText, evidence.Quote) {
			return errors.New("production request evidence is not an exact, unique source quote")
		}
		seenRequestEvidence[evidence.ObjectID] = true
	}

	facts := append([]recipeFact(nil), recipe.Facts...)
	facts = append(facts, input.RequestFact)
	gaps := append([]recipeGap(nil), recipe.Gaps...)
	knownGaps := make(map[string]bool, len(gaps)+len(out.NewGaps))
	for _, gap := range gaps {
		knownGaps[gap.ID] = true
	}
	for _, gap := range out.NewGaps {
		if err := validateProductionGap(gap, knownGaps); err != nil {
			return err
		}
		knownGaps[gap.ID] = true
		gaps = append(gaps, gap)
	}
	compileInput := recipeCompileInput{Facts: facts, Gaps: gaps}
	if err := validateRecipeProposal(compileInput, out.Proposal); err != nil {
		return fmt.Errorf("production workflow contract: %w", err)
	}
	if !contains(out.Proposal.GoalFactIDs, input.RequestFact.ID) {
		return errors.New("production goal must be grounded in the new product request")
	}

	objectsCovered := map[string]bool{}
	sourceRequirements := map[string]bool{}
	referencedNewGaps := map[string]bool{}
	requirementIDs := map[string]recipeRequirement{}
	for _, requirement := range out.Proposal.Requirements {
		requirementIDs[requirement.ID] = requirement
	}
	for _, coverage := range out.SourceCoverage {
		object, ok := requestObjects[coverage.ObjectID]
		if !ok || objectsCovered[coverage.ObjectID] {
			return errors.New("source coverage references an unknown or duplicate request object")
		}
		objectsCovered[coverage.ObjectID] = true
		switch coverage.Disposition {
		case "requirement":
			if len(coverage.RequirementIDs) == 0 || strings.TrimSpace(coverage.Reason) != "" {
				return errors.New("requirement source coverage must identify requirements without a discard reason")
			}
			for _, id := range coverage.RequirementIDs {
				requirement, exists := requirementIDs[id]
				if !exists || requirement.Basis != "source" || !contains(requirement.FactIDs, input.RequestFact.ID) {
					return errors.New("source object maps to an unknown or ungrounded requirement")
				}
				sourceRequirements[id] = true
			}
		case "context":
			if len(coverage.RequirementIDs) != 0 || strings.TrimSpace(coverage.Reason) == "" || len(coverage.GapIDs) != 0 {
				return errors.New("context source coverage requires a reason and cannot silently map to requirements")
			}
		case "unclear":
			if len(coverage.RequirementIDs) != 0 || strings.TrimSpace(coverage.Reason) == "" || len(coverage.GapIDs) == 0 {
				return errors.New("unclear source coverage must create an explicit knowledge gap")
			}
		default:
			return errors.New("invalid production source disposition")
		}
		for _, id := range coverage.GapIDs {
			if !knownGaps[id] {
				return errors.New("source coverage references an unknown knowledge gap")
			}
			referencedNewGaps[id] = true
		}
		_ = object
	}
	if len(objectsCovered) != len(requestObjects) {
		return fmt.Errorf("production source coverage incomplete: %d/%d", len(objectsCovered), len(requestObjects))
	}
	for _, requirement := range out.Proposal.Requirements {
		if requirement.Basis == "source" && (!contains(requirement.FactIDs, input.RequestFact.ID) || !sourceRequirements[requirement.ID]) {
			return errors.New("source requirement is not tied to an exact request object")
		}
	}

	recipeRequirements := map[string]bool{}
	for _, requirement := range recipe.Requirements {
		recipeRequirements[requirement.ID] = true
	}
	requirementCoverage := map[string]productionRequirementCoverage{}
	for _, coverage := range out.RequirementCoverage {
		if _, ok := requirementIDs[coverage.RequirementID]; !ok || requirementCoverage[coverage.RequirementID].RequirementID != "" {
			return errors.New("unknown or duplicate requirement coverage")
		}
		if !validLabel(coverage.Rationale) {
			return errors.New("requirement coverage rationale is required")
		}
		switch coverage.Status {
		case "covered":
			if len(coverage.RecipeRequirementIDs) == 0 || len(coverage.GapIDs) != 0 {
				return errors.New("covered requirements must map to learned requirements and have no unresolved gap")
			}
		case "partial":
			if len(coverage.GapIDs) == 0 {
				return errors.New("partially covered requirements must expose unresolved gaps")
			}
		case "uncovered":
			if len(coverage.RecipeRequirementIDs) != 0 || len(coverage.GapIDs) == 0 {
				return errors.New("uncovered requirements must not claim learned coverage and must expose a gap")
			}
		default:
			return errors.New("invalid requirement coverage status")
		}
		seenRecipeRequirements := map[string]bool{}
		for _, id := range coverage.RecipeRequirementIDs {
			if !recipeRequirements[id] || seenRecipeRequirements[id] {
				return errors.New("requirement coverage references an unknown or duplicate learned requirement")
			}
			seenRecipeRequirements[id] = true
		}
		for _, id := range coverage.GapIDs {
			if !knownGaps[id] {
				return errors.New("requirement coverage references an unknown knowledge gap")
			}
			referencedNewGaps[id] = true
		}
		requirementCoverage[coverage.RequirementID] = coverage
	}
	if len(requirementCoverage) != len(requirementIDs) {
		return errors.New("production requirement coverage is incomplete")
	}
	for _, gap := range out.NewGaps {
		if !referencedNewGaps[gap.ID] {
			return errors.New("orphan production knowledge gap is not linked to a request or requirement")
		}
	}

	learnedCapabilities := map[string]recipeCapability{}
	for _, capability := range recipe.Capabilities {
		if capability.Owner != "stepharbor" && capability.ID != "stepharbor.workflow.dag" {
			learnedCapabilities[capability.ID] = capability
		}
	}
	for _, capability := range out.Proposal.Capabilities {
		if capability.Owner == "stepharbor" || capability.ID == "stepharbor.workflow.dag" {
			return errors.New("StepHarbor orchestration cannot be reassigned as a product capability")
		}
		if learned, ok := learnedCapabilities[capability.ID]; ok &&
			(learned.Owner != capability.Owner || learned.Status != capability.Status ||
				learned.Name != capability.Name || learned.Purpose != capability.Purpose) {
			return errors.New("production plan rewrites a learned capability contract")
		}
	}

	stepIDs := map[string]bool{}
	for _, step := range out.Proposal.Steps {
		stepIDs[step.ID] = true
	}
	stepCoverage := map[string]bool{}
	coveredRequirements := map[string]bool{}
	for _, coverage := range out.StepCoverage {
		if !stepIDs[coverage.StepID] || stepCoverage[coverage.StepID] || len(coverage.RequirementIDs) == 0 {
			return errors.New("unknown, duplicate or unlinked production step coverage")
		}
		stepCoverage[coverage.StepID] = true
		seenRequirements := map[string]bool{}
		for _, id := range coverage.RequirementIDs {
			if _, ok := requirementIDs[id]; !ok || seenRequirements[id] {
				return errors.New("step coverage references an unknown or duplicate requirement")
			}
			seenRequirements[id] = true
			coveredRequirements[id] = true
		}
	}
	if len(stepCoverage) != len(stepIDs) || len(coveredRequirements) != len(requirementIDs) {
		return errors.New("every production step and requirement must have an explicit coverage mapping")
	}
	return nil
}

func canonicalizeProductionProposal(out productionProposal) productionProposal {
	sort.Strings(out.Proposal.GoalFactIDs)
	sort.Slice(out.Proposal.Inputs, func(i, j int) bool { return out.Proposal.Inputs[i].Name < out.Proposal.Inputs[j].Name })
	sort.Slice(out.Proposal.Requirements, func(i, j int) bool { return out.Proposal.Requirements[i].ID < out.Proposal.Requirements[j].ID })
	sort.Slice(out.Proposal.Capabilities, func(i, j int) bool { return out.Proposal.Capabilities[i].ID < out.Proposal.Capabilities[j].ID })
	for i := range out.Proposal.Steps {
		step := &out.Proposal.Steps[i]
		sort.Strings(step.DependsOn)
		sort.Strings(step.FactIDs)
		sort.Strings(step.GapIDs)
		sort.Slice(step.Inputs, func(a, b int) bool { return step.Inputs[a].Name < step.Inputs[b].Name })
		sort.Slice(step.Outputs, func(a, b int) bool { return step.Outputs[a].Name < step.Outputs[b].Name })
		sort.Slice(step.Bindings, func(a, b int) bool { return step.Bindings[a].Input < step.Bindings[b].Input })
		sort.Strings(step.AcceptanceCriteria)
	}
	byID := make(map[string]recipeStep, len(out.Proposal.Steps))
	indegree := make(map[string]int, len(out.Proposal.Steps))
	children := make(map[string][]string, len(out.Proposal.Steps))
	for _, step := range out.Proposal.Steps {
		byID[step.ID] = step
		indegree[step.ID] = len(step.DependsOn)
		for _, parent := range step.DependsOn {
			children[parent] = append(children[parent], step.ID)
		}
	}
	var ready []string
	for id, degree := range indegree {
		if degree == 0 {
			ready = append(ready, id)
		}
	}
	sort.Strings(ready)
	ordered := make([]recipeStep, 0, len(byID))
	for len(ready) > 0 {
		id := ready[0]
		ready = ready[1:]
		ordered = append(ordered, byID[id])
		for _, child := range children[id] {
			indegree[child]--
			if indegree[child] == 0 {
				ready = append(ready, child)
				sort.Strings(ready)
			}
		}
	}
	if len(ordered) == len(byID) {
		out.Proposal.Steps = ordered
	}
	sort.Slice(out.Proposal.Verification, func(i, j int) bool { return out.Proposal.Verification[i].ID < out.Proposal.Verification[j].ID })
	for i := range out.Proposal.Verification {
		sort.Strings(out.Proposal.Verification[i].Targets)
		sort.Strings(out.Proposal.Verification[i].FactIDs)
		sort.Strings(out.Proposal.Verification[i].GapIDs)
	}
	sort.Slice(out.SourceCoverage, func(i, j int) bool { return out.SourceCoverage[i].ObjectID < out.SourceCoverage[j].ObjectID })
	sort.Slice(out.RequirementCoverage, func(i, j int) bool {
		return out.RequirementCoverage[i].RequirementID < out.RequirementCoverage[j].RequirementID
	})
	for i := range out.RequirementCoverage {
		sort.Strings(out.RequirementCoverage[i].RecipeRequirementIDs)
		sort.Strings(out.RequirementCoverage[i].GapIDs)
	}
	sort.Slice(out.StepCoverage, func(i, j int) bool { return out.StepCoverage[i].StepID < out.StepCoverage[j].StepID })
	for i := range out.StepCoverage {
		sort.Strings(out.StepCoverage[i].RequirementIDs)
	}
	sort.Slice(out.NewGaps, func(i, j int) bool { return out.NewGaps[i].ID < out.NewGaps[j].ID })
	return out
}

func productionBlockers(out productionProposal) []string {
	requirements := map[string]recipeRequirement{}
	for _, requirement := range out.Proposal.Requirements {
		requirements[requirement.ID] = requirement
	}
	steps := map[string]recipeStep{}
	for _, step := range out.Proposal.Steps {
		steps[step.ID] = step
	}
	capabilities := map[string]recipeCapability{}
	for _, capability := range out.Proposal.Capabilities {
		capabilities[capability.ID] = capability
	}
	var blockers []string
	for _, coverage := range out.RequirementCoverage {
		requirement := requirements[coverage.RequirementID]
		if requirement.Priority == "must" && coverage.Status != "covered" {
			blockers = append(blockers, "must requirement "+requirement.ID+" is "+coverage.Status)
		}
	}
	for _, mapping := range out.StepCoverage {
		step := steps[mapping.StepID]
		capability := capabilities[step.CapabilityID]
		for _, requirementID := range mapping.RequirementIDs {
			if requirements[requirementID].Priority != "must" {
				continue
			}
			if capability.Owner == "plugin" {
				blockers = append(blockers, "must requirement "+requirementID+" depends on plugin capability "+capability.ID+" requiring registration")
			}
			if capability.Owner == "human" {
				blockers = append(blockers, "must requirement "+requirementID+" requires human approval at capability "+capability.ID)
			}
		}
	}
	sort.Strings(blockers)
	return dedupeProductionStrings(blockers)
}

func dedupeProductionStrings(items []string) []string {
	if len(items) == 0 {
		return []string{}
	}
	sort.Strings(items)
	out := items[:0]
	for _, item := range items {
		if len(out) == 0 || out[len(out)-1] != item {
			out = append(out, item)
		}
	}
	return out
}

func compileProductionPlan(ctx context.Context, store artifact.Store, recipeRef artifact.Ref, request []byte, modelName string, planner productionPlanner) (ProductionPlan, error) {
	var plan ProductionPlan
	if store == nil || planner == nil || modelName == "" || len(request) == 0 || len(request) > maxProductionRequest {
		return plan, errors.New("production planning requires a recipe, request up to 64 KiB and an explicit model")
	}
	recipe, err := artifact.ReadJSON[Recipe](ctx, store, recipeRef, maxArtifact)
	if err != nil {
		return plan, err
	}
	if err := validateRecipeLineage(ctx, store, recipeRef, recipe); err != nil {
		return plan, fmt.Errorf("learned Recipe is invalid: %w", err)
	}
	requestInventory, err := inventory(nil, nil, request)
	if err != nil {
		return plan, err
	}
	if len(requestInventory.Objects) > maxProductionObjects {
		return plan, errors.New("production request exceeds the 256 source-object limit")
	}
	requestRef, err := store.Put(ctx, strings.NewReader(string(request)), "text/plain; charset=utf-8")
	if err != nil {
		return plan, err
	}
	requestFact := productionRequestFact(requestInventory, requestRef, request)
	input := productionModelInput{
		RequestText: string(request), RequestRef: requestRef,
		RequestInventory: requestInventory, RequestFact: requestFact,
		Recipe: productionContext(recipe),
	}
	payload, err := json.Marshal(input)
	if err != nil {
		return plan, err
	}
	if len(payload) > maxProductionInput {
		return plan, fmt.Errorf("production model input exceeds %d bytes; no knowledge was truncated", maxProductionInput)
	}
	proposal, err := planner(ctx, input)
	if err != nil {
		return plan, err
	}
	if err := validateProductionProposal(input, recipe, proposal); err != nil {
		return plan, err
	}
	proposal = canonicalizeProductionProposal(proposal)
	blockers := productionBlockers(proposal)
	status := "candidate_only"
	if len(blockers) > 0 {
		status = "blocked"
	}
	plan = ProductionPlan{
		SchemaVersion: productionSchemaVersion,
		ID:            "production-" + digest([]byte(recipeRef.SHA256 + ":" + requestRef.SHA256))[:16],
		Status:        status, Validation: "structural_only", Execution: "not_executable",
		Recipe: recipeRef, RecipeID: recipe.ID, RecipeVersion: recipe.Version,
		Request: requestRef, RequestSHA256: requestRef.SHA256, Model: modelName,
		SourceCoverage:      proposal.SourceCoverage,
		RequirementCoverage: proposal.RequirementCoverage,
		StepCoverage:        proposal.StepCoverage, NewGaps: proposal.NewGaps,
		Proposal: proposal.Proposal, Blockers: blockers,
	}
	return plan, nil
}

func decodeProductionProposal(raw []byte) (productionProposal, error) {
	var proposal productionProposal
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&proposal); err != nil {
		return proposal, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		if err == nil {
			return proposal, errors.New("trailing production proposal data")
		}
		return proposal, err
	}
	return proposal, nil
}

func readProductionBlob(ctx context.Context, store artifact.Store, ref artifact.Ref, limit int64) ([]byte, error) {
	if ref.Validate() != nil || ref.Size <= 0 || ref.Size > limit {
		return nil, errors.New("invalid or oversized generation artifact")
	}
	reader, err := store.Open(ctx, ref)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	raw, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) != ref.Size || digest(raw) != ref.SHA256 {
		return nil, errors.New("generation artifact digest or size mismatch")
	}
	return raw, nil
}

func loadProductionPlan(ctx context.Context, store artifact.Store, ref artifact.Ref) (ProductionPlan, Recipe, []byte, error) {
	var plan ProductionPlan
	var recipe Recipe
	raw, err := readProductionBlob(ctx, store, ref, maxArtifact)
	if err != nil {
		return plan, recipe, nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&plan); err != nil {
		return plan, recipe, nil, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return plan, recipe, nil, errors.New("trailing production plan data")
	}
	recipe, err = artifact.ReadJSON[Recipe](ctx, store, plan.Recipe, maxArtifact)
	if err != nil {
		return plan, recipe, nil, err
	}
	if err := validateRecipeLineage(ctx, store, plan.Recipe, recipe); err != nil {
		return plan, recipe, nil, err
	}
	request, err := readProductionBlob(ctx, store, plan.Request, maxProductionRequest)
	if err != nil {
		return plan, recipe, nil, err
	}
	if plan.SchemaVersion != productionSchemaVersion || plan.RecipeID != recipe.ID ||
		plan.RecipeVersion != recipe.Version || plan.RequestSHA256 != plan.Request.SHA256 ||
		plan.ID != "production-"+digest([]byte(plan.Recipe.SHA256 + ":" + plan.Request.SHA256))[:16] ||
		plan.Validation != "structural_only" || plan.Execution != "not_executable" ||
		(plan.Status != "candidate_only" && plan.Status != "blocked") || strings.TrimSpace(plan.Model) == "" {
		return plan, recipe, nil, errors.New("production plan is blocked or has inconsistent provenance")
	}
	inv, err := inventory(nil, nil, request)
	if err != nil {
		return plan, recipe, nil, err
	}
	input := productionModelInput{
		RequestText: string(request), RequestRef: plan.Request, RequestInventory: inv,
		RequestFact: productionRequestFact(inv, plan.Request, request), Recipe: productionContext(recipe),
	}
	proposal := productionProposal{
		Proposal: plan.Proposal, SourceCoverage: plan.SourceCoverage,
		RequirementCoverage: plan.RequirementCoverage, StepCoverage: plan.StepCoverage, NewGaps: plan.NewGaps,
	}
	if err := validateProductionProposal(input, recipe, proposal); err != nil {
		return plan, recipe, nil, err
	}
	blockers := productionBlockers(proposal)
	expectedStatus := "candidate_only"
	if len(blockers) != 0 {
		expectedStatus = "blocked"
	}
	if plan.Status != expectedStatus || !sameRecipeJSON(blockers, plan.Blockers) {
		return plan, recipe, nil, errors.New("production plan blocker ledger does not match its proposal")
	}
	return plan, recipe, request, nil
}
