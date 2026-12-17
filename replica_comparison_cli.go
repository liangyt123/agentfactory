package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"time"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

// Bind an independent comparison approval to an existing compiled plan only
// after exact source and renderer replay. Does not run a renderer or publish.
func runReplicaComparisonBind(args []string, w io.Writer) error {
	f := flag.NewFlagSet("replica-comparison-bind", flag.ContinueOnError)
	source := f.String("source", "", "local normalized source bound to the existing plan")
	from := f.String("from", "", "compiled upstream editing plan reference file")
	approval := f.String("approval", "", "independently reviewed comparison approval reference file")
	artifacts := f.String("artifacts", "", "local artifact store")
	if err := f.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if f.NArg() != 0 || *source == "" || *from == "" || *approval == "" || *artifacts == "" {
		return errors.New("replica-comparison-bind requires -source, -from, -approval and -artifacts")
	}
	r, e := parseRecipeArtifactRef(*from)
	if e != nil || r == nil {
		return errors.New("invalid compiled editing plan ref")
	}
	a, e := parseRecipeArtifactRef(*approval)
	if e != nil || a == nil {
		return errors.New("invalid independent replica approval ref")
	}
	store, e := artifact.NewFilesystem(*artifacts, maxArtifact)
	if e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	rec, e := artifact.ReadJSON[hfPlanRecord](ctx, store, *r, maxArtifact)
	if e != nil {
		return e
	}
	if rec.ReplicaApproval != nil && *rec.ReplicaApproval != *a {
		return errors.New("cannot replace a previously bound replica approval")
	}
	rec.ReplicaApproval = a
	b, e := verifyAndBindHFPlanForRender(ctx, store, rec, *source)
	if e != nil {
		return e
	}
	if b.ReplicaComparison == nil {
		return errors.New("missing verified replica compiled projection")
	}
	rr, e := saveJSON(ctx, store, rec)
	if e != nil {
		return e
	}
	return json.NewEncoder(w).Encode(rr)
}
