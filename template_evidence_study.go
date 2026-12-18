package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"time"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const evidenceStudySchema = "agentfactory.evidence-scene-witness/v1"

type sourceEvidenceStudy struct {
	Schema   string       `json:"schema"`
	Template string       `json:"template_sha256"`
	Surface  string       `json:"surface"`
	Timing   artifact.Ref `json:"original_timing_witness"`
	Frames   []int64      `json:"original_frame_indices"`
	Limit    string       `json:"scope_and_uncertainty"`
}

// A separately versioned editorial read of already verified first-minute
// witnesses. Production consumes this projection, never the reference movie.
func replaySourceEvidenceStudy(ctx context.Context, store artifact.Store, pinned templaterules.Ref, template string) (*templaterules.EvidenceStudy, error) {
	r, err := readPrivateCarryJSON[sourceEvidenceStudy](ctx, store, narrativeArtifact(pinned), 4096)
	if err != nil || r.Schema != evidenceStudySchema || r.Template != template ||
		r.Surface != "scene-wide-evidence" || !editorialReason(r.Limit, 240) {
		return nil, errors.New("missing or mismatched evidence-scene observation")
	}
	base, err := readPrivateCarryJSON[measuredExhibitReceipt](ctx, store, r.Timing, 32<<10)
	if err != nil || base.Source != template || base.Schema != exhibitTimingSchema ||
		!sameRecipeJSON(r.Frames, []int64{base.Marks.Start, base.Marks.Stable, base.Marks.Cut - 1}) || base.Marks.Cut > 1800 {
		return nil, errors.New("evidence-scene layout requires ordered first-minute reference witnesses")
	}
	indices, err := base.Marks.indices()
	if err != nil || len(indices) != len(base.Frames) {
		return nil, errors.New("evidence-scene reference has missing witnesses")
	}
	for i, n := range indices {
		if n == r.Frames[0] || n == r.Frames[1] || n == r.Frames[2] {
			q := base.Frames[i]
			b, err := readProductionBlob(ctx, store, q, exhibitWitnessPixels)
			if err != nil || len(b) != exhibitWitnessPixels || digest(b) != q.SHA256 {
				return nil, errors.New("evidence-scene reference witness is absent or changed")
			}
		}
	}
	return &templaterules.EvidenceStudy{Witness: pinned, Surface: r.Surface}, nil
}

func runEvidenceStudy(args []string, w io.Writer) error {
	f := flag.NewFlagSet("template-rule-add-evidence-study", flag.ContinueOnError)
	a := f.String("artifacts", "data/artifacts", "private CAS")
	db := f.String("template-rule-db", "", "local SQLite")
	base := f.String("base-rule", "", "immutable source timing rule")
	name := f.String("template-rule", "", "new immutable rule version")
	marks := f.String("reviewed-layout", "", "reviewed layout witness, no target content")
	if err := f.Parse(args); err != nil {
		return err
	}
	sel, err := templaterules.Parse(*name)
	if err != nil || f.NArg() != 0 || *db == "" || *base == *name || *marks == "" {
		return errors.New("need exact base, a new immutable rule, and reviewed source layout")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	store, err := artifact.NewFilesystem(*a, maxArtifact)
	if err != nil {
		return err
	}
	_, prior, err := resolveTemplateRuleProduction(ctx, store, *db, *base)
	if err != nil {
		return err
	}
	var observation sourceEvidenceStudy
	if err := readNarrativeFile(*marks, 4096, &observation); err != nil {
		return err
	}
	if prior.Selection.Rule.ExhibitTiming == nil || observation.Timing != narrativeArtifact(prior.Selection.Rule.ExhibitTiming.Evidence) {
		return errors.New("reviewed composition is not tied to the selected original timing evidence")
	}
	ref, err := saveJSON(ctx, store, observation)
	if err != nil {
		return err
	}
	version := prior.Selection.Version
	version.Name, version.Version = sel.Name, sel.Version
	version.Rule.EvidenceStudy, err = replaySourceEvidenceStudy(ctx, store, templaterules.Ref{SHA256: ref.SHA256, Size: ref.Size, MediaType: ref.MediaType}, version.TemplateSHA256)
	if err != nil {
		return err
	}
	reg, err := templaterules.Register(ctx, *db, version)
	if err != nil {
		return err
	}
	pinned, _, err := resolveTemplateRuleProduction(ctx, store, *db, *name)
	if err != nil {
		return err
	}
	return json.NewEncoder(w).Encode(struct {
		Selection templaterules.Resolved `json:"selection"`
		Resolved  artifact.Ref           `json:"resolved_rule"`
	}{reg, pinned})
}
