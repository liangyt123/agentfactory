package videoingest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/fineassets"
)

func TestNativeRouteFactsOnlyReuseExactMediaPlanAndPhase(t *testing.T) {
	source := strings.Repeat("a", 64)
	plan := EditingPlan{SourceSHA256: source, PrivateImageRanges: []PrivateImageRange{{NativeRoute: &NativeRouteDiagram{}}}}
	key, err := nativeRoutePlanSHA(plan)
	if err != nil {
		t.Fatal(err)
	}
	media := []byte("test byte identity of a prior verified raster")
	out := filepath.Join(t.TempDir(), "media.mp4")
	if err := os.WriteFile(out, media, 0600); err != nil {
		t.Fatal(err)
	}
	report := NativeRoutePixelReport{Gate: nativeRouteGate, Phase: nativeRoutePhase, SourceSHA256: source, PlanSHA256: key,
		MediaSHA256: fineassets.Digest(media), Status: "passed", Observations: []fineassets.Observation{{ID: "checked", Passed: true}}}
	facts := &NativeRoutePixelFacts{report: report}
	// A second pixel decode with this nonexistent binary would fail: the
	// already verified live witness, not a stored JSON report, is consumed.
	if found, err := CheckNativeRoutePixels(t.Context(), "/missing-ffmpeg", out, plan, facts); err != nil || len(found) != 1 {
		t.Fatalf("exact, trusted witness was not reused: %v", err)
	}
	facts.report.Phase = "template-loading"
	if _, err := CheckNativeRoutePixels(t.Context(), "/missing-ffmpeg", out, plan, facts); err == nil {
		t.Fatal("accepted wrong phase")
	}
	facts.report = report
	changed := plan
	changed.Title = "a different plan"
	if _, err := CheckNativeRoutePixels(t.Context(), "/missing-ffmpeg", out, changed, facts); err == nil {
		t.Fatal("accepted wrong plan")
	}
	if err := os.WriteFile(out, []byte("different film"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := CheckNativeRoutePixels(t.Context(), "/missing-ffmpeg", out, plan, facts); err == nil {
		t.Fatal("accepted wrong film")
	}
}
