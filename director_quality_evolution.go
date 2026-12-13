package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

type qualityDistance struct {
	Tone int `json:"tone"`
	Edge int `json:"edge"`
}
type qualityLocal struct {
	Shot      string          `json:"shot"`
	Observed  []int           `json:"observed"`
	Target    []int           `json:"target"`
	Errors    qualityDistance `json:"errors"`
	Incumbent int             `json:"incumbent"`
}
type qualityAudit struct {
	Schema           string                  `json:"schema"`
	Identity         map[string]string       `json:"identity"`
	Local            map[string]qualityLocal `json:"local"`
	ArtisticStatus   string                  `json:"artistic_status"`
	PromotionAllowed *bool                   `json:"promotion_allowed"`
}
type qualityProbe struct {
	Role             string          `json:"role"`
	Value            int             `json:"value"`
	Errors           qualityDistance `json:"errors"`
	Motion           int             `json:"motion_error"`
	Passed           bool            `json:"passed"`
	VideoSHA         string          `json:"video_sha256"`
	Path             string          `json:"path"`
	PromotionAllowed *bool           `json:"promotion_allowed"`
}
type qualityPair struct {
	Value      int          `json:"value"`
	Fit        qualityProbe `json:"fit"`
	Regression qualityProbe `json:"regression"`
}

func qualityScore(p qualityPair) int {
	return p.Fit.Errors.Tone + p.Fit.Errors.Edge + p.Regression.Errors.Tone + p.Regression.Errors.Edge
}
func qualitySafe(p, b qualityPair) bool {
	for _, x := range [][2]qualityProbe{{p.Fit, b.Fit}, {p.Regression, b.Regression}} {
		if !x[0].Passed || !x[1].Passed || x[0].Errors.Tone > x[1].Errors.Tone || x[0].Errors.Edge > x[1].Errors.Edge || x[0].Motion > x[1].Motion+20 {
			return false
		}
	}
	return true
}
func qualityNext(best int, tried map[int]bool, gap bool) []int {
	if !gap {
		return nil
	}
	values := []int{500, 1000}
	if len(tried) > 1 {
		values = []int{best - 250, best + 250, 250, 750}
	}
	var out []int
	for _, v := range values {
		if v >= 0 && v <= 1000 && !tried[v] {
			out = append(out, v)
			tried[v] = true
			if len(out) == 2 {
				break
			}
		}
	}
	return out
}
func qualityAuditValid(a qualityAudit) bool {
	if a.Schema != "director-quality-audit/v1" || a.ArtisticStatus != "unknown" || a.PromotionAllowed == nil || *a.PromotionAllowed || !directorMonitorHash.MatchString(a.Identity["video"]) || len(a.Local) != 2 {
		return false
	}
	for _, role := range []string{"fit", "holdout"} {
		x, ok := a.Local[role]
		if !ok || x.Shot == "" || len(x.Observed) != 4 || len(x.Target) != 4 || x.Errors.Tone < 0 || x.Errors.Edge < 0 || x.Incumbent < 0 || x.Incumbent > 1000 || x.Incumbent%250 != 0 {
			return false
		}
	}
	return true
}
func runDirectorQualityEvolution(args []string) error {
	fs := flag.NewFlagSet("director-quality-evolve", flag.ContinueOnError)
	specPath := fs.String("spec", "", "source-bound evolution spec")
	state := fs.String("state", "", "completed Director candidate state")
	output := fs.String("output", "", "private quality continuation directory")
	provider := fs.String("provider", "", "trusted Python provider directory")
	python := fs.String("python", "", "trusted Python executable")
	rounds := fs.Int("rounds", 2, "material research rounds 1..3")
	parallel := fs.Int("parallel", 2, "concurrent experiments 1..2")
	minutes := fs.Int("minutes", 20, "deadline minutes 1..90")
	resume := fs.Bool("resume", false, "replay completed probes and continue")
	artisticWait := fs.Duration("artistic-wait", 0, "wait for evidence-bound external artistic review (0..10m)")
	if e := fs.Parse(args); e != nil {
		return e
	}
	if fs.NArg() != 0 || *specPath == "" || *state == "" || *output == "" || !filepath.IsAbs(*provider) || !filepath.IsAbs(*python) || *rounds < 1 || *rounds > 3 || *parallel < 1 || *parallel > 2 || *minutes < 1 || *minutes > 90 || *artisticWait < 0 || *artisticWait > 10*time.Minute {
		return errors.New("invalid quality evolution options")
	}
	spec, e := readDirectorState(*specPath)
	if e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(*minutes)*time.Minute)
	defer cancel()
	result, e := directorQualityContinuation(ctx, spec, *state, *output, *provider, *python, *rounds, *parallel, *resume, *artisticWait)
	if e != nil {
		return e
	}
	return json.NewEncoder(os.Stdout).Encode(result)
}
func directorQualityContinuation(ctx context.Context, spec map[string]json.RawMessage, state, out, prov, py string, rounds, parallel int, resume bool, artisticWait time.Duration) (map[string]any, error) {
	root, e := filepath.EvalSymlinks(directorString(spec, "workspace"))
	if e != nil || !filepath.IsAbs(root) {
		return nil, errors.New("invalid quality workspace")
	}
	state, e = filepath.EvalSymlinks(state)
	if e != nil || !directorContained(root, state) {
		return nil, errors.New("quality state outside workspace")
	}
	if block, err := priorMechanismBlock(ctx, spec, root, state); err != nil {
		return nil, err
	} else if block != nil {
		return block, nil
	}
	out, e = filepath.Abs(out)
	if e != nil {
		return nil, e
	}
	parent, e := filepath.EvalSymlinks(filepath.Dir(out))
	if e != nil {
		return nil, e
	}
	out = filepath.Join(parent, filepath.Base(out))
	if !directorContained(root, out) {
		return nil, errors.New("quality output outside workspace")
	}
	prov, e = filepath.EvalSymlinks(prov)
	if e != nil {
		return nil, e
	}
	py, e = filepath.EvalSymlinks(py)
	if e != nil {
		return nil, e
	}
	pd, e := directorProviderDigest(prov)
	if e != nil {
		return nil, e
	}
	pythonBytes, e := os.ReadFile(py)
	if e != nil {
		return nil, e
	}
	sb, e := os.ReadFile(state)
	if e != nil {
		return nil, e
	}
	if !resume {
		if e = os.Mkdir(out, 0700); e != nil {
			return nil, e
		}
	} else {
		actual, e := filepath.EvalSymlinks(out)
		if e != nil || actual != out {
			return nil, errors.New("invalid quality resume directory")
		}
	}
	lock, e := os.OpenFile(filepath.Join(out, ".lock"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return nil, e
	}
	fmt.Fprintln(lock, os.Getpid())
	lock.Close()
	defer os.Remove(lock.Name())
	write := func(name string, v any) error {
		return experimentWriteOrMatch(filepath.Join(out, name), evolutionJSON(v))
	}
	if e = write("configuration.json", map[string]any{"spec_sha256": evolutionDigest(evolutionJSON(spec)), "state_sha256": evolutionDigest(sb), "provider_sha256": pd, "python_sha256": evolutionDigest(pythonBytes), "rounds": rounds, "parallel": parallel, "search_policy": "mechanism-first/v2"}); e != nil {
		return nil, e
	}
	var identity map[string]string
	graph := func(op, role, sourceState string, values []int) ([]json.RawMessage, error) {
		labels := make([]string, len(values))
		for i := range labels {
			labels[i] = fmt.Sprintf("quality-%02d", i+1)
		}
		p, h := evolutionGraph(labels, func(ctx context.Context, i int) (json.RawMessage, error) {
			d, e := directorProviderDigest(prov)
			if e != nil || d != pd {
				return nil, errors.New("quality provider changed")
			}
			req := map[string]any{"spec": spec, "state": sourceState, "output": out, "operation": op, "role": role, "value": values[i]}
			if identity != nil && sourceState == state {
				req["identity"] = identity
			}
			cmd := exec.CommandContext(ctx, py, "-I", filepath.Join(prov, "director_quality.py"))
			cmd.Stdin = bytes.NewReader(evolutionJSON(req))
			cmd.Stderr = os.Stderr
			raw, e := cmd.Output()
			if e != nil {
				return nil, e
			}
			var result map[string]json.RawMessage
			if len(raw) > directorStateLimit || json.Unmarshal(raw, &result) != nil || string(result["promotion_allowed"]) != "false" {
				return nil, errors.New("invalid quality provider result")
			}
			d, e = directorProviderDigest(prov)
			if e != nil || d != pd {
				return nil, errors.New("quality provider changed during experiment")
			}
			return raw, nil
		})
		res, _, e := executeBoundProductionParallel(ctx, p, "director", productionValues{}, h, 10*time.Minute, parallel)
		if e != nil {
			return nil, e
		}
		var r struct {
			Rows []json.RawMessage `json:"rows"`
		}
		if json.Unmarshal(res["evolution-join"]["report"], &r) != nil || len(r.Rows) != len(values) {
			return nil, errors.New("incomplete quality DAG join")
		}
		return r.Rows, nil
	}
	readAudit := func(path string) (qualityAudit, json.RawMessage, error) {
		raw, e := graph("audit", "", path, []int{0})
		var a qualityAudit
		if e != nil {
			return a, nil, e
		}
		if json.Unmarshal(raw[0], &a) != nil || !qualityAuditValid(a) {
			return a, nil, errors.New("invalid native quality audit")
		}
		return a, raw[0], nil
	}
	audit, ar, e := readAudit(state)
	if e != nil {
		return nil, e
	}
	identity = audit.Identity
	if e = write("initial-audit.json", ar); e != nil {
		return nil, e
	}
	if audit.Local["fit"].Incumbent != audit.Local["holdout"].Incumbent {
		return nil, errors.New("mixed finish incumbent unsupported")
	}
	initial := audit.Local["fit"].Incumbent
	measureRole := func(role string, values []int) ([]qualityProbe, error) {
		if len(values) == 0 {
			return nil, nil
		}
		rows, e := graph("probe", role, state, values)
		if e != nil {
			return nil, e
		}
		var probes []qualityProbe
		for i, r := range rows {
			var x qualityProbe
			if json.Unmarshal(r, &x) != nil || x.Value != values[i] || x.Role != role || x.PromotionAllowed == nil || *x.PromotionAllowed || x.Errors.Tone < 0 || x.Errors.Edge < 0 || x.Motion < 0 || !directorMonitorHash.MatchString(x.VideoSHA) || !directorContained(out, x.Path) {
				return nil, errors.New("invalid quality experiment")
			}
			if e = write(fmt.Sprintf("%s-%04d-measured.json", role, x.Value), r); e != nil {
				return nil, e
			}
			probes = append(probes, x)
		}
		return probes, nil
	}
	measure := func(values []int) ([]qualityPair, error) {
		fit, e := measureRole("fit", values)
		if e != nil {
			return nil, e
		}
		reg, e := measureRole("holdout", values)
		if e != nil {
			return nil, e
		}
		pairs := make([]qualityPair, len(values))
		for i, v := range values {
			pairs[i] = qualityPair{Value: v, Fit: fit[i], Regression: reg[i]}
		}
		return pairs, nil
	}
	base, e := measure([]int{initial})
	if e != nil {
		return nil, e
	}
	b, best := base[0], base[0]
	tried := map[int]bool{initial: true}
	var pairs []qualityPair
	var pruned []qualityScreenReceipt
	gap := audit.Local["fit"].Errors.Edge > 25 || audit.Local["fit"].Errors.Tone > 25 || audit.Local["holdout"].Errors.Edge > 25 || audit.Local["holdout"].Errors.Tone > 25
	progress := mechanismProgress{}
	stopReason := "budget_or_search_space_exhausted"
	for r := 1; r <= rounds; r++ {
		beforeScore := qualityScore(best)
		values := qualityNext(best.Value, tried, gap)
		if len(values) == 0 {
			break
		}
		reg, e := measureRole("holdout", values)
		if e != nil {
			return nil, e
		}
		var survivors []int
		byValue := map[int]qualityProbe{}
		var rejected []qualityScreenReceipt
		for _, p := range reg {
			byValue[p.Value] = p
			if reason := qualityScreen(p, b.Regression, qualityScore(best)); reason != "" {
				rejected = append(rejected, qualityScreenReceipt{Value: p.Value, Regression: p, Reason: reason})
			} else {
				survivors = append(survivors, p.Value)
			}
		}
		pruned = append(pruned, rejected...)
		fit, e := measureRole("fit", survivors)
		if e != nil {
			return nil, e
		}
		var rows []qualityPair
		for _, p := range fit {
			rows = append(rows, qualityPair{Value: p.Value, Fit: p, Regression: byValue[p.Value]})
		}
		for _, x := range rows {
			pairs = append(pairs, x)
			if qualitySafe(x, b) && qualityScore(x) < qualityScore(best) {
				best = x
			}
		}
		if e = write(fmt.Sprintf("quality-round-%02d.json", r), map[string]any{"candidates": rows, "pruned": rejected, "best": best}); e != nil {
			return nil, e
		}
		fmt.Fprintf(os.Stderr, "quality round %d best finish=%d error=%d\n", r, best.Value, qualityScore(best))
		if progress.Observe(beforeScore, qualityScore(best)) {
			stopReason = "two_rounds_without_meaningful_diagnostic_gain"
			break
		}
	}
	result := map[string]any{"schema": "director-quality-evolution/v1", "initial_audit": json.RawMessage(ar), "baseline": b, "candidates": pairs, "pruned": pruned, "search_policy": "mechanism-first/v2", "skipped_fit_probes": len(pruned), "stop_reason": stopReason, "best": best, "status": "retain_baseline_artistic_review_pending", "promotion_allowed": false, "production_approved": false, "artistic_status": "unknown", "limitations": []string{"Native tonal and edge distances are not artistic ratings. Same-topic development/regression only.", "Two supported world-scene assets; other shots audited at midpoint only.", "A new full candidate is generated only on diagnostic improvement, not approved for release."}}
	finalState := state
	finalIdentity := identity
	if best.Value != initial && qualityScore(best)*100 <= qualityScore(b)*95 {
		raw, e := graph("export", "", state, []int{best.Value})
		if e != nil {
			return nil, e
		}
		var seed struct {
			Path string `json:"production_state"`
			SHA  string `json:"production_state_sha256"`
		}
		if json.Unmarshal(raw[0], &seed) != nil || !directorContained(out, seed.Path) {
			return nil, errors.New("invalid quality export")
		}
		data, e := os.ReadFile(seed.Path)
		if e != nil || evolutionDigest(data) != seed.SHA {
			return nil, errors.New("quality seed mismatch")
		}
		if e = write("qualified.json", map[string]any{"selection": best, "export": raw[0]}); e != nil {
			return nil, e
		}
		prod, e := resourceFullProduction(ctx, out, prov, py, seed.Path)
		if e != nil {
			return nil, e
		}
		result["production"] = prod
		result["status"] = "retain_baseline_full_technical_blocked"
		if directorString(prod, "status") == "auto_candidate_review_pending" {
			path := filepath.Join(out, "full-production", "state.json")
			after, rr, e := readAudit(path)
			if e != nil {
				return nil, e
			}
			if e = write("final-audit.json", rr); e != nil {
				return nil, e
			}
			result["final_audit"] = rr
			passed := true
			totalBefore, totalAfter := 0, 0
			for _, role := range []string{"fit", "holdout"} {
				x, y := audit.Local[role].Errors, after.Local[role].Errors
				totalBefore += x.Edge + x.Tone
				totalAfter += y.Edge + y.Tone
				if y.Edge > x.Edge || y.Tone > x.Tone {
					passed = false
				}
			}
			if passed && totalAfter < totalBefore {
				result["status"] = "diagnostic_improved_artistic_review_pending"
				finalState = path
				finalIdentity = after.Identity
			} else {
				result["status"] = "retain_baseline_full_diagnostic_regression"
			}
		}
	}
	review := map[string]any{"schema": "director-artistic-review-request/v1", "candidate_state": finalState, "candidate_video_sha256": finalIdentity["video"], "template_sha256": finalIdentity["reference"], "criteria": []string{"semantic appropriateness of visual metaphors and claim accuracy", "cinematic composition, materials, lighting and spatial coherence", "editing rhythm, visual variety and transitions", "subtitle legibility and spoken-word alignment", "sound design and voice intelligibility", "independent-topic transfer"}, "status": "unresolved_external_artistic_review", "promotion_allowed": false}
	if e = write("artistic-review-request.json", review); e != nil {
		return nil, e
	}
	result["review_request"] = review
	if e = write("quality-final.json", result); e != nil {
		return nil, e
	}
	// Prepare source-bound review media through StepHarbor; native diagnostics
	// never stand in for a visual decision. Reopening consumes a host response.
	art, e := artisticReviewGraph(ctx, spec, finalState, filepath.Join(out, "artistic-evidence"), artisticWait)
	if e != nil {
		return nil, e
	}
	result["artistic_feedback"] = art
	study, e := mechanismFirstStudy(ctx, art, filepath.Join(out, "artistic-evidence"), prov, py, parallel, root)
	if e != nil {
		return nil, e
	}
	result["mechanism_study"] = study
	if study["status"] == "blocked_on_new_mechanism_prototypes" {
		result["status"] = "blocked_on_new_mechanism_prototypes"
	}
	return result, nil
}
