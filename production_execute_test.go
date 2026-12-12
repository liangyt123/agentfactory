package main

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func algorithmProposalFixture() recipeProposal {
	catalog := builtinProductionCatalog()
	find, check := catalog[0].Descriptor, catalog[1].Descriptor
	return recipeProposal{Inputs: find.Inputs, Steps: []recipeStep{
		{ID: "find", Owner: "plugin", Execution: "tool", CapabilityID: find.ID, Inputs: find.Inputs, Outputs: find.Outputs,
			Bindings: []recipeBinding{{Input: "values", Source: "request", Output: "values"}, {Input: "target", Source: "request", Output: "target"}}},
		{ID: "check", Owner: "plugin", Execution: "tool", CapabilityID: check.ID, Inputs: check.Inputs, Outputs: check.Outputs, DependsOn: []string{"find"},
			Bindings: []recipeBinding{{Input: "values", Source: "request", Output: "values"}, {Input: "target", Source: "request", Output: "target"}, {Input: "index", Source: "step_output", StepID: "find", Output: "index"}}},
	}}
}

func TestBoundProductionExecutesRealAlgorithmDAG(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	p := algorithmProposalFixture()
	in := productionValues{"values": json.RawMessage("[1,2,2,4]"), "target": json.RawMessage("2")}
	out, versions, err := executeBoundProduction(ctx, p, "algorithm", in, builtinProductionCatalog())
	if err != nil {
		t.Fatal(err)
	}
	if string(out["find"]["index"]) != "1" || string(out["check"]["valid"]) != "true" || versions["find"] != "algorithm/lower_bound@v1" {
		t.Fatalf("incorrect algorithm execution: %v %v", out, versions)
	}
}

func TestBoundProductionRejectsUnregisteredOrMismatchedCapability(t *testing.T) {
	p := algorithmProposalFixture()
	p.Steps[0].CapabilityID = "invented"
	if _, err := bindProductionHandlers(p, "algorithm", builtinProductionCatalog()); err == nil {
		t.Fatal("unregistered capability accepted")
	}
	p = algorithmProposalFixture()
	p.Steps[0].Outputs = []recipeField{{Name: "index", Type: "string", Required: true, Description: "Wrong type"}}
	if _, err := bindProductionHandlers(p, "algorithm", builtinProductionCatalog()); err == nil {
		t.Fatal("incorrect output contract accepted")
	}
	p = algorithmProposalFixture()
	p.Steps[0].Owner = "human"
	if _, err := bindProductionHandlers(p, "algorithm", builtinProductionCatalog()); err == nil {
		t.Fatal("human approval bypassed")
	}
}

func TestProductionValueContracts(t *testing.T) {
	p := algorithmProposalFixture()
	for _, raw := range []string{"null", "1.5", "\"2\"", "9223372036854775808"} {
		in := productionValues{"values": json.RawMessage("[]"), "target": json.RawMessage(raw)}
		if err := validateProductionValues(p.Inputs, in); err == nil {
			t.Fatalf("invalid integer accepted: %s", raw)
		}
	}
}

func TestProductionDomainSelectionFailsClosed(t *testing.T) {
	p := algorithmProposalFixture()
	catalog := builtinProductionCatalog()
	if domain, err := selectProductionDomain(p, "auto", catalog); err != nil || domain != "algorithm" {
		t.Fatalf("unique domain not selected: %s %v", domain, err)
	}
	mirror := builtinProductionCatalog()
	for i := range mirror {
		mirror[i].Descriptor.Domain = "other"
	}
	if _, err := selectProductionDomain(p, "auto", append(catalog, mirror...)); err == nil {
		t.Fatal("ambiguous domain selected")
	}
	if _, err := selectProductionDomain(p, "unknown", catalog); err == nil {
		t.Fatal("unknown domain selected")
	}
}
