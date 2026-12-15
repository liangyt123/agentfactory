package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"time"

	"github.com/liangyt123/agentfactory/internal/dagwait"
	"github.com/liangyt123/stepharbor"
	"github.com/liangyt123/stepharbor/plugins/artifact"
	"github.com/liangyt123/stepharbor/plugins/codec/record"
	"github.com/liangyt123/stepharbor/plugins/storage/memory"
	"github.com/liangyt123/stepharbor/plugins/storage/sqlite"
	"github.com/liangyt123/stepharbor/plugins/workflow"
	"github.com/liangyt123/stepharbor/src/dag"
	"github.com/liangyt123/stepharbor/src/recovery"
	"github.com/liangyt123/stepharbor/src/scheduler"
	"github.com/liangyt123/stepharbor/src/worker"
)

type productionValues map[string]json.RawMessage

type productionCapabilityDescriptor struct {
	Domain  string        `json:"domain"`
	ID      string        `json:"id"`
	Version string        `json:"version"`
	Purpose string        `json:"purpose"`
	Inputs  []recipeField `json:"inputs"`
	Outputs []recipeField `json:"outputs"`
}

type productionHandler struct {
	ReplaySafe bool
	Reusable   bool
	Descriptor productionCapabilityDescriptor
	Execute    func(context.Context, productionValues) (productionValues, error)
}

type productionExecutionReport struct {
	SchemaVersion string                  `json:"schema_version"`
	Plan          artifact.Ref            `json:"production_plan"`
	Inputs        artifact.Ref            `json:"inputs"`
	Domain        string                  `json:"domain"`
	Status        string                  `json:"status"`
	Bindings      map[string]string       `json:"capability_versions"`
	Outputs       map[string]artifact.Ref `json:"step_outputs"`
}

func typedProductionValue(raw json.RawMessage, kind string) bool {
	if len(raw) == 0 || len(raw) > 32<<10 {
		return false
	}
	var value any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if dec.Decode(&value) != nil || dec.Decode(new(any)) != io.EOF {
		return false
	}
	if isArtifactContract(kind) {
		var ref artifact.Ref
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		return dec.Decode(&ref) == nil && dec.Decode(new(any)) == io.EOF && ref.Validate() == nil && ref.MediaType == "application/json"
	}
	switch kind {
	case "string":
		_, ok := value.(string)
		return ok
	case "boolean":
		_, ok := value.(bool)
		return ok
	case "number":
		n, ok := value.(json.Number)
		if !ok {
			return false
		}
		_, err := n.Float64()
		return err == nil
	case "integer":
		n, ok := value.(json.Number)
		if !ok {
			return false
		}
		_, err := strconv.ParseInt(string(n), 10, 64)
		return err == nil
	case "object":
		_, ok := value.(map[string]any)
		return ok
	case "array":
		_, ok := value.([]any)
		return ok
	}
	return false
}

func validateProductionValues(fields []recipeField, values productionValues) error {
	if values == nil {
		return errors.New("production values must be an object")
	}
	known := map[string]recipeField{}
	for _, f := range fields {
		known[f.Name] = f
		if f.Required && values[f.Name] == nil {
			return fmt.Errorf("missing required field %s", f.Name)
		}
	}
	for name, raw := range values {
		f, ok := known[name]
		if !ok || !typedProductionValue(raw, f.Type) {
			return fmt.Errorf("invalid or unknown field %s", name)
		}
	}
	raw, err := json.Marshal(values)
	if err != nil || len(raw) > 48<<10 {
		return errors.New("production values exceed limit")
	}
	return nil
}

func sameFieldContract(a, b []recipeField) bool {
	if len(a) != len(b) {
		return false
	}
	fields := map[string]recipeField{}
	for _, f := range a {
		fields[f.Name] = f
	}
	for _, f := range b {
		expected, ok := fields[f.Name]
		if !ok || expected.Type != f.Type || expected.Required != f.Required {
			return false
		}
	}
	return true
}

// The registry is supplied by trusted application code, never by a Recipe.
func bindProductionHandlers(p recipeProposal, domain string, catalog []productionHandler) (map[string]productionHandler, error) {
	byID := map[string]productionHandler{}
	for _, handler := range catalog {
		d := handler.Descriptor
		if d.Domain != domain {
			continue
		}
		if !recipeIdentifier.MatchString(d.ID) || !recipeIdentifier.MatchString(d.Version) ||
			handler.Execute == nil || validateRecipeFields(d.Inputs) != nil || validateRecipeFields(d.Outputs) != nil {
			return nil, errors.New("invalid trusted capability registration")
		}
		if _, exists := byID[d.ID]; exists {
			return nil, errors.New("ambiguous registered capability")
		}
		byID[d.ID] = handler
	}
	bound := map[string]productionHandler{}
	for _, step := range p.Steps {
		handler, ok := byID[step.CapabilityID]
		if !ok || step.Owner != "plugin" || step.Execution != "tool" ||
			!sameFieldContract(step.Inputs, handler.Descriptor.Inputs) ||
			!sameFieldContract(step.Outputs, handler.Descriptor.Outputs) {
			return nil, fmt.Errorf("step %s has no exact authorized capability contract", step.ID)
		}
		bound[step.ID] = handler
	}
	if len(bound) == 0 || len(bound) != len(p.Steps) {
		return nil, errors.New("empty or duplicate production steps")
	}
	return bound, nil
}

// Resolve only a unique complete match; never guess a domain from prose.
func selectProductionDomain(p recipeProposal, requested string, catalog []productionHandler) (string, error) {
	if requested != "auto" {
		_, err := bindProductionHandlers(p, requested, catalog)
		return requested, err
	}
	domains := map[string]bool{}
	for _, handler := range catalog {
		domains[handler.Descriptor.Domain] = true
	}
	var selected string
	for domain := range domains {
		if _, err := bindProductionHandlers(p, domain, catalog); err == nil {
			if selected != "" {
				return "", errors.New("multiple domains match; choose one explicitly")
			}
			selected = domain
		}
	}
	if selected == "" {
		return "", errors.New("no domain matches every production step")
	}
	return selected, nil
}

func resolveProductionInputs(step recipeStep, request productionValues, parents []dag.Parent[workflow.Result]) (productionValues, error) {
	outputs := map[string]productionValues{}
	for _, parent := range parents {
		var values productionValues
		if err := json.Unmarshal(parent.Value.Output, &values); err != nil {
			return nil, err
		}
		outputs[parent.ID] = values
	}
	in := productionValues{}
	for _, binding := range step.Bindings {
		var source productionValues
		switch binding.Source {
		case "request":
			source = request
		case "step_output":
			source = outputs[binding.StepID]
			if source == nil {
				return nil, errors.New("missing declared parent")
			}
		default:
			return nil, errors.New("unknown input binding")
		}
		if raw, ok := source[binding.Output]; ok {
			in[binding.Input] = bytes.Clone(raw)
		}
	}
	return in, validateProductionValues(step.Inputs, in)
}

func executeBoundProduction(ctx context.Context, p recipeProposal, domain string, request productionValues, catalog []productionHandler) (map[string]productionValues, map[string]string, error) {
	return executeBoundProductionTimed(ctx, p, domain, request, catalog, 0)
}

func executeBoundProductionTimed(ctx context.Context, p recipeProposal, domain string, request productionValues, catalog []productionHandler, timeout time.Duration) (map[string]productionValues, map[string]string, error) {
	return executeBoundProductionParallel(ctx, p, domain, request, catalog, timeout, 1)
}

// Explicit bounded parallelism for independent trusted experiments. Existing callers stay serial.
func executeBoundProductionParallel(ctx context.Context, p recipeProposal, domain string, request productionValues, catalog []productionHandler, timeout time.Duration, parallel int) (map[string]productionValues, map[string]string, error) {
	return executeBoundProductionWithStorage(ctx, p, domain, request, catalog, timeout, parallel, memory.Storage(), "bound-production-run")
}

// executeBoundProductionDurable is used by resumable production stages. The
// caller owns a stable SQLite path and content-derived logical run identity.
func executeBoundProductionDurable(ctx context.Context, p recipeProposal, domain string, request productionValues, catalog []productionHandler, timeout time.Duration, databasePath, runID string) (map[string]productionValues, map[string]string, error) {
	if !filepath.IsAbs(databasePath) || !recipeIdentifier.MatchString(runID) {
		return nil, nil, errors.New("durable production requires an absolute database path and valid logical run ID")
	}
	return executeBoundProductionWithStorage(ctx, p, domain, request, catalog, timeout, 1, sqlite.Storage(databasePath), runID)
}

func executeBoundProductionWithStorage(ctx context.Context, p recipeProposal, domain string, request productionValues, catalog []productionHandler, timeout time.Duration, parallel int, storage stepharbor.Storage, runID string) (map[string]productionValues, map[string]string, error) {
	if parallel < 1 || parallel > 4 {
		return nil, nil, errors.New("invalid production parallelism")
	}
	if parallel > len(p.Steps) {
		parallel = len(p.Steps)
	}
	if timeout < 0 || timeout > 45*time.Minute {
		return nil, nil, errors.New("invalid production step timeout")
	}
	if !recipeIdentifier.MatchString(domain) || len(p.Steps) == 0 || len(p.Steps) > maxRecipeSteps {
		return nil, nil, errors.New("invalid domain or step count")
	}
	if err := validateRecipeFields(p.Inputs); err != nil {
		return nil, nil, err
	}
	if err := validateProductionValues(p.Inputs, request); err != nil {
		return nil, nil, err
	}
	for _, step := range p.Steps {
		if err := validateRecipeFields(step.Inputs); err != nil {
			return nil, nil, err
		}
		if err := validateRecipeFields(step.Outputs); err != nil {
			return nil, nil, err
		}
	}
	if err := validateRecipeBindings(p.Inputs, p.Steps); err != nil {
		return nil, nil, err
	}
	bound, err := bindProductionHandlers(p, domain, catalog)
	if err != nil {
		return nil, nil, err
	}
	steps := map[string]recipeStep{}
	versions := map[string]string{}
	nodes := make([]workflow.Node, 0, len(p.Steps))
	for _, step := range p.Steps {
		steps[step.ID] = step
		d := bound[step.ID].Descriptor
		versions[step.ID] = d.Domain + "/" + d.ID + "@" + d.Version
		raw, err := json.Marshal(map[string]string{"step": step.ID})
		if err != nil {
			return nil, nil, err
		}
		nodes = append(nodes, workflow.Node{ID: step.ID, Capability: "agentfactory.bound-step", CapabilityVersion: "1", Input: raw, DependsOn: step.DependsOn})
	}
	registry := workflow.NewRegistry()
	resolve := func(raw json.RawMessage) (recipeStep, error) {
		var input map[string]string
		if err := json.Unmarshal(raw, &input); err != nil || len(input) != 1 {
			return recipeStep{}, errors.New("invalid bound step invocation")
		}
		step, ok := steps[input["step"]]
		if !ok {
			return recipeStep{}, errors.New("unregistered production step")
		}
		return step, nil
	}
	if err := registry.Register(workflow.Capability{
		Name: "agentfactory.bound-step", Version: "1",
		Description: "Execute an explicitly bound trusted production capability.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"step":{"type":"string"}},"required":["step"],"additionalProperties":false}`),
		Validate: func(raw json.RawMessage) error {
			_, err := resolve(raw)
			return err
		},
		Execute: func(ctx context.Context, raw json.RawMessage, parents []dag.Parent[workflow.Result]) (json.RawMessage, error) {
			step, err := resolve(raw)
			if err != nil {
				return nil, err
			}
			in, err := resolveProductionInputs(step, request, parents)
			if err != nil {
				return nil, err
			}
			out, err := bound[step.ID].Execute(ctx, in)
			if err != nil {
				if !bound[step.ID].ReplaySafe {
					return nil, recovery.Permanent(err)
				}
				return nil, err
			}
			if err := validateProductionValues(step.Outputs, out); err != nil {
				return nil, err
			}
			return json.Marshal(out)
		},
	}); err != nil {
		return nil, nil, err
	}
	if !recipeIdentifier.MatchString(runID) {
		return nil, nil, errors.New("production storage requires a valid logical run ID")
	}
	cfg := stepharbor.Config{Storage: storage, RecordCodec: record.RecordOptions{}, Workers: parallel, Middleware: []worker.Middleware{decisionExecutionMiddleware()}}
	if parallel > 1 {
		cfg.Resources = scheduler.ResourceConfig{CPUSlots: parallel, LiveSlots: parallel}
	}
	if timeout > 0 {
		cfg.ConfigureWorker = func(_ stepharbor.WorkerInfo, cfg *worker.Config) error {
			cfg.Timeout = timeout
			return nil
		}
	}
	app, completion, err := dagwait.Open(ctx, cfg)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = app.Close() }()
	graphName := "bound-production-" + digest([]byte(runID))[:24]
	binding, err := workflow.BindDAG(app, record.RecordOptions{}, graphName, "1", dag.Limits{MaxNodes: len(nodes), MaxParallel: parallel}, registry)
	if err != nil {
		return nil, nil, err
	}
	compiled, err := binding.Compile(workflow.Definition{ID: graphName, Version: "1", Nodes: nodes})
	if err != nil {
		return nil, nil, err
	}
	if err := app.Start(ctx); err != nil {
		return nil, nil, err
	}
	graph, err := completion.Run(ctx, binding.Handle, runID, compiled.Nodes)
	if err != nil {
		snapshot, snapshotErr := binding.Handle.Snapshot(context.Background(), runID)
		if snapshotErr == nil {
			for _, node := range snapshot.Nodes {
				if node.Status == dag.Failed || node.Status == dag.Blocked || node.Status == dag.Cancelled {
					return nil, nil, fmt.Errorf("production DAG step %q ended %s: %s (run error: %w)", node.ID, node.Status, node.Error, err)
				}
			}
		}
		if snapshotErr != nil {
			return nil, nil, fmt.Errorf("production DAG run failed: %w (snapshot error: %v)", err, snapshotErr)
		}
		return nil, nil, fmt.Errorf("production DAG run failed without a terminal failed node: %w", err)
	}
	results := map[string]productionValues{}
	stepIDs := make(map[string]bool, len(p.Steps))
	for _, step := range p.Steps {
		stepIDs[step.ID] = true
		value, ok := graph.Values[step.ID]
		if !ok || value.Capability != "agentfactory.bound-step" {
			for _, node := range graph.Nodes {
				if node.ID == step.ID {
					return nil, nil, fmt.Errorf("production DAG step %q ended %s: %s", step.ID, node.Status, node.Error)
				}
			}
			return nil, nil, fmt.Errorf("production DAG omitted expected step %q (nodes=%d, results=%d)", step.ID, len(graph.Nodes), len(graph.Values))
		}
		var out productionValues
		if err := json.Unmarshal(value.Output, &out); err != nil {
			return nil, nil, err
		}
		if err := validateProductionValues(step.Outputs, out); err != nil {
			return nil, nil, err
		}
		results[step.ID] = out
	}
	for id := range graph.Values {
		if !stepIDs[id] {
			return nil, nil, fmt.Errorf("production DAG returned unexpected step %q", id)
		}
	}
	return results, versions, nil
}

func algorithmInput(values productionValues) ([]int64, int64, error) {
	var numbers []int64
	var target int64
	if err := json.Unmarshal(values["values"], &numbers); err != nil {
		return nil, 0, err
	}
	if err := json.Unmarshal(values["target"], &target); err != nil {
		return nil, 0, err
	}
	if len(numbers) > 2048 || !sort.SliceIsSorted(numbers, func(i, j int) bool { return numbers[i] < numbers[j] }) {
		return nil, 0, errors.New("lower bound requires at most 2048 sorted integers")
	}
	return numbers, target, nil
}

func builtinProductionCatalog() []productionHandler {
	field := func(name, kind, description string) recipeField {
		return recipeField{Name: name, Type: kind, Description: description, Required: true}
	}
	inputs := []recipeField{field("values", "array", "Sorted integer values"), field("target", "integer", "Target integer")}
	index := field("index", "integer", "First position not less than target")
	return []productionHandler{
		{
			ReplaySafe: true, Reusable: true,
			Descriptor: productionCapabilityDescriptor{Domain: "algorithm", ID: "lower_bound", Version: "v1", Purpose: "Compute lower bound on sorted integers", Inputs: inputs, Outputs: []recipeField{index}},
			Execute: func(_ context.Context, in productionValues) (productionValues, error) {
				numbers, target, err := algorithmInput(in)
				if err != nil {
					return nil, err
				}
				i := sort.Search(len(numbers), func(i int) bool { return numbers[i] >= target })
				return productionValues{"index": json.RawMessage(strconv.Itoa(i))}, nil
			},
		},
		{
			ReplaySafe: true,
			Descriptor: productionCapabilityDescriptor{Domain: "algorithm", ID: "check_lower_bound", Version: "v1", Purpose: "Check lower bound using an independent linear oracle", Inputs: append(append([]recipeField(nil), inputs...), index), Outputs: []recipeField{field("valid", "boolean", "Oracle agreement")}},
			Execute: func(_ context.Context, in productionValues) (productionValues, error) {
				numbers, target, err := algorithmInput(in)
				if err != nil {
					return nil, err
				}
				var actual int
				if err := json.Unmarshal(in["index"], &actual); err != nil {
					return nil, err
				}
				want := 0
				for want < len(numbers) && numbers[want] < target {
					want++
				}
				if actual != want {
					return nil, errors.New("independent lower bound check failed")
				}
				return productionValues{"valid": json.RawMessage("true")}, nil
			},
		},
	}
}

func runProductionExecution(command string, args []string) error {
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	domain := fs.String("domain", "", "explicitly approved registered domain")
	from := fs.String("from", "", "immutable production plan reference")
	input := fs.String("inputs", "", "operator-provided JSON input object")
	artifactDir := fs.String("artifacts", "data/artifacts", "private artifact store")
	execute := fs.Bool("execute", false, "authorize execution of registered pure capabilities")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("unexpected production execution arguments")
	}
	catalog := applicationProductionCatalog(nil, productionResources{})
	if command == "production-capabilities" {
		if *from != "" || *input != "" || *execute {
			return errors.New("capability discovery does not execute")
		}
		var descriptors []productionCapabilityDescriptor
		for _, handler := range catalog {
			if *domain == "" || *domain == handler.Descriptor.Domain {
				descriptors = append(descriptors, handler.Descriptor)
			}
		}
		return json.NewEncoder(os.Stdout).Encode(descriptors)
	}
	if !*execute || *domain == "" || *from == "" || *input == "" {
		return errors.New("production-execute requires explicit -execute, -domain, -from and -inputs")
	}
	ref, err := parseRecipeArtifactRef(*from)
	if err != nil || ref == nil {
		return errors.New("invalid production plan reference")
	}
	raw, err := readSource(*input)
	if err != nil || len(raw) > 48<<10 {
		return errors.New("invalid or oversized production inputs")
	}
	var values productionValues
	if err := json.Unmarshal(raw, &values); err != nil {
		return err
	}
	store, err := artifact.NewFilesystem(*artifactDir, maxArtifact)
	if err != nil {
		return err
	}
	catalog = applicationProductionCatalog(store, productionResources{})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	plan, _, _, err := loadProductionPlan(ctx, store, *ref)
	if err != nil {
		return err
	}
	priorities := map[string]string{}
	for _, req := range plan.Proposal.Requirements {
		priorities[req.ID] = req.Priority
	}
	for _, coverage := range plan.RequirementCoverage {
		if priorities[coverage.RequirementID] == "must" && coverage.Status != "covered" {
			return errors.New("uncovered mandatory requirement blocks execution")
		}
	}
	inputRef, err := saveJSON(ctx, store, values)
	if err != nil {
		return err
	}
	selected, err := selectProductionDomain(plan.Proposal, *domain, catalog)
	if err != nil {
		return err
	}
	results, versions, err := executeBoundProduction(ctx, plan.Proposal, selected, values, catalog)
	if err != nil {
		return err
	}
	report := productionExecutionReport{SchemaVersion: "agentfactory.production-execution/v1", Plan: *ref, Inputs: inputRef,
		Domain: selected, Status: "executed_not_certified", Bindings: versions, Outputs: map[string]artifact.Ref{}}
	for id, out := range results {
		report.Outputs[id], err = saveJSON(ctx, store, out)
		if err != nil {
			return err
		}
	}
	reportRef, err := saveJSON(ctx, store, report)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(reportRef)
}
