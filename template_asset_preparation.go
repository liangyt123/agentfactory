package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const editorialAssetLockSchema = "agentfactory.editorial-asset-lock/v8"

type editorialAssetLock struct {
	Project       *artifact.Ref               `json:"validated_yaml_project,omitempty"`
	ProjectRow    *templaterules.YAMLRecord   `json:"validated_sqlite_row,omitempty"`
	ProjectPolicy string                      `json:"project_preflight_policy,omitempty"`
	Schema        string                      `json:"schema"`
	Inputs        string                      `json:"editing_inputs_sha256"`
	TableStates   []editorialLockedTableState `json:"source_table_states,omitempty"`
	Slots         []editorialLockedSlot       `json:"slots"`
}

type editorialLockedTableState struct {
	Start   int64                `json:"start_frame"`
	End     int64                `json:"end_frame"`
	Asset   int                  `json:"latest_asset,omitempty"`
	Context string               `json:"context_stage,omitempty"`
	Vector  string               `json:"host_svg_sha256"`
	Box     videoingest.SceneBox `json:"box"`
}

type editorialLockedSlot struct {
	Stage *videoingest.PhotoStage `json:"comparison_stage,omitempty"`

	Focus *videoingest.SemanticFocus `json:"semantic_focus,omitempty"`

	SourceJob     string                            `json:"source_evidence_job,omitempty"`
	SourceCropSHA string                            `json:"source_evidence_crop_sha256,omitempty"`
	ExhibitTiming *videoingest.PrivateExhibitTiming `json:"exhibit_timing,omitempty"`
	ExhibitGroup  string                            `json:"exhibit_group,omitempty"`
	InsetAt       int64                             `json:"presenter_inset_at_frame,omitempty"`
	AssetSHA      string                            `json:"asset_sha256"`
	Type          string                            `json:"type"`
	ComparisonSHA string                            `json:"documentary_projection_sha256,omitempty"`
	Start         int64                             `json:"start_frame"`
	End           int64                             `json:"end_frame"`
	Image         videoingest.SceneBox              `json:"image_box"`
	Presenter     videoingest.SceneBox              `json:"presenter_box"`
}

// Build the lock from the same reservations the storyboard compiler uses.
func editorialPreparation(ctx context.Context, store artifact.Store, base hfPlanRecord) (editorialAssetLock, error) {
	if base.ParagraphEvidence == nil || base.TemplateRule == nil || base.CaptionEvidence == nil || base.DirectorPolicy != audienceSkillStoryboardPolicy {
		return editorialAssetLock{}, errors.New("asset preparation requires exact approved narration, rule and paragraph plan")
	}
	base.AssetLock = nil
	sha, err := sceneBaseDigest(base)
	if err != nil {
		return editorialAssetLock{}, err
	}
	rule, err := readRuleResolution(ctx, store, *base.TemplateRule)
	if err != nil {
		return editorialAssetLock{}, err
	}
	clock, err := loadDirectorClock(ctx, store, base)
	if err != nil {
		return editorialAssetLock{}, err
	}
	slots := templateDirectorSlots(base.Plan, rule.Selection.Rule, clock, base.DirectorPolicy)
	_, scenes, err := productionCarry(ctx, store, &base, clock, &rule, slots)
	if err != nil {
		return editorialAssetLock{}, fmt.Errorf("required assets cannot be locked: %w", err)
	}
	out := editorialAssetLock{Schema: editorialAssetLockSchema, Inputs: sha, Slots: []editorialLockedSlot{}}
	states, err := base.Plan.TableStates()
	if err != nil {
		return out, err
	}
	for _, st := range states {
		out.TableStates = append(out.TableStates, editorialLockedTableState{st.Start, st.End, st.Asset, st.Context, digest([]byte(st.SVG)), st.Box()})
	}
	paragraph, err := readParagraphVisualPlan(ctx, store, base, &rule)
	if err != nil {
		return out, err
	}
	if paragraph != nil && paragraph.Project != nil {
		out.Project, out.ProjectRow, out.ProjectPolicy = paragraph.Project, paragraph.ProjectEntry, "agentfactory.project-preflight/v1"
	}
	byStart := make(map[int64]videoingest.Scene, len(scenes))
	for _, shot := range scenes {
		byStart[shot.Scene.StartFrame] = shot.Scene
	}
	for _, v := range base.Plan.PrivateImageRanges {
		scene := byStart[v.Start]
		if scene.EndFrame != v.End || len(scene.Layers) != 1 || scene.Layers[0].Asset != v.Asset {
			return editorialAssetLock{}, errors.New("asset preparation did not fill the required scene parameters")
		}
		a := base.Plan.Assets[v.Asset-1]
		if digest(a.JPEG) != a.SHA {
			return editorialAssetLock{}, errors.New("required asset bytes differ from the staged digest")
		}
		slot := editorialLockedSlot{AssetSHA: a.SHA, Type: "source_still", Start: v.Start, End: v.End,
			Image: scene.Layers[0].Box, Presenter: scene.Presenter}
		slot.Focus, slot.Stage = v.Focus, v.Stage
		slot.ExhibitGroup = v.ExhibitGroup
		if v.ExhibitTiming != nil {
			slot.InsetAt = v.Start + v.ExhibitTiming.Dwell
			slot.ExhibitTiming = v.ExhibitTiming
		}
		if v.EvidenceScene != nil {
			slot.Type, slot.SourceJob, slot.SourceCropSHA = "source_evidence", v.EvidenceScene.Job, v.EvidenceScene.CropSHA
			if base.Plan.IsTableAsset(v.Asset) {
				slot.Type, slot.Image, slot.Presenter = "source_table_row", videoingest.SourceTableBox(), videoingest.FullScenePresenter()
			}
		} else if v.Comparison {
			slot.Type, slot.ComparisonSHA = "documentary_comparison", v.Document.SHA256
		} else if a.Synthetic {
			slot.Type = "illustration"
		}
		out.Slots = append(out.Slots, slot)
	}
	return out, nil
}

func lockEditorialAssets(ctx context.Context, store artifact.Store, base hfPlanRecord, output string) (hfPlanRecord, error) {
	if base.AssetLock != nil || base.SceneEvidence != nil || base.Plan.SceneProgram != nil {
		return base, errors.New("assets must be locked before storyboard")
	}
	lock, err := editorialPreparation(ctx, store, base)
	if err != nil {
		return base, err
	}
	ref, err := saveJSON(ctx, store, lock)
	if err != nil {
		return base, err
	}
	if output != "" {
		if err := writeLocalVideoJSON(filepath.Join(output, "editorial-asset-lock.json"), lock); err != nil {
			return base, err
		}
	}
	base.AssetLock = &ref
	return base, nil
}

// A self-consistent lock from a different run must not satisfy an explicitly
// selected rule or paragraph. Check this at both consumers before processing.
func requireRequestedAssetLock(record hfPlanRecord, resources productionResources) error {
	if record.DirectorPolicy != audienceSkillStoryboardPolicy || record.AssetLock == nil || record.ParagraphEvidence == nil {
		return errors.New("missing locked editorial assets handoff")
	}
	if resources.TemplateRule == nil || record.TemplateRule == nil || *resources.TemplateRule != *record.TemplateRule {
		return errors.New("locked editorial assets differ from the requested template rule")
	}
	if resources.ParagraphPlan != nil && *resources.ParagraphPlan != *record.ParagraphEvidence {
		return errors.New("locked editorial assets differ from the requested paragraph plan")
	}
	return nil
}

func verifyEditorialAssetLock(ctx context.Context, store artifact.Store, record hfPlanRecord) error {
	if record.ParagraphEvidence == nil && record.AssetLock == nil && record.DirectorPolicy != audienceSkillStoryboardPolicy {
		return nil
	}
	if record.ParagraphEvidence == nil || record.AssetLock == nil {
		return errors.New("fixed-rule director requires the locked editorial assets node output")
	}
	lock, err := readPrivateCarryJSON[editorialAssetLock](ctx, store, *record.AssetLock, 128<<10)
	if err != nil || lock.Schema != editorialAssetLockSchema {
		return errors.New("invalid editorial asset lock")
	}
	actual, err := editorialPreparation(ctx, store, record)
	if err != nil {
		return err
	}
	if !sameRecipeJSON(lock, actual) {
		return errors.New("prepared assets, timed slots or editorial inputs changed after locking")
	}
	return nil
}
