package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"sync/atomic"

	"github.com/liangyt123/agentfactory/internal/dagwait"
	"github.com/liangyt123/stepharbor"
	"github.com/liangyt123/stepharbor/plugins/artifact"
	"github.com/liangyt123/stepharbor/plugins/codec/record"
	"github.com/liangyt123/stepharbor/plugins/storage/memory"
	"github.com/liangyt123/stepharbor/plugins/workflow"
	"github.com/liangyt123/stepharbor/src/dag"
)

const (
	maxChunkObjects = 16
	maxChunkBytes   = 8192
	maxChunks       = 333 // three DAG nodes per chunk; framework limit 1000
	maxArtifact     = 32 << 20
)

type learningModel func(context.Context, string, Inventory) (Candidate, error)

type learningInput struct {
	Chunk artifact.Ref `json:"chunk"`
	Role  string       `json:"role"`
}

type analysisReceipt struct {
	Chunk     artifact.Ref `json:"chunk"`
	Role      string       `json:"role"`
	Candidate artifact.Ref `json:"candidate"`
}

type chunkReview struct {
	Chunk       artifact.Ref `json:"chunk"`
	Extraction  artifact.Ref `json:"extraction"`
	Review      artifact.Ref `json:"review"`
	Differences []string     `json:"different_or_unresolved_objects"`
}

type learningReport struct {
	Status              string                  `json:"status"`
	Inventory           artifact.Ref            `json:"inventory"`
	SourceArtifacts     map[string]artifact.Ref `json:"source_artifacts,omitempty"`
	EvidenceLimitations []string                `json:"evidence_limitations,omitempty"`
	Model               string                  `json:"model"`
	Calls               int64                   `json:"model_calls"`
	ChunkReviews        []artifact.Ref          `json:"chunk_reviews"`
	SemanticPlan        *artifact.Ref           `json:"semantic_plan,omitempty"`
	PlanningCalls       int                     `json:"planning_calls"`
	Reconciliations     []artifact.Ref          `json:"reconciliations"`
	Domain              *artifact.Ref           `json:"domain_snapshot,omitempty"`
}

// Split without dropping or rewriting an original object. Oversized input is
// rejected explicitly, not truncated. Chunk boundaries are not semantic proof.
func splitInventory(inv Inventory) ([]Inventory, error) {
	return partitionInventory(inv, maxChunkObjects, maxChunkBytes, maxChunks)
}

func partitionInventory(inv Inventory, objectLimit, byteLimit, chunkLimit int) ([]Inventory, error) {
	if len(inv.Objects) == 0 {
		return nil, errors.New("empty inventory")
	}
	var chunks []Inventory
	for start := 0; start < len(inv.Objects); {
		end := start
		size := 0
		for end < len(inv.Objects) && end-start < objectLimit {
			b, err := json.Marshal(inv.Objects[end])
			if err != nil {
				return nil, err
			}
			if len(b) > byteLimit {
				return nil, fmt.Errorf("object %s exceeds chunk byte limit", inv.Objects[end].Locator)
			}
			if size+len(b) > byteLimit {
				break
			}
			size += len(b)
			end++
		}
		chunks = append(chunks, Inventory{Sources: inv.Sources, Objects: inv.Objects[start:end]})
		if len(chunks) > chunkLimit {
			return nil, errors.New("too many chunks for one learning run")
		}
		start = end
	}
	return chunks, nil
}

func saveJSON(ctx context.Context, store artifact.Store, value any) (artifact.Ref, error) {
	b, err := json.Marshal(value)
	if err != nil {
		return artifact.Ref{}, err
	}
	return store.Put(ctx, bytes.NewReader(b), "application/json")
}

// Use short aliases for model output, then restore the stable evidence IDs.
// The model cannot supply an arbitrary artifact reference or source locator.
func analyzeChunk(ctx context.Context, model learningModel, role string, inv Inventory) (Candidate, error) {
	aliased := Inventory{Objects: append([]Object(nil), inv.Objects...)}
	ids := make(map[string]string, len(inv.Objects))
	for i := range aliased.Objects {
		id := strconv.Itoa(i + 1)
		ids[id] = aliased.Objects[i].ID
		aliased.Objects[i].ID = id
	}
	out, err := model(ctx, role, aliased)
	if err != nil {
		return Candidate{}, err
	}
	if err = check(aliased, out); err != nil {
		return Candidate{}, err
	}
	for i := range out.Claims {
		for j := range out.Claims[i].Evidence {
			e := &out.Claims[i].Evidence[j]
			e.ObjectID = ids[e.ObjectID]
		}
		for j := range out.Claims[i].PreservedDetails {
			for k := range out.Claims[i].PreservedDetails[j].Evidence {
				e := &out.Claims[i].PreservedDetails[j].Evidence[k]
				e.ObjectID = ids[e.ObjectID]
			}
		}
	}
	for i := range out.Coverage {
		out.Coverage[i].ObjectID = ids[out.Coverage[i].ObjectID]
	}
	return out, check(inv, out)
}

// Exact agreement is only a diagnostic. Paraphrases require semantic review;
// matching claims can still be wrong. Neither branch certifies knowledge.
func compareCandidates(inv Inventory, a, b Candidate) []string {
	fingerprints := func(c Candidate) map[string]map[string]bool {
		out := map[string]map[string]bool{}
		for _, d := range c.Coverage {
			out[d.ObjectID] = map[string]bool{"status:" + d.Status: true}
		}
		for _, claim := range c.Claims {
			for _, e := range claim.Evidence {
				out[e.ObjectID][claim.Origin+"\x00"+claim.Statement+"\x00"+e.Quote] = true
			}
			for _, detail := range claim.PreservedDetails {
				for _, e := range detail.Evidence {
					if out[e.ObjectID] == nil {
						out[e.ObjectID] = map[string]bool{}
					}
					out[e.ObjectID]["preserved:"+detail.Kind+"\x00"+detail.Text+"\x00"+e.Quote] = true
				}
			}
		}
		return out
	}
	x, y := fingerprints(a), fingerprints(b)
	var differences []string
	for _, o := range inv.Objects {
		left, right := x[o.ID], y[o.ID]
		different := len(left) != len(right) || !left["status:extracted"] || !right["status:extracted"]
		for key := range left {
			if !right[key] {
				different = true
			}
		}
		if different {
			differences = append(differences, o.ID)
		}
	}
	return differences
}

func learn(ctx context.Context, inv Inventory, chunks []Inventory, groups []reconciliationGroup, store artifact.Store, modelName string, model learningModel, reconcile reconciliationModel, maxCalls int, videoReports ...artifact.Ref) (report learningReport, err error) {
	if err = validateAnalysisChunks(inv, chunks); err != nil {
		return report, err
	}
	required := 2*len(chunks) + len(groups)
	if store == nil || model == nil || reconcile == nil || modelName == "" || maxCalls < required || maxCalls > 2000 || len(groups) == 0 || 3*len(chunks)+len(groups) > 1000 {
		return report, fmt.Errorf("learning requires a model, artifact store and call budget of at least %d (max 2000)", required)
	}
	report = learningReport{Status: "incomplete", Model: modelName}
	report.Inventory, err = saveJSON(ctx, store, inv)
	if err != nil {
		return report, err
	}
	allowed := map[artifact.Ref]bool{}
	definition := workflow.Definition{ID: "tutorial-learning", Version: "1"}
	add := func(id, capability string, input learningInput, parents ...string) error {
		raw, e := json.Marshal(input)
		if e != nil {
			return e
		}
		definition.Nodes = append(definition.Nodes, workflow.Node{ID: id, Capability: capability, CapabilityVersion: "1", Input: raw, DependsOn: parents})
		return nil
	}
	for i, chunk := range chunks {
		ref, e := saveJSON(ctx, store, chunk)
		if e != nil {
			return report, e
		}
		allowed[ref] = true
		id := strconv.Itoa(i)
		for _, role := range []string{"extract", "review"} {
			if e = add(role+"-"+id, "tutorial.analyze", learningInput{ref, role}); e != nil {
				return report, e
			}
		}
		if e = add("compare-"+id, "tutorial.compare", learningInput{ref, "compare"}, "extract-"+id, "review-"+id); e != nil {
			return report, e
		}
	}
	for i, group := range groups {
		var parents []string
		for _, n := range group.Chunks {
			parents = append(parents, "compare-"+strconv.Itoa(n))
		}
		input, e := json.Marshal(struct {
			Group int `json:"group"`
		}{i})
		if e != nil {
			return report, e
		}
		definition.Nodes = append(definition.Nodes, workflow.Node{ID: "reconcile-" + strconv.Itoa(i), Capability: "tutorial.reconcile", CapabilityVersion: "1", Input: input, DependsOn: parents})
	}
	decode := func(raw json.RawMessage, compare bool) (learningInput, error) {
		var input learningInput
		if e := json.Unmarshal(raw, &input); e != nil {
			return input, e
		}
		if !allowed[input.Chunk] || (compare && input.Role != "compare") || (!compare && input.Role != "extract" && input.Role != "review") {
			return input, errors.New("unknown chunk or role")
		}
		return input, nil
	}
	var calls atomic.Int64
	reserve := func() bool {
		for {
			n := calls.Load()
			if n >= int64(maxCalls) {
				return false
			}
			if calls.CompareAndSwap(n, n+1) {
				return true
			}
		}
	}
	registry := workflow.NewRegistry()
	register := func(name string, compare bool, execute workflow.Executor) error {
		return registry.Register(workflow.Capability{
			Name: name, Version: "1", Description: "Tutorial candidate knowledge " + name,
			InputSchema: json.RawMessage(`{"type":"object","required":["chunk","role"]}`),
			Validate:    func(raw json.RawMessage) error { _, e := decode(raw, compare); return e },
			Execute:     execute,
		})
	}
	if err = register("tutorial.analyze", false, func(ctx context.Context, raw json.RawMessage, parents []dag.Parent[workflow.Result]) (json.RawMessage, error) {
		input, e := decode(raw, false)
		if e != nil || len(parents) != 0 {
			return nil, errors.New("invalid analysis invocation")
		}
		chunk, e := artifact.ReadJSON[Inventory](ctx, store, input.Chunk, maxArtifact)
		if e != nil {
			return nil, e
		}
		if !reserve() {
			return nil, errors.New("model call budget exhausted")
		}
		candidate, e := analyzeChunk(ctx, model, input.Role, chunk)
		if e != nil {
			return nil, e
		}
		ref, e := saveJSON(ctx, store, candidate)
		if e != nil {
			return nil, e
		}
		return json.Marshal(analysisReceipt{input.Chunk, input.Role, ref})
	}); err != nil {
		return report, err
	}
	if err = register("tutorial.compare", true, func(ctx context.Context, raw json.RawMessage, parents []dag.Parent[workflow.Result]) (json.RawMessage, error) {
		input, e := decode(raw, true)
		if e != nil || len(parents) != 2 {
			return nil, errors.New("invalid comparison invocation")
		}
		chunk, e := artifact.ReadJSON[Inventory](ctx, store, input.Chunk, maxArtifact)
		if e != nil {
			return nil, e
		}
		var receipts [2]analysisReceipt
		var candidates [2]Candidate
		for i, role := range []string{"extract", "review"} {
			if parents[i].Value.Capability != "tutorial.analyze" || json.Unmarshal(parents[i].Value.Output, &receipts[i]) != nil || receipts[i].Chunk != input.Chunk || receipts[i].Role != role {
				return nil, errors.New("mismatched analysis receipt")
			}
			candidates[i], e = artifact.ReadJSON[Candidate](ctx, store, receipts[i].Candidate, maxArtifact)
			if e != nil {
				return nil, e
			}
			if e = check(chunk, candidates[i]); e != nil {
				return nil, e
			}
		}
		ref, e := saveJSON(ctx, store, chunkReview{input.Chunk, receipts[0].Candidate, receipts[1].Candidate, compareCandidates(chunk, candidates[0], candidates[1])})
		if e != nil {
			return nil, e
		}
		return json.Marshal(ref)
	}); err != nil {
		return report, err
	}
	groupIndex := func(raw json.RawMessage) (int, error) {
		var input struct {
			Group *int `json:"group"`
		}
		if json.Unmarshal(raw, &input) != nil || input.Group == nil || *input.Group < 0 || *input.Group >= len(groups) {
			return 0, errors.New("invalid reconciliation group")
		}
		return *input.Group, nil
	}
	if err = registry.Register(workflow.Capability{
		Name: "tutorial.reconcile", Version: "1", Description: "Reconcile topic claims with original evidence",
		InputSchema: json.RawMessage(`{"type":"object","required":["group"]}`),
		Validate:    func(raw json.RawMessage) error { _, e := groupIndex(raw); return e },
		Execute: func(ctx context.Context, raw json.RawMessage, parents []dag.Parent[workflow.Result]) (json.RawMessage, error) {
			i, e := groupIndex(raw)
			if e != nil {
				return nil, e
			}
			receipt, e := reconcileGroup(ctx, store, groups[i], parents, reconcile, reserve, hierarchyBudget(maxCalls-required, len(groups), i))
			if e != nil {
				return nil, e
			}
			ref, e := saveJSON(ctx, store, receipt)
			if e != nil {
				return nil, e
			}
			return json.Marshal(ref)
		},
	}); err != nil {
		return report, err
	}
	app, completion, err := dagwait.Open(ctx, stepharbor.Config{Storage: memory.Storage(), RecordCodec: record.RecordOptions{}})
	if err != nil {
		return report, err
	}
	defer func() { err = errors.Join(err, app.Close()) }()
	binding, err := workflow.BindDAG(app, record.RecordOptions{}, "tutorial-learning", "1", dag.Limits{MaxNodes: 1000, MaxParallel: 2}, registry)
	if err != nil {
		return report, err
	}
	compiled, err := binding.Compile(definition)
	if err != nil {
		return report, err
	}
	if err = app.Start(ctx); err != nil {
		return report, err
	}
	result, err := completion.Run(ctx, binding.Handle, "learning-run", compiled.Nodes)
	report.Calls = calls.Load()
	if err != nil {
		return report, err
	}
	if len(result.Values) != len(compiled.Nodes) {
		return report, errors.New("learning graph did not succeed at every node")
	}
	for i := range chunks {
		value, ok := result.Values["compare-"+strconv.Itoa(i)]
		var ref artifact.Ref
		if !ok || value.Capability != "tutorial.compare" || json.Unmarshal(value.Output, &ref) != nil || ref.Validate() != nil {
			return report, errors.New("missing comparison result")
		}
		report.ChunkReviews = append(report.ChunkReviews, ref)
	}
	report.Status = "candidate_only"
	for i := range groups {
		value, ok := result.Values["reconcile-"+strconv.Itoa(i)]
		var ref artifact.Ref
		if !ok || value.Capability != "tutorial.reconcile" || json.Unmarshal(value.Output, &ref) != nil || ref.Validate() != nil {
			return report, errors.New("missing reconciliation result")
		}
		receipt, e := artifact.ReadJSON[reconciliationReceipt](ctx, store, ref, maxArtifact)
		if e != nil {
			return report, e
		}
		if receipt.Status != "candidate_only" {
			report.Status = "unresolved"
		}
		report.Reconciliations = append(report.Reconciliations, ref)
	}
	domainRef, err := persistLearningDomain(ctx, store, inv, report.Inventory, report.Reconciliations, modelName, videoReports...)
	if err != nil {
		return report, err
	}
	report.Domain = &domainRef
	return report, nil
}
