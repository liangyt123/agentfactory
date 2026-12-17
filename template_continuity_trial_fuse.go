package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"slices"
	"time"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const continuityFusionSchema = "agentfactory.visual-continuity-fusion/v1"

type continuityFusionProof struct {
	Schema  string
	BaseSHA string
	Arms    [2]artifact.Ref
}

func replayContinuityTrialRule(ctx context.Context, store artifact.Store, ref artifact.Ref, base templaterules.Resolved) (templaterules.Rule, error) {
	b, err := readProductionBlob(ctx, store, ref, visualTrialLimit)
	if err != nil {
		return templaterules.Rule{}, err
	}
	var header struct{ Schema string }
	if err = json.Unmarshal(b, &header); err != nil {
		return templaterules.Rule{}, err
	}
	if header.Schema == continuityFusionSchema {
		var fuse continuityFusionProof
		if err = json.Unmarshal(b, &fuse); err != nil {
			return templaterules.Rule{}, err
		}
		return deriveContinuityFusion(ctx, store, fuse, base)
	}
	var proof continuityTrialProof
	if err = json.Unmarshal(b, &proof); err != nil {
		return templaterules.Rule{}, err
	}
	rule, _, err := deriveContinuityTrial(proof, base)
	return rule, err
}

func deriveContinuityFusion(ctx context.Context, store artifact.Store, f continuityFusionProof, base templaterules.Resolved) (templaterules.Rule, error) {
	if f.Schema != continuityFusionSchema || f.BaseSHA != base.Digest || f.Arms[0].SHA256 >= f.Arms[1].SHA256 {
		return templaterules.Rule{}, errors.New("fusion requires two distinct, ordered proofs bound to the same base")
	}
	var observations [2][]continuityObservation
	var source string
	var sampleSet []continuityAttachment
	for i, r := range f.Arms {
		b, err := readProductionBlob(ctx, store, r, visualTrialLimit)
		if err != nil {
			return templaterules.Rule{}, err
		}
		var p continuityTrialProof
		if err = json.Unmarshal(b, &p); err != nil {
			return templaterules.Rule{}, err
		}
		_, samples, err := deriveContinuityTrial(p, base)
		if err != nil {
			return templaterules.Rule{}, err
		}
		if i == 0 {
			source, sampleSet = p.VisualSHA, samples
		} else if source != p.VisualSHA || !slices.Equal(sampleSet, samples) {
			return templaterules.Rule{}, errors.New("only independently reviewed observations on identical media can fuse")
		}
		observations[i] = p.Observations
	}
	return continuityRuleWithStills(base.Rule, fuseContinuityEdges(observations[:]...)), nil
}

func fuseContinuityEdges(arms ...[]continuityObservation) []int {
	// Each accepted observation supplies three independent layer states.
	// Absence cannot veto evidence; a contradictory known state never wins by
	// ordering, duplication or vote. It prevents transfer for that dimension.
	var edges [18][3]uint8
	mask := func(s string) uint8 {
		switch s {
		case "same":
			return 1
		case "changed":
			return 2
		}
		return 0
	}
	for _, arm := range arms {
		for _, o := range arm {
			for _, e := range o.Edges {
				if e.From < 0 || e.To >= len(edges) || e.To != e.From+1 || e.From/3 != e.To/3 {
					continue
				}
				for i, s := range []string{e.Base, e.Caption, e.Emphasis} {
					edges[e.From][i] |= mask(s)
				}
			}
		}
	}
	var out []int
	for i := 0; i+2 < len(edges); i += 3 {
		if edges[i] == [3]uint8{1, 2, 1} && edges[i+1] == [3]uint8{1, 1, 2} {
			out = append(out, i, i+1, i+2)
		}
	}
	return out
}

func runTemplateContinuityTrialFuse(args []string) error {
	fs := flag.NewFlagSet("template-continuity-trial-fuse", flag.ContinueOnError)
	db := fs.String("template-rule-db", "", "SQLite template library")
	cas := fs.String("artifacts", "", "private trial CAS")
	baseName := fs.String("base-rule", "", "verified base name@version")
	left := fs.String("arm-a", "", "first registered arm name@version")
	right := fs.String("arm-b", "", "second registered arm name@version")
	name := fs.String("template-rule", "", "new combined trial name@version")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 || *db == "" || *cas == "" {
		return errors.New("typed trial fusion requires private CAS, SQLite and exact rule versions")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	store, err := artifact.NewFilesystem(*cas, maxArtifact)
	if err != nil {
		return err
	}
	read := func(name string) (templaterules.Resolved, error) {
		s, err := templaterules.Parse(name)
		if err != nil {
			return templaterules.Resolved{}, err
		}
		return templaterules.Resolve(ctx, *db, s)
	}
	base, err := read(*baseName)
	if err != nil {
		return err
	}
	f := continuityFusionProof{Schema: continuityFusionSchema, BaseSHA: base.Digest}
	for i, s := range []string{*left, *right} {
		arm, err := read(s)
		if err != nil {
			return err
		}
		if err = verifyContinuityTrialProjection(ctx, store, base, arm); err != nil {
			return err
		}
		f.Arms[i] = narrativeArtifact(*arm.ContinuityTrialEvidence)
	}
	if f.Arms[0].SHA256 > f.Arms[1].SHA256 {
		f.Arms[0], f.Arms[1] = f.Arms[1], f.Arms[0]
	}
	rule, err := deriveContinuityFusion(ctx, store, f, base)
	if err != nil {
		return err
	}
	ref, err := saveJSON(ctx, store, f)
	if err != nil {
		return err
	}
	sel, err := templaterules.Parse(*name)
	if err != nil {
		return err
	}
	v := base.Version
	v.Name, v.Version, v.Rule = sel.Name, sel.Version, rule
	v.ContinuityTrialEvidence = &templaterules.Ref{SHA256: ref.SHA256, Size: ref.Size, MediaType: ref.MediaType}
	combined, err := templaterules.Register(ctx, *db, v)
	if err != nil {
		return err
	}
	if err = verifyContinuityTrialProjection(ctx, store, base, combined); err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(combined)
}
