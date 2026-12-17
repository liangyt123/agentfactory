package main

import (
	"encoding/json"
	"errors"
	"flag"
	"io"

	"github.com/liangyt123/agentfactory/examples/pattern-replay"
)

func runPatternReplay(args []string, w io.Writer) error {
	f := flag.NewFlagSet("pattern-replay", flag.ContinueOnError)
	path := f.String("experiment", "", "bounded local symbolic evidence and held-out experiment JSON")
	if err := f.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if *path == "" || f.NArg() != 0 {
		return errors.New("pattern-replay requires -experiment")
	}
	var x patternreplay.Experiment
	if err := readNarrativeFile(*path, 192<<10, &x); err != nil {
		return err
	}
	r, err := patternreplay.Evaluate(x)
	if err != nil {
		return err
	}
	if err := json.NewEncoder(w).Encode(r); err != nil {
		return err
	}
	if !r.AllExpected || !r.CompleteDiagnosticCoverage {
		return errors.New("diagnostic comparisons are incomplete or did not meet expectations")
	}
	return nil
}
