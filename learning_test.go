package main

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestLearningGraph(t *testing.T) {
	inv, err := inventory(nil, nil, []byte("# Movement\nEight movement directions\nFive rows of eight frames\n# Idle\n"))
	if err != nil {
		t.Fatal(err)
	}
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	chunks, err := splitInventory(inv)
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int64
	model := func(_ context.Context, role string, source Inventory) (Candidate, error) {
		calls.Add(1)
		out := Candidate{}
		for _, obj := range source.Objects {
			if role == "review" && obj.Text == "# Idle" {
				out.Coverage = append(out.Coverage, Disposition{obj.ID, "unknown", "unresolved idle"})
				continue
			}
			claim := Claim{ID: obj.ID, Statement: obj.Text, Origin: "source", Evidence: []Evidence{{obj.ID, obj.Text}}}
			if preservationSignal.MatchString(obj.Text) {
				claim.PreservedDetails = []PreservedDetail{{Kind: "parameter", Text: obj.Text, Evidence: []Evidence{{obj.ID, obj.Text}}}}
			}
			out.Claims = append(out.Claims, claim)
			out.Coverage = append(out.Coverage, Disposition{obj.ID, "extracted", ""})
		}
		return out, nil
	}
	groups := []reconciliationGroup{{[]int{1}, []int{0}}}
	reconcile := func(_ context.Context, input reconciliationInput) (reconciliationOutput, error) {
		out := reconciliationOutput{Gaps: []knowledgeGap{}}
		for _, o := range input.Objects {
			out.Candidate.Coverage = append(out.Candidate.Coverage, Disposition{o.ID, "unknown", "fixture"})
		}
		for _, c := range input.Claims {
			out.Decisions = append(out.Decisions, claimDecision{c.ID, "unresolved", nil, "fixture"})
		}
		return out, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := learn(ctx, inv, chunks, groups, store, "fixture", model, reconcile, 2); err == nil || calls.Load() != 0 {
		t.Fatal("insufficient budget did not prevent calls", err, calls.Load())
	}
	report, err := learn(ctx, inv, chunks, groups, store, "fixture", model, reconcile, 3)
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != "unresolved" || report.Calls != 3 || calls.Load() != 2 || len(report.ChunkReviews) != 1 || len(report.Reconciliations) != 1 {
		t.Fatalf("unexpected report: %+v", report)
	}
	pair, err := artifact.ReadJSON[chunkReview](ctx, store, report.ChunkReviews[0], maxArtifact)
	if err != nil || len(pair.Differences) != 1 || pair.Differences[0] != inv.Objects[3].ID {
		t.Fatalf("idle discrepancy lost: %+v %v", pair, err)
	}
	candidate, err := artifact.ReadJSON[Candidate](ctx, store, pair.Extraction, maxArtifact)
	if err != nil || check(inv, candidate) != nil {
		t.Fatal("stable evidence IDs not restored", err)
	}
}

func TestLearningRejectsMissingCoverage(t *testing.T) {
	inv, err := inventory(nil, nil, []byte("# Idle\n"))
	if err != nil {
		t.Fatal(err)
	}
	model := func(context.Context, string, Inventory) (Candidate, error) { return Candidate{}, nil }
	if _, err := analyzeChunk(context.Background(), model, "extract", inv); err == nil {
		t.Fatal("accepted missing coverage")
	}
}

func TestSplitPreservesEveryObject(t *testing.T) {
	inv := Inventory{}
	for i := 0; i < 2*maxChunkObjects+1; i++ {
		inv.Objects = append(inv.Objects, Object{Text: "source"})
	}
	chunks, err := splitInventory(inv)
	if err != nil || len(chunks) != 3 {
		t.Fatalf("unexpected chunking %d %v", len(chunks), err)
	}
	var n int
	for _, chunk := range chunks {
		for _, obj := range chunk.Objects {
			if !sameObject(obj, inv.Objects[n]) {
				t.Fatal("source object changed")
			}
			n++
		}
	}
	if n != len(inv.Objects) {
		t.Fatal("source objects lost")
	}
}
