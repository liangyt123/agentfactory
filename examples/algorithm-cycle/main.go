// The second production domain is a bounded executable algorithm, not a
// browser fixture. No model or untrusted generated host code is required.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"sort"
	"time"

	"github.com/liangyt123/agentfactory/productioncycle"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

type candidate struct {
	Algorithm string `json:"algorithm"`
	Strict    bool   `json:"strict"`
}

type testCase struct {
	ID     string `json:"id"`
	Values []int  `json:"values"`
	Target int    `json:"target"`
}

type observation struct {
	ID       string `json:"id"`
	Actual   int    `json:"actual"`
	Expected int    `json:"expected"`
}

type receipt struct {
	Candidate artifact.Ref  `json:"candidate"`
	Suite     artifact.Ref  `json:"suite"`
	Results   []observation `json:"results"`
}

func put(ctx context.Context, store artifact.Store, v any) (artifact.Ref, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return artifact.Ref{}, err
	}
	return store.Put(ctx, bytes.NewReader(raw), "application/json")
}

// Execute the candidate binary search. Strict=true is an intentionally buggy
// revision for lower-bound semantics: it returns the upper bound on equality.
func execute(c candidate, values []int, target int) int {
	lo, hi := 0, len(values)
	for lo < hi {
		mid := lo + (hi-lo)/2
		if values[mid] < target || (c.Strict && values[mid] == target) {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return lo
}

// Independent linear oracle, not another binary search implementation.
func expected(values []int, target int) int {
	for i, value := range values {
		if value >= target {
			return i
		}
	}
	return len(values)
}

func runDemo(ctx context.Context, store artifact.Store) (productioncycle.Report, error) {
	initial, err := put(ctx, store, candidate{Algorithm: "lower_bound", Strict: true})
	if err != nil {
		return productioncycle.Report{}, err
	}
	makeSuite := func(cases []testCase) (productioncycle.Suite, error) {
		ref, err := put(ctx, store, cases)
		out := productioncycle.Suite{Ref: ref}
		for _, item := range cases {
			out.CaseIDs = append(out.CaseIDs, item.ID)
		}
		return out, err
	}
	development, err := makeSuite([]testCase{
		{ID: "duplicates", Values: []int{1, 2, 2, 4}, Target: 2},
		{ID: "absent", Values: []int{1, 3, 5}, Target: 4},
	})
	if err != nil {
		return productioncycle.Report{}, err
	}
	holdout, err := makeSuite([]testCase{
		{ID: "empty", Values: []int{}, Target: 1},
		{ID: "all_equal", Values: []int{-3, -3, -3}, Target: -3},
		{ID: "below", Values: []int{0, 1}, Target: -1},
		{ID: "above", Values: []int{0, 1}, Target: 8},
	})
	if err != nil {
		return productioncycle.Report{}, err
	}
	load := func(ctx context.Context, ref artifact.Ref) (candidate, error) {
		out, err := artifact.ReadJSON[candidate](ctx, store, ref, 1<<20)
		if err != nil {
			return out, err
		}
		if out.Algorithm != "lower_bound" {
			return out, errors.New("unexpected algorithm contract")
		}
		return out, nil
	}
	return productioncycle.Run(ctx, productioncycle.Options{
		Initial: initial, Development: development, Holdout: holdout, MaxRepairs: 1,
		CheckCandidate: func(ctx context.Context, ref artifact.Ref) error {
			_, err := load(ctx, ref)
			return err
		},
		CheckRevision: func(ctx context.Context, old, next artifact.Ref) error {
			a, err := load(ctx, old)
			if err != nil {
				return err
			}
			b, err := load(ctx, next)
			if err != nil {
				return err
			}
			if a.Algorithm != b.Algorithm || a.Strict == b.Strict {
				return errors.New("algorithm revision did not preserve its task contract")
			}
			return nil
		},
		Verify: func(ctx context.Context, ref, suite artifact.Ref) (productioncycle.Verification, error) {
			out := productioncycle.Verification{Candidate: ref, Suite: suite}
			c, err := load(ctx, ref)
			if err != nil {
				return out, err
			}
			cases, err := artifact.ReadJSON[[]testCase](ctx, store, suite, 1<<20)
			if err != nil {
				return out, err
			}
			observed := receipt{Candidate: ref, Suite: suite}
			for _, item := range cases {
				if !sort.IntsAreSorted(item.Values) {
					return out, errors.New("invalid sorted input fixture")
				}
				actual, want := execute(c, item.Values, item.Target), expected(item.Values, item.Target)
				observed.Results = append(observed.Results, observation{ID: item.ID, Actual: actual, Expected: want})
				out.Cases = append(out.Cases, productioncycle.CaseResult{ID: item.ID, Passed: actual == want})
			}
			out.Receipt, err = put(ctx, store, observed)
			return out, err
		},
		Repair: func(ctx context.Context, ref, suite artifact.Ref, observed productioncycle.Verification) (artifact.Ref, error) {
			if suite != development.Ref || observed.Suite != suite || observed.Candidate != ref {
				return artifact.Ref{}, errors.New("repair received non-development evidence")
			}
			c, err := load(ctx, ref)
			if err != nil {
				return artifact.Ref{}, err
			}
			// A deterministic repair adapter for this example. A future LLM
			// adapter can propose a candidate through the same interface.
			for _, item := range observed.Cases {
				if item.ID == "duplicates" && !item.Passed && c.Strict {
					c.Strict = false
					return put(ctx, store, c)
				}
			}
			return artifact.Ref{}, errors.New("no supported repair")
		},
	})
}

func main() {
	dir := flag.String("artifacts", "data/algorithm-artifacts", "private artifact directory")
	flag.Parse()
	store, err := artifact.NewFilesystem(*dir, 32<<20)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	report, err := runDemo(ctx, store)
	if err == nil {
		_, err = put(ctx, store, report)
	}
	if err == nil {
		err = json.NewEncoder(os.Stdout).Encode(report)
	}
	if err != nil || report.Status != "holdout_passed" {
		fmt.Fprintf(os.Stderr, "algorithm cycle: %s %v\n", report.Status, err)
		os.Exit(1)
	}
}
