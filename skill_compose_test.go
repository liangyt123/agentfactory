package main

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func TestComposeSkillsExecutesLinkedCapabilities(t *testing.T) {
	p := algorithmProposalFixture()
	// Two fragments: one computes a lower bound, the other checks it.
	a := Recipe{Inputs: p.Inputs, Steps: p.Steps[:1]}
	check := p.Steps[1]
	check.DependsOn = nil
	check.Bindings = []recipeBinding{
		{Input: "values", Source: "request", Output: "values"},
		{Input: "target", Source: "request", Output: "target"},
		{Input: "index", Source: "request", Output: "index"},
	}
	b := Recipe{Inputs: check.Inputs, Steps: []recipeStep{check}}
	fragments := []compositionFragment{{Alias: "a", Recipe: a}, {Alias: "b", Recipe: b}}
	links := []compositionLink{{FromStep: "a-find", Output: "index", ToStep: "b-check", Input: "index"}}
	plan, handlers, versions, err := composeRegisteredSkills(fragments, links, builtinProductionCatalog())
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Inputs) != 4 || versions["a-find"] != "algorithm/lower_bound@v1" {
		t.Fatalf("unexpected composition: %+v %v", plan, versions)
	}
	input := productionValues{
		"a-values": json.RawMessage("[1,2,2,4]"), "a-target": json.RawMessage("2"),
		"b-values": json.RawMessage("[1,2,2,4]"), "b-target": json.RawMessage("2"),
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	out, _, err := executeBoundProduction(ctx, plan, "composition", input, handlers)
	if err != nil || string(out["b-check"]["valid"]) != "true" {
		t.Fatalf("composition failed: %v %v", out, err)
	}
	links[0].Output = "unknown"
	if _, _, _, err := composeRegisteredSkills(fragments, links, builtinProductionCatalog()); err == nil {
		t.Fatal("unknown output accepted")
	}
}
