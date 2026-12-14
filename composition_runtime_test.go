package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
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

func memoTestHandler(execute func(context.Context, productionValues) (productionValues, error)) productionHandler {
	input := recipeField{Name: "value", Type: "integer", Required: true, Description: "Input integer."}
	output := recipeField{Name: "result", Type: "integer", Required: true, Description: "Output integer."}
	return productionHandler{
		ReplaySafe: true, Reusable: true,
		Descriptor: productionCapabilityDescriptor{Domain: "test", ID: "memo", Version: "v1", Inputs: []recipeField{input}, Outputs: []recipeField{output}},
		Execute:    execute,
	}
}

func TestCompositionMemoCoalescesConcurrentIdenticalCalls(t *testing.T) {
	const callers = 12
	var calls atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	var startOnce sync.Once
	handler := memoTestHandler(func(ctx context.Context, in productionValues) (productionValues, error) {
		calls.Add(1)
		startOnce.Do(func() { close(started) })
		select {
		case <-release:
			return productionValues{"result": append(json.RawMessage(nil), in["value"]...)}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	catalog, hits := memoizedProductionCatalog([]productionHandler{handler})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	type result struct {
		values productionValues
		err    error
	}
	results := make([]result, callers)
	ready := make(chan struct{}, callers)
	var wg sync.WaitGroup
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			ready <- struct{}{}
			values, err := catalog[0].Execute(ctx, productionValues{"value": json.RawMessage("7")})
			results[index] = result{values: values, err: err}
		}(i)
	}
	for i := 0; i < callers; i++ {
		<-ready
	}
	select {
	case <-started:
	case <-ctx.Done():
		close(release)
		wg.Wait()
		t.Fatal("memoized handler did not start")
	}
	deadline := time.After(2 * time.Second)
	for hits.Load() < callers-1 {
		select {
		case <-deadline:
			close(release)
			wg.Wait()
			t.Fatalf("only %d of %d calls joined the in-flight result", hits.Load(), callers-1)
		case <-time.After(time.Millisecond):
		}
	}
	close(release)
	wg.Wait()
	if calls.Load() != 1 || hits.Load() != callers-1 {
		t.Fatalf("identical calls were not coalesced: calls=%d hits=%d", calls.Load(), hits.Load())
	}
	for i, result := range results {
		if result.err != nil || string(result.values["result"]) != "7" {
			t.Fatalf("caller %d received %v, %v", i, result.values, result.err)
		}
	}
	// Returned values must not alias the shared cached snapshot.
	results[0].values["result"][0] = '9'
	cached, err := catalog[0].Execute(ctx, productionValues{"value": json.RawMessage("7")})
	if err != nil || string(cached["result"]) != "7" {
		t.Fatalf("caller mutated cached output: %s, %v", cached["result"], err)
	}
}

func TestCompositionMemoDoesNotCacheFailures(t *testing.T) {
	var calls atomic.Int32
	handler := memoTestHandler(func(_ context.Context, in productionValues) (productionValues, error) {
		if calls.Add(1) == 1 {
			return nil, errors.New("transient capability failure")
		}
		return productionValues{"result": append(json.RawMessage(nil), in["value"]...)}, nil
	})
	catalog, hits := memoizedProductionCatalog([]productionHandler{handler})
	input := productionValues{"value": json.RawMessage("11")}
	if _, err := catalog[0].Execute(context.Background(), input); err == nil {
		t.Fatal("first transient failure was hidden")
	}
	got, err := catalog[0].Execute(context.Background(), input)
	if err != nil || string(got["result"]) != "11" || calls.Load() != 2 || hits.Load() != 0 {
		t.Fatalf("failed result was cached: output=%v calls=%d hits=%d err=%v", got, calls.Load(), hits.Load(), err)
	}
}

func TestCompositionExecutionRunsIndependentNodesConcurrently(t *testing.T) {
	inputField := func(name string) recipeField {
		return recipeField{Name: name, Type: "integer", Required: true, Description: name}
	}
	stepInput := inputField("value")
	stepOutput := inputField("result")
	started := make(chan struct{})
	var startOnce sync.Once
	var active, maxActive atomic.Int32
	makeHandler := func(id string) productionHandler {
		return productionHandler{
			ReplaySafe: true, Reusable: true,
			Descriptor: productionCapabilityDescriptor{
				Domain: "composition", ID: id, Version: "v1",
				Inputs: []recipeField{stepInput}, Outputs: []recipeField{stepOutput},
			},
			Execute: func(ctx context.Context, in productionValues) (productionValues, error) {
				current := active.Add(1)
				defer active.Add(-1)
				for observed := maxActive.Load(); current > observed; observed = maxActive.Load() {
					if maxActive.CompareAndSwap(observed, current) {
						break
					}
				}
				if current >= 2 {
					startOnce.Do(func() { close(started) })
				}
				select {
				case <-started:
				case <-ctx.Done():
					return nil, ctx.Err()
				}
				return productionValues{"result": append(json.RawMessage(nil), in["value"]...)}, nil
			},
		}
	}
	p := recipeProposal{
		Inputs: []recipeField{inputField("left"), inputField("right")},
		Steps: []recipeStep{
			{ID: "left-step", Owner: "plugin", Execution: "tool", CapabilityID: "left",
				Inputs: []recipeField{stepInput}, Outputs: []recipeField{stepOutput},
				Bindings: []recipeBinding{{Input: "value", Source: "request", Output: "left"}}},
			{ID: "right-step", Owner: "plugin", Execution: "tool", CapabilityID: "right",
				Inputs: []recipeField{stepInput}, Outputs: []recipeField{stepOutput},
				Bindings: []recipeBinding{{Input: "value", Source: "request", Output: "right"}}},
		},
	}
	handlers := []productionHandler{makeHandler("left"), makeHandler("right")}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	results, reused, err := executeCompositionProduction(ctx, p, productionValues{
		"left": json.RawMessage("13"), "right": json.RawMessage("17"),
	}, handlers)
	if err != nil {
		t.Fatal(err)
	}
	if maxActive.Load() != 2 || reused != 0 {
		t.Fatalf("independent nodes did not overlap: max_active=%d reused=%d", maxActive.Load(), reused)
	}
	if string(results["left-step"]["result"]) != "13" || string(results["right-step"]["result"]) != "17" {
		t.Fatalf("parallel DAG returned wrong outputs: %v", results)
	}

	// Replay-safe but non-reusable verifiers are not declared pure enough
	// for overlapping execution. They retain the old serial guarantee.
	var serialActive, serialMax atomic.Int32
	serialHandlers := make([]productionHandler, 0, len(handlers))
	for _, original := range handlers {
		handler := original
		handler.ReplaySafe, handler.Reusable = true, false
		handler.Execute = func(_ context.Context, in productionValues) (productionValues, error) {
			current := serialActive.Add(1)
			defer serialActive.Add(-1)
			for observed := serialMax.Load(); current > observed; observed = serialMax.Load() {
				if serialMax.CompareAndSwap(observed, current) {
					break
				}
			}
			time.Sleep(10 * time.Millisecond)
			return productionValues{"result": append(json.RawMessage(nil), in["value"]...)}, nil
		}
		serialHandlers = append(serialHandlers, handler)
	}
	serialResults, _, err := executeCompositionProduction(ctx, p, productionValues{
		"left": json.RawMessage("19"), "right": json.RawMessage("23"),
	}, serialHandlers)
	if err != nil || serialMax.Load() != 1 {
		t.Fatalf("non-replayable nodes overlapped: max_active=%d err=%v", serialMax.Load(), err)
	}
	if string(serialResults["left-step"]["result"]) != "19" || string(serialResults["right-step"]["result"]) != "23" {
		t.Fatalf("serial effectful DAG returned wrong outputs: %v", serialResults)
	}
}

func BenchmarkCompositionDAGParallelism(b *testing.B) {
	benchmarkCompositionWork(b, 32_000_000)
}
func BenchmarkCompositionFloor(b *testing.B) { benchmarkCompositionWork(b, 0) }
func benchmarkCompositionWork(b *testing.B, work int) {
	inputs := make([]recipeField, 0, 4)
	steps := make([]recipeStep, 0, 4)
	handlers := make([]productionHandler, 0, 4)
	values := productionValues{}
	for i := 0; i < 4; i++ {
		inputName := fmt.Sprintf("input_%d", i)
		stepID := fmt.Sprintf("step_%d", i)
		capabilityID := fmt.Sprintf("cpu_%d", i)
		input := recipeField{Name: "value", Type: "integer", Required: true, Description: "Input integer."}
		output := recipeField{Name: "result", Type: "integer", Required: true, Description: "CPU workload result."}
		inputs = append(inputs, recipeField{Name: inputName, Type: "integer", Required: true, Description: inputName})
		values[inputName] = json.RawMessage(strconv.Itoa(i + 1))
		steps = append(steps, recipeStep{
			ID: stepID, Owner: "plugin", Execution: "tool", CapabilityID: capabilityID,
			Inputs: []recipeField{input}, Outputs: []recipeField{output},
			Bindings: []recipeBinding{{Input: "value", Source: "request", Output: inputName}},
		})
		seed := int64(i + 1)
		handlers = append(handlers, productionHandler{
			ReplaySafe: true,
			Descriptor: productionCapabilityDescriptor{
				Domain: "benchmark", ID: capabilityID, Version: "v1",
				Inputs: []recipeField{input}, Outputs: []recipeField{output},
			},
			Execute: func(context.Context, productionValues) (productionValues, error) {
				value := seed
				for n := 0; n < work; n++ {
					value = value*6364136223846793005 + 1442695040888963407
				}
				return productionValues{"result": json.RawMessage(strconv.FormatInt(value, 10))}, nil
			},
		})
	}
	proposal := recipeProposal{Inputs: inputs, Steps: steps}
	ctx := context.Background()
	for _, parallel := range []int{1, 4} {
		b.Run(fmt.Sprintf("workers_%d", parallel), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, _, err := executeBoundProductionParallel(ctx, proposal, "benchmark", values, handlers, 0, parallel); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestCompositionMemoCanceledWaiterAndLeaderPanic(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	catalog, _ := memoizedProductionCatalog([]productionHandler{memoTestHandler(func(_ context.Context, in productionValues) (productionValues, error) {
		if calls.Add(1) == 1 {
			close(started)
			<-release
			panic("fixture")
		}
		return productionValues{"result": in["value"]}, nil
	})})
	invoke := func(ctx context.Context) error {
		_, err := catalog[0].Execute(ctx, productionValues{"value": json.RawMessage("1")})
		return err
	}
	done := make(chan error, 1)
	go func() { done <- invoke(context.Background()) }()
	<-started
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := invoke(ctx)
	close(release)
	if !errors.Is(err, context.Canceled) || <-done == nil {
		t.Fatal("cancellation or panic lost")
	}
	if err := invoke(context.Background()); err != nil || calls.Load() != 2 {
		t.Fatal("panic cached", err)
	}
}
