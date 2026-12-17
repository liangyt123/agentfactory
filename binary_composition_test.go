package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

// Exercise the compiled production CLI against an independent correctness oracle.
func TestBinarySkillComposition(t *testing.T) {
	binary := os.Getenv("AF_TEST_BINARY")
	if binary == "" {
		t.Skip("AF_TEST_BINARY is required for production binary verification")
	}
	binary, err := filepath.Abs(binary)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	root := t.TempDir()
	fixture := filepath.Join(root, "fixture")
	store, err := artifact.NewFilesystem(fixture, maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	_, first := runtimeTestRecipe(t, store, "recipe-binary-first")
	_, second := runtimeTestRecipe(t, store, "recipe-binary-second")
	headPath := filepath.Join(root, "catalog.json")
	catalog, err := mutateSkillCatalog(ctx, store, headPath, func(c *skillCatalog) error {
		if err := registerCatalogSkill(ctx, store, c, first); err != nil {
			return err
		}
		return registerCatalogSkill(ctx, store, c, second)
	})
	if err != nil {
		t.Fatal(err)
	}
	spec := compositionSpec{Skills: []compositionSelection{
		{Alias: "first", ID: "recipe-binary-first"},
		{Alias: "second", ID: "recipe-binary-second"},
	}}
	headRaw, err := os.ReadFile(headPath)
	if err != nil {
		t.Fatal(err)
	}
	plan := binarySkillRequest(t, ctx, binary, headPath, fixture, skillRuntimeRequest{
		Operation: "plan", Goal: "Compute two lower bounds.", Spec: &spec,
	})
	if plan.PlanRef == nil || plan.Catalog == nil || *plan.Catalog != catalog {
		t.Fatal("binary did not plan from the frozen catalog")
	}

	cases := []struct {
		values []int
		target int
	}{
		{[]int{1, 2, 2, 4}, 2},
		{[]int{-8, -3, 0, 5}, -9},
		{[]int{1, 2, 3}, 9},
		{[]int{7, 7, 7}, 7},
		{[]int{-4, 0, 8, 17}, 3},
	}
	for index, tc := range cases {
		values, _ := json.Marshal(tc.values)
		target, _ := json.Marshal(tc.target)
		// Offset the second branch so the two operations cannot share a memo key.
		secondValues := make([]int, len(tc.values))
		for i, value := range tc.values {
			secondValues[i] = value + 1000
		}
		secondValuesRaw, _ := json.Marshal(secondValues)
		secondTargetRaw, _ := json.Marshal(tc.target + 1000)
		run := binarySkillRequest(t, ctx, binary, headPath, fixture, skillRuntimeRequest{
			Operation: "run", PlanRef: plan.PlanRef, Inputs: productionValues{
				"first-values": values, "first-target": target,
				"second-values": secondValuesRaw, "second-target": secondTargetRaw,
			},
		})
		if run.RunRef == nil {
			t.Fatal("binary returned no execution receipt")
		}
		result, err := artifact.ReadJSON[compositionExecution](ctx, store, *run.RunRef, maxArtifact)
		if err != nil || result.Status != "executed_not_certified" || result.Plan != *plan.PlanRef || len(result.Outputs) != 2 {
			t.Fatalf("invalid binary execution: %+v %v", result, err)
		}
		want := 0
		for want < len(tc.values) && tc.values[want] < tc.target {
			want++
		}
		for _, step := range []string{"first-solve", "second-solve"} {
			out, err := artifact.ReadJSON[productionValues](ctx, store, result.Outputs[step], maxArtifact)
			var got *int
			if err != nil || len(out) != 1 || json.Unmarshal(out["index"], &got) != nil || got == nil || *got != want {
				t.Fatalf("case %d %s: expected %d, got %s (%v)", index, step, want, out["index"], err)
			}
		}
	}
	if after, err := os.ReadFile(headPath); err != nil || !bytes.Equal(headRaw, after) {
		t.Fatal("binary modified the frozen catalog head")
	}
}

func binarySkillRequest(t *testing.T, ctx context.Context, binary, head, dir string, request skillRuntimeRequest) skillRuntimeResponse {
	t.Helper()
	raw, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, binary, "skill-runtime", "-catalog", head, "-artifacts", dir)
	cmd.Dir = dir
	cmd.Stdin = bytes.NewReader(append(raw, '\n'))
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("binary %s failed: %v: %s", request.Operation, err, stderr.String())
	}
	var response skillRuntimeResponse
	if err := json.Unmarshal(out, &response); err != nil || !response.OK {
		t.Fatalf("binary %s rejected: %s (%v)", request.Operation, out, err)
	}
	return response
}
