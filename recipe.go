package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const (
	recipeSchemaVersion = "agentfactory.recipe/v1"
	maxRecipeInputBytes = 48 << 10
	maxRecipeFacts      = 2048
	maxRecipeGaps       = 2048
	maxRecipeSteps      = 256
	maxRecipeVersions   = 256
)

var recipeIdentifier = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)

type recipeCitation struct {
	Kind         string        `json:"kind"`
	ObjectID     string        `json:"object_id,omitempty"`
	Response     *artifact.Ref `json:"response,omitempty"`
	ExcerptIndex int           `json:"excerpt_index,omitempty"`
	Quote        string        `json:"quote"`
}

type recipeFact struct {
	ID               string            `json:"id"`
	Origin           string            `json:"origin"`
	Status           string            `json:"status"`
	Text             string            `json:"text"`
	Evidence         []recipeCitation  `json:"evidence"`
	PreservedDetails []PreservedDetail `json:"preserved_details,omitempty"`
	Receipt          artifact.Ref      `json:"receipt"`
}

type recipeGap struct {
	ID       string         `json:"id"`
	Kind     string         `json:"kind"`
	Question string         `json:"question"`
	Status   string         `json:"status"`
	Objects  []string       `json:"object_ids,omitempty"`
	Receipts []artifact.Ref `json:"receipts,omitempty"`
	Reason   string         `json:"reason,omitempty"`
}

type recipeCompileInput struct {
	Facts []recipeFact `json:"candidate_facts"`
	Gaps  []recipeGap  `json:"knowledge_gaps"`
}

type recipeRequirement struct {
	ID        string   `json:"id" schema:"required"`
	Statement string   `json:"statement" schema:"required"`
	Priority  string   `json:"priority" schema:"required"`
	Basis     string   `json:"basis" schema:"required"`
	FactIDs   []string `json:"fact_ids"`
	GapIDs    []string `json:"gap_ids"`
	Rationale string   `json:"rationale" schema:"required"`
}

type recipeCapability struct {
	ID        string   `json:"id" schema:"required"`
	Name      string   `json:"name" schema:"required"`
	Purpose   string   `json:"purpose" schema:"required"`
	Owner     string   `json:"owner" schema:"required"`
	Status    string   `json:"status" schema:"required"`
	FactIDs   []string `json:"fact_ids"`
	GapIDs    []string `json:"gap_ids"`
	Rationale string   `json:"rationale" schema:"required"`
}

type recipeField struct {
	Name        string `json:"name" schema:"required"`
	Type        string `json:"type" schema:"required"`
	Required    bool   `json:"required"`
	Description string `json:"description" schema:"required"`
}

type recipeBinding struct {
	Input  string `json:"input" schema:"required"`
	Source string `json:"source" schema:"required"`
	StepID string `json:"step_id,omitempty"`
	Output string `json:"output" schema:"required"`
}

type recipeStep struct {
	ID                 string          `json:"id" schema:"required"`
	Name               string          `json:"name" schema:"required"`
	Purpose            string          `json:"purpose" schema:"required"`
	Owner              string          `json:"owner" schema:"required"`
	Execution          string          `json:"execution" schema:"required"`
	CapabilityID       string          `json:"capability_id" schema:"required"`
	DependsOn          []string        `json:"depends_on"`
	Inputs             []recipeField   `json:"inputs"`
	Bindings           []recipeBinding `json:"bindings" schema:"required"`
	Outputs            []recipeField   `json:"outputs" schema:"required"`
	Basis              string          `json:"basis" schema:"required"`
	FactIDs            []string        `json:"fact_ids"`
	GapIDs             []string        `json:"gap_ids"`
	Rationale          string          `json:"rationale" schema:"required"`
	AcceptanceCriteria []string        `json:"acceptance_criteria" schema:"required"`
}

type recipeVerification struct {
	ID        string   `json:"id" schema:"required"`
	Kind      string   `json:"kind" schema:"required"`
	Targets   []string `json:"target_steps" schema:"required"`
	Criteria  string   `json:"criteria" schema:"required"`
	Basis     string   `json:"basis" schema:"required"`
	FactIDs   []string `json:"fact_ids"`
	GapIDs    []string `json:"gap_ids"`
	Rationale string   `json:"rationale" schema:"required"`
}

type recipeProposal struct {
	Title        string               `json:"title" schema:"required"`
	Goal         string               `json:"product_goal" schema:"required"`
	Platform     string               `json:"platform" schema:"required"`
	GoalFactIDs  []string             `json:"goal_fact_ids" schema:"required"`
	Inputs       []recipeField        `json:"inputs" schema:"required"`
	Requirements []recipeRequirement  `json:"requirements" schema:"required"`
	Capabilities []recipeCapability   `json:"capabilities" schema:"required"`
	Steps        []recipeStep         `json:"steps" schema:"required"`
	Verification []recipeVerification `json:"verification" schema:"required"`
}

type recipeFrameworkBoundary struct {
	StepHarbor   string `json:"stepharbor"`
	AgentFactory string `json:"agentfactory"`
	Plugins      string `json:"plugins"`
	Human        string `json:"human"`
}

type recipeProvenance struct {
	Learning  artifact.Ref   `json:"learning_report"`
	Inventory artifact.Ref   `json:"source_inventory"`
	Research  *artifact.Ref  `json:"research_report,omitempty"`
	Review    *artifact.Ref  `json:"review_report,omitempty"`
	Receipts  []artifact.Ref `json:"reconciliation_receipts"`
}

type Recipe struct {
	SchemaVersion string                  `json:"schema_version"`
	ID            string                  `json:"recipe_id"`
	Version       int                     `json:"version"`
	Parent        *artifact.Ref           `json:"parent,omitempty"`
	Status        string                  `json:"status"`
	Validation    string                  `json:"validation"`
	Execution     string                  `json:"execution_status"`
	Title         string                  `json:"title"`
	Goal          string                  `json:"product_goal"`
	Platform      string                  `json:"platform"`
	GoalFactIDs   []string                `json:"goal_fact_ids"`
	Inputs        []recipeField           `json:"inputs"`
	Boundary      recipeFrameworkBoundary `json:"framework_boundary"`
	Provenance    recipeProvenance        `json:"provenance"`
	Facts         []recipeFact            `json:"candidate_facts"`
	Gaps          []recipeGap             `json:"knowledge_gaps"`
	Requirements  []recipeRequirement     `json:"requirements"`
	Capabilities  []recipeCapability      `json:"capabilities"`
	Steps         []recipeStep            `json:"steps"`
	Verification  []recipeVerification    `json:"verification"`
}

type recipeCompiler func(context.Context, recipeCompileInput) (recipeProposal, error)

func validateCandidateSubset(inv Inventory, candidate Candidate) error {
	if len(candidate.Coverage) == 0 {
		return errors.New("candidate has no coverage")
	}
	objects := make(map[string]Object, len(inv.Objects))
	for _, o := range inv.Objects {
		objects[o.ID] = o
	}
	subset := Inventory{Sources: inv.Sources}
	seen := map[string]bool{}
	for _, d := range candidate.Coverage {
		o, ok := objects[d.ObjectID]
		if !ok || seen[d.ObjectID] {
			return errors.New("candidate coverage references unknown or duplicate source object")
		}
		seen[d.ObjectID] = true
		subset.Objects = append(subset.Objects, o)
	}
	return check(subset, candidate)
}

func appendRecipeGap(gaps *[]recipeGap, gap recipeGap) {
	for i := range *gaps {
		if (*gaps)[i].ID == gap.ID {
			return
		}
	}
	*gaps = append(*gaps, gap)
}

func collectReceiptFacts(ctx context.Context, store artifact.Store, inv Inventory, roots []artifact.Ref) ([]recipeFact, []recipeGap, []artifact.Ref, error) {
	var facts []recipeFact
	var gaps []recipeGap
	var receipts []artifact.Ref
	visited := map[artifact.Ref]bool{}
	factIDs := map[string]bool{}
	var visit func(artifact.Ref, int) error
	visit = func(ref artifact.Ref, depth int) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if visited[ref] {
			return nil
		}
		if depth > 16 || len(visited) >= maxResearchReceipts {
			return errors.New("recipe receipt traversal limit exceeded")
		}
		visited[ref] = true
		receipts = append(receipts, ref)
		receipt, err := artifact.ReadJSON[reconciliationReceipt](ctx, store, ref, maxArtifact)
		if err != nil {
			return err
		}
		if receipt.Status != "candidate_only" && receipt.Status != "unresolved" {
			return errors.New("invalid reconciliation receipt status")
		}
		if receipt.Status == "unresolved" {
			appendRecipeGap(&gaps, recipeGap{
				ID:   "gap-" + digest([]byte(ref.SHA256 + "\x00receipt"))[:16],
				Kind: "reconciliation", Question: "Review unresolved reconciliation receipt and its child evidence.",
				Status: "unresolved", Receipts: []artifact.Ref{ref}, Reason: receipt.Reason,
			})
		}
		if receipt.Output == nil {
			if receipt.Status == "candidate_only" {
				return errors.New("candidate-only reconciliation receipt has no output")
			}
		} else if err := validateCandidateSubset(inv, receipt.Output.Candidate); err != nil {
			if receipt.Status == "candidate_only" {
				return fmt.Errorf("candidate-only receipt failed structural validation: %w", err)
			}
			appendRecipeGap(&gaps, recipeGap{
				ID:   "gap-" + digest([]byte(ref.SHA256 + "\x00candidate-validation"))[:16],
				Kind: "candidate_validation", Question: "Review candidate claims that failed structural validation.",
				Status: "unresolved", Receipts: []artifact.Ref{ref}, Reason: err.Error(),
			})
		} else {
			for _, claim := range receipt.Output.Candidate.Claims {
				if receipt.Status != "candidate_only" || (claim.Origin != "source" && claim.Origin != "inferred") || len(claim.Evidence) == 0 {
					appendRecipeGap(&gaps, recipeGap{
						ID:   "gap-" + digest([]byte(ref.SHA256 + "\x00claim\x00" + claim.ID))[:16],
						Kind: "claim_review", Question: "Review claim: " + claim.Statement,
						Status: "unresolved", Receipts: []artifact.Ref{ref}, Reason: "Claim is not an evidence-backed candidate-only claim.",
					})
					continue
				}
				id := "fact-" + digest([]byte(ref.SHA256 + "\x00" + claim.ID))[:16]
				if factIDs[id] {
					continue
				}
				factIDs[id] = true
				origin := "source_candidate"
				if claim.Origin == "inferred" {
					origin = "inferred_candidate"
				}
				fact := recipeFact{ID: id, Origin: origin, Status: "candidate_only", Text: claim.Statement, PreservedDetails: append([]PreservedDetail(nil), claim.PreservedDetails...), Receipt: ref}
				for _, evidence := range claim.Evidence {
					fact.Evidence = append(fact.Evidence, recipeCitation{Kind: "tutorial", ObjectID: evidence.ObjectID, Quote: evidence.Quote})
				}
				facts = append(facts, fact)
			}
		}
		for _, child := range receipt.Children {
			if err := visit(child, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	for _, root := range roots {
		if err := visit(root, 0); err != nil {
			return nil, nil, nil, err
		}
	}
	return facts, gaps, receipts, nil
}

func collectExternalRecipeFacts(ctx context.Context, store artifact.Store, learningRef artifact.Ref, plan researchPlan, inv Inventory, reviewRef artifact.Ref) ([]recipeFact, map[string]reviewedGap, artifact.Ref, error) {
	review, err := artifact.ReadJSON[evidenceReviewReport](ctx, store, reviewRef, maxArtifact)
	if err != nil {
		return nil, nil, artifact.Ref{}, err
	}
	if review.Status != "unverified" || review.Model == "" || len(review.Items) != len(plan.Items) {
		return nil, nil, artifact.Ref{}, errors.New("invalid evidence review report")
	}
	research, err := artifact.ReadJSON[researchReport](ctx, store, review.Research, maxArtifact)
	if err != nil {
		return nil, nil, artifact.Ref{}, err
	}
	if research.Status != "external_unverified" || research.Pending != len(plan.Items)-len(research.Results) || len(research.Results) > len(plan.Items) {
		return nil, nil, artifact.Ref{}, errors.New("invalid research report")
	}
	storedPlan, err := artifact.ReadJSON[researchPlan](ctx, store, research.Plan, maxArtifact)
	if err != nil {
		return nil, nil, artifact.Ref{}, err
	}
	if storedPlan.Learning != learningRef {
		return nil, nil, artifact.Ref{}, errors.New("research report belongs to a different learning run")
	}
	reencoded, err := json.Marshal(plan)
	if err != nil || digest(reencoded) != research.Plan.SHA256 || int64(len(reencoded)) != research.Plan.Size {
		return nil, nil, artifact.Ref{}, errors.New("research plan does not match source receipts")
	}
	objects := make(map[string]Object, len(inv.Objects))
	for _, object := range inv.Objects {
		objects[object.ID] = object
	}
	facts := []recipeFact{}
	reviewedItems := map[string]reviewedGap{}
	for i, item := range plan.Items {
		reviewed := review.Items[i]
		if reviewed.ID != item.ID {
			return nil, nil, artifact.Ref{}, errors.New("review item identity mismatch")
		}
		if i < len(research.Results) {
			result := research.Results[i]
			if result.ID != item.ID || (result.Status != "failed" && result.Status != "external_unverified") ||
				(result.Response != nil) != (result.Status == "external_unverified") ||
				(result.Response == nil && reviewed.Response != nil) ||
				(result.Response != nil && (reviewed.Response == nil || *result.Response != *reviewed.Response)) {
				return nil, nil, artifact.Ref{}, errors.New("research response identity mismatch")
			}
		} else if reviewed.Response != nil {
			return nil, nil, artifact.Ref{}, errors.New("review references a response outside research report")
		}
		reviewedItems[item.ID] = reviewed
		if reviewed.Status != "candidate_only" {
			continue
		}
		if reviewed.Response == nil || len(reviewed.Assessments) != 2 {
			return nil, nil, artifact.Ref{}, errors.New("candidate-only review lacks response or both assessments")
		}
		raw, err := artifact.ReadJSON[json.RawMessage](ctx, store, *reviewed.Response, maxResearchResult)
		if err != nil {
			return nil, nil, artifact.Ref{}, err
		}
		excerpts, err := externalExcerpts(raw)
		if err != nil {
			return nil, nil, artifact.Ref{}, err
		}
		input := evidenceReviewInput{Gap: item.Gap, External: excerpts}
		for _, id := range item.Gap.Objects {
			object, ok := objects[id]
			if !ok {
				return nil, nil, artifact.Ref{}, errors.New("review gap references unknown source object")
			}
			input.Original = append(input.Original, object)
		}
		for _, assessment := range reviewed.Assessments {
			if err := validateEvidenceAssessment(input, assessment); err != nil {
				return nil, nil, artifact.Ref{}, errors.New("stored evidence assessment failed validation")
			}
		}
		if assessmentStatus(reviewed.Assessments[0], reviewed.Assessments[1]) != "candidate_only" {
			return nil, nil, artifact.Ref{}, errors.New("stored review assessments do not agree")
		}
		id := "fact-" + digest([]byte(reviewRef.SHA256 + "\x00" + item.ID))[:16]
		fact := recipeFact{ID: id, Origin: "external_candidate", Status: "candidate_only", Text: reviewed.Assessments[0].Answer, Receipt: reviewRef}
		for _, assessment := range reviewed.Assessments {
			for _, citation := range assessment.External {
				fact.Evidence = append(fact.Evidence, recipeCitation{Kind: "external", Response: reviewed.Response, ExcerptIndex: citation.Index, Quote: citation.Quote})
			}
			for _, citation := range assessment.Original {
				fact.Evidence = append(fact.Evidence, recipeCitation{Kind: "tutorial", ObjectID: citation.ObjectID, Quote: citation.Quote})
			}
		}
		facts = append(facts, fact)
	}
	return facts, reviewedItems, review.Research, nil
}

func collectRecipeKnowledge(ctx context.Context, store artifact.Store, learningRef artifact.Ref, reviewRef *artifact.Ref) (recipeCompileInput, recipeProvenance, error) {
	input := recipeCompileInput{Facts: []recipeFact{}, Gaps: []recipeGap{}}
	provenance := recipeProvenance{Learning: learningRef, Receipts: []artifact.Ref{}}
	learning, err := artifact.ReadJSON[learningReport](ctx, store, learningRef, maxArtifact)
	if err != nil {
		return input, provenance, err
	}
	if learning.Status != "candidate_only" && learning.Status != "unresolved" {
		return input, provenance, errors.New("learning report must be candidate_only or unresolved")
	}
	if len(learning.ChunkReviews) == 0 || len(learning.Reconciliations) == 0 {
		return input, provenance, errors.New("learning report lacks chunk reviews or reconciliation receipts")
	}
	inv, err := artifact.ReadJSON[Inventory](ctx, store, learning.Inventory, maxArtifact)
	if err != nil {
		return input, provenance, err
	}
	if len(inv.Objects) == 0 {
		return input, provenance, errors.New("source inventory is empty")
	}
	originalObjects := make(map[string]Object, len(inv.Objects))
	for _, object := range inv.Objects {
		if object.ID == "" || originalObjects[object.ID].ID != "" {
			return input, provenance, errors.New("invalid source inventory identities")
		}
		originalObjects[object.ID] = object
	}
	provenance.Inventory = learning.Inventory
	for i, limitation := range learning.EvidenceLimitations {
		appendRecipeGap(&input.Gaps, recipeGap{
			ID:   "gap-" + digest([]byte(learning.Inventory.SHA256 + "\x00evidence-limitation\x00" + strconv.Itoa(i)))[:16],
			Kind: "missing_visual_evidence", Question: limitation, Status: "context_unresolved",
			Reason: "The source inventory does not contain the missing modality; do not infer visual-only details.",
		})
	}
	chunkCoverage := map[string]bool{}
	for _, ref := range learning.ChunkReviews {
		pair, err := artifact.ReadJSON[chunkReview](ctx, store, ref, maxArtifact)
		if err != nil {
			return input, provenance, err
		}
		chunk, err := artifact.ReadJSON[Inventory](ctx, store, pair.Chunk, maxArtifact)
		if err != nil {
			return input, provenance, err
		}
		chunkSeen := map[string]bool{}
		for _, object := range chunk.Objects {
			original, ok := originalObjects[object.ID]
			if !ok || !sameObject(original, object) || chunkSeen[object.ID] || chunkCoverage[object.ID] {
				return input, provenance, errors.New("chunk review source does not match original inventory")
			}
			chunkSeen[object.ID], chunkCoverage[object.ID] = true, true
		}
		extraction, err := artifact.ReadJSON[Candidate](ctx, store, pair.Extraction, maxArtifact)
		if err != nil {
			return input, provenance, err
		}
		review, err := artifact.ReadJSON[Candidate](ctx, store, pair.Review, maxArtifact)
		if err != nil {
			return input, provenance, err
		}
		if err := check(chunk, extraction); err != nil {
			return input, provenance, err
		}
		if err := check(chunk, review); err != nil {
			return input, provenance, err
		}
		for _, id := range pair.Differences {
			if !containsObject(chunk, id) {
				return input, provenance, errors.New("chunk review difference references unknown object")
			}
			appendRecipeGap(&input.Gaps, recipeGap{ID: "gap-" + digest([]byte(ref.SHA256 + "\x00" + id))[:16], Kind: "blind_review_difference", Question: "Resolve extraction and blind-review disagreement for source object " + id + ".", Status: "unresolved", Receipts: []artifact.Ref{ref}})
		}
	}
	if len(chunkCoverage) != len(inv.Objects) {
		return input, provenance, errors.New("chunk reviews do not cover the full source inventory")
	}
	var facts []recipeFact
	var receiptGaps []recipeGap
	var receipts []artifact.Ref
	if learning.Domain != nil {
		facts, receiptGaps, receipts, err = collectDomainRecipeKnowledge(ctx, store, *learning.Domain)
	} else {
		facts, receiptGaps, receipts, err = collectReceiptFacts(ctx, store, inv, learning.Reconciliations)
	}
	if err != nil {
		return input, provenance, err
	}
	input.Facts = append(input.Facts, facts...)
	for _, gap := range receiptGaps {
		appendRecipeGap(&input.Gaps, gap)
	}
	provenance.Receipts = receipts
	plan, err := collectResearchPlan(ctx, store, learningRef)
	if err != nil {
		return input, provenance, err
	}
	for _, item := range plan.Items {
		appendRecipeGap(&input.Gaps, recipeGap{ID: item.ID, Kind: item.Gap.Kind, Question: item.Gap.Question, Status: "not_researched", Objects: item.Gap.Objects, Receipts: item.Receipts})
	}
	for _, ref := range plan.LocalReview {
		appendRecipeGap(&input.Gaps, recipeGap{ID: "gap-" + digest([]byte(ref.SHA256 + "\x00local-review"))[:16], Kind: "local_review", Question: "Review unresolved local reconciliation receipt.", Status: "unresolved", Receipts: []artifact.Ref{ref}})
	}
	if reviewRef != nil {
		externalFacts, reviewed, researchRef, err := collectExternalRecipeFacts(ctx, store, learningRef, plan, inv, *reviewRef)
		if err != nil {
			return input, provenance, err
		}
		input.Facts = append(input.Facts, externalFacts...)
		provenance.Review, provenance.Research = reviewRef, &researchRef
		for i := range input.Gaps {
			if item, ok := reviewed[input.Gaps[i].ID]; ok {
				input.Gaps[i].Status = item.Status
				if item.Status != "candidate_only" {
					input.Gaps[i].Reason = "External evidence has not resolved this gap."
				}
			}
		}
	}
	factSeen := map[string]bool{}
	for _, fact := range input.Facts {
		if factSeen[fact.ID] {
			return input, provenance, errors.New("duplicate candidate fact identity")
		}
		factSeen[fact.ID] = true
	}
	if len(input.Facts) == 0 {
		return input, provenance, errors.New("no evidence-backed candidate facts available for recipe compilation")
	}
	if len(input.Facts) > maxRecipeFacts || len(input.Gaps) > maxRecipeGaps {
		return input, provenance, errors.New("recipe knowledge exceeds item limits")
	}
	return input, provenance, nil
}

func containsObject(inv Inventory, id string) bool {
	for _, object := range inv.Objects {
		if object.ID == id {
			return true
		}
	}
	return false
}

func validateRecipeFields(fields []recipeField) error {
	seen := map[string]bool{}
	for _, field := range fields {
		if !recipeIdentifier.MatchString(field.Name) || seen[field.Name] || !validLabel(field.Description) {
			return errors.New("invalid contract field")
		}
		seen[field.Name] = true
		switch field.Type {
		case "string", "number", "integer", "boolean", "object", "array":
		default:
			if !isArtifactContract(field.Type) {
				return errors.New("invalid contract field type")
			}
		}
	}
	return nil
}

func validateRecipeBindings(requestInputs []recipeField, steps []recipeStep) error {
	requestFields := make(map[string]recipeField, len(requestInputs))
	for _, field := range requestInputs {
		requestFields[field.Name] = field
	}
	stepByID := make(map[string]recipeStep, len(steps))
	for _, step := range steps {
		stepByID[step.ID] = step
	}
	usedRequest := map[string]bool{}
	for _, step := range steps {
		inputFields := make(map[string]recipeField, len(step.Inputs))
		for _, field := range step.Inputs {
			inputFields[field.Name] = field
		}
		bound := map[string]bool{}
		for _, binding := range step.Bindings {
			target, ok := inputFields[binding.Input]
			if !ok || bound[binding.Input] {
				return errors.New("binding references an unknown or duplicate step input")
			}
			bound[binding.Input] = true
			var source recipeField
			switch binding.Source {
			case "request":
				if binding.StepID != "" {
					return errors.New("request binding cannot reference a workflow step")
				}
				var exists bool
				source, exists = requestFields[binding.Output]
				if !exists {
					return errors.New("request binding references an unknown request field")
				}
				usedRequest[binding.Output] = true
			case "step_output":
				if binding.StepID == "" || !contains(step.DependsOn, binding.StepID) {
					return errors.New("step output binding must reference a direct dependency")
				}
				parent, exists := stepByID[binding.StepID]
				if !exists {
					return errors.New("step output binding references an unknown dependency")
				}
				found := false
				for _, output := range parent.Outputs {
					if output.Name == binding.Output {
						source, found = output, true
						break
					}
				}
				if !found {
					return errors.New("step output binding references an unknown output field")
				}
			default:
				return errors.New("unsupported recipe binding source")
			}
			if source.Type != target.Type {
				return errors.New("recipe binding type mismatch")
			}
			if target.Required && !source.Required {
				return errors.New("required step input cannot bind to an optional source field")
			}
		}
		for _, input := range step.Inputs {
			if input.Required && !bound[input.Name] {
				return errors.New("required step input has no explicit binding")
			}
		}
	}
	for _, input := range requestInputs {
		if input.Required && !usedRequest[input.Name] {
			return errors.New("required product request input is not consumed by any step")
		}
	}
	return nil
}

func validateRecipeProposal(input recipeCompileInput, p recipeProposal) error {
	if !validLabel(p.Title) || strings.TrimSpace(p.Goal) == "" || len(p.Goal) > 2048 || !validLabel(p.Platform) {
		return errors.New("recipe title, product goal and platform are required")
	}
	if len(p.Inputs) == 0 || len(p.Inputs) > 64 {
		return errors.New("recipe needs a bounded top-level product request contract")
	}
	if err := validateRecipeFields(p.Inputs); err != nil {
		return err
	}
	facts := map[string]bool{}
	for _, fact := range input.Facts {
		if fact.ID == "" || facts[fact.ID] || fact.Status != "candidate_only" || strings.TrimSpace(fact.Text) == "" || len(fact.Evidence) == 0 {
			return errors.New("recipe input contains invalid or duplicate candidate fact")
		}
		switch fact.Origin {
		case "source_candidate", "inferred_candidate", "external_candidate", "request_candidate":
		default:
			return errors.New("recipe input contains an unknown candidate fact origin")
		}
		facts[fact.ID] = true
	}
	gaps := map[string]bool{}
	for _, gap := range input.Gaps {
		if gap.ID == "" || !validLabel(gap.Kind) || strings.TrimSpace(gap.Question) == "" || len(gap.Question) > 2048 || gaps[gap.ID] {
			return errors.New("recipe input contains invalid knowledge gap")
		}
		switch gap.Status {
		case "not_researched", "unresolved", "candidate_only", "conflict", "review_failed", "research_failed", "research_pending", "review_pending", "context_unresolved":
		default:
			return errors.New("recipe input contains an unknown knowledge gap state")
		}
		gaps[gap.ID] = true
	}
	checkRefs := func(factIDs, gapIDs []string) error {
		seen := map[string]bool{}
		for _, id := range factIDs {
			if !facts[id] || seen[id] {
				return errors.New("unknown or duplicate recipe fact reference")
			}
			seen[id] = true
		}
		seen = map[string]bool{}
		for _, id := range gapIDs {
			if !gaps[id] || seen[id] {
				return errors.New("unknown or duplicate recipe gap reference")
			}
			seen[id] = true
		}
		return nil
	}
	if len(p.GoalFactIDs) == 0 || checkRefs(p.GoalFactIDs, nil) != nil {
		return errors.New("product goal must cite candidate facts")
	}
	if len(p.Requirements) == 0 || len(p.Requirements) > 128 || len(p.Capabilities) == 0 || len(p.Capabilities) > 128 || len(p.Steps) == 0 || len(p.Steps) > maxRecipeSteps || len(p.Verification) < 2 || len(p.Verification) > 256 {
		return errors.New("recipe needs bounded requirements, capabilities, workflow steps and verification criteria")
	}
	requirementIDs := map[string]bool{}
	for _, r := range p.Requirements {
		if !recipeIdentifier.MatchString(r.ID) || requirementIDs[r.ID] || strings.TrimSpace(r.Statement) == "" || len(r.Statement) > 2048 || !validLabel(r.Rationale) {
			return errors.New("invalid recipe requirement")
		}
		requirementIDs[r.ID] = true
		if r.Priority != "must" && r.Priority != "should" && r.Priority != "could" {
			return errors.New("invalid requirement priority")
		}
		if r.Basis != "source" && r.Basis != "inferred" {
			return errors.New("invalid requirement basis")
		}
		if err := checkRefs(r.FactIDs, r.GapIDs); err != nil {
			return err
		}
		if r.Basis == "source" && len(r.FactIDs) == 0 || r.Basis == "inferred" && len(r.FactIDs)+len(r.GapIDs) == 0 {
			return errors.New("requirement lacks provenance")
		}
	}
	capabilities := map[string]recipeCapability{}
	for _, c := range p.Capabilities {
		if !recipeIdentifier.MatchString(c.ID) || capabilities[c.ID].ID != "" || !validLabel(c.Name) || strings.TrimSpace(c.Purpose) == "" || len(c.Purpose) > 1024 || !validLabel(c.Rationale) {
			return errors.New("invalid recipe capability")
		}
		if err := checkRefs(c.FactIDs, c.GapIDs); err != nil {
			return err
		}
		if len(c.FactIDs)+len(c.GapIDs) == 0 {
			return errors.New("capability dependency lacks provenance")
		}
		switch c.Owner {
		case "plugin":
			if c.Status != "requires_registration" {
				return errors.New("plugins cannot be assumed registered")
			}
		case "agentfactory_ai":
			if c.Status != "unverified" {
				return errors.New("AI capability must remain unverified")
			}
		case "human":
			if c.Status != "human_required" {
				return errors.New("human capability must remain an approval requirement")
			}
		default:
			return errors.New("recipe model cannot assign framework ownership")
		}
		capabilities[c.ID] = c
	}
	stepIDs := map[string]recipeStep{}
	for _, s := range p.Steps {
		if !recipeIdentifier.MatchString(s.ID) || stepIDs[s.ID].ID != "" || !validLabel(s.Name) || strings.TrimSpace(s.Purpose) == "" || len(s.Purpose) > 2048 || !validLabel(s.Rationale) || len(s.AcceptanceCriteria) == 0 || len(s.AcceptanceCriteria) > 16 || len(s.Bindings) > 64 {
			return errors.New("invalid recipe workflow step")
		}
		if err := checkRefs(s.FactIDs, s.GapIDs); err != nil {
			return err
		}
		if s.Basis != "source" && s.Basis != "inferred" || s.Basis == "source" && len(s.FactIDs) == 0 || s.Basis == "inferred" && len(s.FactIDs)+len(s.GapIDs) == 0 {
			return errors.New("workflow step lacks valid provenance")
		}
		capability, ok := capabilities[s.CapabilityID]
		if !ok || capability.Owner != s.Owner {
			return errors.New("workflow step references unknown or mismatched capability")
		}
		switch s.Owner {
		case "agentfactory_ai":
			if s.Execution != "ai" {
				return errors.New("AI step must use ai execution")
			}
		case "plugin":
			if s.Execution != "tool" {
				return errors.New("plugin step must use tool execution")
			}
		case "human":
			if s.Execution != "human" {
				return errors.New("human step must use human execution")
			}
		default:
			return errors.New("workflow step cannot replace StepHarbor orchestration")
		}
		if len(s.Outputs) == 0 || len(s.Inputs) > 64 || len(s.Outputs) > 64 {
			return errors.New("workflow step requires bounded output contract")
		}
		if err := validateRecipeFields(s.Inputs); err != nil {
			return err
		}
		if err := validateRecipeFields(s.Outputs); err != nil {
			return err
		}
		for _, criterion := range s.AcceptanceCriteria {
			if strings.TrimSpace(criterion) == "" || len(criterion) > 512 {
				return errors.New("invalid step acceptance criterion")
			}
		}
		stepIDs[s.ID] = s
	}
	if err := validateRecipeBindings(p.Inputs, p.Steps); err != nil {
		return err
	}
	for id := range capabilities {
		used := false
		for _, step := range p.Steps {
			if step.CapabilityID == id {
				used = true
				break
			}
		}
		if !used {
			return errors.New("orphan capability dependency")
		}
	}
	indegree := map[string]int{}
	children := map[string][]string{}
	for id := range stepIDs {
		indegree[id] = 0
	}
	for _, step := range p.Steps {
		seen := map[string]bool{}
		for _, parent := range step.DependsOn {
			if parent == step.ID || stepIDs[parent].ID == "" || seen[parent] {
				return errors.New("unknown, duplicate or self-referencing workflow dependency")
			}
			seen[parent] = true
			indegree[step.ID]++
			children[parent] = append(children[parent], step.ID)
		}
	}
	queue := []string{}
	for id, degree := range indegree {
		if degree == 0 {
			queue = append(queue, id)
		}
	}
	visited := 0
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		visited++
		for _, child := range children[id] {
			indegree[child]--
			if indegree[child] == 0 {
				queue = append(queue, child)
			}
		}
	}
	if visited != len(stepIDs) {
		return errors.New("recipe workflow contains a dependency cycle")
	}
	verificationIDs := map[string]bool{}
	hasAutomated, hasManual := false, false
	for _, v := range p.Verification {
		if !recipeIdentifier.MatchString(v.ID) || verificationIDs[v.ID] || strings.TrimSpace(v.Criteria) == "" || len(v.Criteria) > 1024 || !validLabel(v.Rationale) {
			return errors.New("invalid recipe verification criterion")
		}
		verificationIDs[v.ID] = true
		switch v.Kind {
		case "automated_test", "static_check", "runtime_test", "manual_review", "artifact_inspection":
		default:
			return errors.New("invalid verification kind")
		}
		if v.Kind == "automated_test" {
			hasAutomated = true
		}
		if v.Kind == "manual_review" {
			hasManual = true
		}
		if len(v.Targets) == 0 {
			return errors.New("verification must target workflow steps")
		}
		for _, target := range v.Targets {
			if stepIDs[target].ID == "" {
				return errors.New("verification targets unknown step")
			}
		}
		if err := checkRefs(v.FactIDs, v.GapIDs); err != nil {
			return err
		}
		if len(v.FactIDs)+len(v.GapIDs) == 0 {
			return errors.New("verification criterion lacks provenance")
		}
		if v.Basis != "source" && v.Basis != "inferred" {
			return errors.New("invalid verification basis")
		}
	}
	if !hasAutomated || !hasManual {
		return errors.New("recipe must include automated and manual verification")
	}
	return nil
}

func validateRecipe(r Recipe) error {
	if r.SchemaVersion != recipeSchemaVersion || !recipeIdentifier.MatchString(r.ID) || !strings.HasPrefix(r.ID, "recipe-") || r.Version < 1 || r.Version > maxRecipeVersions || r.Status != "candidate_only" || r.Validation != "structural_only" || r.Execution != "not_executable" {
		return errors.New("invalid recipe envelope")
	}
	if r.Boundary.StepHarbor == "" || r.Boundary.AgentFactory == "" || r.Boundary.Plugins == "" || r.Boundary.Human == "" {
		return errors.New("missing framework responsibility boundary")
	}
	if r.Provenance.Learning.Validate() != nil || r.Provenance.Inventory.Validate() != nil || len(r.Provenance.Receipts) == 0 {
		return errors.New("incomplete recipe provenance")
	}
	for _, ref := range r.Provenance.Receipts {
		if ref.Validate() != nil {
			return errors.New("invalid receipt provenance")
		}
	}
	if r.Provenance.Review != nil && r.Provenance.Review.Validate() != nil || r.Provenance.Research != nil && r.Provenance.Research.Validate() != nil {
		return errors.New("invalid external research provenance")
	}
	input := recipeCompileInput{Facts: r.Facts, Gaps: r.Gaps}
	proposal := recipeProposal{Title: r.Title, Goal: r.Goal, Platform: r.Platform, GoalFactIDs: r.GoalFactIDs, Inputs: r.Inputs, Requirements: r.Requirements, Capabilities: []recipeCapability{}, Steps: r.Steps, Verification: r.Verification}
	frameworkCount := 0
	for _, capability := range r.Capabilities {
		if capability.Owner != "stepharbor" {
			if capability.ID == "stepharbor.workflow.dag" {
				return errors.New("model capability collides with StepHarbor framework dependency")
			}
			proposal.Capabilities = append(proposal.Capabilities, capability)
			continue
		}
		frameworkCount++
		if capability.ID != "stepharbor.workflow.dag" || capability.Status != "framework_dependency" || capability.Name != "StepHarbor workflow and server/runtime orchestration" || capability.Purpose == "" || capability.Rationale == "" {
			return errors.New("invalid StepHarbor framework dependency")
		}
	}
	if frameworkCount != 1 {
		return errors.New("recipe must declare exactly one StepHarbor orchestration dependency")
	}
	if err := validateRecipeProposal(input, proposal); err != nil {
		return err
	}
	if r.Version == 1 && r.Parent != nil || r.Version > 1 && r.Parent == nil {
		return errors.New("invalid recipe version ancestry")
	}
	if r.Parent != nil && r.Parent.Validate() != nil {
		return errors.New("invalid parent recipe reference")
	}
	return nil
}

func sameRecipeJSON(a, b any) bool {
	left, err := json.Marshal(a)
	if err != nil {
		return false
	}
	right, err := json.Marshal(b)
	return err == nil && string(left) == string(right)
}

func sameRecipeRef(a, b *artifact.Ref) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func validateRecipeEvidence(ctx context.Context, store artifact.Store, r Recipe) error {
	expectedInput, expectedProvenance, err := collectRecipeKnowledge(ctx, store, r.Provenance.Learning, r.Provenance.Review)
	if err != nil {
		return err
	}
	if r.Provenance.Inventory != expectedProvenance.Inventory ||
		!sameRecipeJSON(r.Provenance.Receipts, expectedProvenance.Receipts) ||
		!sameRecipeRef(r.Provenance.Research, expectedProvenance.Research) ||
		!sameRecipeRef(r.Provenance.Review, expectedProvenance.Review) ||
		!sameRecipeJSON(r.Facts, expectedInput.Facts) ||
		!sameRecipeJSON(r.Gaps, expectedInput.Gaps) {
		return errors.New("recipe facts, gaps or provenance do not match immutable source artifacts")
	}
	inv, err := artifact.ReadJSON[Inventory](ctx, store, r.Provenance.Inventory, maxArtifact)
	if err != nil {
		return err
	}
	objects := map[string]string{}
	for _, object := range inv.Objects {
		objects[object.ID] = object.Text
	}
	receipts := map[artifact.Ref]bool{}
	for _, ref := range r.Provenance.Receipts {
		receipts[ref] = true
	}
	if r.Provenance.Review != nil {
		receipts[*r.Provenance.Review] = true
	}
	responses := map[artifact.Ref]bool{}
	if r.Provenance.Research != nil {
		research, err := artifact.ReadJSON[researchReport](ctx, store, *r.Provenance.Research, maxArtifact)
		if err != nil {
			return err
		}
		if research.Status != "external_unverified" {
			return errors.New("invalid research provenance status")
		}
		for _, result := range research.Results {
			if result.Response != nil {
				responses[*result.Response] = true
			}
		}
	}
	if (r.Provenance.Review == nil) != (r.Provenance.Research == nil) {
		return errors.New("review and research provenance must be paired")
	}
	responseCache := map[artifact.Ref][]externalExcerpt{}
	factIDs := map[string]bool{}
	for _, fact := range r.Facts {
		if fact.ID == "" || factIDs[fact.ID] || fact.Status != "candidate_only" ||
			(fact.Origin != "source_candidate" && fact.Origin != "inferred_candidate" && fact.Origin != "external_candidate") ||
			strings.TrimSpace(fact.Text) == "" || len(fact.Evidence) == 0 || fact.Receipt.Validate() != nil || !receipts[fact.Receipt] {
			return errors.New("invalid or untraceable recipe candidate fact")
		}
		factIDs[fact.ID] = true
		for _, detail := range fact.PreservedDetails {
			switch detail.Kind {
			case "parameter", "condition", "sequence", "exception", "observed_result", "asset", "interaction", "other":
			default:
				return errors.New("invalid recipe preserved detail kind")
			}
			if strings.TrimSpace(detail.Text) == "" || len(detail.Evidence) == 0 {
				return errors.New("recipe preserved detail lacks exact evidence")
			}
			for _, evidence := range detail.Evidence {
				source, ok := objects[evidence.ObjectID]
				if !ok || strings.TrimSpace(evidence.Quote) == "" || !strings.Contains(source, evidence.Quote) || !strings.Contains(evidence.Quote, detail.Text) {
					return errors.New("recipe preserved detail does not match immutable source evidence")
				}
			}
		}
		for _, citation := range fact.Evidence {
			if strings.TrimSpace(citation.Quote) == "" {
				return errors.New("empty recipe evidence quote")
			}
			switch citation.Kind {
			case "tutorial":
				text, ok := objects[citation.ObjectID]
				if !ok || !strings.Contains(text, citation.Quote) || citation.Response != nil || citation.ExcerptIndex != 0 {
					return errors.New("recipe tutorial citation does not match source inventory")
				}
			case "external":
				if citation.Response == nil || citation.Response.Validate() != nil || !responses[*citation.Response] ||
					citation.ExcerptIndex < 1 || citation.ObjectID != "" {
					return errors.New("invalid external recipe citation reference")
				}
				excerpts, ok := responseCache[*citation.Response]
				if !ok {
					raw, e := artifact.ReadJSON[json.RawMessage](ctx, store, *citation.Response, maxResearchResult)
					if e != nil {
						return e
					}
					excerpts, e = externalExcerpts(raw)
					if e != nil {
						return e
					}
					responseCache[*citation.Response] = excerpts
				}
				found := false
				for _, excerpt := range excerpts {
					if excerpt.Index == citation.ExcerptIndex && strings.Contains(excerpt.Text, citation.Quote) {
						found = true
						break
					}
				}
				if !found {
					return errors.New("recipe external citation does not match stored MCP response")
				}
			default:
				return errors.New("unknown recipe citation kind")
			}
		}
	}
	for _, gap := range r.Gaps {
		if gap.ID == "" || strings.TrimSpace(gap.Question) == "" || gap.Kind == "" || gap.Status == "" {
			return errors.New("invalid recipe gap ledger entry")
		}
		for _, ref := range gap.Receipts {
			if ref.Validate() != nil {
				return errors.New("invalid recipe gap receipt reference")
			}
		}
	}
	return nil
}

func validateRecipeLineage(ctx context.Context, store artifact.Store, ref artifact.Ref, current Recipe) error {
	if err := ref.Validate(); err != nil {
		return errors.New("invalid recipe lineage reference")
	}
	stored, err := artifact.ReadJSON[Recipe](ctx, store, ref, maxArtifact)
	if err != nil {
		return err
	}
	if !sameRecipeJSON(stored, current) {
		return errors.New("recipe value does not match its immutable artifact reference")
	}
	current = stored
	if err := validateRecipe(current); err != nil {
		return err
	}
	if err := validateRecipeEvidence(ctx, store, current); err != nil {
		return err
	}
	seen := map[artifact.Ref]bool{ref: true}
	for current.Version > 1 {
		if len(seen) >= maxRecipeVersions || current.Parent == nil {
			return errors.New("recipe lineage is incomplete or exceeds the version limit")
		}
		parentRef := *current.Parent
		if seen[parentRef] {
			return errors.New("recipe lineage contains a repeated parent reference")
		}
		parent, err := artifact.ReadJSON[Recipe](ctx, store, parentRef, maxArtifact)
		if err != nil {
			return err
		}
		if err := validateRecipe(parent); err != nil {
			return fmt.Errorf("invalid parent recipe: %w", err)
		}
		if parent.ID != current.ID || parent.Version != current.Version-1 {
			return errors.New("recipe parent must have the same ID and immediately preceding version")
		}
		if err := validateRecipeEvidence(ctx, store, parent); err != nil {
			return fmt.Errorf("invalid parent recipe evidence: %w", err)
		}
		seen[parentRef] = true
		current = parent
	}
	if current.Parent != nil {
		return errors.New("first recipe version cannot have a parent")
	}
	return nil
}

func compileRecipe(ctx context.Context, store artifact.Store, learningRef artifact.Ref, reviewRef, previousRef *artifact.Ref, modelName string, compiler recipeCompiler) (Recipe, error) {
	out := Recipe{SchemaVersion: recipeSchemaVersion, Status: "candidate_only", Validation: "structural_only", Execution: "not_executable"}
	if modelName == "" || compiler == nil {
		return out, errors.New("recipe compiler model is required")
	}
	input, provenance, err := collectRecipeKnowledge(ctx, store, learningRef, reviewRef)
	if err != nil {
		return out, err
	}
	encoded, err := json.Marshal(input)
	if err != nil {
		return out, err
	}
	if len(encoded) > maxRecipeInputBytes {
		return out, fmt.Errorf("recipe input exceeds %d bytes; no source facts were truncated", maxRecipeInputBytes)
	}
	proposal, err := compiler(ctx, input)
	if err != nil {
		return out, err
	}
	if err = validateRecipeProposal(input, proposal); err != nil {
		return out, err
	}
	id := "recipe-" + digest([]byte(provenance.Inventory.SHA256))[:16]
	version := 1
	if previousRef != nil {
		previous, e := artifact.ReadJSON[Recipe](ctx, store, *previousRef, maxArtifact)
		if e != nil {
			return out, e
		}
		if e = validateRecipeLineage(ctx, store, *previousRef, previous); e != nil {
			return out, fmt.Errorf("previous recipe lineage is invalid: %w", e)
		}
		if previous.Version >= maxRecipeVersions {
			return out, errors.New("recipe version limit exceeded")
		}
		id, version = previous.ID, previous.Version+1
		parent := *previousRef
		out.Parent = &parent
	}
	out.ID, out.Version = id, version
	out.Title, out.Goal, out.Platform, out.GoalFactIDs = proposal.Title, proposal.Goal, proposal.Platform, proposal.GoalFactIDs
	out.Inputs = proposal.Inputs
	out.Boundary = recipeFrameworkBoundary{
		StepHarbor:   "StepHarbor owns DAG scheduling, dependency ordering, execution-state transitions, workflow run lifecycle and server/runtime lifecycle orchestration through registered framework capabilities; it does not generate product-specific code.",
		AgentFactory: "AgentFactory AI owns product interpretation, requirement synthesis, software design and code generation.",
		Plugins:      "Specialized tools and external services are plugin capabilities; each requires explicit registration, permission review and independent verification.",
		Human:        "Humans approve product decisions, security-sensitive actions and final acceptance.",
	}
	out.Provenance, out.Facts, out.Gaps = provenance, input.Facts, input.Gaps
	out.Requirements, out.Steps, out.Verification = proposal.Requirements, proposal.Steps, proposal.Verification
	out.Capabilities = append([]recipeCapability{{
		ID: "stepharbor.workflow.dag", Name: "StepHarbor workflow and server/runtime orchestration",
		Purpose: "Execute the declared dependency graph, own workflow state transitions and coordinate server/runtime lifecycle through registered StepHarbor capabilities.",
		Owner:   "stepharbor", Status: "framework_dependency",
		Rationale: "Framework responsibility is fixed by the AgentFactory architecture; concrete server/runtime operations still require capability-level verification and consumer acceptance tests.",
	}}, proposal.Capabilities...)
	if err := validateRecipe(out); err != nil {
		return Recipe{}, err
	}
	if err := validateRecipeEvidence(ctx, store, out); err != nil {
		return Recipe{}, err
	}
	return out, nil
}
