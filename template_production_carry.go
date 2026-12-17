package main

import (
	"context"
	"errors"
	"sort"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

// The same host compilation runs before decisions and when replaying them.
// Placement remains the retrieval proof; continuity never mutates its cue.
func productionCarry(ctx context.Context, store artifact.Store, r *hfPlanRecord, c directorClock, rule *ruleEvidence, slots []sceneSlot) ([]sceneSlot, map[int]reservedStoryboardShot, error) {
	r.Plan.PrivateImageRanges = nil
	var e fineAssetEvidence
	if r.AssetEvidence != nil {
		var err error
		e, err = artifact.ReadJSON[fineAssetEvidence](ctx, store, *r.AssetEvidence, maxArtifact)
		if err != nil {
			return nil, nil, err
		}
	}
	paragraph, err := readParagraphVisualPlan(ctx, store, *r, e, rule)
	if err != nil {
		return nil, nil, err
	}
	slots = editorialCutSlots(slots, paragraph, c.Cues)
	editorial := paragraph != nil && paragraph.Schema == paragraphEditorialSchema
	if e.CarryApproval == nil && !editorial {
		if err := checkRequiredParagraphWindows(paragraph, c.Cues, nil); err != nil {
			return nil, nil, err
		}
		return slots, nil, nil
	}
	var windows []privateCarryWindow
	if e.CarryApproval != nil {
		if rule == nil || e.RevealApproval == nil || !e.SceneOnly || e.Ledger.Ranker != fineassets.SceneCaptionRanker || len(e.Acquisition) != 0 {
			return nil, nil, errors.New("image continuity requires fixed-rule staging and independent word review")
		}
		a, err := readPrivateCarryJSON[privateCarryApproval](ctx, store, *e.CarryApproval, 24<<10)
		if err != nil {
			return nil, nil, err
		}
		lib, err := readPrivateCarryJSON[fineassets.Library](ctx, store, e.Library, maxArtifact)
		if err != nil {
			return nil, nil, err
		}
		windows, err = compilePrivateCarry(a, *r, c, lib, rule.Selection.Digest, e.Library)
		if err != nil {
			return nil, nil, err
		}
	}
	mins, err := assetRevealLimits(ctx, store, *r, c)
	if err != nil {
		return nil, nil, err
	}
	for _, w := range windows {
		if min, ok := mins[w.Asset]; !ok || min != w.Start {
			return nil, nil, errors.New("image continuity start differs from independently approved reveal")
		}
	}
	if editorial {
		windows, err = compileEditorialWindows(*paragraph, r.Plan, windows, mins)
		if err != nil {
			return nil, nil, err
		}
	} else if err := checkRequiredParagraphWindows(paragraph, c.Cues, windows); err != nil {
		return nil, nil, err
	}
	if len(windows) == 0 {
		return slots, nil, nil
	}
	slots, reserved, ranges, err := reservePrivateCarry(slots, c.Cues, windows)
	if err != nil {
		return nil, nil, err
	}
	r.Plan.PrivateImageRanges = ranges
	return slots, reserved, nil
}

func reservePrivateCarry(slots []sceneSlot, cues []videoingest.EditingCaption, windows []privateCarryWindow) ([]sceneSlot, map[int]reservedStoryboardShot, []videoingest.PrivateImageRange, error) {
	if len(slots) == 0 || len(windows) == 0 {
		return nil, nil, nil, errors.New("image continuity has no source coverage")
	}
	end := slots[len(slots)-1].EndFrame
	inside := func(x int64) bool {
		for _, w := range windows {
			if w.Start < x && x < w.End {
				return true
			}
		}
		return false
	}
	edges := []int64{0, end}
	for _, s := range slots {
		if !inside(s.EndFrame) {
			edges = append(edges, s.EndFrame)
		}
	}
	ranges := make([]videoingest.PrivateImageRange, 0, len(windows))
	byStart := map[int64]privateCarryWindow{}
	var last int64
	for _, w := range windows {
		if w.Start < last || w.End <= w.Start || w.End > end || w.End-w.Start > 900 {
			return nil, nil, nil, errors.New("image continuity window is outside the scene budget")
		}
		last = w.End
		edges = append(edges, w.Start, w.End)
		ranges = append(ranges, videoingest.PrivateImageRange{Asset: w.Asset, Start: w.Start, End: w.End})
		byStart[w.Start] = w
	}
	sort.Slice(edges, func(i, j int) bool { return edges[i] < edges[j] })
	var out []sceneSlot
	reserved := map[int]reservedStoryboardShot{}
	base := 0
	for i := 1; i < len(edges); i++ {
		a, b := edges[i-1], edges[i]
		if a == b {
			continue
		}
		for base+1 < len(slots) && slots[base].EndFrame <= a {
			base++
		}
		next := slots[base]
		next.StartFrame, next.EndFrame = a, b
		next.Captions = nil
		for _, cue := range cues {
			if cue.StartFrame < b && cue.EndFrame > a {
				next.Captions = append(next.Captions, cue)
			}
		}
		if w, ok := byStart[a]; ok {
			if w.End != b {
				return nil, nil, nil, errors.New("image continuity window was fragmented")
			}
			image, presenter := videoingest.PrivateScenePhotoBoxes()
			reserved[len(out)] = reservedStoryboardShot{Scene: videoingest.Scene{StartFrame: a, EndFrame: b, Presenter: presenter, Background: "#101722", Layers: []videoingest.SceneLayer{{Kind: "image", Box: image, Color: "#FFFFFF", Asset: w.Asset}}}}
		}
		out = append(out, next)
	}
	if len(out) > 300 || len(reserved) != len(windows) {
		return nil, nil, nil, errors.New("image continuity exceeds scene coverage budget")
	}
	return out, reserved, ranges, nil
}

func mergeCarryScenes(dst, src map[int]reservedStoryboardShot) error {
	for i, s := range src {
		if _, overlap := dst[i]; overlap {
			return errors.New("approved image continuity conflicts with another host-owned scene")
		}
		dst[i] = s
	}
	return nil
}
