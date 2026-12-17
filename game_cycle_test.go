package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/liangyt123/agentfactory/productioncycle"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestRepairOnlyReplacesChangedSource(t *testing.T) {
	files := map[string][]byte{"game.js": []byte("old"), "style.css": []byte("style")}
	patch := gameRepairOutput{Files: []gameGenerationFile{{Path: "game.js", Encoding: "utf8", Content: "new"}}}
	changed, err := repairSourceFiles(files, patch)
	if err != nil || string(changed["game.js"]) != "new" || string(files["game.js"]) != "old" {
		t.Fatal("repair must not mutate original source")
	}
	patch.Files[0].Path = "game-project.json"
	if _, err := repairSourceFiles(files, patch); err == nil {
		t.Fatal("project mutation accepted")
	}
	patch.Files[0].Path = "game.js"
	patch.Files[0].Content = "old"
	if _, err := repairSourceFiles(files, patch); err == nil {
		t.Fatal("no-op repair accepted")
	}
}

func TestGameCycleRejectsDuplicateHoldout(t *testing.T) {
	development := runtimeSuiteFixture()
	holdout := runtimeSuiteFixture()
	holdout.Cases[0].ID = "different-id"
	if err := validateCycleSuites(development, holdout); err == nil {
		t.Fatal("renaming a case must not make it held out")
	}
	holdout.Cases[0].Steps[0].Key = "ArrowLeft"
	if err := validateCycleSuites(development, holdout); err != nil {
		t.Fatal(err)
	}
}

func TestGameCycleStopsOnRegression(t *testing.T) {
	previous := runtimeOutput{Results: []runtimeCaseResult{{ID: "a", Status: "passed"}, {ID: "b", Status: "failed"}}}
	improved := runtimeOutput{Results: []runtimeCaseResult{{ID: "a", Status: "passed"}, {ID: "b", Status: "passed"}}}
	regressed := runtimeOutput{Results: []runtimeCaseResult{{ID: "a", Status: "failed"}, {ID: "b", Status: "passed"}}}
	if productioncycle.HasRegression(runtimeCases(previous), runtimeCases(improved)) || !productioncycle.HasRegression(runtimeCases(previous), runtimeCases(regressed)) {
		t.Fatal("a gain on another case cannot excuse regression")
	}
}

func TestGameCycleKeepsImmutableAttemptsAndSealedHoldout(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	recipeRef := productionRecipeArtifact(t, store)
	plan, err := compileProductionPlan(ctx, store, recipeRef, []byte("# Product\nBuild a browser game.\n"), "fixture", fixtureProductionPlanner)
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
	initial, err := saveJSON(ctx, store, candidate)
	if err != nil {
		t.Fatal(err)
	}
	dev, holdout := runtimeSuiteFixture(), runtimeSuiteFixture()
	holdout.Cases[0].ID = "held-out"
	holdout.Cases[0].Steps[0].Key = "ArrowLeft"
	image := "local/verifier@sha256:" + strings.Repeat("a", 64)

	// Inject deterministic model and verifier doubles to test the real DAG,
	// artifact lineage, and stopping rules. This is not browser evidence.
	for _, tc := range []struct {
		name        string
		holdoutPass bool
		want        string
	}{
		{"acceptance", true, "holdout_passed"},
		{"holdout failure", false, "holdout_failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			verify := func(_ context.Context, _ string, files map[string][]byte, suite runtimeSuite) (runtimeOutput, error) {
				item := suite.Cases[0]
				pass := string(files["game.js"]) == "repaired source"
				if item.ID == "held-out" {
					pass = pass && tc.holdoutPass
				}
				result := runtimeCaseResult{ID: item.ID, Status: "passed", Steps: []runtimeStepResult{
					{Index: 0, Status: "passed"},
					{Index: 1, Status: "passed", Observed: item.Steps[1].Equals},
				}}
				if !pass {
					result.Status = "failed"
					result.Steps[1].Status = "failed"
					result.Steps[1].Observed = "not moved"
				}
				return runtimeOutput{Results: []runtimeCaseResult{result}}, nil
			}
			repair := func(ctx context.Context, ref artifact.Ref, suite runtimeSuite, observed runtimeOutput) (artifact.Ref, error) {
				if suite.Cases[0].ID != dev.Cases[0].ID || observed.Results[0].Status != "failed" {
					return artifact.Ref{}, errors.New("unexpected repair input")
				}
				c, err := artifact.ReadJSON[gameCandidate](ctx, store, ref, maxArtifact)
				if err != nil {
					return artifact.Ref{}, err
				}
				for i := range c.Files {
					if c.Files[i].Path == "game.js" {
						c.Files[i].Artifact, err = store.Put(ctx, bytes.NewReader([]byte("repaired source")), generatedMediaType("game.js"))
						if err != nil {
							return artifact.Ref{}, err
						}
					}
				}
				return saveJSON(ctx, store, c)
			}
			report, err := executeGameCycleJournal(ctx, store, initial, dev, holdout, image, 2, verify, repair, nil)
			if err != nil {
				t.Fatal(err)
			}
			if report.Status != tc.want || report.ModelCalls != 1 || len(report.Attempts) != 2 ||
				report.Current == initial || report.Best == nil || *report.Best != report.Current || report.HoldoutResult == nil {
				t.Fatalf("unexpected cycle result: %+v", report)
			}
			receipt, err := artifact.ReadJSON[runtimeReceipt](ctx, store, *report.HoldoutResult, maxArtifact)
			if err != nil || receipt.Candidate != report.Current || receipt.Suite != report.Holdout {
				t.Fatalf("holdout receipt lost lineage: %+v %v", receipt, err)
			}
			old, err := loadGameCandidateFiles(ctx, store, initial)
			if err != nil || string(old["game.js"]) == "repaired source" {
				t.Fatal("repair modified original immutable candidate", err)
			}
		})
	}
}
