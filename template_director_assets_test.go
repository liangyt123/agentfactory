package main

import (
	"github.com/liangyt123/agentfactory/fineassets"
	"testing"
)

func TestDirectorAssetSubjectIsNotTheMatchingCue(t *testing.T) {
	p := fineassets.Placement{Query: fineassets.Query{Start: 200, End: 260, Text: "Ask who holds the debt."}, ID: "a", SHA: "content-hash"}
	a := fineassets.Asset{ID: "a", Description: "A government debt data table excerpt."}
	g := directorStagedAsset(1, p, a, 235)
	if g["description"] != a.Description || g["matched_cue"] != p.Text || g["asset_id"] != "a" || g["end_frame"] != int64(235) {
		t.Fatalf("wrong director asset projection: %v", g)
	}
}
