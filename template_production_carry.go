package main

import (
	"context"
	"errors"
	"sort"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

// The same host compilation runs before decisions and when replaying them.
// Placement remains the retrieval proof; continuity never mutates its cue.
func productionCarry(ctx context.Context, store artifact.Store, r *hfPlanRecord, c directorClock, rule *ruleEvidence, slots []sceneSlot) ([]sceneSlot, map[int]reservedStoryboardShot, error) {
	r.Plan.PrivateImageRanges = nil
	r.Plan.NativeRouteMotionMP4 = ""
	r.Plan.LedgerContinuity = false
	r.Plan.OpeningLedgerExhibit = nil
	r.Plan.SourceTables = nil
	var e fineAssetEvidence
	if r.AssetEvidence != nil {
		var err error
		e, err = readFineAssetEvidence(ctx, store, *r.AssetEvidence)
		if err != nil {
			return nil, nil, err
		}
	}
	paragraph, err := readParagraphVisualPlan(ctx, store, *r, rule)
	if err != nil {
		return nil, nil, err
	}
	if (r.LedgerContinuity || r.OpeningExhibit != nil) && (paragraph == nil || paragraph.LocalDirector != localDirectorPolicy || paragraph.SourcePresentation != spokenTablePolicy) {
		return nil, nil, errors.New("ledger continuity lacks authoritative private source-table planning")
	}
	slots = editorialCutSlots(slots, paragraph, c.Cues, c)
	if e.CarryApproval == nil && paragraph == nil {
		return slots, nil, nil
	}
	var windows []privateCarryWindow
	if e.CarryApproval != nil {
		if rule == nil || e.RevealApproval == nil || !e.SceneOnly || e.Ledger.Ranker != fineassets.SceneCaptionRanker || (len(e.Acquisition) != 0 && len(e.Ledger.Assignments) == 0) {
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
		if len(e.Acquisition) > 0 {
			if err := fineassets.ValidateEditorialOrigins(lib, e.Acquisition); err != nil {
				return nil, nil, err
			}
		}
		var intents []cueVisualIntent
		if paragraph != nil && len(paragraph.CueActions) > 0 {
			inv, err := readFilmCoverage(ctx, store, *r)
			if err != nil {
				return nil, nil, err
			}
			intents = inv.CueIntents
		}
		windows, err = compilePrivateCarry(a, *r, c, lib, rule.Selection.Digest, e.Library, intents)
		if err != nil {
			return nil, nil, err
		}
	}
	// Automatically sourced photographic stills are standalone, never a
	// substitute for an independently reconstructed exhibit progression.
	if len(e.Acquisition) > 0 {
		for _, w := range windows {
			if !r.Plan.Assets[w.Asset-1].Synthetic {
				return nil, nil, errors.New("stock photo cannot participate in reconstructed continuity")
			}
		}
	}
	comparisons, err := verifyDocumentaryComparisons(ctx, store, paragraph, r.Plan, e.RevealApproval)
	if err != nil {
		return nil, nil, err
	}
	evidence, err := verifySourceEvidenceScenes(ctx, store, paragraph, r.Plan, e.RevealApproval)
	if err != nil {
		return nil, nil, err
	}
	holds := map[int]int{}
	mins, err := assetRevealLimits(ctx, store, *r, c, holds)
	if err != nil {
		return nil, nil, err
	}
	for _, w := range windows {
		if min, ok := mins[w.Asset]; !ok || min != w.Start {
			return nil, nil, errors.New("image continuity start differs from independently approved reveal")
		}
	}
	if paragraph != nil {
		windows, err = compileEditorialWindows(*paragraph, r.Plan, windows, mins, exhibitScope{rule.Selection.Rule.ExhibitTiming, holds})
		if err != nil {
			return nil, nil, err
		}
	}
	if e.RevealApproval != nil {
		a, err := readVerifiedAssetReveals(ctx, store, *e.RevealApproval)
		if err != nil {
			return nil, nil, err
		}
		attachPhotoWindows(windows, a)
	}
	phoneEditorial := paragraph != nil && paragraph.LocalDirector == localDirectorPolicy && paragraph.SourcePresentation == spokenTablePolicy
	for i := range windows {
		windows[i].SourceEvidence = evidence[windows[i].Asset]
		windows[i].CenteredExhibit = phoneEditorial && windows[i].ExhibitInset && windows[i].ExhibitGroup != "" && windows[i].SourceEvidence == nil
	}
	if err := validateRenderedBriefWindows(paragraph, c.Cues, windows); err != nil {
		return nil, nil, err
	}
	if paragraph != nil && paragraph.SourcePresentation != "" {
		if e.RevealApproval == nil {
			return nil, nil, errors.New("spoken tables require verified source approval")
		}
		reveal, err := readVerifiedAssetReveals(ctx, store, *e.RevealApproval)
		if err != nil {
			return nil, nil, err
		}
		r.Plan.SourceTables, err = bindSpokenTables(*paragraph, r.Plan, reveal, windows, c, rule.Selection.Rule)
		if err != nil {
			return nil, nil, err
		}
	}
	if r.LedgerContinuity && len(r.Plan.SourceTables) == 0 {
		return nil, nil, errors.New("ledger continuity requires approved source rows")
	}
	r.Plan.LedgerContinuity = r.LedgerContinuity
	if r.OpeningExhibit != nil {
		if !phoneEditorial || !r.LedgerContinuity || rule == nil || paragraph.Project == nil {
			return nil, nil, errors.New("opening shelf requires the bound private authored first source table")
		}
		r.Plan.OpeningLedgerExhibit, err = bindPrivateOpeningExhibit(ctx, store, *r.OpeningExhibit, r.Plan.SourceSHA256, rule.Selection.Digest)
		if err != nil {
			return nil, nil, err
		}
	}
	if err := checkProjectRenderWindows(ctx, store, paragraph, e, r.Plan, windows); err != nil {
		return nil, nil, err
	}
	if paragraph != nil {
		c = withSpokenTableClock(c, *paragraph, r.Plan, r.Plan.SourceTables)
	}
	if err := compileCueActions(paragraph, r.Plan, c, windows); err != nil {
		return nil, nil, err
	}
	if len(windows) == 0 {
		return slots, nil, nil
	}
	slots, reserved, ranges, err := reservePrivateCarry(slots, c.Cues, windows, comparisons)
	if err != nil {
		return nil, nil, err
	}
	if paragraph != nil && paragraph.Project != nil {
		if err := bindSemanticFocus(paragraph.CueActions, c, windows, ranges, r.Plan, rule.Selection.Rule, phoneEditorial); err != nil {
			return nil, nil, err
		}
		if r.PhotoMattes != nil {
			if err := bindSpatialPhotoMattes(ctx, store, *r.PhotoMattes, r.Plan, ranges, phoneEditorial); err != nil {
				return nil, nil, err
			}
		}
		if r.NativeRoute != nil {
			if err := bindNativeRouteDiagram(ctx, store, *r.NativeRoute, &r.Plan, ranges, phoneEditorial); err != nil {
				return nil, nil, err
			}
		}
		for k, shot := range reserved {
			for _, view := range ranges {
				if view.Stage != nil && shot.Scene.StartFrame == view.Start && shot.Scene.EndFrame == view.End && len(shot.Scene.Layers) == 1 && shot.Scene.Layers[0].Asset == view.Asset {
					shot.Scene.Layers[0].Box, shot.Scene.Presenter = view.Stage.Boxes()
					shot.Scene.Background = view.Stage.Base
					reserved[k] = shot
				}
			}
		}
	}
	r.Plan.PrivateImageRanges = ranges
	return slots, reserved, nil
}

func reservePrivateCarry(slots []sceneSlot, cues []videoingest.EditingCaption, windows []privateCarryWindow, comparisons map[int]*videoingest.PrivateChapterDocument) ([]sceneSlot, map[int]reservedStoryboardShot, []videoingest.PrivateImageRange, error) {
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
		ranges = append(ranges, videoingest.PrivateImageRange{Photo: w.Photo, Asset: w.Asset, Start: w.Start, End: w.End, FullGraphic: w.FullGraphic, Document: comparisons[w.Asset], Comparison: comparisons[w.Asset] != nil, ExhibitInset: w.ExhibitInset, ExhibitTiming: w.Timing, ExhibitGroup: w.ExhibitGroup, EvidenceScene: w.SourceEvidence, CenteredExhibit: w.CenteredExhibit})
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
			if w.SourceEvidence != nil {
				image, presenter = videoingest.SourceEvidenceBoxes(w.ExhibitInset)
			} else if w.CenteredExhibit {
				image, presenter = videoingest.CenteredExhibitBoxes()
			} else if w.ExhibitInset {
				image, presenter = videoingest.PrivateExhibitInsetBoxes(comparisons[w.Asset] != nil)
			} else if w.FullGraphic {
				image, presenter = videoingest.PrivateFullGraphicBox(), videoingest.FullScenePresenter()
			} else if comparisons[w.Asset] != nil {
				image, presenter = videoingest.PrivateDocumentaryComparisonBoxes()
			}
			reserved[len(out)] = reservedStoryboardShot{Scene: videoingest.Scene{StartFrame: a, EndFrame: b, Presenter: presenter, Background: "#101722", Layers: []videoingest.SceneLayer{{Kind: "image", Box: image, Color: "#FFFFFF", Asset: w.Asset}}}}
		}
		out = append(out, next)
	}
	if len(out) > 300 || len(reserved) != len(windows) {
		return nil, nil, nil, errors.New("image continuity exceeds scene coverage budget")
	}
	return out, reserved, ranges, nil
}

// Use the same ownership rules when compiling, repairing and replaying.
func fixedStoryboardReservations(c directorClock, slots []sceneSlot, rule templaterules.Rule, policy string, required map[int]reservedStoryboardShot, paragraph *paragraphVisualPlan) (map[int]reservedStoryboardShot, error) {
	if policy == audienceSkillStoryboardPolicy && paragraph != nil && paragraph.LocalDirector == localDirectorPolicy {
		shots := make(map[int]reservedStoryboardShot, len(slots))
		for i, slot := range slots {
			if shot, ok := required[i]; ok {
				shots[i] = shot
				continue
			}
			shots[i] = reservedStoryboardShot{Scene: videoingest.Scene{StartFrame: slot.StartFrame, EndFrame: slot.EndFrame,
				Presenter: videoingest.FullScenePresenter(), Background: "#101722"}}
		}
		return shots, nil
	}
	if policy == audienceSkillStoryboardPolicy {
		return c.storyboardWithRequired(sourceBranchPolicy, slots, required), nil
	}
	var shots map[int]reservedStoryboardShot
	if policy == styledStoryboardPolicy {
		shots = c.styledStoryboard(slots, rule)
	} else {
		shots = c.audienceStoryboardForPolicy(slots, rule, policy)
	}
	if err := mergeCarryScenes(shots, required); err != nil {
		return nil, err
	}
	return shots, nil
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
