package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"time"
)

// Evolution is domain policy; all render/probe effects are bound StepHarbor nodes.
// A native policy is deliberately limited to one validated primitive. No arbitrary
// code, learned artistic score, or global catalog promotion is inferred.
type evolutionObservation struct {
	Role             string `json:"role"`
	Scale            int    `json:"scale"`
	Error            int    `json:"error"`
	Passed           bool   `json:"passed"`
	VideoSHA         string `json:"video_sha256"`
	Path             string `json:"path"`
	PromotionAllowed *bool  `json:"promotion_allowed"`
}
type evolutionState struct {
	SpecSHA          string                 `json:"spec_sha256"`
	ProviderSHA      string                 `json:"provider_sha256"`
	PythonSHA        string                 `json:"python_sha256"`
	Output           string                 `json:"output"`
	Identity         json.RawMessage        `json:"identity"`
	Budget           int                    `json:"budget"`
	Parallel         int                    `json:"parallel"`
	Round            int                    `json:"round"`
	Step             int                    `json:"step"`
	Best             evolutionObservation   `json:"best"`
	Baseline         evolutionObservation   `json:"baseline"`
	Trials           []evolutionObservation `json:"trials"`
	Stagnant         int                    `json:"stagnant"`
	Reason           string                 `json:"reason,omitempty"`
	DecisionMode     string                 `json:"decision_mode,omitempty"`
	DecisionIdentity string                 `json:"decision_identity,omitempty"`
	ResearchSpace    bool                   `json:"research_space,omitempty"`
	QualityRounds    int                    `json:"quality_rounds,omitempty"`
}

func evolutionCandidates(s evolutionState) []int {
	seen := map[int]bool{}
	for _, x := range s.Trials {
		seen[x.Scale] = true
	}
	var result []int
	for _, x := range []int{s.Best.Scale - s.Step, s.Best.Scale + s.Step} {
		if x < 500 {
			x = 500
		}
		if x > 1800 {
			x = 1800
		}
		if !seen[x] {
			result = append(result, x)
			seen[x] = true
		}
	}
	return result
}
func evolutionAdvance(s *evolutionState, rows []evolutionObservation) {
	sort.Slice(rows, func(i, j int) bool { return rows[i].Scale < rows[j].Scale })
	improved := false
	for _, x := range rows {
		s.Trials = append(s.Trials, x)
		if x.Passed && (!s.Best.Passed || x.Error < s.Best.Error) {
			s.Best = x
			improved = true
		}
	}
	s.Round++
	if improved {
		s.Stagnant = 0
	} else {
		s.Stagnant++
	}
	if s.Step > 50 {
		s.Step /= 2
	}
	switch {
	case s.Best.Passed && s.Best.Error <= 25:
		s.Reason = "diagnostic_target_met"
	case s.Round >= s.Budget:
		s.Reason = "round_budget_exhausted"
	case s.Stagnant >= 2:
		s.Reason = "no_measured_improvement"
	case s.DecisionMode == "" && len(evolutionCandidates(*s)) == 0:
		s.Reason = "parameter_space_exhausted"
	}
}
func evolutionJSON(v any) []byte      { b, _ := json.Marshal(v); return b }
func evolutionDigest(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

// Branches are independent, and the join depends on every candidate. No local
// goroutine pool or scheduling infrastructure. Reuse bound production execution.
func evolutionGraph(labels []string, invoke func(context.Context, int) (json.RawMessage, error)) (recipeProposal, []productionHandler) {
	field := []recipeField{contractField("observation", "object")}
	p := recipeProposal{}
	var handlers []productionHandler
	join := recipeStep{ID: "evolution-join", Owner: "plugin", Execution: "tool", CapabilityID: "evolution-join", Outputs: []recipeField{contractField("report", "object")}}
	for i, id := range labels {
		i, id := i, id
		p.Steps = append(p.Steps, recipeStep{ID: id, Owner: "plugin", Execution: "tool", CapabilityID: id, Outputs: field})
		handlers = append(handlers, productionHandler{Descriptor: productionCapabilityDescriptor{Domain: "director", ID: id, Version: "v1", Purpose: "Execute registered evolution probe", Outputs: field}, Execute: func(ctx context.Context, _ productionValues) (productionValues, error) {
			v, e := invoke(ctx, i)
			if e != nil {
				return nil, e
			}
			return productionValues{"observation": v}, nil
		}})
		join.DependsOn = append(join.DependsOn, id)
		join.Inputs = append(join.Inputs, contractField(id, "object"))
		join.Bindings = append(join.Bindings, recipeBinding{Input: id, Source: "step_output", StepID: id, Output: "observation"})
	}
	p.Steps = append(p.Steps, join)
	handlers = append(handlers, productionHandler{Descriptor: productionCapabilityDescriptor{Domain: "director", ID: join.ID, Version: "v1", Purpose: "Join complete measured evolution branches", Inputs: join.Inputs, Outputs: join.Outputs}, Execute: func(_ context.Context, in productionValues) (productionValues, error) {
		var rows []json.RawMessage
		for _, id := range labels {
			rows = append(rows, in[id])
		}
		return productionValues{"report": evolutionJSON(map[string]any{"rows": rows})}, nil
	}})
	return p, handlers
}

func runDirectorEvolution(args []string) error {
	fs := flag.NewFlagSet("director-evolve", flag.ContinueOnError)
	specPath := fs.String("spec", "", "private source-bound evolution spec")
	output := fs.String("output", "", "private run directory inside workspace")
	provider := fs.String("provider", "", "absolute trusted Python provider directory")
	python := fs.String("python", "", "absolute trusted Python executable")
	budget := fs.Int("rounds", 3, "maximum adaptive rounds (1..8)")
	parallel := fs.Int("parallel", 2, "parallel experiment limit (1..2)")
	resume := fs.Bool("resume", false, "resume completed round checkpoints")
	checkpoint := fs.Int("checkpoint-after", 0, "optional test interruption after N completed rounds")
	decisionMode := fs.String("decision-provider", "native", "native, external or explicitly configured local")
	decisionWait := fs.Duration("decision-wait", 3*time.Minute, "maximum wait per intelligent decision")
	artisticWait := fs.Duration("artistic-wait", 0, "wait for evidence-bound external artistic review (0..10m)")
	qualityRounds := fs.Int("quality-rounds", 0, "after resource full candidate, continue native quality research (0..3)")
	researchSpace := fs.Bool("research-space", false, "derive candidates from REA media evidence and Resource2Skill experience; optionally produce full review candidate")
	expand := fs.Bool("expand-mechanisms", false, "on rejected camera candidate, explore registered scene mechanisms")
	minutes := fs.Int("minutes", 30, "total invocation deadline in minutes (1..90)")
	if e := fs.Parse(args); e != nil {
		return e
	}
	if *qualityRounds < 0 || *qualityRounds > 3 || (*qualityRounds > 0 && !*researchSpace) || *artisticWait < 0 || *artisticWait > 10*time.Minute || (*artisticWait > 0 && *qualityRounds == 0) {
		return errors.New("quality continuation requires resource search")
	}
	if fs.NArg() != 0 || *specPath == "" || *output == "" || !filepath.IsAbs(*provider) || !filepath.IsAbs(*python) || *budget < 1 || *budget > 8 || *parallel < 1 || *parallel > 2 || *minutes < 1 || *minutes > 90 || *checkpoint < 0 || *checkpoint > *budget {
		return errors.New("invalid evolution configuration")
	}
	var decider *decisionProvider
	if *decisionMode != "native" {
		var err error
		decider, err = newDecisionProvider(*decisionMode, *decisionWait)
		if err != nil {
			return err
		}
	}
	spec, e := readDirectorState(*specPath)
	if e != nil {
		return e
	}
	specRaw := evolutionJSON(spec)
	root, e := filepath.EvalSymlinks(directorString(spec, "workspace"))
	if e != nil || !filepath.IsAbs(root) {
		return errors.New("invalid evolution workspace")
	}
	abs, e := filepath.Abs(*output)
	if e != nil {
		return e
	}
	parent, e := filepath.EvalSymlinks(filepath.Dir(abs))
	if e != nil {
		return e
	}
	out := filepath.Join(parent, filepath.Base(abs))
	if !directorContained(root, out) {
		return errors.New("evolution output outside workspace")
	}
	prov, e := filepath.EvalSymlinks(*provider)
	if e != nil {
		return e
	}
	pd, e := directorProviderDigest(prov)
	if e != nil {
		return e
	}
	py, e := filepath.EvalSymlinks(*python)
	if e != nil {
		return e
	}
	pyBytes, e := os.ReadFile(py)
	if e != nil {
		return e
	}
	pyd := evolutionDigest(pyBytes)
	if !*resume {
		if e = os.Mkdir(out, 0700); e != nil {
			return e
		}
	} else {
		resolved, err := filepath.EvalSymlinks(out)
		if err != nil || resolved != out {
			return errors.New("invalid resume directory")
		}
	}
	lock, e := os.OpenFile(filepath.Join(out, ".lock"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return fmt.Errorf("evolution lock: %w", e)
	}
	fmt.Fprintln(lock, os.Getpid())
	lock.Close()
	defer os.Remove(lock.Name())
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(*minutes)*time.Minute)
	defer cancel()
	s := evolutionState{SpecSHA: evolutionDigest(specRaw), ProviderSHA: pd, PythonSHA: pyd, Output: out, Budget: *budget, Parallel: *parallel, Step: 250, ResearchSpace: *researchSpace, QualityRounds: *qualityRounds}
	if decider != nil {
		s.DecisionMode = *decisionMode
		s.DecisionIdentity = decider.identity()
		if decider.local != nil {
			s.DecisionIdentity += ":" + evolutionDigest([]byte(decider.local.Endpoint))
		}
	}
	invoke := func(ctx context.Context, op, role string, scale int) (json.RawMessage, error) {
		now, err := directorProviderDigest(prov)
		if err != nil || now != pd {
			return nil, errors.New("evolution provider changed")
		}
		req := map[string]any{"spec": spec, "output": out, "operation": op, "role": role, "scale": scale, "research_space": *researchSpace}
		if len(s.Identity) > 0 {
			req["identity"] = s.Identity
		}
		cmd := exec.CommandContext(ctx, py, "-I", filepath.Join(prov, "director_evolution.py"))
		cmd.Stdin = bytes.NewReader(evolutionJSON(req))
		cmd.Stderr = os.Stderr
		raw, err := cmd.Output()
		if err != nil {
			return nil, err
		}
		var v map[string]json.RawMessage
		if len(raw) > directorStateLimit || json.Unmarshal(raw, &v) != nil || string(v["promotion_allowed"]) != "false" {
			return nil, errors.New("invalid evolution provider result")
		}
		now, err = directorProviderDigest(prov)
		if err != nil || now != pd {
			return nil, errors.New("evolution provider changed during probe")
		}
		return raw, nil
	}
	graph := func(op, role string, scales []int) ([]json.RawMessage, error) {
		labels := make([]string, len(scales))
		for i := range scales {
			labels[i] = fmt.Sprintf("evolution-%02d", i+1)
		}
		p, h := evolutionGraph(labels, func(ctx context.Context, i int) (json.RawMessage, error) { return invoke(ctx, op, role, scales[i]) })
		res, _, err := executeBoundProductionParallel(ctx, p, "director", productionValues{}, h, 10*time.Minute, *parallel)
		if err != nil {
			return nil, err
		}
		var r struct {
			Rows []json.RawMessage `json:"rows"`
		}
		if json.Unmarshal(res["evolution-join"]["report"], &r) != nil || len(r.Rows) != len(scales) {
			return nil, errors.New("incomplete evolution join")
		}
		return r.Rows, nil
	}
	probes := func(role string, scales []int) ([]evolutionObservation, error) {
		raw, err := graph("probe", role, scales)
		if err != nil {
			return nil, err
		}
		rows := make([]evolutionObservation, len(raw))
		for i, b := range raw {
			x := &rows[i]
			if json.Unmarshal(b, x) != nil || x.Scale != scales[i] || x.Role != role || x.Error < 0 || x.PromotionAllowed == nil || *x.PromotionAllowed || !directorMonitorHash.MatchString(x.VideoSHA) || !directorContained(out, x.Path) {
				return nil, errors.New("invalid measured evolution receipt")
			}
		}
		return rows, nil
	}
	write := func(name string, v any) error { return directorGapWrite(filepath.Join(out, name), evolutionJSON(v)) }
	// Each committed round is immutable. On resume revalidate each referenced
	// local receipt and actual encoded media via the registered provider.
	if *resume {
		expected := s
		for i := 0; i <= *budget; i++ {
			path := filepath.Join(out, fmt.Sprintf("round-%02d.json", i))
			b, err := os.ReadFile(path)
			if os.IsNotExist(err) {
				break
			}
			var loaded evolutionState
			if err != nil || len(b) > directorStateLimit || json.Unmarshal(b, &loaded) != nil || loaded.Round != i {
				return errors.New("invalid evolution checkpoint")
			}
			if i == 0 {
				if len(loaded.Identity) == 0 || len(loaded.Trials) != 1 || loaded.Trials[0].Scale != 1000 {
					return errors.New("invalid baseline checkpoint")
				}
				expected.Identity = loaded.Identity
				expected.Baseline = loaded.Trials[0]
				expected.Best = loaded.Trials[0]
				expected.Trials = loaded.Trials
			} else {
				if expected.Reason != "" {
					return errors.New("checkpoint past terminal round")
				}
				scales := evolutionCandidates(expected)
				var proposal evolutionProposal
				if decider != nil {
					proposal, err = evolutionDecision(ctx, out, expected, decider, true)
					if err != nil {
						return err
					}
					scales = append([]int(nil), proposal.Scales...)
				}
				n := len(expected.Trials)
				if (len(scales) == 0 && proposal.Action != "stop") || len(loaded.Trials) != n+len(scales) {
					return errors.New("invalid round candidate count")
				}
				rows := append([]evolutionObservation(nil), loaded.Trials[n:]...)
				sort.Ints(scales)
				for j, x := range rows {
					if x.Scale != scales[j] {
						return errors.New("checkpoint candidate differs from policy")
					}
				}
				if decider != nil {
					evolutionApplyProposal(&expected, proposal, rows)
				} else {
					evolutionAdvance(&expected, rows)
				}
			}
			if !bytes.Equal(evolutionJSON(expected), evolutionJSON(loaded)) {
				return errors.New("checkpoint differs from deterministic replay")
			}
			s = expected
		}
		if len(s.Identity) == 0 {
			return errors.New("no completed initial checkpoint")
		}
		raw, err := graph("prepare", "", []int{0})
		if err != nil || len(raw) != 1 {
			return fmt.Errorf("resume input verification: %v", err)
		}
		for _, x := range s.Trials {
			rows, err := probes("fit", []int{x.Scale})
			if err != nil || len(rows) != 1 || !bytes.Equal(evolutionJSON(rows[0]), evolutionJSON(x)) {
				return errors.New("resume observation mismatch")
			}
		}
	} else {
		raw, err := graph("prepare", "", []int{0})
		if err != nil {
			return err
		}
		var prepared struct {
			Identity json.RawMessage `json:"identity"`
		}
		if json.Unmarshal(raw[0], &prepared) != nil || len(prepared.Identity) == 0 {
			return errors.New("missing evolution input identity")
		}
		s.Identity = prepared.Identity
		rows, err := probes("fit", []int{1000})
		if err != nil {
			return err
		}
		s.Baseline = rows[0]
		s.Best = rows[0]
		s.Trials = rows
		if err = write("round-00.json", s); err != nil {
			return err
		}
	}
	for s.Reason == "" && s.Round < s.Budget {
		scales := evolutionCandidates(s)
		var proposal evolutionProposal
		if decider != nil {
			var err error
			proposal, err = evolutionDecideGraph(ctx, out, s, decider)
			if err != nil {
				return err
			}
			scales = proposal.Scales
		}
		if len(scales) == 0 && proposal.Action != "stop" {
			s.Reason = "parameter_space_exhausted"
			break
		}
		var rows []evolutionObservation
		var err error
		if len(scales) > 0 {
			rows, err = probes("fit", scales)
			if err != nil {
				return err
			}
		}
		if decider != nil {
			evolutionApplyProposal(&s, proposal, rows)
		} else {
			evolutionAdvance(&s, rows)
		}
		if err = write(fmt.Sprintf("round-%02d.json", s.Round), s); err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "evolution round %d: incumbent=%d error=%d\n", s.Round, s.Best.Scale, s.Best.Error)
		if *checkpoint == s.Round {
			return json.NewEncoder(os.Stdout).Encode(map[string]any{"status": "checkpointed", "state": s, "promotion_allowed": false})
		}
	}
	// Freeze fit winner before evaluating distinct holdout. Never tune on holdout.
	scales := []int{1000}
	if s.Best.Scale != 1000 {
		scales = append(scales, s.Best.Scale)
	}
	hold, err := probes("holdout", scales)
	if err != nil {
		return err
	}
	qualified := len(hold) == 2 && s.Baseline.Passed && s.Best.Passed && s.Best.Error+10 < s.Baseline.Error && hold[0].Passed && hold[1].Passed && hold[1].Error <= hold[0].Error
	result := map[string]any{"schema": "director-native-evolution/v1", "state": s, "holdout": hold, "status": "retain_baseline", "promotion_allowed": false, "production_approved": false, "limitations": []string{"Motion diagnostic only, not artistic quality; same-topic separate shot, not independent theme.", "Native bounded camera parameter search; no new algorithm or semantic invention.", "Local silent previews; full audio, captions, and continuity require existing production DAG."}}
	if qualified {
		raw, err := graph("export", "", []int{s.Best.Scale})
		if err != nil {
			return err
		}
		result["status"] = "local_candidate_review_pending"
		result["export"] = raw[0]
	}
	if decider != nil {
		result["limitations"] = []string{"Motion diagnostic only, not artistic quality; same-topic separate shot, not independent theme.", "Provider designs experiments within one registered camera primitive; no new algorithm or semantic invention.", "Local silent previews; full audio, captions, and continuity require existing production DAG."}
		result["decision_scope"] = "Fit-only bounded experiment design; external identity unattested; no automatic promotion."
	}
	raw := evolutionJSON(result)
	if err = experimentWriteOrMatch(filepath.Join(out, "final.json"), raw); err != nil {
		return err
	}
	if *researchSpace {
		r, e := runResourceExpansion(ctx, out, prov, py, s.Baseline, hold[0], graph)
		if e != nil {
			return e
		}
		result["resource_report"] = r
		result["camera_status"] = result["status"]
		result["status"] = r["status"]
		if *qualityRounds > 0 && r["status"] == "auto_candidate_review_pending" {
			qout := filepath.Join(out, "quality-continuation")
			_, statErr := os.Stat(qout)
			q, e := directorQualityContinuation(ctx, spec, filepath.Join(out, "full-production", "state.json"), qout, prov, py, *qualityRounds, *parallel, *resume && statErr == nil, *artisticWait)
			if e != nil {
				return e
			}
			result["quality_report"] = q
			result["status"] = q["status"]
		}
	} else if *expand && !qualified {
		if err = runMechanismExpansion(out, s.Baseline, hold[0], raw, graph); err != nil {
			return err
		}
		result["mechanism_report"] = filepath.Join(out, "mechanism-final.json")
	}
	return json.NewEncoder(os.Stdout).Encode(result)
}
