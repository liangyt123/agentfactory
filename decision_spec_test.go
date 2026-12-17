package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestDecisionInputPreservesDomainConstraints(t *testing.T) {
	for _, tc := range []struct {
		kind   string
		limits map[string]int
	}{{"scene_program", map[string]int{"minimum": 20}}, {"game_collision", map[string]int{"radius": 3}}} {
		original := map[string]any{"evidence": "source-bound"}
		raw, err := decisionInput(original, decisionSpecification{Schema: "agentfactory.decision-spec/v1", OutputKind: tc.kind, RequiredInputFields: []string{"evidence"}, Constraints: tc.limits})
		if err != nil {
			t.Fatal(err)
		}
		if len(original) != 1 {
			t.Fatal("mutated task data")
		}
		var got struct {
			Evidence string `json:"evidence"`
			Spec     struct {
				Kind        string         `json:"output_kind"`
				Constraints map[string]int `json:"constraints"`
			} `json:"output_specification"`
		}
		if err = json.Unmarshal(raw, &got); err != nil || got.Evidence != "source-bound" || got.Spec.Kind != tc.kind || !sameRecipeJSON(got.Spec.Constraints, tc.limits) {
			t.Fatalf("%s %v", raw, err)
		}
	}
	if _, err := decisionInput(map[string]any{"output_specification": "spoof"}, decisionSpecification{Schema: "agentfactory.decision-spec/v1", OutputKind: "scene", Constraints: 1}); err == nil {
		t.Fatal("accepted conflicting specification")
	}
	if _, err := decisionInput(map[string]any{"evidence": "ok"}, decisionSpecification{Schema: "agentfactory.decision-spec/v1", OutputKind: "scene", RequiredInputFields: []string{"missing"}, Constraints: 1}); err == nil {
		t.Fatal("missing required input accepted")
	}
	if _, err := decisionInput(map[string]any{"evidence": nil}, decisionSpecification{Schema: "agentfactory.decision-spec/v1", OutputKind: "scene", RequiredInputFields: []string{"evidence"}, Constraints: 1}); err == nil {
		t.Fatal("null required input accepted")
	}
}

func TestOutputSpecificationReflectsShapeWithoutInventedRequirements(t *testing.T) {
	type nested struct {
		Required string `json:"required"`
		Count    int    `json:"count"`
	}
	type response struct {
		Items []nested `json:"items"`
		Note  *string  `json:"note,omitempty"`
	}
	spec := outputSpecification[response]()
	if spec.Status != "available" || len(spec.Shape) == 0 {
		t.Fatalf("missing shape: %+v", spec)
	}
	var shape map[string]any
	if err := json.Unmarshal(spec.Shape, &shape); err != nil {
		t.Fatal(err)
	}
	if _, ok := shape["required"]; ok {
		t.Fatal("inferred required fields were imposed")
	}
	props := shape["properties"].(map[string]any)
	item := props["items"].(map[string]any)["items"].(map[string]any)
	if _, ok := item["required"]; ok {
		t.Fatal("nested required list was imposed")
	}
	if _, ok := item["properties"].(map[string]any)["required"]; !ok {
		t.Fatal("field named required was removed")
	}
	bad := outputSpecification[struct {
		C chan int `json:"c"`
	}]()
	if bad.Status != "unavailable" || len(bad.Shape) != 0 {
		t.Fatalf("unsupported type misrepresented: %+v", bad)
	}
}

func TestCompatibleDecisionBytesPreservesLegacyIdentity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "request.json")
	request := withOutputSpecification[struct {
		OK bool `json:"ok"`
	}](decisionRequest{Schema: "agentfactory.external-decision-request/v1", ID: "id", Purpose: "test", Prompt: "safe"})
	legacy := request
	legacy.Context = nil
	legacy.OutputSpecification = nil
	old, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, old, 0600); err != nil {
		t.Fatal(err)
	}
	got, err := compatibleDecisionBytes(path, request, false)
	if err != nil || !bytes.Equal(got, old) {
		t.Fatal("legacy request not preserved", err)
	}
	request.Prompt = "changed"
	got, err = compatibleDecisionBytes(path, request, false)
	if err != nil || bytes.Equal(got, old) {
		t.Fatal("changed request reused", err)
	}
}
