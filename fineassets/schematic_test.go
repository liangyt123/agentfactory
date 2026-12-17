package fineassets

import (
	"testing"
)

func TestEditorialDiagramAndExactReplay(t *testing.T) {
	shapes := []DiagramShape{
		{Kind: "box", Color: "support", X: 8, Y: 11, U: 33, V: 39},
		{Kind: "line", Color: "light", X: 33, Y: 24, U: 65, V: 24},
		{Kind: "ellipse", Color: "accent", X: 65, Y: 11, U: 90, V: 39},
	}
	jpg, err := DrawEditorialDiagram(shapes)
	if err != nil {
		t.Fatal(err)
	}
	sha := Digest(jpg)
	replay, err := DrawEditorialDiagram(shapes)
	if err != nil || Digest(replay) != sha {
		t.Fatalf("drawing not deterministic: %v", err)
	}
	q := []Query{{Start: 0, End: 70, Text: "speaker introduction"}, {Start: 70, End: 140, Text: "source phrase"}}
	lib := Library{Schema: Schema, Assets: []Asset{{ID: "schematic", Description: q[0].Text, OriginalSHA: sha, SHA: sha, JPEG: jpg, Synthetic: true}}}
	ledger := Ledger{Schema: Schema, Method: "lexical", Ranker: SceneCaptionRanker, Queries: q, Assignments: []Assignment{{Query: 1, ID: "schematic"}}}
	p, err := Match(lib, q, ledger)
	if err != nil || len(p) != 1 || p[0].Start != 70 || p[0].SHA != sha {
		t.Fatalf("exact assignment not replayed: %#v %v", p, err)
	}
	ledger.Assignments[0].Query = -1
	if _, err = Match(lib, q, ledger); err == nil {
		t.Fatal("accepted out of bounds assignment")
	}
	shapes[0].Kind = "execute"
	if _, err = DrawEditorialDiagram(shapes); err == nil {
		t.Fatal("accepted unsupported primitive")
	}
}
