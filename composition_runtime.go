package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

type pinnedComposition struct {
	SchemaVersion string                  `json:"schema_version"`
	Goal          string                  `json:"goal"`
	Catalog       artifact.Ref            `json:"catalog"`
	Spec          compositionSpec         `json:"spec"`
	Recipes       map[string]artifact.Ref `json:"recipes"`
	Inputs        []recipeField           `json:"inputs"`
	Steps         []recipeStep            `json:"steps"`
	Bindings      map[string]string       `json:"capability_versions"`
	Effects       []string                `json:"effect_steps"`
	Resources     string                  `json:"resource_config_sha256"`
}

type compositionExecution struct {
	SchemaVersion string                  `json:"schema_version"`
	Plan          artifact.Ref            `json:"plan"`
	Inputs        artifact.Ref            `json:"inputs"`
	Outputs       map[string]artifact.Ref `json:"step_outputs"`
	Bindings      map[string]string       `json:"capability_versions"`
	Status        string                  `json:"status"`
	Reused        int64                   `json:"reused_results"`
}

type compositionVerification struct {
	SchemaVersion string       `json:"schema_version"`
	Execution     artifact.Ref `json:"execution"`
	Plan          artifact.Ref `json:"plan"`
	Status        string       `json:"status"`
	ReplayedSteps int          `json:"replayed_steps"`
	Limitations   []string     `json:"limitations"`
}

type compositeSkillArtifact struct {
	SchemaVersion string       `json:"schema_version"`
	Plan          artifact.Ref `json:"plan"`
	Verification  artifact.Ref `json:"verification"`
	Title         string       `json:"title"`
	Scope         string       `json:"scope"`
}

func compositionResourceDigest(resources productionResources) string {
	raw, _ := json.Marshal(resources)
	return digest(raw)
}

func pinComposition(ctx context.Context, store artifact.Store, catalogRef artifact.Ref, catalog skillCatalog, spec compositionSpec, goal string, resources productionResources) (pinnedComposition, error) {
	out := pinnedComposition{SchemaVersion: "agentfactory.pinned-composition/v1", Goal: goal,
		Catalog: catalogRef, Spec: spec, Recipes: map[string]artifact.Ref{}, Effects: []string{}, Resources: compositionResourceDigest(resources)}
	if catalogRef.Validate() != nil || strings.TrimSpace(goal) == "" || len(goal) > 2048 {
		return out, errors.New("bounded goal and immutable skill catalog required")
	}
	var fragments []compositionFragment
	for _, selected := range spec.Skills {
		entry, ok := catalog.Skills[selected.ID]
		if !ok {
			return out, errors.New("composition skill is not registered")
		}
		r, err := catalogRecipe(ctx, store, entry.Active)
		if err != nil {
			return out, err
		}
		fragments = append(fragments, compositionFragment{Alias: selected.Alias, Recipe: r})
		out.Recipes[selected.Alias] = entry.Active
	}
	p, handlers, versions, err := composeRegisteredSkills(fragments, spec.Links, applicationProductionCatalog(store, resources))
	if err != nil {
		return out, err
	}
	bound, err := bindProductionHandlers(p, "composition", handlers)
	if err != nil {
		return out, err
	}
	out.Inputs, out.Steps, out.Bindings = p.Inputs, p.Steps, versions
	for _, step := range p.Steps {
		if !bound[step.ID].ReplaySafe {
			out.Effects = append(out.Effects, step.ID)
		}
	}
	sort.Strings(out.Effects)
	return out, nil
}

func loadPinnedComposition(ctx context.Context, store artifact.Store, ref artifact.Ref, resources productionResources) (pinnedComposition, recipeProposal, []productionHandler, error) {
	var p recipeProposal
	stored, err := artifact.ReadJSON[pinnedComposition](ctx, store, ref, maxArtifact)
	if err != nil {
		return stored, p, nil, err
	}
	if stored.SchemaVersion != "agentfactory.pinned-composition/v1" || stored.Resources != compositionResourceDigest(resources) {
		return stored, p, nil, errors.New("composition schema or operator resource configuration differs")
	}
	catalog, err := artifact.ReadJSON[skillCatalog](ctx, store, stored.Catalog, maxArtifact)
	if err != nil {
		return stored, p, nil, err
	}
	rebuilt, err := pinComposition(ctx, store, stored.Catalog, catalog, stored.Spec, stored.Goal, resources)
	if err != nil || !sameRecipeJSON(stored, rebuilt) {
		return stored, p, nil, errors.New("pinned composition differs from its catalog and capability contracts")
	}
	var fragments []compositionFragment
	for _, item := range stored.Spec.Skills {
		r, err := catalogRecipe(ctx, store, stored.Recipes[item.Alias])
		if err != nil {
			return stored, p, nil, err
		}
		fragments = append(fragments, compositionFragment{Alias: item.Alias, Recipe: r})
	}
	p, handlers, _, err := composeRegisteredSkills(fragments, stored.Spec.Links, applicationProductionCatalog(store, resources))
	return stored, p, handlers, err
}

func cloneProductionValues(values productionValues) productionValues {
	out := productionValues{}
	for key, value := range values {
		out[key] = append(json.RawMessage(nil), value...)
	}
	return out
}

type productionMemoEntry struct {
	done   chan struct{}
	values productionValues
	err    error
}

const maxCompositionExecutionParallelism = 4

// Within a run, memoize only explicitly reusable deterministic capabilities,
// keyed by version and exact inputs. Never merge verifiers or effects. A
// per-key in-flight entry coalesces identical work while unrelated keys run
// concurrently; the mutex protects only the map and is never held in user code.
func memoizedProductionCatalog(catalog []productionHandler) ([]productionHandler, *atomic.Int64) {
	out := append([]productionHandler(nil), catalog...)
	hits := &atomic.Int64{}
	var mu sync.Mutex
	memo := map[string]*productionMemoEntry{}
	for i, h := range out {
		if !h.ReplaySafe || !h.Reusable {
			continue
		}
		handler := h
		out[i].Execute = func(ctx context.Context, in productionValues) (productionValues, error) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			raw, err := json.Marshal(in)
			if err != nil {
				return nil, err
			}
			d := handler.Descriptor
			key := d.Domain + "/" + d.ID + "@" + d.Version + ":" + digest(raw)

			mu.Lock()
			if pending, ok := memo[key]; ok {
				// Count both completed cache hits and requests coalesced onto
				// an in-flight execution. Failed runs never publish a receipt.
				hits.Add(1)
				mu.Unlock()
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-pending.done:
					if pending.err != nil {
						return nil, pending.err
					}
					return cloneProductionValues(pending.values), nil
				}
			}
			pending := &productionMemoEntry{done: make(chan struct{})}
			memo[key] = pending
			mu.Unlock()

			result, callErr := callMemoizedProductionHandler(ctx, handler, in)
			mu.Lock()
			if callErr != nil {
				// Failed and cancelled work is never cached. Existing waiters
				// receive this attempt's error; a later call may retry.
				delete(memo, key)
			} else {
				pending.values = cloneProductionValues(result)
			}
			pending.err = callErr
			close(pending.done)
			mu.Unlock()
			if callErr != nil {
				return nil, callErr
			}
			return cloneProductionValues(result), nil
		}
	}
	return out, hits
}

func callMemoizedProductionHandler(ctx context.Context, handler productionHandler, in productionValues) (result productionValues, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			result = nil
			err = fmt.Errorf("memoized capability panicked: %v", recovered)
		}
	}()
	result, err = handler.Execute(ctx, cloneProductionValues(in))
	if err != nil {
		return nil, err
	}
	if err := validateProductionValues(handler.Descriptor.Outputs, result); err != nil {
		return nil, err
	}
	return result, nil
}

func compositionExecutionParallelism(handlers []productionHandler) int {
	if len(handlers) == 0 {
		return 1
	}
	for _, handler := range handlers {
		// Only explicitly reusable deterministic capabilities are allowed
		// to overlap. Replay-safe but non-reusable verifiers stay serial.
		if !handler.ReplaySafe || !handler.Reusable {
			return 1
		}
	}
	return maxCompositionExecutionParallelism
}

func executeCompositionProduction(ctx context.Context, p recipeProposal, inputs productionValues, handlers []productionHandler) (map[string]productionValues, int64, error) {
	memoized, hits := memoizedProductionCatalog(handlers)
	parallel := compositionExecutionParallelism(handlers)
	results, _, err := executeBoundProductionParallel(ctx, p, "composition", inputs, memoized, 0, parallel)
	return results, hits.Load(), err
}

func executePinnedComposition(ctx context.Context, store artifact.Store, planRef artifact.Ref, inputs productionValues, resources productionResources, allowEffects bool) (compositionExecution, error) {
	out := compositionExecution{SchemaVersion: "agentfactory.composition-execution/v1", Plan: planRef,
		Status: "incomplete", Outputs: map[string]artifact.Ref{}}
	plan, p, handlers, err := loadPinnedComposition(ctx, store, planRef, resources)
	if err != nil {
		return out, err
	}
	if len(plan.Effects) != 0 && !allowEffects {
		return out, errors.New("effectful composition requires explicit execution authorization")
	}
	if err := validateProductionValues(p.Inputs, inputs); err != nil {
		return out, err
	}
	out.Inputs, err = saveJSON(ctx, store, inputs)
	if err != nil {
		return out, err
	}
	results, reused, err := executeCompositionProduction(ctx, p, inputs, handlers)
	if err != nil {
		return out, err
	}
	for id, result := range results {
		out.Outputs[id], err = saveJSON(ctx, store, result)
		if err != nil {
			return out, err
		}
	}
	out.Bindings, out.Reused, out.Status = plan.Bindings, reused, "executed_not_certified"
	return out, nil
}

// Independently replay without memoization. This certifies reproducibility
// of registered pure execution only, not whether the user's goal is met.
// Effects are never silently replayed, even if a receipt says they passed.
func verifyPinnedComposition(ctx context.Context, store artifact.Store, executionRef artifact.Ref, resources productionResources) (compositionVerification, error) {
	out := compositionVerification{SchemaVersion: "agentfactory.composition-verification/v1", Execution: executionRef,
		Status: "not_verified", Limitations: []string{"Replay verifies deterministic outputs, not semantic goal satisfaction or held-out quality."}}
	run, err := artifact.ReadJSON[compositionExecution](ctx, store, executionRef, maxArtifact)
	if err != nil {
		return out, err
	}
	out.Plan = run.Plan
	if run.SchemaVersion != "agentfactory.composition-execution/v1" || run.Status != "executed_not_certified" {
		return out, errors.New("incomplete or invalid composition execution")
	}
	plan, p, handlers, err := loadPinnedComposition(ctx, store, run.Plan, resources)
	if err != nil {
		return out, err
	}
	if !sameRecipeJSON(plan.Bindings, run.Bindings) || len(run.Outputs) != len(p.Steps) {
		return out, errors.New("execution ledger does not cover the pinned graph")
	}
	input, err := artifact.ReadJSON[productionValues](ctx, store, run.Inputs, maxArtifact)
	if err != nil {
		return out, err
	}
	if err := validateProductionValues(p.Inputs, input); err != nil {
		return out, err
	}
	for _, step := range p.Steps {
		ref, ok := run.Outputs[step.ID]
		if !ok {
			return out, errors.New("missing logical step output")
		}
		values, err := artifact.ReadJSON[productionValues](ctx, store, ref, maxArtifact)
		if err != nil {
			return out, err
		}
		if err := validateProductionValues(step.Outputs, values); err != nil {
			return out, err
		}
	}
	if len(plan.Effects) != 0 {
		out.Status = "structural_only_effects_not_replayed"
		out.Limitations = append(out.Limitations, "Effectful steps require domain-specific independent acceptance receipts; no composite admission.")
		return out, nil
	}
	results, _, err := executeBoundProduction(ctx, p, "composition", input, handlers)
	if err != nil {
		return out, err
	}
	for _, step := range p.Steps {
		stored, err := artifact.ReadJSON[productionValues](ctx, store, run.Outputs[step.ID], maxArtifact)
		if err != nil || !sameRecipeJSON(stored, results[step.ID]) {
			return out, fmt.Errorf("independent replay differs at %s", step.ID)
		}
		out.ReplayedSteps++
	}
	out.Status = "pure_execution_reproduced"
	return out, nil
}

func learnCompositeSkill(ctx context.Context, store artifact.Store, ref artifact.Ref, title string, resources productionResources) (compositeSkillArtifact, error) {
	var out compositeSkillArtifact
	if strings.TrimSpace(title) == "" || len(title) > 256 {
		return out, errors.New("composite skill title required")
	}
	stored, err := artifact.ReadJSON[compositionVerification](ctx, store, ref, maxArtifact)
	if err != nil {
		return out, err
	}
	replayed, err := verifyPinnedComposition(ctx, store, stored.Execution, resources)
	if err != nil || !sameRecipeJSON(stored, replayed) || replayed.Status != "pure_execution_reproduced" {
		return out, errors.New("composite learning requires reproducible pure execution evidence")
	}
	return compositeSkillArtifact{SchemaVersion: "agentfactory.composite-skill/v1", Plan: stored.Plan, Verification: ref,
		Title: title, Scope: "reusable_pinned_graph_not_runtime_promoted"}, nil
}
