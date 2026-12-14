package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

// This opt-in integration test drives the compiled production CLI, not the
// test executable. Both arms receive the exact same immutable fixture.
func TestEngineeringBinaryComposition(t *testing.T) {
	candidate := os.Getenv("AF_RSI_BINARY")
	if candidate == "" {
		t.Skip("AF_RSI_BINARY is required for production binary verification")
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
	type binaryArm struct {
		Name string
		Path string
		SHA  string
	}
	arms := []binaryArm{}
	if baseline := os.Getenv("AF_RSI_BASE_BINARY"); baseline != "" {
		arms = append(arms, binaryArm{Name: "baseline", Path: baseline})
	}
	arms = append(arms, binaryArm{Name: "candidate", Path: candidate})
	for i := range arms {
		arms[i].Path, err = filepath.Abs(arms[i].Path)
		if err != nil {
			t.Fatal(err)
		}
		arms[i].SHA = engineeringBinarySHA(t, arms[i].Path)
	}
	// Only data is copied; neither arm can reuse the other arm's results.
	headRaw, err := os.ReadFile(headPath)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(fixture)
	if err != nil {
		t.Fatal(err)
	}
	type observation struct {
		Arm       string         `json:"arm"`
		BinarySHA string         `json:"binary_sha256"`
		Case      int            `json:"case"`
		ElapsedNS int64          `json:"elapsed_ns"`
		RunSHA    string         `json:"run_sha256"`
		Expected  int            `json:"expected_index"`
		Outputs   map[string]int `json:"outputs"`
	}
	var observations []observation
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
		// Alternate order to reduce systematic warm-up bias. These timings
		// are observations, not a statistically certified improvement.
		for offset := range arms {
			arm := arms[(index+offset)%len(arms)]
			dir := filepath.Join(root, fmt.Sprintf("%s-%d", arm.Name, index))
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			for _, entry := range entries {
				raw, err := os.ReadFile(filepath.Join(fixture, entry.Name()))
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, entry.Name()), raw, 0600); err != nil {
					t.Fatal(err)
				}
			}
			armHead := filepath.Join(root, fmt.Sprintf("%s-%d-catalog.json", arm.Name, index))
			if err := os.WriteFile(armHead, headRaw, 0600); err != nil {
				t.Fatal(err)
			}
			armStore, err := artifact.NewFilesystem(dir, maxArtifact)
			if err != nil {
				t.Fatal(err)
			}
			plan := engineeringBinaryRequest(t, ctx, arm.Path, armHead, dir, skillRuntimeRequest{
				Operation: "plan", Goal: "Compute two lower bounds.", Spec: &spec,
			})
			if plan.PlanRef == nil || plan.Catalog == nil || *plan.Catalog != catalog {
				t.Fatal("binary did not plan from the frozen catalog")
			}
			values, _ := json.Marshal(tc.values)
			target, _ := json.Marshal(tc.target)
			// Keep the two graph branches independent and use different
			// memo keys, so this exercises actual DAG parallelism rather
			// than collapsing both nodes into one cached computation.
			secondValues := make([]int, len(tc.values))
			for i, value := range tc.values {
				secondValues[i] = value + 1000
			}
			secondTarget := tc.target + 1000
			secondValuesRaw, _ := json.Marshal(secondValues)
			secondTargetRaw, _ := json.Marshal(secondTarget)
			inputs := productionValues{
				"first-values": values, "first-target": target,
				"second-values": secondValuesRaw, "second-target": secondTargetRaw,
			}
			start := time.Now()
			run := engineeringBinaryRequest(t, ctx, arm.Path, armHead, dir, skillRuntimeRequest{
				Operation: "run", PlanRef: plan.PlanRef, Inputs: inputs,
			})
			elapsed := time.Since(start)
			if run.RunRef == nil {
				t.Fatal("binary returned no execution receipt")
			}
			result, err := artifact.ReadJSON[compositionExecution](ctx, armStore, *run.RunRef, maxArtifact)
			if err != nil || result.Status != "executed_not_certified" || result.Plan != *plan.PlanRef || len(result.Outputs) != 2 {
				t.Fatalf("invalid binary execution: %+v %v", result, err)
			}
			want := 0
			for want < len(tc.values) && tc.values[want] < tc.target {
				want++
			}
			outputs := map[string]int{}
			for _, step := range []string{"first-solve", "second-solve"} {
				out, err := artifact.ReadJSON[productionValues](ctx, armStore, result.Outputs[step], maxArtifact)
				var got *int
				if err != nil || len(out) != 1 || json.Unmarshal(out["index"], &got) != nil || got == nil || *got != want {
					t.Fatalf("%s case %d %s: expected %d, got %s (%v)", arm.Name, index, step, want, out["index"], err)
				}
				outputs[step] = *got
			}
			if after, err := os.ReadFile(armHead); err != nil || !bytes.Equal(headRaw, after) {
				t.Fatal("binary modified the frozen catalog head")
			}
			observations = append(observations, observation{arm.Name, arm.SHA, index, elapsed.Nanoseconds(), run.RunRef.SHA256, want, outputs})
		}
	}
	for _, arm := range arms {
		if engineeringBinarySHA(t, arm.Path) != arm.SHA {
			t.Fatal("binary changed during verification")
		}
	}
	if path := os.Getenv("AF_RSI_BINARY_REPORT"); path != "" {
		raw, err := json.MarshalIndent(map[string]any{
			"schema": "agentfactory.binary-composition-observations/v1", "catalog": catalog,
			"observations": observations, "paired": len(arms) == 2, "oracle": "independent linear lower bound", "promotion_allowed": false,
		}, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write(raw); err != nil {
			f.Close()
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func engineeringBinarySHA(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func engineeringBinaryRequest(t *testing.T, ctx context.Context, binary, head, dir string, request skillRuntimeRequest) skillRuntimeResponse {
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
