package main

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func runtimeTestRecipe(t *testing.T, store artifact.Store, id string) (Recipe, artifact.Ref) {
	t.Helper()
	baseRef := productionRecipeArtifact(t, store)
	recipe, err := catalogRecipe(context.Background(), store, baseRef)
	if err != nil {
		t.Fatal(err)
	}
	recipe.ID = id
	recipe.Version = 1
	recipe.Parent = nil

	var framework recipeCapability
	for _, capability := range recipe.Capabilities {
		if capability.Owner == "stepharbor" {
			framework = capability
			break
		}
	}
	factID, gapID := recipe.GoalFactIDs[0], recipe.Gaps[0].ID
	inputs := []recipeField{
		{Name: "values", Type: "array", Required: true, Description: "Sorted integer values."},
		{Name: "target", Type: "integer", Required: true, Description: "Target integer."},
	}
	outputs := []recipeField{{Name: "index", Type: "integer", Required: true, Description: "First position not less than target."}}
	recipe.Inputs = inputs
	recipe.Capabilities = []recipeCapability{
		framework,
		{ID: "lower_bound", Name: "Lower bound", Purpose: "Compute the first position not less than the target.",
			Owner: "plugin", Status: "requires_registration", FactIDs: []string{factID}, Rationale: "Use the registered deterministic algorithm capability."},
	}
	recipe.Steps = []recipeStep{{
		ID: "solve", Name: "Compute lower bound", Purpose: "Compute the first position not less than the target.",
		Owner: "plugin", Execution: "tool", CapabilityID: "lower_bound", Inputs: inputs,
		Bindings: []recipeBinding{
			{Input: "values", Source: "request", Output: "values"},
			{Input: "target", Source: "request", Output: "target"},
		},
		Outputs: outputs, Basis: "source", FactIDs: []string{factID},
		Rationale:          "The algorithm is a registered pure capability.",
		AcceptanceCriteria: []string{"The returned index matches the lower-bound definition."},
	}}
	recipe.Verification = []recipeVerification{
		{ID: "automated", Kind: "automated_test", Targets: []string{"solve"},
			Criteria: "Compare the output with an independent lower-bound oracle.", Basis: "source",
			FactIDs: []string{factID}, Rationale: "The source establishes the algorithm target."},
		{ID: "manual", Kind: "manual_review", Targets: []string{"solve"},
			Criteria: "Review the algorithm contract and its boundary cases.", Basis: "inferred",
			GapIDs: []string{gapID}, Rationale: "Boundary behavior requires explicit review."},
	}
	if err := validateRecipe(recipe); err != nil {
		t.Fatalf("runtime fixture Recipe invalid: %v", err)
	}
	ref, err := saveJSON(context.Background(), store, recipe)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateRecipeLineage(context.Background(), store, ref, recipe); err != nil {
		t.Fatalf("runtime fixture Recipe lineage invalid: %v", err)
	}
	return recipe, ref
}

func TestSkillCatalogRuntimeHotReloadKeepsInFlightCompositionPinned(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	base, baseRef := runtimeTestRecipe(t, store, "recipe-hot-reload")
	_, secondRef := runtimeTestRecipe(t, store, "recipe-hot-reload-second")
	headPath := filepath.Join(t.TempDir(), "skill-catalog.json")
	firstCatalogRef, err := mutateSkillCatalog(ctx, store, headPath, func(catalog *skillCatalog) error {
		if err := registerCatalogSkill(ctx, store, catalog, baseRef); err != nil {
			return err
		}
		return registerCatalogSkill(ctx, store, catalog, secondRef)
	})
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := newSkillCatalogRuntime(ctx, store, headPath)
	if err != nil {
		t.Fatal(err)
	}
	spec := compositionSpec{Skills: []compositionSelection{
		{Alias: "first", ID: base.ID},
		{Alias: "second", ID: "recipe-hot-reload-second"},
	}}
	firstPlan, err := runtime.PinComposition(ctx, spec, "Run two pure algorithm skills.", productionResources{})
	if err != nil {
		t.Fatal(err)
	}
	firstPlanRef, err := saveJSON(ctx, store, firstPlan)
	if err != nil {
		t.Fatal(err)
	}
	if firstPlan.Catalog != firstCatalogRef || firstPlan.Recipes["first"] != baseRef {
		t.Fatal("initial composition did not pin the first catalog snapshot")
	}

	child := base
	child.Version = 2
	parent := baseRef
	child.Parent = &parent
	child.Title += " hot-reloaded revision"
	child.Steps = append([]recipeStep(nil), base.Steps...)
	child.Steps[0].ID = "solve_v2"
	child.Steps[0].Purpose = "Use the revised lower-bound workflow."
	child.Verification = append([]recipeVerification(nil), base.Verification...)
	for i := range child.Verification {
		child.Verification[i].Targets = []string{"solve_v2"}
	}
	childRef, err := saveJSON(ctx, store, child)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateRecipeLineage(ctx, store, childRef, child); err != nil {
		t.Fatal(err)
	}
	secondCatalogRef, err := mutateSkillCatalog(ctx, store, headPath, func(catalog *skillCatalog) error {
		entry := catalog.Skills[base.ID]
		entry.Active = childRef
		entry.History = append(entry.History, catalogRevision{Recipe: childRef, Version: child.Version})
		catalog.Skills[base.ID] = entry
		catalog.LastAction = "test_promote"
		catalog.LastEvidence = &childRef
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	changed, err := runtime.Reload(ctx)
	if err != nil || !changed {
		t.Fatalf("catalog reload changed=%v err=%v", changed, err)
	}

	secondPlan, err := runtime.PinComposition(ctx, spec, "Run two pure algorithm skills.", productionResources{})
	if err != nil {
		t.Fatal(err)
	}
	secondPlanRef, err := saveJSON(ctx, store, secondPlan)
	if err != nil {
		t.Fatal(err)
	}
	if secondPlan.Catalog != secondCatalogRef || secondPlan.Recipes["first"] != childRef {
		t.Fatal("new composition did not pick up the promoted Recipe")
	}
	if firstPlan.Recipes["first"] != baseRef || firstPlan.Steps[0].ID != "first-solve" ||
		secondPlan.Steps[0].ID != "first-solve_v2" {
		t.Fatal("hot reload mutated an existing composition or failed to update a new one")
	}

	// An old plan remains executable after the active catalog has moved on.
	loadedOld, _, _, err := loadPinnedComposition(ctx, store, firstPlanRef, productionResources{})
	if err != nil || loadedOld.Catalog != firstCatalogRef {
		t.Fatalf("old pinned plan changed after reload: %+v %v", loadedOld, err)
	}
	loadedNew, _, _, err := loadPinnedComposition(ctx, store, secondPlanRef, productionResources{})
	if err != nil || loadedNew.Catalog != secondCatalogRef {
		t.Fatalf("new pinned plan is invalid: %+v %v", loadedNew, err)
	}
	inputs := productionValues{
		"first-values":  json.RawMessage("[1,2,2,4]"),
		"first-target":  json.RawMessage("2"),
		"second-values": json.RawMessage("[1,2,2,4]"),
		"second-target": json.RawMessage("3"),
	}
	execution, err := executePinnedComposition(ctx, store, firstPlanRef, inputs, productionResources{}, false)
	if err != nil || execution.Status != "executed_not_certified" || len(execution.Outputs) != len(firstPlan.Steps) {
		t.Fatalf("in-flight pinned graph did not execute against its original snapshot: %+v %v", execution, err)
	}

	// A corrupt replacement must not destroy the last known-good in-memory
	// snapshot, and must block new pins until the head is repaired.
	if err := os.WriteFile(headPath, []byte(`{"sha256":"invalid"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := runtime.PinComposition(ctx, spec, "Run two pure algorithm skills.", productionResources{}); err == nil {
		t.Fatal("new pin accepted a corrupt catalog head")
	}
	status, err := runtime.Status()
	if err != nil || status.Catalog != secondCatalogRef || status.Generation != 2 {
		t.Fatalf("last known-good snapshot was lost: %+v %v", status, err)
	}
}

func TestSkillCatalogRuntimeRejectsInvalidActiveRecipe(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	recipe, recipeRef := runtimeTestRecipe(t, store, "recipe-active-validation")
	second, secondRef := runtimeTestRecipe(t, store, "recipe-active-validation-second")
	headPath := filepath.Join(t.TempDir(), "skill-catalog.json")
	initialCatalog, err := mutateSkillCatalog(ctx, store, headPath, func(catalog *skillCatalog) error {
		if err := registerCatalogSkill(ctx, store, catalog, recipeRef); err != nil {
			return err
		}
		return registerCatalogSkill(ctx, store, catalog, secondRef)
	})
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := newSkillCatalogRuntime(ctx, store, headPath)
	if err != nil {
		t.Fatal(err)
	}

	spec := compositionSpec{Skills: []compositionSelection{
		{Alias: "first", ID: recipe.ID},
		{Alias: "second", ID: second.ID},
	}}
	if _, err := runtime.PinComposition(ctx, spec, "Run two pure algorithm skills.", productionResources{}); err != nil {
		t.Fatalf("valid active Recipes did not compose: %v", err)
	}

	invalid := recipe
	invalid.ID = "recipe-wrong-active-id"
	invalidRef, err := saveJSON(ctx, store, invalid)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mutateSkillCatalog(ctx, store, headPath, func(catalog *skillCatalog) error {
		entry := catalog.Skills[recipe.ID]
		entry.Active = invalidRef
		entry.History = append(entry.History, catalogRevision{Recipe: invalidRef, Version: invalid.Version})
		catalog.Skills[recipe.ID] = entry
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if changed, err := runtime.Reload(ctx); err == nil || changed {
		t.Fatalf("invalid active Recipe was published: changed=%v err=%v", changed, err)
	}
	status, err := runtime.Status()
	if err != nil || status.Catalog != initialCatalog || status.Generation != 1 {
		t.Fatalf("invalid candidate replaced the last good snapshot: %+v %v", status, err)
	}
	if _, err := runtime.PinComposition(ctx, spec, "Run two pure algorithm skills.", productionResources{}); err == nil ||
		!strings.Contains(err.Error(), "active Recipe identity differs") {
		t.Fatalf("new composition did not reject the invalid active Recipe: %v", err)
	}
}

func TestSkillCatalogRuntimeWatcherPublishesNewSnapshot(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	recipe, recipeRef := runtimeTestRecipe(t, store, "recipe-watch")
	headPath := filepath.Join(t.TempDir(), "skill-catalog.json")
	if _, err := mutateSkillCatalog(ctx, store, headPath, func(catalog *skillCatalog) error {
		return registerCatalogSkill(ctx, store, catalog, recipeRef)
	}); err != nil {
		t.Fatal(err)
	}
	runtime, err := newSkillCatalogRuntime(ctx, store, headPath)
	if err != nil {
		t.Fatal(err)
	}
	changes := make(chan skillRuntimeStatus, 1)
	if err := runtime.Watch(ctx, 100*time.Millisecond, func(status skillRuntimeStatus) {
		select {
		case changes <- status:
		default:
		}
	}, func(err error) {
		t.Errorf("unexpected watcher reload error: %v", err)
	}); err != nil {
		t.Fatal(err)
	}
	child := recipe
	child.Version = 2
	parent := recipeRef
	child.Parent = &parent
	child.Title += " watched"
	childRef, err := saveJSON(ctx, store, child)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mutateSkillCatalog(ctx, store, headPath, func(catalog *skillCatalog) error {
		entry := catalog.Skills[recipe.ID]
		entry.Active = childRef
		entry.History = append(entry.History, catalogRevision{Recipe: childRef, Version: child.Version})
		catalog.Skills[recipe.ID] = entry
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case status := <-changes:
		if status.Generation != 2 || status.Skills[0].Recipe != childRef {
			t.Fatalf("watcher published wrong snapshot: %+v", status)
		}
	case <-ctx.Done():
		t.Fatal("catalog watcher did not publish the new snapshot")
	}
}

func TestSkillRuntimeJSONLStatusAndReload(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	root := t.TempDir()
	artifactDir := filepath.Join(root, "artifacts")
	store, err := artifact.NewFilesystem(artifactDir, maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	_, recipeRef := runtimeTestRecipe(t, store, "recipe-jsonl")
	headPath := filepath.Join(root, "skill-catalog.json")
	if _, err := mutateSkillCatalog(ctx, store, headPath, func(catalog *skillCatalog) error {
		return registerCatalogSkill(ctx, store, catalog, recipeRef)
	}); err != nil {
		t.Fatal(err)
	}
	input := strings.Join([]string{
		`{"operation":"status"}`,
		`{"operation":"reload"}`,
		`{"operation":"status","unknown":true}`,
	}, "\n") + "\n"
	var output, logs strings.Builder
	if err := runSkillRuntimeIO(ctx, []string{"-catalog", headPath, "-artifacts", artifactDir, "-poll-interval", "100ms"}, strings.NewReader(input), &output, &logs); err != nil {
		t.Fatal(err)
	}
	scanner := bufio.NewScanner(strings.NewReader(output.String()))
	var responses []skillRuntimeResponse
	for scanner.Scan() {
		var response skillRuntimeResponse
		if err := json.Unmarshal(scanner.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		responses = append(responses, response)
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if len(responses) != 3 || !responses[0].OK || !responses[1].OK || responses[1].Changed ||
		responses[2].OK || !strings.Contains(responses[2].Error, "unknown field") {
		t.Fatalf("unexpected JSONL runtime responses: %+v", responses)
	}
}
