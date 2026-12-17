package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

// The matching cue is not a description of the image. Resolve the exact
// content independently so selecting a nearby cue cannot mislabel a card.
func directorAssetSubjects(ctx context.Context, store artifact.Store, r hfPlanRecord) (map[string]fineassets.Asset, error) {
	facts := map[string]fineassets.Asset{}
	if len(r.Plan.Assets) == 0 {
		return facts, nil
	}
	if r.AssetEvidence == nil {
		return nil, errors.New("director assets lack source library evidence")
	}
	e, err := artifact.ReadJSON[fineAssetEvidence](ctx, store, *r.AssetEvidence, maxArtifact)
	if err != nil || e.Schema != fineassets.Schema {
		return nil, errors.New("director assets have an invalid source library receipt")
	}
	lib, err := artifact.ReadJSON[fineassets.Library](ctx, store, e.Library, maxArtifact)
	if err != nil {
		return nil, err
	}
	if err = lib.Validate(); err != nil {
		return nil, err
	}
	for _, a := range lib.Assets {
		facts[a.ID] = a
	}
	for _, p := range r.Plan.Assets {
		a, ok := facts[p.ID]
		if !ok || a.SHA != p.SHA || fineassets.Digest(p.JPEG) != p.SHA || a.Synthetic != p.Synthetic {
			return nil, fmt.Errorf("director asset %q does not match its approved library identity", p.ID)
		}
	}
	return facts, nil
}

func directorStagedAsset(index int, p fineassets.Placement, subject fineassets.Asset, end int64) map[string]any {
	// Neither the private reference media nor provider URL is a director input.
	return map[string]any{"asset_index": index, "asset_id": p.ID, "sha256": p.SHA, "description": subject.Description,
		"matched_cue": p.Text, "synthetic": subject.Synthetic, "start_frame": p.Start, "end_frame": end}
}
