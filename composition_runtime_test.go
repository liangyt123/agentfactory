package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestArtifactContractsAndCompositionRegistry(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	source := videoingest.Source{SHA256: strings.Repeat("a", 64), DurationMS: 8000}
	speech := videoingest.Speech{SchemaVersion: "agentfactory.asr/v1", SourceSHA256: source.SHA256, DurationMS: 8000,
		Provider: "fixture", Model: "fixture", Language: "zh", Segments: []videoingest.SpeechSegment{
			{Start: 1, End: 2, Text: "测试语音", Words: []videoingest.SpeechWord{{Start: 1, End: 2, Text: "测试语音", Probability: 1}}},
		}}
	speechRef, err := saveJSON(ctx, store, speech)
	if err != nil {
		t.Fatal(err)
	}
	tokens, err := videoingest.CutTokens(speech, source)
	if err != nil {
		t.Fatal(err)
	}
	plan := videoingest.RoughCutPlan{SchemaVersion: "agentfactory.roughcut-plan/v1", Source: source, Transcript: speechRef, Tokens: tokens}
	planRef, err := saveJSON(ctx, store, plan)
	if err != nil {
		t.Fatal(err)
	}
	approval, err := saveJSON(ctx, store, videoingest.CutApproval{Plan: planRef, IDs: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	catalog := applicationProductionCatalog(store, productionResources{})
	byID := map[string]productionCapabilityDescriptor{}
	for _, h := range catalog {
		byID[h.Descriptor.ID] = h.Descriptor
	}
	fragment := func(id string) Recipe {
		d := byID[id]
		var bindings []recipeBinding
		for _, input := range d.Inputs {
			bindings = append(bindings, recipeBinding{Input: input.Name, Source: "request", Output: input.Name})
		}
		return Recipe{Inputs: d.Inputs, Steps: []recipeStep{{ID: "run", Owner: "plugin", Execution: "tool",
			CapabilityID: d.ID, Inputs: d.Inputs, Outputs: d.Outputs, Bindings: bindings}}}
	}
	fragments := []compositionFragment{
		{Alias: "cut", Recipe: fragment("roughcut_decision")},
		{Alias: "sub", Recipe: fragment("roughcut_subtitles")},
		{Alias: "math", Recipe: fragment("lower_bound")},
	}
	links := []compositionLink{{FromStep: "cut-run", Output: "decision", ToStep: "sub-run", Input: "decision"}}
	p, handlers, _, err := composeRegisteredSkills(fragments, links, catalog)
	if err != nil {
		t.Fatal(err)
	}
	planRaw, _ := json.Marshal(planRef)
	approvalRaw, _ := json.Marshal(approval)
	in := productionValues{"cut-plan": planRaw, "cut-approval": approvalRaw, "math-values": json.RawMessage("[1,2,2,4]"), "math-target": json.RawMessage("2")}
	results, _, err := executeBoundProduction(ctx, p, "composition", in, handlers)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := capabilityRef(results["sub-run"], "subtitles")
	if err != nil {
		t.Fatal(err)
	}
	subtitle, err := artifact.ReadJSON[map[string]any](ctx, store, ref, maxArtifact)
	if err != nil || !strings.Contains(subtitle["srt"].(string), "测试语音") || string(results["math-run"]["index"]) != "1" {
		t.Fatalf("invalid composed outputs: %v %v", subtitle, err)
	}
	links[0].FromStep, links[0].Output = "math-run", "index"
	if _, _, _, err := composeRegisteredSkills(fragments, links, catalog); err == nil {
		t.Fatal("nominal artifact type mismatch accepted")
	}
	if _, ok := byID["roughcut_render"]; ok {
		t.Fatal("effect registered without operator resources")
	}
}

func TestCompositionMemoDoesNotReuseVerifierOrEffects(t *testing.T) {
	p := algorithmProposalFixture()
	catalog, hits := memoizedProductionCatalog(builtinProductionCatalog())
	in := productionValues{"values": json.RawMessage("[1,2,2,4]"), "target": json.RawMessage("2")}
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		if _, _, err := executeBoundProduction(ctx, p, "algorithm", in, catalog); err != nil {
			t.Fatal(err)
		}
	}
	if hits.Load() != 1 {
		t.Fatalf("expected exactly one compute memo hit, got %d", hits.Load())
	}
}

func TestCompositionDiscoveryAndPlannerRejectBadContracts(t *testing.T) {
	score, err := compositionCosine([]float32{1, 0}, []float32{1, 0})
	if err != nil || score != 1 {
		t.Fatal(score, err)
	}
	if _, err := compositionCosine([]float32{0, 0}, []float32{1, 0}); err == nil {
		t.Fatal("zero vector accepted")
	}
	spec := compositionSpec{Skills: []compositionSelection{{Alias: "a", ID: "one"}, {Alias: "b", ID: "unknown"}},
		Links: []compositionLink{{FromStep: "a-run", Output: "index", ToStep: "b-run", Input: "index"}}}
	options := []compositionOption{{ID: "one"}, {ID: "two"}}
	if validateCompositionSelection(spec, options) == nil {
		t.Fatal("planner invented a skill")
	}
	spec.Skills[1].ID = "two"
	if err := validateCompositionSelection(spec, options); err != nil {
		t.Fatal(err)
	}
}
