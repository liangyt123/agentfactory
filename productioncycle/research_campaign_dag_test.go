package productioncycle

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestResearchCampaignDAG(t *testing.T) {
	s, f := newCampaignFixture(t)
	root := filepath.Join(t.TempDir(), "campaign")
	r, err := RunResearchCampaign(context.Background(), root, s, f)
	if err != nil || r.Status != "comparison_complete" || r.Comparison == nil || r.Comparison.DeltaTotal != 250000 || r.ReservedUnits != 10 || r.PromotionAllowed {
		t.Fatalf("campaign DAG: %+v %v", r, err)
	}
	for _, name := range []string{"spec.json", "source.started.json", "source.result.json", "evolve.started.json", "evolve.result.json", "transfer.started.json", "transfer.result.json", "budget/budget.json"} {
		if _, err := os.Stat(filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := RunResearchCampaign(context.Background(), root, s, f); err == nil {
		t.Fatal("ambiguous replay accepted")
	}
}
