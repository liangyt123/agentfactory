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
	"sort"
	"time"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

type compositionSelection struct {
	Alias string `json:"alias"`
	ID    string `json:"skill_id"`
}

type compositionLink struct {
	FromStep string `json:"from_step"`
	Output   string `json:"output"`
	ToStep   string `json:"to_step"`
	Input    string `json:"input"`
}

type compositionSpec struct {
	Skills []compositionSelection `json:"skills"`
	Links  []compositionLink      `json:"links"`
}

type compositionFragment struct {
	Alias  string
	Recipe Recipe
}

type compositionReport struct {
	SchemaVersion string                  `json:"schema_version"`
	Status        string                  `json:"status"`
	Spec          artifact.Ref            `json:"spec"`
	Recipes       map[string]artifact.Ref `json:"recipes"`
	Inputs        []recipeField           `json:"inputs"`
	Steps         []recipeStep            `json:"steps"`
	InputValues   *artifact.Ref           `json:"input_values,omitempty"`
	Outputs       map[string]artifact.Ref `json:"outputs,omitempty"`
	Bindings      map[string]string       `json:"capability_versions"`
}

// Compose only already registered pure capabilities. Namespace IDs and keep
// source Recipe references separate; a composition is not a new learned fact.
func composeRegisteredSkills(fragments []compositionFragment, links []compositionLink, catalog []productionHandler) (recipeProposal, []productionHandler, map[string]string, error) {
	var out recipeProposal
	if len(fragments) < 2 || len(fragments) > 8 || len(links) > 128 {
		return out, nil, nil, errors.New("composition requires 2..8 skills and at most 128 links")
	}
	aliases := map[string]bool{}
	stepIndex := map[string]int{}
	inputNames := map[string]bool{}
	handlers := map[string]productionHandler{}
	versions := map[string]string{}
	for _, fragment := range fragments {
		alias, r := fragment.Alias, fragment.Recipe
		if !recipeIdentifier.MatchString(alias) || len(alias) > 16 || aliases[alias] {
			return out, nil, nil, errors.New("invalid or duplicate composition alias")
		}
		aliases[alias] = true
		p := recipeProposal{Inputs: r.Inputs, Steps: r.Steps}
		if err := validateRecipeBindings(p.Inputs, p.Steps); err != nil {
			return out, nil, nil, err
		}
		domain, err := selectProductionDomain(p, "auto", catalog)
		if err != nil {
			return out, nil, nil, fmt.Errorf("skill %s: %w", alias, err)
		}
		bound, err := bindProductionHandlers(p, domain, catalog)
		if err != nil {
			return out, nil, nil, err
		}
		for _, f := range p.Inputs {
			f.Name = alias + "-" + f.Name
			if !recipeIdentifier.MatchString(f.Name) || inputNames[f.Name] {
				return out, nil, nil, errors.New("invalid or colliding namespaced input")
			}
			inputNames[f.Name] = true
			out.Inputs = append(out.Inputs, f)
		}
		for _, step := range p.Steps {
			h := bound[step.ID]
			version := h.Descriptor.Domain + "/" + h.Descriptor.ID + "@" + h.Descriptor.Version
			capID := "cap-" + digest([]byte(version))[:32]
			h.Descriptor.ID, h.Descriptor.Domain = capID, "composition"
			handlers[capID] = h
			step.ID = alias + "-" + step.ID
			if !recipeIdentifier.MatchString(step.ID) {
				return out, nil, nil, errors.New("namespaced step exceeds ID contract")
			}
			if _, ok := stepIndex[step.ID]; ok {
				return out, nil, nil, errors.New("colliding namespaced step")
			}
			step.CapabilityID = capID
			step.DependsOn = append([]string(nil), step.DependsOn...)
			step.Bindings = append([]recipeBinding(nil), step.Bindings...)
			for i := range step.DependsOn {
				step.DependsOn[i] = alias + "-" + step.DependsOn[i]
			}
			for i := range step.Bindings {
				b := &step.Bindings[i]
				if b.Source == "request" {
					b.Output = alias + "-" + b.Output
				} else {
					b.StepID = alias + "-" + b.StepID
				}
			}
			stepIndex[step.ID] = len(out.Steps)
			versions[step.ID] = version
			out.Steps = append(out.Steps, step)
		}
	}
	linked := map[string]bool{}
	for _, link := range links {
		from, okFrom := stepIndex[link.FromStep]
		to, okTo := stepIndex[link.ToStep]
		key := link.ToStep + "/" + link.Input
		if !okFrom || !okTo || from == to || linked[key] {
			return out, nil, nil, errors.New("invalid or duplicate composition link")
		}
		linked[key] = true
		step := &out.Steps[to]
		replaced := false
		for i := range step.Bindings {
			b := &step.Bindings[i]
			if b.Input == link.Input && b.Source == "request" {
				*b = recipeBinding{Input: link.Input, Source: "step_output", StepID: link.FromStep, Output: link.Output}
				replaced = true
				break
			}
		}
		if !replaced {
			return out, nil, nil, errors.New("link may replace only a declared external request binding")
		}
		if !contains(step.DependsOn, link.FromStep) {
			step.DependsOn = append(step.DependsOn, link.FromStep)
		}
	}
	used := map[string]bool{}
	for _, step := range out.Steps {
		for _, b := range step.Bindings {
			if b.Source == "request" {
				used[b.Output] = true
			}
		}
	}
	fields := out.Inputs[:0]
	for _, f := range out.Inputs {
		if used[f.Name] {
			fields = append(fields, f)
		}
	}
	out.Inputs = fields
	if len(out.Inputs) > 64 || len(out.Steps) > maxRecipeSteps {
		return out, nil, nil, errors.New("composition exceeds input or step budget")
	}
	if err := validateRecipeBindings(out.Inputs, out.Steps); err != nil {
		return out, nil, nil, err
	}
	// Verify acyclicity before publishing even a preview.
	visiting, done := map[string]bool{}, map[string]bool{}
	var visit func(string) error
	visit = func(id string) error {
		if visiting[id] {
			return errors.New("composition dependency cycle")
		}
		if done[id] {
			return nil
		}
		i, ok := stepIndex[id]
		if !ok {
			return errors.New("unknown composition dependency")
		}
		visiting[id] = true
		for _, parent := range out.Steps[i].DependsOn {
			if err := visit(parent); err != nil {
				return err
			}
		}
		delete(visiting, id)
		done[id] = true
		return nil
	}
	for _, step := range out.Steps {
		if err := visit(step.ID); err != nil {
			return out, nil, nil, err
		}
	}
	sort.Slice(out.Inputs, func(i, j int) bool { return out.Inputs[i].Name < out.Inputs[j].Name })
	var registered []productionHandler
	for _, h := range handlers {
		registered = append(registered, h)
	}
	sort.Slice(registered, func(i, j int) bool { return registered[i].Descriptor.ID < registered[j].Descriptor.ID })
	return out, registered, versions, nil
}

func runSkillCompose(args []string) error {
	fs := flag.NewFlagSet("skill-compose", flag.ContinueOnError)
	head := fs.String("catalog", "data/skill-catalog.json", "local skill catalog head")
	specPath := fs.String("spec", "", "explicit skill selection and dependency links JSON")
	inputPath := fs.String("inputs", "", "namespaced input JSON")
	artifactDir := fs.String("artifacts", "data/artifacts", "private artifact store")
	execute := fs.Bool("execute", false, "authorize registered pure capabilities")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 || *specPath == "" || (*execute != (*inputPath != "")) {
		return errors.New("skill-compose requires -spec; execution additionally requires -execute and -inputs")
	}
	raw, err := readSource(*specPath)
	if err != nil || len(raw) > 64<<10 {
		return errors.New("invalid composition spec")
	}
	var spec compositionSpec
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&spec); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("trailing composition spec data")
	}
	if len(spec.Skills) < 2 || len(spec.Skills) > 8 {
		return errors.New("composition requires 2..8 selected skills")
	}
	store, err := artifact.NewFilesystem(*artifactDir, maxArtifact)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	catalog, _, err := loadSkillCatalog(ctx, store, *head)
	if err != nil {
		return err
	}
	report := compositionReport{SchemaVersion: "agentfactory.skill-composition/v1", Status: "bound_not_executed",
		Recipes: map[string]artifact.Ref{}, Outputs: map[string]artifact.Ref{}}
	var fragments []compositionFragment
	for _, selected := range spec.Skills {
		entry, ok := catalog.Skills[selected.ID]
		if !ok {
			return errors.New("composition references an unregistered skill")
		}
		r, err := catalogRecipe(ctx, store, entry.Active)
		if err != nil {
			return err
		}
		fragments = append(fragments, compositionFragment{Alias: selected.Alias, Recipe: r})
		report.Recipes[selected.Alias] = entry.Active
	}
	plan, handlers, versions, err := composeRegisteredSkills(fragments, spec.Links, applicationProductionCatalog(store, productionResources{}))
	if err != nil {
		return err
	}
	report.Spec, err = saveJSON(ctx, store, spec)
	if err != nil {
		return err
	}
	report.Inputs, report.Steps, report.Bindings = plan.Inputs, plan.Steps, versions
	if *execute {
		raw, err := readSource(*inputPath)
		if err != nil || len(raw) > 48<<10 {
			return errors.New("invalid composition inputs")
		}
		var values productionValues
		if err := json.Unmarshal(raw, &values); err != nil {
			return err
		}
		input, err := saveJSON(ctx, store, values)
		if err != nil {
			return err
		}
		results, _, err := executeBoundProduction(ctx, plan, "composition", values, handlers)
		if err != nil {
			return err
		}
		report.InputValues = &input
		for id, result := range results {
			report.Outputs[id], err = saveJSON(ctx, store, result)
			if err != nil {
				return err
			}
		}
		report.Status = "executed_not_certified"
	}
	ref, err := saveJSON(ctx, store, report)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(ref)
}
