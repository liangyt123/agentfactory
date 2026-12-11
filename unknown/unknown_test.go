package unknown

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestGapLifecycleRequiresEvidenceBackedResolution(t *testing.T) {
	ctx := context.Background()
	store, err := artifact.NewFilesystem(t.TempDir(), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := store.Put(ctx, strings.NewReader("runtime verifier receipt"), "text/plain")
	if err != nil {
		t.Fatal(err)
	}
	evidenceID := "ev-" + strings.Repeat("b", 64)
	gap, err := NewGap(Gap{Kind: "missing_visual_evidence", Question: "Does the character turn before attacking?"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if _, err := Apply(gap, Event{To: StatusResolved, Reason: "shortcut", At: now}); err == nil {
		t.Fatal("gap resolved without evidence")
	}
	gap, err = Apply(gap, Event{To: StatusResearching, Reason: "inspect clip and runtime", At: now})
	if err != nil {
		t.Fatal(err)
	}
	gap, err = Apply(gap, Event{To: StatusPartiallyResolved, Reason: "frame evidence found", EvidenceIDs: []string{evidenceID}, At: now.Add(time.Second)})
	if err != nil {
		t.Fatal(err)
	}
	resolution := &Resolution{
		Summary: "The runtime test confirms the turn-before-attack sequence.",
		Level:   "experimentally_verified", Method: "deterministic_playback_test",
		Verifier: "game-runtime-verifier", EvidenceIDs: []string{evidenceID},
		Receipt: &receipt, ResolvedAt: now.Add(2 * time.Second),
	}
	gap, err = Apply(gap, Event{
		To: StatusResolved, Reason: "runtime acceptance passed",
		EvidenceIDs: []string{evidenceID}, Resolution: resolution, At: now.Add(2 * time.Second),
	})
	if err != nil {
		t.Fatal(err)
	}
	ref, err := Save(ctx, store, gap)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(ctx, store, ref)
	if err != nil || loaded.Status != StatusResolved || len(loaded.History) != 3 {
		t.Fatalf("gap lifecycle round trip failed: %+v %v", loaded, err)
	}
	if _, err := Apply(gap, Event{To: StatusOpen, Reason: "reopen", At: now.Add(3 * time.Second)}); err == nil {
		t.Fatal("resolved gap was reopened in place")
	}
}

func TestGapRejectsModelOnlyExperimentalResolution(t *testing.T) {
	ctx := context.Background()
	store, err := artifact.NewFilesystem(t.TempDir(), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := store.Put(ctx, strings.NewReader("verification receipt"), "text/plain")
	if err != nil {
		t.Fatal(err)
	}
	evidenceID := "ev-" + strings.Repeat("c", 64)
	gap, err := NewGap(Gap{Kind: "verification", Question: "Is the collision shape correct?"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	_, err = Apply(gap, Event{
		To: StatusResolved, Reason: "model said so", EvidenceIDs: []string{evidenceID}, At: now,
		Resolution: &Resolution{
			Summary: "The model thinks it is correct.", Level: "experimentally_verified",
			Method: "model_review", Verifier: "model", EvidenceIDs: []string{evidenceID},
			Receipt: &receipt, ResolvedAt: now,
		},
	})
	if err == nil {
		t.Fatal("model-only experimental resolution was accepted")
	}
}
