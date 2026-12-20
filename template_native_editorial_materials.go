package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

// The independently locked inventory already names the required realization
// channel and cue. Source workers receive needs, never a second director plan.
func nativeEditorialRequirements(ctx context.Context, store artifact.Store, b hfPlanRecord, rule ruleEvidence, root string) ([]filmCoverageItem, error) {
	inv, err := readFilmCoverage(ctx, store, b)
	if err != nil {
		return nil, err
	}
	if err := validateCueOutline(inv, b.Plan.Captions); err != nil {
		return nil, err
	}
	var required []filmCoverageItem
	var needs []editorialAssetNeed
	channels := map[int]string{}
	for _, item := range inv.Items {
		if item.Channel == "caption" {
			continue
		}
		required = append(required, item)
		if earlier := channels[item.Cue]; earlier != "" && earlier != item.Channel {
			return nil, fmt.Errorf("cue %d needs two incompatible visual channels; the current asset slot accepts only one", item.Cue)
		}
		channels[item.Cue] = item.Channel
		needs = append(needs, editorialAssetNeed{FirstCue: item.Cue, LastCue: item.Cue,
			Purpose: item.Need, Channel: item.Channel, Anchor: item.Anchor})
	}
	if len(channels) == 0 || len(channels) > fineassets.MaxPlacements {
		return nil, errors.New("locked coverage needs at least one visual and must fit the existing asset placement budget")
	}
	if root != "" {
		err = writeLocalVideoJSON(filepath.Join(root, "editorial-asset-needs.json"), map[string]any{
			"schema": "agentfactory.editorial-asset-needs/v1", "source_sha256": inv.SourceSHA,
			"caption_clock_sha256": inv.CaptionSHA, "resolved_rule_sha256": rule.Selection.Digest,
			"locked_must_cover": b.CoverageInventory, "required_visuals": needs, "locked_cue_intents": inv.CueIntents,
		})
	}
	return required, err
}

func prepareNativeEditorialMaterials(ctx context.Context, store artifact.Store, b hfPlanRecord, r productionResources) (hfPlanRecord, error) {
	if b.TemplateRule == nil || !sameRecipeJSON(b.TemplateRule, r.TemplateRule) ||
		b.ParagraphEvidence != nil || b.AssetEvidence != nil || b.SceneEvidence != nil ||
		b.AssetLock != nil || b.Plan.SceneProgram != nil || len(b.Plan.Assets) != 0 ||
		b.DirectorPolicy != audienceSkillStoryboardPolicy {
		return b, errors.New("native asset preparation requires the locked planning inventory before any director project or storyboard")
	}
	rule, err := readRuleResolution(ctx, store, *b.TemplateRule)
	if err != nil {
		return b, err
	}
	required, err := nativeEditorialRequirements(ctx, store, b, rule, r.OutputRoot)
	if err != nil {
		return b, err
	}
	cfg := r.FineAssets
	if cfg == nil {
		var missing []int
		for _, n := range required {
			missing = append(missing, n.Cue)
		}
		return b, &missingEditorialAssets{slices.Compact(missing)}
	}
	if !cfg.SceneOnly || !cfg.SceneCueCoverage || cfg.RevealApproval == nil || !privateEditingImageOnly(*cfg) {
		return b, errors.New("native asset preparation accepts only independently approved local source and reveal inputs")
	}
	staged, err := buildFineAssetPlan(ctx, store, b, *cfg)
	if err != nil {
		return b, err
	}
	if _, err := verifyNativeEditorialMaterials(ctx, store, staged, required); err != nil {
		return b, err
	}
	_, windows, err := readingSelection(ctx, store, staged)
	if err != nil {
		return b, err
	}
	if short := shortReadings(windows); len(short) > 0 && r.ProjectAuthor.Header.Paragraph.LocalDirector != localDirectorPolicy {
		return b, short
	}
	return staged, nil
}

// Reuse the same reveal clock and evidence-source compiler used by the actual
// pre-render gate. Arrived but invalid proof is not a request to keep waiting.
func verifyNativeEditorialMaterials(ctx context.Context, store artifact.Store, b hfPlanRecord, required []filmCoverageItem) (fineAssetEvidence, error) {
	var empty fineAssetEvidence
	if b.AssetEvidence == nil || b.ParagraphEvidence != nil || b.AssetLock != nil ||
		b.SceneEvidence != nil || b.Plan.SceneProgram != nil {
		return empty, errors.New("native director needs verified staged assets before its final YAML")
	}
	e, err := readFineAssetEvidence(ctx, store, *b.AssetEvidence)
	if err != nil {
		return empty, err
	}
	// Rebuild the base directly. Its exact inventory, clock and source are the
	// identity of this asset selection, including on a reopened process.
	base := b
	base.Plan.Assets, base.AssetEvidence = nil, nil
	base.Plan.SceneImagesOnly, base.Plan.SceneAssetQueryPolicy = false, ""
	fresh, err := replayFineAssets(ctx, store, base, *b.AssetEvidence)
	if err != nil || !sameRecipeJSON(fresh, b) {
		return empty, errors.New("staged assets differ from their approved planning inventory, captions or replay")
	}
	clock, err := loadDirectorClock(ctx, store, b)
	if err != nil {
		return empty, err
	}
	if e.RevealApproval == nil {
		return empty, errors.New("staged materials lack independent reveal approval")
	}
	a, err := readVerifiedAssetReveals(ctx, store, *e.RevealApproval)
	if err != nil {
		return empty, err
	}
	limits, err := bindAssetRevealLimits(a, b, clock, e)
	if err != nil {
		return empty, err
	}
	images := make(map[int]assetRevealImage)
	placements := make(map[string]fineassets.Placement)
	for _, item := range b.Plan.Assets {
		placements[item.ID] = item
	}
	lib, err := readPrivateCarryJSON[fineassets.Library](ctx, store, e.Library, maxArtifact)
	if err != nil {
		return empty, err
	}
	var sourceSlots []paragraphImageSlot
	for _, img := range a.Images {
		if _, exists := images[img.Cue]; exists {
			return empty, fmt.Errorf("cue %d has ambiguous verified material", img.Cue)
		}
		images[img.Cue] = img
		if img.Photo != nil {
			if err := checkLicensedPhoto(img, placements[img.ID], lib.Assets, img.Photo.Subject); err != nil {
				return empty, fmt.Errorf("cue %d: %w", img.Cue, err)
			}
		} else if img.SourceEvidence != nil {
			if img.Mode != "facts" {
				return empty, fmt.Errorf("cue %d primary source needs independently timed factual reveal", img.Cue)
			}
			sourceSlots = append(sourceSlots, paragraphImageSlot{Cue: img.Cue, Use: "source_evidence", EvidenceJob: img.SourceEvidence.Display.Job})
		} else if !placements[img.ID].Synthetic {
			return empty, fmt.Errorf("cue %d is neither a verified original source nor a labeled illustration", img.Cue)
		}
	}
	if _, err := compileSourceEvidenceScenes(ctx, store, &paragraphVisualPlan{
		Beats: []paragraphVisualBeat{{ImageSlots: sourceSlots}},
	}, b.Plan, a); err != nil {
		return empty, err
	}
	// A family still requires reviewed continuity. An independent single-cue
	// illustration instead needs its own source and pixel receipt below.
	carried := map[int]bool{}
	if e.CarryApproval != nil {
		approval, err := readPrivateCarryJSON[privateCarryApproval](ctx, store, *e.CarryApproval, 24<<10)
		if err != nil {
			return empty, err
		}
		lib, err := readPrivateCarryJSON[fineassets.Library](ctx, store, e.Library, maxArtifact)
		if err != nil {
			return empty, err
		}
		rule, err := readRuleResolution(ctx, store, *b.TemplateRule)
		if err != nil {
			return empty, err
		}
		inv, err := readFilmCoverage(ctx, store, b)
		if err != nil {
			return empty, err
		}
		windows, err := compilePrivateCarry(approval, b, clock, lib, rule.Selection.Digest, e.Library, inv.CueIntents)
		if err != nil {
			return empty, err
		}
		for _, w := range windows {
			if onset, ok := limits[w.Asset]; !ok || onset != w.Start || !b.Plan.Assets[w.Asset-1].Synthetic {
				return empty, fmt.Errorf("cue %d continuity proof differs from the verified illustration and reveal", w.Cue)
			}
			carried[w.Cue] = true
		}
	}
	inv, err := readFilmCoverage(ctx, store, b)
	if err != nil {
		return empty, err
	}
	for cue, img := range images {
		if img.Photo != nil && img.PauseTail {
			next, ok := images[cue+1]
			if !ok || next.Photo == nil || cue+1 >= len(inv.CueIntents) || inv.CueIntents[cue+1].Kind != cueReplace || inv.CueIntents[cue].Material != licensedPhoto || inv.CueIntents[cue+1].Material != licensedPhoto {
				return empty, errors.New("photo pause-tail only supports a same-topic replacement at the next audible cue")
			}
		}
	}
	if _, err = verifiedStandaloneDiagrams(ctx, store, b.Plan, a, inv); err != nil {
		return empty, err
	}
	var missing []int
	for _, n := range required {
		img, ok := images[n.Cue]
		if !ok {
			missing = append(missing, n.Cue)
			continue
		}
		switch n.Channel {
		case licensedPhoto:
			if carried[n.Cue] {
				return empty, errors.New("licensed example cannot be used as a synthetic exhibit")
			}
			if err := checkLicensedPhoto(img, placements[img.ID], lib.Assets, n.Anchor); err != nil {
				return empty, fmt.Errorf("cue %d: %w", n.Cue, err)
			}
		case "evidence":
			if img.SourceEvidence == nil || img.Photo != nil {
				return empty, fmt.Errorf("cue %d requires primary-source evidence, not an illustration", n.Cue)
			}
			if !slices.ContainsFunc(img.Anchors, func(a assetRevealAnchor) bool {
				return strings.Contains(normalizedOnset(a.Claim), normalizedOnset(n.Anchor))
			}) {
				return empty, fmt.Errorf("cue %d material approval is bound to a different required spoken claim", n.Cue)
			}
		case "diagram":
			if img.SourceEvidence != nil || img.Photo != nil || !placements[img.ID].Synthetic {
				return empty, fmt.Errorf("cue %d requires a labeled illustration, not a documentary source", n.Cue)
			}
			if carried[n.Cue] && img.StandaloneDiagram != nil {
				return empty, fmt.Errorf("cue %d cannot be both an independent diagram and a family state", n.Cue)
			}
			if img.StandaloneDiagram != nil && !strings.Contains(img.Anchors[0].Words, n.Anchor) {
				return empty, fmt.Errorf("cue %d diagram reveal does not cover the required spoken claim", n.Cue)
			}
			if !carried[n.Cue] && img.StandaloneDiagram == nil {
				missing = append(missing, n.Cue)
			}
		}
	}
	if len(missing) != 0 {
		return empty, &missingEditorialAssets{slices.Compact(missing)}
	}
	return e, nil
}

func lockPreparedStoryboard(ctx context.Context, store artifact.Store, b hfPlanRecord, r productionResources) (hfPlanRecord, error) {
	if r.ProjectAuthor != nil {
		if b.TemplateRule == nil || !sameRecipeJSON(b.TemplateRule, r.TemplateRule) {
			return b, errors.New("prepared director assets lack the exact requested rule")
		}
		rule, err := readRuleResolution(ctx, store, *b.TemplateRule)
		if err != nil {
			return b, err
		}
		required, err := nativeEditorialRequirements(ctx, store, b, rule, "")
		if err != nil {
			return b, err
		}
		e, err := verifyNativeEditorialMaterials(ctx, store, b, required)
		if err != nil {
			return b, err
		}
		author := *r.ProjectAuthor
		author.Header.Library, author.Header.Reveal, author.Header.Carry = e.Library, *e.RevealApproval, e.CarryApproval
		r.ProjectAuthor = &author
		p, err := decideDirectorProjectYAML(ctx, store, b, rule, r)
		if err != nil {
			return b, fmt.Errorf("author final director YAML after asset verification: %w", err)
		}
		ref, err := saveJSON(ctx, store, p)
		if err != nil {
			return b, err
		}
		// Seal the purely deterministic material ledger against the final
		// project as well as the planning inputs already verified above.
		// Keep the same selected bytes/queries; do not run a new ranker.
		origin, err := artifact.ReadJSON[hfPlanRecord](ctx, store, e.Base, maxArtifact)
		if err != nil {
			return b, err
		}
		origin.ParagraphEvidence, b.ParagraphEvidence = &ref, &ref
		e.Base, err = saveJSON(ctx, store, origin)
		if err != nil {
			return b, err
		}
		finalAssets, err := saveJSON(ctx, store, e)
		if err != nil {
			return b, err
		}
		b.AssetEvidence = &finalAssets
		// Revised metric treatment is the rendered layout, not a legacy
		// placeholder. Lock the requested private geometry before storyboard;
		// predecessor checkpoints retain their original lock inputs.
		if editorialRecoveryRule(rule.Selection.Rule) {
			b.PhotoMattes, b.NativeRoute = r.PhotoMattes, r.NativeRoute
			b.LedgerContinuity, b.OpeningExhibit = r.LedgerContinuity, r.OpeningExhibit
		}
		if err := writeEditorialParagraph(r.OutputRoot, p); err != nil {
			return b, err
		}
	}
	return lockEditorialAssets(ctx, store, b, r.OutputRoot)
}
