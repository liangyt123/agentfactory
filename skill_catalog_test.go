package main

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestCatalogPromotionRecomputesEvidenceAndRollsBack(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	baseRef := productionRecipeArtifact(t, store)
	base, err := catalogRecipe(ctx, store, baseRef)
	if err != nil {
		t.Fatal(err)
	}
	child := base
	child.Version++
	child.Parent = &baseRef
	child.Title += " revised"
	childRef, err := saveJSON(ctx, store, child)
	if err != nil {
		t.Fatal(err)
	}
	suite := skillSuite{Cases: []skillCase{
		{ID: "one", Request: "Build a browser game.", Requirements: []string{base.Requirements[0].ID}},
		{ID: "two", Request: "Build a second browser game.", Requirements: []string{base.Requirements[0].ID}},
	}}
	comparison, err := evaluateSkillRevision(ctx, store, baseRef, childRef, suite, "fixture", func(r Recipe) productionPlanner {
		return func(ctx context.Context, in productionModelInput) (productionProposal, error) {
			p, err := fixtureProductionPlanner(ctx, in)
			if err != nil {
				return p, err
			}
			if r.Version == 1 && in.RequestText == suite.Cases[0].Request {
				p.RequirementCoverage[0].Status = "partial"
				p.RequirementCoverage[0].GapIDs = []string{in.Recipe.Gaps[0].ID}
			}
			return p, nil
		}
	})
	if err != nil || comparison.Decision != "candidate_preferred_for_planning" {
		t.Fatalf("unexpected fixture evaluation: %+v %v", comparison, err)
	}
	ref, err := saveJSON(ctx, store, comparison)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "catalog.json")
	first, err := mutateSkillCatalog(ctx, store, path, func(c *skillCatalog) error {
		return registerCatalogSkill(ctx, store, c, baseRef)
	})
	if err != nil {
		t.Fatal(err)
	}
	forged := comparison
	forged.CandidatePassed = 99
	forgedRef, err := saveJSON(ctx, store, forged)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mutateSkillCatalog(ctx, store, path, func(c *skillCatalog) error {
		return promoteCatalogSkill(ctx, store, c, forgedRef, nil)
	}); err == nil {
		t.Fatal("forged score promoted")
	}
	second, err := mutateSkillCatalog(ctx, store, path, func(c *skillCatalog) error {
		return reconcileCatalogSkill(ctx, store, c, ref, nil)
	})
	if err != nil {
		t.Fatal(err)
	}
	catalog, head, err := loadSkillCatalog(ctx, store, path)
	if err != nil || head == nil || *head != second || catalog.Previous == nil || *catalog.Previous != first {
		t.Fatal("catalog history not persisted", err)
	}
	hits, err := searchSkillCatalog(ctx, store, catalog, "browser", "", 8)
	if err != nil || len(hits) != 1 || hits[0].Recipe != childRef || hits[0].Scope != "evaluated_planning_only" {
		t.Fatalf("unexpected search: %+v %v", hits, err)
	}
	regression, err := evaluateSkillRevision(ctx, store, baseRef, childRef, suite, "fixture", func(r Recipe) productionPlanner {
		return func(ctx context.Context, in productionModelInput) (productionProposal, error) {
			p, err := fixtureProductionPlanner(ctx, in)
			if err != nil {
				return p, err
			}
			if r.Version == 2 && in.RequestText == suite.Cases[0].Request {
				p.RequirementCoverage[0].Status = "partial"
				p.RequirementCoverage[0].GapIDs = []string{in.Recipe.Gaps[0].ID}
			}
			return p, nil
		}
	})
	if err != nil || len(regression.Regressions) != 1 {
		t.Fatal("regression fixture did not detect regression", err)
	}
	regressionRef, err := saveJSON(ctx, store, regression)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mutateSkillCatalog(ctx, store, path, func(c *skillCatalog) error {
		return reconcileCatalogSkill(ctx, store, c, regressionRef, nil)
	}); err != nil {
		t.Fatal(err)
	}
	catalog, _, err = loadSkillCatalog(ctx, store, path)
	if err != nil || catalog.Skills[base.ID].Active != baseRef || len(catalog.Skills[base.ID].History) != 2 || catalog.LastAction != "rollback_planning_regression" {
		t.Fatal("rollback lost revision history", err)
	}
	if _, err := mutateSkillCatalog(ctx, store, path, func(c *skillCatalog) error {
		return promoteCatalogSkill(ctx, store, c, ref, nil)
	}); err == nil {
		t.Fatal("replayed old promotion accepted")
	}
}
