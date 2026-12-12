package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/liangyt123/stepharbor/plugins/artifact"
	"github.com/liangyt123/stepharbor/plugins/llm"
)

// The Recipe is the immutable skill revision. This evaluator measures only
// planning coverage against operator-authored held-out requests, not runtime
// behavior. It never modifies a Recipe or activates a candidate.
type skillCase struct {
	ID           string   `json:"id"`
	Request      string   `json:"request"`
	Requirements []string `json:"required_recipe_requirements"`
}

type skillSuite struct {
	Cases []skillCase `json:"cases"`
}

type skillCaseResult struct {
	ID       string        `json:"id"`
	Status   string        `json:"status"`
	Plan     *artifact.Ref `json:"plan,omitempty"`
	Missing  []string      `json:"missing_requirements"`
	Blockers []string      `json:"blockers"`
}

type skillComparison struct {
	SchemaVersion    string            `json:"schema_version"`
	Scope            string            `json:"scope"`
	Baseline         artifact.Ref      `json:"baseline"`
	Candidate        artifact.Ref      `json:"candidate"`
	Suite            artifact.Ref      `json:"suite"`
	Model            string            `json:"model"`
	BaselineResults  []skillCaseResult `json:"baseline_results"`
	CandidateResults []skillCaseResult `json:"candidate_results"`
	BaselinePassed   int               `json:"baseline_passed"`
	CandidatePassed  int               `json:"candidate_passed"`
	Regressions      []string          `json:"regressions"`
	Decision         string            `json:"decision"`
	Execution        string            `json:"execution_status"`
}

func validateSkillSuite(s skillSuite, baseline Recipe) error {
	if len(s.Cases) < 2 || len(s.Cases) > 32 {
		return errors.New("skill evaluation requires 2..32 independent cases")
	}
	known := map[string]bool{}
	for _, req := range baseline.Requirements {
		known[req.ID] = true
	}
	ids, requests := map[string]bool{}, map[string]bool{}
	for _, item := range s.Cases {
		request := strings.TrimSpace(item.Request)
		if !recipeIdentifier.MatchString(item.ID) || ids[item.ID] || request == "" ||
			len(item.Request) > maxProductionRequest || requests[request] ||
			len(item.Requirements) == 0 || len(item.Requirements) > maxRecipeSteps {
			return errors.New("invalid or duplicate skill evaluation case")
		}
		ids[item.ID], requests[request] = true, true
		seen := map[string]bool{}
		for _, id := range item.Requirements {
			if !known[id] || seen[id] {
				return fmt.Errorf("case %s has unknown or duplicate baseline requirement %s", item.ID, id)
			}
			seen[id] = true
		}
	}
	return nil
}

// Do not let a candidate optimize by silently changing the source facts,
// unresolved gaps, or contract of a mandatory baseline requirement.
func validateSkillRevision(baseline, candidate Recipe, baselineRef artifact.Ref) error {
	if candidate.ID != baseline.ID || candidate.Version != baseline.Version+1 ||
		candidate.Parent == nil || *candidate.Parent != baselineRef {
		return errors.New("candidate must be the direct immutable child of baseline")
	}
	if !sameRecipeJSON(baseline.Facts, candidate.Facts) ||
		!sameRecipeJSON(baseline.Gaps, candidate.Gaps) ||
		baseline.Goal != candidate.Goal || baseline.Platform != candidate.Platform ||
		!sameRecipeJSON(baseline.GoalFactIDs, candidate.GoalFactIDs) ||
		!sameRecipeJSON(baseline.Inputs, candidate.Inputs) {
		return errors.New("optimization cannot change the evidence ledger or product input contract")
	}
	next := map[string]recipeRequirement{}
	for _, req := range candidate.Requirements {
		next[req.ID] = req
	}
	for _, req := range baseline.Requirements {
		if req.Priority == "must" && !sameRecipeJSON(req, next[req.ID]) {
			return fmt.Errorf("mandatory requirement changed: %s", req.ID)
		}
	}
	return nil
}

func scoreSkillCase(item skillCase, plan ProductionPlan) skillCaseResult {
	out := skillCaseResult{ID: item.ID, Status: "failed", Missing: []string{}, Blockers: append([]string{}, plan.Blockers...)}
	covered := map[string]bool{}
	for _, entry := range plan.RequirementCoverage {
		if entry.Status == "covered" {
			for _, id := range entry.RecipeRequirementIDs {
				covered[id] = true
			}
		}
	}
	for _, id := range item.Requirements {
		if !covered[id] {
			out.Missing = append(out.Missing, id)
		}
	}
	if len(out.Missing) == 0 && len(out.Blockers) == 0 && plan.Status == "candidate_only" {
		out.Status = "passed"
	}
	return out
}

func decideSkillComparison(out *skillComparison) {
	out.Decision = "retain_baseline"
	out.Regressions = []string{}
	out.BaselinePassed, out.CandidatePassed = 0, 0
	if len(out.BaselineResults) == 0 || len(out.BaselineResults) != len(out.CandidateResults) {
		out.Decision = "incomplete"
		return
	}
	incomplete := false
	for i, baseline := range out.BaselineResults {
		candidate := out.CandidateResults[i]
		if baseline.ID != candidate.ID || (baseline.Status != "passed" && baseline.Status != "failed") ||
			(candidate.Status != "passed" && candidate.Status != "failed") {
			incomplete = true
			continue
		}
		if baseline.Status == "passed" {
			out.BaselinePassed++
			if candidate.Status != "passed" {
				out.Regressions = append(out.Regressions, baseline.ID)
			}
		}
		if candidate.Status == "passed" {
			out.CandidatePassed++
		}
	}
	if incomplete {
		out.Decision = "incomplete"
	} else if len(out.Regressions) == 0 && out.CandidatePassed > out.BaselinePassed {
		out.Decision = "candidate_preferred_for_planning"
	}
}

func evaluateSkillRevision(ctx context.Context, store artifact.Store, baselineRef, candidateRef artifact.Ref, suite skillSuite, model string, plannerFactory func(Recipe) productionPlanner) (skillComparison, error) {
	out := skillComparison{SchemaVersion: "agentfactory.skill-comparison/v1", Scope: "held_out_structural_planning_only", Baseline: baselineRef, Candidate: candidateRef, Model: model, Execution: "not_executable"}
	if store == nil || plannerFactory == nil || strings.TrimSpace(model) == "" {
		return out, errors.New("skill evaluation requires a store and explicit planner")
	}
	baseline, err := artifact.ReadJSON[Recipe](ctx, store, baselineRef, maxArtifact)
	if err != nil {
		return out, err
	}
	candidate, err := artifact.ReadJSON[Recipe](ctx, store, candidateRef, maxArtifact)
	if err != nil {
		return out, err
	}
	if err := validateRecipeLineage(ctx, store, baselineRef, baseline); err != nil {
		return out, err
	}
	if err := validateRecipeLineage(ctx, store, candidateRef, candidate); err != nil {
		return out, err
	}
	if err := validateSkillRevision(baseline, candidate, baselineRef); err != nil {
		return out, err
	}
	if err := validateSkillSuite(suite, baseline); err != nil {
		return out, err
	}
	out.Suite, err = saveJSON(ctx, store, suite)
	if err != nil {
		return out, err
	}
	planners := []productionPlanner{plannerFactory(baseline), plannerFactory(candidate)}
	for _, planner := range planners {
		if planner == nil {
			return out, errors.New("skill evaluation planner is unavailable")
		}
	}
	for _, item := range suite.Cases {
		// Run both versions for each held-out case; the planner receives the
		// request but never the evaluator's expected requirement IDs.
		for i, ref := range []artifact.Ref{baselineRef, candidateRef} {
			if err := ctx.Err(); err != nil {
				return out, err
			}
			plan, planErr := compileProductionPlan(ctx, store, ref, []byte(item.Request), model, planners[i])
			result := skillCaseResult{ID: item.ID, Status: "incomplete", Missing: []string{}, Blockers: []string{}}
			if planErr == nil {
				planRef, err := saveJSON(ctx, store, plan)
				if err != nil {
					return out, err
				}
				result = scoreSkillCase(item, plan)
				result.Plan = &planRef
			}
			if i == 0 {
				out.BaselineResults = append(out.BaselineResults, result)
			} else {
				out.CandidateResults = append(out.CandidateResults, result)
			}
		}
	}
	decideSkillComparison(&out)
	return out, nil
}

func runSkillEvaluate(args []string) error {
	fs := flag.NewFlagSet("skill-evaluate", flag.ContinueOnError)
	baselinePath := fs.String("baseline", "", "baseline Recipe artifact reference")
	candidatePath := fs.String("candidate", "", "candidate Recipe artifact reference")
	suitePath := fs.String("suite", "", "operator-authored held-out suite JSON")
	artifactDir := fs.String("artifacts", "data/artifacts", "private artifact store")
	budget := fs.Int("max-calls", 0, "exact model call budget: twice the case count")
	reconcile := fs.String("reconcile-catalog", "", "explicitly authorize planning-only automatic promotion or rollback in this local catalog")
	optimization := fs.String("optimization", "", "optimization report for training-request leakage check")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 || *suitePath == "" || (*optimization != "" && *reconcile == "") {
		return errors.New("skill-evaluate requires baseline, candidate and suite flags")
	}
	baseline, err := parseRecipeArtifactRef(*baselinePath)
	if err != nil || baseline == nil {
		return errors.New("invalid baseline reference")
	}
	candidate, err := parseRecipeArtifactRef(*candidatePath)
	if err != nil || candidate == nil {
		return errors.New("invalid candidate reference")
	}
	raw, err := readSource(*suitePath)
	if err != nil {
		return err
	}
	if len(raw) > 2<<20 {
		return errors.New("held-out suite exceeds 2 MiB")
	}
	var suite skillSuite
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&suite); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("trailing held-out suite data")
	}
	if len(suite.Cases) < 2 || len(suite.Cases) > 32 || *budget != 2*len(suite.Cases) {
		return errors.New("explicit max-calls must equal twice the 2..32 held-out cases")
	}
	cfg := llm.ChatConfig{
		Endpoint: os.Getenv("AF_ENDPOINT"), APIKey: os.Getenv("AF_API_KEY"), Model: os.Getenv("AF_MODEL"),
		MaxResponseBytes: 1 << 20,
		OutputConfig:     llm.OutputConfig{Timeout: 90 * time.Second, Structured: true, Retries: 0},
	}
	if err := cfg.Validate(); err != nil {
		return err
	}
	store, err := artifact.NewFilesystem(*artifactDir, maxArtifact)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
	defer cancel()
	report, err := evaluateSkillRevision(ctx, store, *baseline, *candidate, suite, cfg.Model, func(recipe Recipe) productionPlanner {
		return newProductionPlanner(cfg, recipe)
	})
	if err != nil {
		return err
	}
	ref, err := saveJSON(ctx, store, report)
	if err != nil {
		return err
	}
	if err := json.NewEncoder(os.Stdout).Encode(ref); err != nil {
		return err
	}
	if *reconcile != "" {
		opt, err := parseRecipeArtifactRef(*optimization)
		if err != nil {
			return err
		}
		// A tie or incomplete evaluation leaves the catalog untouched.
		if report.Decision != "candidate_preferred_for_planning" && len(report.Regressions) == 0 {
			return nil
		}
		_, err = mutateSkillCatalog(ctx, store, *reconcile, func(catalog *skillCatalog) error {
			return reconcileCatalogSkill(ctx, store, catalog, ref, opt)
		})
		return err
	}
	return nil
}
