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

func TestLawMetadataRequiresCitationConsistentScopeAndFalsifiers(t *testing.T) {
	evidenceID := "ev-" + strings.Repeat("a", 64)
	law := &LawMetadata{
		Schema: "agentfactory.knowledge-law/v1", Domain: "video_editing",
		SourceSHA256: strings.Repeat("b", 64), Applicability: []string{"presenter-led"},
		Predictions: []string{"graphic stays above captions"}, Falsifiers: []string{"graphic overlaps captions"},
		SupportingEvidenceIDs: []string{evidenceID},
	}
	fact, err := NewFact(Fact{Statement: "Keep explanatory graphics clear of captions", Origin: OriginInferredCandidate,
		Citations: []Citation{{EvidenceID: evidenceID, Quote: "graphic stays above captions", Role: "supports"}}, Law: law})
	if err != nil {
		t.Fatal(err)
	}
	law.SupportingEvidenceIDs = []string{"ev-" + strings.Repeat("c", 64)}
	if _, err := NewFact(Fact{Statement: fact.Statement, Origin: fact.Origin, Citations: fact.Citations, Law: law}); err == nil {
		t.Fatal("law support detached from fact citation was accepted")
	}
}

func TestVideoPlannerAdmissionIsDenyByDefaultAndScopeBound(t *testing.T) {
	ctx := context.Background()
	store, err := artifact.NewFilesystem(t.TempDir(), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := store.Put(ctx, strings.NewReader("independent scoped review"), "text/plain")
	if err != nil {
		t.Fatal(err)
	}
	evidenceID := "ev-" + strings.Repeat("a", 64)
	sourceSHA := strings.Repeat("b", 64)
	fact, err := NewFact(Fact{
		Statement: "Keep explanatory graphics clear of captions", Origin: OriginInferredCandidate,
		Citations: []Citation{{EvidenceID: evidenceID, Quote: "graphic stays above captions", Role: "supports"}},
		Law: &LawMetadata{Schema: "agentfactory.knowledge-law/v1", Domain: "video_editing", SourceSHA256: sourceSHA,
			Applicability: []string{"presenter-led"}, Predictions: []string{"no overlap"}, Falsifiers: []string{"overlap"}, SupportingEvidenceIDs: []string{evidenceID}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := AdmitForVideoPlanner(fact, sourceSHA, "presenter-led"); got.Decision != "excluded" || got.Reason != "not_independently_verified" {
		t.Fatalf("candidate fact admitted: %+v", got)
	}
	verified, err := Promote(fact, Verification{Method: "independent_visual_review", Authority: "human", Verifier: "reviewer-2",
		Outcome: "passed", Scope: "template presenter-led slots", Evaluation: "in_scope", SourceSHA256: sourceSHA,
		EvidenceIDs: []string{evidenceID}, Receipt: receipt, VerifiedAt: time.Now().UTC()})
	if err != nil {
		t.Fatal(err)
	}
	if got := AdmitForVideoPlanner(verified, sourceSHA, "presenter-led"); got.Decision != "constraint" {
		t.Fatalf("matching scoped law denied: %+v", got)
	}
	if got := AdmitForVideoPlanner(verified, strings.Repeat("d", 64), "presenter-led"); got.Decision != "excluded" {
		t.Fatalf("cross-source law admitted: %+v", got)
	}
	if got := AdmitForVideoPlanner(verified, sourceSHA, "montage"); got.Decision != "excluded" {
		t.Fatalf("out-of-scope law admitted: %+v", got)
	}
}
