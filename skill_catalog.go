package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const maxCatalogSkills = 128

type catalogRevision struct {
	Optimization *artifact.Ref `json:"optimization,omitempty"`
	Recipe       artifact.Ref  `json:"recipe"`
	Version      int           `json:"version"`
	Comparison   *artifact.Ref `json:"comparison,omitempty"`
}

type catalogSkill struct {
	ID      string            `json:"id"`
	Active  artifact.Ref      `json:"active"`
	History []catalogRevision `json:"history"`
}

type skillCatalog struct {
	LastAction    string                  `json:"last_action,omitempty"`
	LastEvidence  *artifact.Ref           `json:"last_evidence,omitempty"`
	SchemaVersion string                  `json:"schema_version"`
	Previous      *artifact.Ref           `json:"previous,omitempty"`
	Skills        map[string]catalogSkill `json:"skills"`
}

type skillSearchHit struct {
	ID      string       `json:"id"`
	Recipe  artifact.Ref `json:"recipe"`
	Version int          `json:"version"`
	Title   string       `json:"title"`
	Goal    string       `json:"goal"`
	Scope   string       `json:"scope"`
	Score   int          `json:"score"`
}

func catalogRecipe(ctx context.Context, store artifact.Store, ref artifact.Ref) (Recipe, error) {
	r, err := artifact.ReadJSON[Recipe](ctx, store, ref, maxArtifact)
	if err == nil {
		err = validateRecipeLineage(ctx, store, ref, r)
	}
	return r, err
}

// Reconstruct the comparison from immutable plans, rather than trusting
// a declared score or the model's promotion recommendation.
func verifySkillComparison(ctx context.Context, store artifact.Store, ref artifact.Ref) (skillComparison, error) {
	report, err := artifact.ReadJSON[skillComparison](ctx, store, ref, maxArtifact)
	if err != nil {
		return report, err
	}
	if report.SchemaVersion != "agentfactory.skill-comparison/v1" ||
		report.Scope != "held_out_structural_planning_only" || report.Execution != "not_executable" ||
		strings.TrimSpace(report.Model) == "" {
		return report, errors.New("comparison scope is not eligible for planning promotion")
	}
	base, err := catalogRecipe(ctx, store, report.Baseline)
	if err != nil {
		return report, err
	}
	child, err := catalogRecipe(ctx, store, report.Candidate)
	if err != nil {
		return report, err
	}
	if err := validateSkillRevision(base, child, report.Baseline); err != nil {
		return report, err
	}
	suite, err := artifact.ReadJSON[skillSuite](ctx, store, report.Suite, maxArtifact)
	if err != nil {
		return report, err
	}
	if err := validateSkillSuite(suite, base); err != nil {
		return report, err
	}
	recomputed := report
	recomputed.BaselineResults, recomputed.CandidateResults = nil, nil
	for i, group := range [][]skillCaseResult{report.BaselineResults, report.CandidateResults} {
		if len(group) != len(suite.Cases) {
			return report, errors.New("comparison missing held-out cases")
		}
		recipe := report.Baseline
		if i == 1 {
			recipe = report.Candidate
		}
		for j, item := range suite.Cases {
			result := group[j]
			if result.ID != item.ID || result.Plan == nil {
				return report, errors.New("incomplete or mismatched held-out result")
			}
			plan, _, request, err := loadProductionPlan(ctx, store, *result.Plan)
			if err != nil {
				return report, err
			}
			if plan.Recipe != recipe || plan.Model != report.Model || string(request) != item.Request {
				return report, errors.New("comparison plan provenance mismatch")
			}
			score := scoreSkillCase(item, plan)
			score.Plan = result.Plan
			if !sameRecipeJSON(score, result) {
				return report, errors.New("comparison score differs from recomputed evidence")
			}
			if i == 0 {
				recomputed.BaselineResults = append(recomputed.BaselineResults, score)
			} else {
				recomputed.CandidateResults = append(recomputed.CandidateResults, score)
			}
		}
	}
	decideSkillComparison(&recomputed)
	if !sameRecipeJSON(recomputed, report) || recomputed.Decision == "incomplete" {
		return report, errors.New("comparison is incomplete or differs from recomputed evidence")
	}
	return recomputed, nil
}

// Reject exact reuse of requests that were used to optimize the candidate.
// This is a leakage check, not proof of semantic independence.
func checkOptimizationHoldout(ctx context.Context, store artifact.Store, comparison skillComparison, optimizationRef artifact.Ref) error {
	report, err := artifact.ReadJSON[skillOptimization](ctx, store, optimizationRef, maxArtifact)
	if err != nil {
		return err
	}
	if report.SchemaVersion != "agentfactory.skill-optimization/v1" || report.Status != "candidate_only" ||
		report.Baseline != comparison.Baseline || report.Candidate != comparison.Candidate {
		return errors.New("optimization does not match the evaluated candidate")
	}
	records, err := loadSkillExperiences(ctx, store, report.Baseline, report.Experience)
	if err != nil {
		return err
	}
	suite, err := artifact.ReadJSON[skillSuite](ctx, store, comparison.Suite, maxArtifact)
	if err != nil {
		return err
	}
	training := map[string]bool{}
	for _, record := range records {
		_, _, request, err := loadProductionPlan(ctx, store, record.Plan)
		if err != nil {
			return err
		}
		training[strings.TrimSpace(string(request))] = true
	}
	for _, item := range suite.Cases {
		if training[strings.TrimSpace(item.Request)] {
			return errors.New("held-out request was used in optimization experience")
		}
	}
	return nil
}

func newSkillCatalog() skillCatalog {
	return skillCatalog{SchemaVersion: "agentfactory.skill-catalog/v1", Skills: map[string]catalogSkill{}}
}

func loadSkillCatalog(ctx context.Context, store artifact.Store, path string) (skillCatalog, *artifact.Ref, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return newSkillCatalog(), nil, nil
	}
	if err != nil {
		return skillCatalog{}, nil, err
	}
	var ref artifact.Ref
	if len(raw) > 4096 || json.Unmarshal(raw, &ref) != nil || ref.Validate() != nil {
		return skillCatalog{}, nil, errors.New("invalid local catalog head")
	}
	catalog, err := artifact.ReadJSON[skillCatalog](ctx, store, ref, maxArtifact)
	if err != nil {
		return catalog, nil, err
	}
	if catalog.SchemaVersion != "agentfactory.skill-catalog/v1" || catalog.Skills == nil || len(catalog.Skills) > maxCatalogSkills {
		return catalog, nil, errors.New("invalid skill catalog")
	}
	for id, entry := range catalog.Skills {
		if id != entry.ID || !recipeIdentifier.MatchString(id) || len(entry.History) == 0 || len(entry.History) > maxRecipeVersions {
			return catalog, nil, errors.New("invalid skill catalog entry")
		}
		found := false
		for _, item := range entry.History {
			if item.Recipe.Validate() != nil || item.Version < 1 || item.Version > maxRecipeVersions {
				return catalog, nil, errors.New("invalid skill catalog history")
			}
			found = found || item.Recipe == entry.Active
		}
		if !found {
			return catalog, nil, errors.New("active skill missing from history")
		}
	}
	return catalog, &ref, nil
}

func registerCatalogSkill(ctx context.Context, store artifact.Store, catalog *skillCatalog, ref artifact.Ref) error {
	recipe, err := catalogRecipe(ctx, store, ref)
	if err != nil {
		return err
	}
	if _, exists := catalog.Skills[recipe.ID]; exists || len(catalog.Skills) >= maxCatalogSkills || recipe.Version != 1 {
		return errors.New("only a new first-version skill can be explicitly registered")
	}
	catalog.Skills[recipe.ID] = catalogSkill{ID: recipe.ID, Active: ref, History: []catalogRevision{{Recipe: ref, Version: 1}}}
	catalog.LastAction, catalog.LastEvidence = "register", &ref
	return nil
}

func promoteCatalogSkill(ctx context.Context, store artifact.Store, catalog *skillCatalog, comparisonRef artifact.Ref, optimizationRef *artifact.Ref) error {
	report, err := verifySkillComparison(ctx, store, comparisonRef)
	if err != nil {
		return err
	}
	if report.Decision != "candidate_preferred_for_planning" {
		return errors.New("candidate has no strict planning improvement")
	}
	if optimizationRef != nil {
		if err := checkOptimizationHoldout(ctx, store, report, *optimizationRef); err != nil {
			return err
		}
	}
	child, err := catalogRecipe(ctx, store, report.Candidate)
	if err != nil {
		return err
	}
	entry, ok := catalog.Skills[child.ID]
	if !ok || entry.Active != report.Baseline || len(entry.History) >= maxRecipeVersions {
		return errors.New("promotion baseline is not the current active skill")
	}
	for _, item := range entry.History {
		if item.Recipe == report.Candidate {
			return errors.New("previously promoted candidate cannot be promoted by replaying old evidence")
		}
	}
	entry.History = append(entry.History, catalogRevision{Recipe: report.Candidate, Version: child.Version, Comparison: &comparisonRef, Optimization: optimizationRef})
	entry.Active = report.Candidate
	catalog.Skills[child.ID] = entry
	catalog.LastAction, catalog.LastEvidence = "promote_planning", &comparisonRef
	return nil
}

func rollbackCatalogSkill(ctx context.Context, store artifact.Store, catalog *skillCatalog, id string, target artifact.Ref) error {
	entry, ok := catalog.Skills[id]
	if !ok || entry.Active == target {
		return errors.New("unknown skill or already active target")
	}
	active, err := catalogRecipe(ctx, store, entry.Active)
	if err != nil {
		return err
	}
	for _, item := range entry.History {
		if item.Recipe != target {
			continue
		}
		r, err := catalogRecipe(ctx, store, target)
		if err != nil {
			return err
		}
		if r.ID != id || r.Version >= active.Version {
			return errors.New("rollback target must be an earlier approved version")
		}
		// Require actual ancestry, not merely an older fork with the same ID.
		for active.Version > r.Version && active.Parent != nil {
			parent := *active.Parent
			if parent == target {
				entry.Active = target
				catalog.Skills[id] = entry
				catalog.LastAction, catalog.LastEvidence = "rollback", &target
				return nil
			}
			active, err = catalogRecipe(ctx, store, parent)
			if err != nil {
				return err
			}
		}
		return errors.New("rollback target is not an ancestor of the active skill")
	}
	return errors.New("rollback target was never approved in this catalog")
}

// Reconcile only the planning scope. A fresh, fully verified comparison
// can promote a direct child or roll back an active child on regression.
// Ties, incompleteness and stale comparisons never change the active head.
func reconcileCatalogSkill(ctx context.Context, store artifact.Store, catalog *skillCatalog, ref artifact.Ref, optimization *artifact.Ref) error {
	report, err := verifySkillComparison(ctx, store, ref)
	if err != nil {
		return err
	}
	r, err := catalogRecipe(ctx, store, report.Candidate)
	if err != nil {
		return err
	}
	entry, ok := catalog.Skills[r.ID]
	if !ok {
		return errors.New("comparison skill is not registered")
	}
	if entry.Active == report.Baseline && report.Decision == "candidate_preferred_for_planning" {
		return promoteCatalogSkill(ctx, store, catalog, ref, optimization)
	}
	if entry.Active == report.Candidate && len(report.Regressions) > 0 {
		if err := rollbackCatalogSkill(ctx, store, catalog, r.ID, report.Baseline); err != nil {
			return err
		}
		catalog.LastAction, catalog.LastEvidence = "rollback_planning_regression", &ref
		return nil
	}
	return errors.New("comparison does not justify a change to the current active skill")
}

func searchSkillCatalog(ctx context.Context, store artifact.Store, catalog skillCatalog, query, platform string, limit int) ([]skillSearchHit, error) {
	if limit < 1 || limit > 32 || len(query) > 512 {
		return nil, errors.New("invalid search bounds")
	}
	terms := strings.FieldsFunc(strings.ToLower(query), func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsPunct(r)
	})
	hits := []skillSearchHit{}
	for _, entry := range catalog.Skills {
		r, err := catalogRecipe(ctx, store, entry.Active)
		if err != nil {
			return nil, err
		}
		if platform != "" && !strings.EqualFold(platform, r.Platform) {
			continue
		}
		var content strings.Builder
		content.WriteString(r.Title + " " + r.Goal + " " + r.Platform)
		for _, req := range r.Requirements {
			content.WriteString(" " + req.Statement)
		}
		for _, fact := range r.Facts {
			content.WriteString(" " + fact.Text)
		}
		for _, cap := range r.Capabilities {
			content.WriteString(" " + cap.Name + " " + cap.Purpose)
		}
		haystack := strings.ToLower(content.String())
		score := 0
		seen := map[string]bool{}
		for _, term := range terms {
			if !seen[term] && strings.Contains(haystack, term) {
				score++
			}
			seen[term] = true
		}
		if len(terms) > 0 && score == 0 {
			continue
		}
		scope := "operator_seed_planning_only"
		for _, item := range entry.History {
			if item.Recipe == entry.Active && item.Comparison != nil {
				scope = "evaluated_planning_only"
			}
		}
		hits = append(hits, skillSearchHit{ID: r.ID, Recipe: entry.Active, Version: r.Version, Title: r.Title, Goal: r.Goal, Scope: scope, Score: score})
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Score == hits[j].Score {
			return hits[i].ID < hits[j].ID
		}
		return hits[i].Score > hits[j].Score
	})
	return hits[:min(limit, len(hits))], nil
}

// Serialize writers and atomically publish an immutable snapshot. A crash
// may leave a lock or an unreferenced snapshot, never a half-written head.
func mutateSkillCatalog(ctx context.Context, store artifact.Store, path string, change func(*skillCatalog) error) (artifact.Ref, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return artifact.Ref{}, err
	}
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return artifact.Ref{}, fmt.Errorf("catalog writer lock: %w", err)
	}
	defer os.Remove(path + ".lock")
	defer lock.Close()
	catalog, previous, err := loadSkillCatalog(ctx, store, path)
	if err != nil {
		return artifact.Ref{}, err
	}
	if err := change(&catalog); err != nil {
		return artifact.Ref{}, err
	}
	catalog.Previous = previous
	ref, err := saveJSON(ctx, store, catalog)
	if err != nil {
		return ref, err
	}
	raw, err := json.Marshal(ref)
	if err != nil {
		return ref, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".skill-catalog-*")
	if err != nil {
		return ref, err
	}
	defer os.Remove(tmp.Name())
	_, err = io.Copy(tmp, bytes.NewReader(raw))
	if err == nil {
		err = tmp.Sync()
	}
	err = errors.Join(err, tmp.Close())
	if err != nil {
		return ref, err
	}
	return ref, os.Rename(tmp.Name(), path)
}

func runSkillCatalog(command string, args []string) error {
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	head := fs.String("catalog", "data/skill-catalog.json", "local catalog head")
	artifactDir := fs.String("artifacts", "data/artifacts", "private artifact store")
	from := fs.String("from", "", "Recipe or comparison reference")
	optimization := fs.String("optimization", "", "optional optimization report for exact training-request leakage check")
	id := fs.String("id", "", "skill ID for rollback")
	query := fs.String("query", "", "lexical search query")
	platform := fs.String("platform", "", "optional exact platform filter")
	limit := fs.Int("limit", 8, "search result limit")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("unexpected catalog arguments")
	}
	store, err := artifact.NewFilesystem(*artifactDir, maxArtifact)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	if command == "skill-search" {
		catalog, _, err := loadSkillCatalog(ctx, store, *head)
		if err != nil {
			return err
		}
		hits, err := searchSkillCatalog(ctx, store, catalog, *query, *platform, *limit)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(hits)
	}
	ref, err := parseRecipeArtifactRef(*from)
	if err != nil || ref == nil {
		return errors.New("catalog mutation requires a valid -from reference")
	}
	opt, err := parseRecipeArtifactRef(*optimization)
	if err != nil || (opt != nil && command != "skill-promote" && command != "skill-reconcile") {
		return errors.New("invalid optimization reference")
	}
	result, err := mutateSkillCatalog(ctx, store, *head, func(catalog *skillCatalog) error {
		switch command {
		case "skill-register":
			return registerCatalogSkill(ctx, store, catalog, *ref)
		case "skill-promote":
			return promoteCatalogSkill(ctx, store, catalog, *ref, opt)
		case "skill-reconcile":
			return reconcileCatalogSkill(ctx, store, catalog, *ref, opt)
		case "skill-rollback":
			return rollbackCatalogSkill(ctx, store, catalog, *id, *ref)
		}
		return errors.New("unknown catalog operation")
	})
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(result)
}
