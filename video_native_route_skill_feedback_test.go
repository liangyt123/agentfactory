package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/internal/videoproduction"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestNativeRouteRejectionIsObservationNotAutomaticSkillDispatch(t *testing.T) {
	ref := artifact.Ref{SHA256: strings.Repeat("a", 64), Size: 20, MediaType: "application/json"}
	source := strings.Repeat("b", 64)
	run := localVideoRun{State: videoproduction.State{Stage: "template_finecut_cycle", SourceSHA256: source}, TemplateRule: &ref}
	failure := &boundNativeRouteFailure{cause: errors.New("decoded route readability failed"), rule: ref, plan: ref,
		evidence: videoingest.NativeRoutePixelReport{Gate: "agentfactory.native-route-pixels/v1", Phase: "after-narration-before-release", SourceSHA256: source,
			PlanSHA256: ref.SHA256, MediaSHA256: strings.Repeat("c", 64), Status: "visual_rejection",
			Defect: &videoingest.NativeRoutePixelDefect{Code: "motion_route_readability", Frame: 1508, Detail: "approved letters unclear on decoded frame"}}}
	root := t.TempDir()
	if err := videoSkillFailureHook(root, &run, "unchanged skill", failure); err != nil {
		t.Fatal(err)
	}
	if run.SkillFeedbackStatus != "rendered_visual_observed" {
		t.Fatalf("did not report observation only: %q", run.SkillFeedbackStatus)
	}
	raw, err := os.ReadFile(filepath.Join(root, videoSkillFailureFile))
	if err != nil || !strings.Contains(string(raw), "motion_route_readability") {
		t.Fatalf("missing typed observation: %v", err)
	}
	failure.evidence.Phase = "template-loading"
	if err := videoSkillFailureHook(t.TempDir(), &run, "unchanged skill", failure); err == nil {
		t.Fatal("accepted a rejection from the wrong phase")
	}
}
