package main

import (
	"context"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/internal/storyplayback"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestContinuousReviewRoutesOnlyObservedDefectAndNeverRetriesInconclusive(t *testing.T) {
	ctx := context.Background()
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	video, clip := strings.Repeat("a", 64), strings.Repeat("b", 64)
	r := storyplayback.Receipt{Schema: storyplayback.Schema, Video: video, Frames: 90, Clips: []storyplayback.Clip{{Start: 0, End: 90, SHA: clip}},
		Beats: []storyplayback.Beat{{Cue: 0, Start: 0, End: 50}, {Cue: 2, Start: 50, End: 90}},
		Verdict: storyplayback.Verdict{Status: "repair", Access: "continuous_av", Media: []string{clip}, Reason: "The explanation briefly obscures the object.",
			Observations: []storyplayback.Observation{{Frame: 21, Reason: "Opening question is clear."}, {Frame: 77, Issue: true, Reason: "The final visual blocks the explained object."}}}}
	ref, err := saveJSON(ctx, store, r)
	if err != nil {
		t.Fatal(err)
	}
	p := videoingest.EditingPlan{Frames: 90, SceneProgram: &videoingest.SceneProgram{Scenes: []videoingest.Scene{{StartFrame: 0, EndFrame: 40}, {StartFrame: 40, EndFrame: 75}, {StartFrame: 75, EndFrame: 90}}}}
	a := templateFineAttempt{Editorial: []sceneVisualVerdict{{StoryStatus: "repair", Story: &ref}, {StoryStatus: "repair", Story: &ref}, {StoryStatus: "repair", Story: &ref}}}
	a.Visual.VideoSHA = video
	got, err := playbackRepairTargets(ctx, store, p, a)
	if err != nil || len(got) != 1 || !got[2] {
		t.Fatalf("retry outside failed scene: %v %v", got, err)
	}
	a.Visual.VideoSHA = clip
	if _, err := playbackRepairTargets(ctx, store, p, a); err == nil {
		t.Fatal("unrelated film triggered a repair")
	}
	a.Editorial[0].StoryStatus = "uncertain"
	if _, err := playbackRepairTargets(ctx, store, p, a); err == nil {
		t.Fatal("missing evidence caused a pointless rerender")
	}
}
