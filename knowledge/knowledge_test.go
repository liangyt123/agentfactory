package knowledge

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestCandidateRequiresIndependentVerificationToPromote(t *testing.T) {
	ctx := context.Background()
	store, err := artifact.NewFilesystem(t.TempDir(), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := store.Put(ctx, strings.NewReader("runtime test passed"), "text/plain")
	if err != nil {
		t.Fatal(err)
	}
	evidenceID := "ev-" + strings.Repeat("a", 64)
	candidate, err := NewFact(Fact{
		Statement: "The player cannot cross blocking terrain.",
		Origin:    OriginSourceCandidate, Status: StatusCandidateOnly,
		Citations: []Citation{{EvidenceID: evidenceID, ObjectID: "object-1", Quote: "blocking terrain stops the player", Role: "supports"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Promote(candidate, Verification{
		Method: "test", Authority: "model", Verifier: "model", Outcome: "passed",
		Scope: "one scene", EvidenceIDs: []string{evidenceID}, Receipt: receipt, VerifiedAt: time.Now().UTC(),
	}); err == nil {
		t.Fatal("model assessment promoted a fact")
	}
	promoted, err := Promote(candidate, Verification{
		Method: "browser_runtime_collision_test", Authority: "runtime", Verifier: "game-runtime-verifier",
		Outcome: "passed", Scope: "scene-1, blocking tile set A",
		EvidenceIDs: []string{evidenceID}, Receipt: receipt, VerifiedAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if candidate.Status != StatusCandidateOnly || promoted.Status != StatusExperimentallyVerified ||
		promoted.ParentFactID != candidate.ID || promoted.Version != 2 || promoted.ID == candidate.ID {
		t.Fatalf("promotion was not immutable: before=%+v after=%+v", candidate, promoted)
	}
	ref, err := Save(ctx, store, promoted)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(ctx, store, ref)
	if err != nil || loaded.ID != promoted.ID {
		t.Fatalf("fact round trip failed: %+v %v", loaded, err)
	}
}

func TestFactRejectsMissingEvidence(t *testing.T) {
	if _, err := NewFact(Fact{
		Statement: "Unsupported statement", Origin: OriginInferredCandidate,
		Citations: []Citation{},
	}); err == nil {
		t.Fatal("fact without evidence was accepted")
	}
}
