package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/liangyt123/agentfactory/internal/storyplayback"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

// The reject must be from continuous playback of the same bytes. Every
// actual failing frame is mapped back to its owning scene. No whole-film
// re-ASR, guess based on subtitles, or waiting for someone to sign a receipt.
func playbackRepairTargets(ctx context.Context, store artifact.Store, p videoingest.EditingPlan, a templateFineAttempt) (map[int]bool, error) {
	if len(a.Editorial) == 0 || a.Editorial[0].StoryStatus == "" || a.Editorial[0].StoryStatus == "pass" {
		return nil, nil
	}
	first := a.Editorial[0]
	if first.StoryStatus == "uncertain" {
		return nil, fmt.Errorf("automatic comparison inconclusive; candidate not deliverable; no identical rerender: %s", first.Reason)
	}
	if first.Story == nil || first.StoryStatus != "repair" || p.SceneProgram == nil {
		return nil, errors.New("unknown whole-film review outcome")
	}
	for _, v := range a.Editorial {
		if v.Story == nil || *v.Story != *first.Story || v.StoryStatus != first.StoryStatus {
			return nil, errors.New("inconsistent whole-film repair references")
		}
	}
	r, err := artifact.ReadJSON[storyplayback.Receipt](ctx, store, *first.Story, maxArtifact)
	if err != nil || r.Holdout || r.Video != a.Visual.VideoSHA || r.Frames != p.Frames || r.Verdict.Status != "repair" {
		return nil, errors.New("unbound whole-film repair verdict")
	}
	if r.Schema == storyplayback.LocalSchema {
		if !r.RepairWitness() {
			return nil, errors.New("local sampled repair does not cite an observed defect in actual matched media")
		}
		return locatePlaybackIssues(p, r)
	}
	if r.Schema != storyplayback.Schema || r.Verdict.Access != "continuous_av" {
		return nil, errors.New("unrecognized repair receipt")
	}
	var hashes []string
	var next int64
	for _, clip := range r.Clips {
		if !canonicalEditorialHash(clip.SHA) || clip.Start != next || clip.End <= clip.Start || clip.End > p.Frames {
			return nil, errors.New("invalid failed playback clock")
		}
		hashes, next = append(hashes, clip.SHA), clip.End
	}
	if next != p.Frames || validateStoryPlayback(r.Verdict, hashes, r.Beats) != nil {
		return nil, errors.New("incomplete observations are not actionable repairs")
	}
	return locatePlaybackIssues(p, r)
}

func locatePlaybackIssues(p videoingest.EditingPlan, r storyplayback.Receipt) (map[int]bool, error) {
	out := map[int]bool{}
	for _, o := range r.Verdict.Observations {
		if !o.Issue {
			continue
		}
		found := false
		for i, s := range p.SceneProgram.Scenes {
			if o.Frame >= s.StartFrame && o.Frame < s.EndFrame {
				out[i], found = true, true
				break
			}
		}
		if !found {
			return nil, errors.New("observed defect outside timeline")
		}
	}
	if len(out) == 0 {
		return nil, errors.New("no actionable scene in playback verdict")
	}
	return out, nil
}
