package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestProductionDAGReportsFailedStep(t *testing.T) {
	p := recipeProposal{
		Inputs: []recipeField{{Name: "value", Type: "integer", Required: true, Description: "value"}},
		Steps:  []recipeStep{{ID: "first", Name: "first", Purpose: "test", Owner: "plugin", Execution: "tool", CapabilityID: "test-step", Inputs: []recipeField{{Name: "value", Type: "integer", Required: true, Description: "value"}}, Outputs: []recipeField{{Name: "value", Type: "integer", Required: true, Description: "value"}}, Bindings: []recipeBinding{{Input: "value", Source: "request", Output: "value"}}}},
	}
	field := []recipeField{{Name: "value", Type: "integer", Required: true, Description: "value"}}
	h := []productionHandler{{Descriptor: productionCapabilityDescriptor{Domain: "test", ID: "test-step", Version: "v1", Inputs: field, Outputs: field}, Execute: func(context.Context, productionValues) (productionValues, error) {
		return nil, errors.New("fixture failure")
	}}}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _, err := executeBoundProductionParallel(ctx, p, "test", productionValues{"value": json.RawMessage("7")}, h, 0, 1)
	if err == nil || !strings.Contains(err.Error(), `step "first" ended failed`) || !strings.Contains(err.Error(), "fixture failure") {
		t.Fatalf("expected failed node diagnostics, got %v", err)
	}
}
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

func TestExecuteBoundProductionDurableReusesCommittedResult(t *testing.T) {
	var executions atomic.Int32
	field := contractField("value", "integer")
	proposal := recipeProposal{
		Inputs: []recipeField{field},
		Steps:  []recipeStep{{ID: "step", Owner: "plugin", Execution: "tool", CapabilityID: "count", Inputs: []recipeField{field}, Outputs: []recipeField{field}, Bindings: []recipeBinding{{Input: "value", Source: "request", Output: "value"}}}},
	}
	catalog := []productionHandler{{
		Descriptor: productionCapabilityDescriptor{Domain: "test", ID: "count", Version: "v1", Purpose: "count once", Inputs: []recipeField{field}, Outputs: []recipeField{field}},
		Execute: func(_ context.Context, in productionValues) (productionValues, error) {
			executions.Add(1)
			return in, nil
		},
	}}
	first := t.TempDir()
	second, third, fourth := t.TempDir(), t.TempDir(), t.TempDir()
	request := productionValues{"value": json.RawMessage("7")}
	scope := map[string]any{"source_sha256": "source-fixture"}
	for _, run := range []struct {
		output, prior string
		assets        *fineAssetConfig
		want          int32
	}{
		{first, "", nil, 1},
		{second, first, nil, 1},
		{third, second, &fineAssetConfig{Generate: true}, 2},
		{fourth, third, &fineAssetConfig{Generate: true, Motion: true}, 3},
		{t.TempDir(), fourth, nil, 3},
	} {
		db, err := videoWorkflowDatabase(run.output, run.prior)
		if err != nil {
			t.Fatal(err)
		}
		id, err := videoTemplatePlanningRunID(db, proposal, request, scope, productionResources{FineAssets: run.assets, OutputRoot: run.output})
		if err != nil {
			t.Fatal(err)
		}
		got, _, err := executeBoundProductionDurable(context.Background(), proposal, "test", request, catalog, 0, db, id)
		if err != nil || string(got["step"]["value"]) != "7" {
			t.Fatalf("planning result after reopen: %v, %v", got, err)
		}
		if got := executions.Load(); got != run.want {
			t.Fatalf("durable plan executions=%d, want %d for assets=%+v", got, run.want, run.assets)
		}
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

func TestVideoProductionWorkerGetsBoundedMediaBudget(t *testing.T) {
	field := []recipeField{{Name: "value", Type: "integer", Required: true, Description: "input"}}
	step := recipeStep{ID: "render", Name: "render", Purpose: "observe native worker deadline", Owner: "plugin", Execution: "tool", CapabilityID: "test-render", Inputs: field, Outputs: field, Bindings: []recipeBinding{{Input: "value", Source: "request", Output: "value"}}}
	h := productionHandler{Descriptor: productionCapabilityDescriptor{Domain: "video", ID: "test-render", Version: "v1", Inputs: field, Outputs: field}, Execute: func(ctx context.Context, in productionValues) (productionValues, error) {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) < 44*time.Minute || time.Until(deadline) > 45*time.Minute {
			return nil, errors.New("missing bounded media processing budget for no-template production")
		}
		return in, nil
	}}
	_, _, err := executeVideoProductionGraph(context.Background(), recipeProposal{Inputs: field, Steps: []recipeStep{step}}, productionValues{"value": json.RawMessage("7")}, []productionHandler{h})
	if err != nil {
		t.Fatal(err)
	}
}
