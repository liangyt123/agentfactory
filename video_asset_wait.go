package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const videoAssetWaitFile = "editorial-asset-wait.json"
const videoAssetWaitSchema = "agentfactory.editorial-asset-wait/v1"

// This is an external input boundary, not a failed node or a render approval.
type editorialAssetWait struct {
	Schema            string        `json:"schema"`
	PlanRun           string        `json:"planning_run"`
	PlanningRecord    artifact.Ref  `json:"planning_record"`
	Paragraph         *artifact.Ref `json:"approved_paragraph,omitempty"`
	Coverage          *artifact.Ref `json:"locked_film_coverage,omitempty"`
	Caption           artifact.Ref  `json:"caption_audio_review"`
	Speech            artifact.Ref  `json:"speech"`
	Rule              artifact.Ref  `json:"resolved_template_rule"`
	Source            string        `json:"source_sha256"`
	FixedParagraph    *artifact.Ref `json:"pinned_paragraph,omitempty"`
	CaptionPreflight  *artifact.Ref `json:"caption_preflight_input,omitempty"`
	CaptionResolution *artifact.Ref `json:"caption_resolution_input,omitempty"`
	Cues              []int         `json:"missing_cues"`
}

type missingEditorialAssets struct{ cues []int }

func (e *missingEditorialAssets) Error() string {
	return fmt.Sprintf("waiting for verified editorial assets at cues %v", e.cues)
}

func readEditorialAssetWait(root string) (*editorialAssetWait, error) {
	if root == "" {
		return nil, nil
	}
	raw, err := readDecision(filepath.Join(root, videoAssetWaitFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out editorialAssetWait
	if decodeDecision(raw, &out) != nil || out.Schema != videoAssetWaitSchema ||
		!recipeIdentifier.MatchString(out.PlanRun) || !canonicalEditorialHash(out.Source) ||
		out.PlanningRecord.Validate() != nil || (out.Paragraph == nil) == (out.Coverage == nil) ||
		out.Paragraph != nil && out.Paragraph.Validate() != nil ||
		out.Coverage != nil && (out.Coverage.Validate() != nil || out.Coverage.MediaType != filmCoverageMedia) || out.Caption.Validate() != nil ||
		out.Speech.Validate() != nil || out.Rule.Validate() != nil || len(out.Cues) == 0 {
		return nil, errors.New("invalid editorial asset wait checkpoint")
	}
	return &out, nil
}

// The pinned StepHarbor DAG only supports output or error. End the durable
// upstream graph at the approved paragraph, then run the existing preparation
// capability on new evidence. Submit the downstream graph only on readiness;
// an incomplete attempt owns no worker, retry, storyboard or render.
func executeVideoPlanning(ctx context.Context, store artifact.Store, plan recipeProposal, in productionValues, scope map[string]any,
	r productionResources, handlers []productionHandler, db string, previous *editorialAssetWait) (map[string]productionValues, map[string]string, *editorialAssetWait, error) {
	i := slices.IndexFunc(plan.Steps, func(s recipeStep) bool { return s.ID == "prepare-assets" })
	if i < 0 {
		if previous != nil {
			return nil, nil, nil, errors.New("cannot resume editorial asset wait without the fixed director path")
		}
		id, err := videoTemplatePlanningRunID(db, plan, in, scope, r)
		if err != nil {
			return nil, nil, nil, err
		}
		out, versions, err := executeBoundProductionDurable(ctx, plan, "video", in, handlers, 45*time.Minute, db, id)
		return out, versions, nil, err
	}
	if i == 0 || len(plan.Steps) < i+2 || plan.Steps[i-1].ID != "paragraph" || plan.Steps[i+1].ID != "lock-assets" {
		return nil, nil, nil, errors.New("invalid editorial asset checkpoint topology")
	}
	before, after := plan, plan
	before.Steps = plan.Steps[:i]
	after.Steps = slices.Clone(plan.Steps[i+1:])
	after.Inputs = after.Steps[0].Inputs
	after.Steps[0].DependsOn = nil
	after.Steps[0].Bindings = []recipeBinding{{Input: "prepared_assets", Source: "request", Output: "prepared_assets"}}
	idResources := r
	idResources.FineAssets = nil // Late evidence cannot change the upstream run.
	id, err := videoTemplatePlanningRunID(db, before, in, scope, idResources)
	if err != nil {
		return nil, nil, nil, err
	}
	if previous != nil && previous.PlanRun != id {
		return nil, nil, nil, errors.New("editorial asset delivery differs from its original planning inputs")
	}
	out, versions, err := executeBoundProductionDurable(ctx, before, "video", in, handlers, 45*time.Minute, db, id)
	if err != nil {
		return nil, nil, nil, err
	}
	paragraph, err := capabilityRef(out["paragraph"], "paragraph_plan")
	if err != nil {
		return nil, nil, nil, err
	}
	base, err := readPlanningStage(ctx, store, out["paragraph"], "paragraph_plan")
	if err != nil {
		return nil, nil, nil, err
	}
	coverage := base.CoverageInventory
	if r.ProjectAuthor == nil {
		coverage = nil // An imported project waits on the approved paragraph, not on a new author.
	}
	if base.CaptionEvidence == nil || base.TemplateRule == nil || (base.ParagraphEvidence == nil) == (coverage == nil) {
		return nil, nil, nil, errors.New("missing approved paragraph or independent planning inventory")
	}
	wait := editorialAssetWait{Schema: videoAssetWaitSchema, PlanRun: id, PlanningRecord: paragraph, Paragraph: base.ParagraphEvidence, Coverage: coverage, Caption: *base.CaptionEvidence,
		Speech: base.Transcript, Rule: *base.TemplateRule, Source: base.Plan.SourceSHA256,
		FixedParagraph: r.ParagraphPlan, CaptionPreflight: r.CaptionPreflight, CaptionResolution: r.CaptionResolution}
	if previous != nil {
		earlier := *previous
		earlier.Cues = nil
		if !sameRecipeJSON(wait, earlier) {
			return nil, nil, nil, errors.New("editorial asset delivery differs from the approved paragraph, speech, rule or captions")
		}
	}
	solo := plan
	solo.Steps = plan.Steps[i : i+1]
	bound, err := bindProductionHandlers(solo, "video", handlers)
	if err != nil {
		return nil, nil, nil, err
	}
	prepare := bound["prepare-assets"]
	// Publish a single complete handoff in the durable state root. A resumed
	// call cannot replace the first fully verified selection or fork the graph.
	readyPath := filepath.Join(filepath.Dir(db), id+"-prepared-assets.json")
	var prepared productionValues
	raw, err := readDecision(readyPath)
	if errors.Is(err, os.ErrNotExist) {
		prepared, err = prepare.Execute(ctx, out["paragraph"])
		var missing *missingEditorialAssets
		if errors.As(err, &missing) {
			if r.ProjectAuthor != nil && r.ProjectAuthor.Header.Paragraph.LocalDirector == localDirectorPolicy {
				return nil, nil, nil, err
			}
			wait.Cues = missing.cues
			if err := writeDecision(filepath.Join(r.OutputRoot, videoAssetWaitFile), wait); err != nil {
				return nil, nil, nil, err
			}
			return out, versions, &wait, nil
		}
		if err == nil {
			if r.ProjectAuthor != nil && r.FineAssets != nil && r.FineAssets.RevealApproval != nil {
				submitted, x := readPrivateCarryJSON[assetRevealApproval](ctx, store, *r.FineAssets.RevealApproval, 32<<10)
				if x != nil {
					return nil, nil, nil, x
				}
				if submitted.ReadingRevision != nil {
					return nil, nil, nil, errors.New("reading revision requires its prior published receipt")
				}
			}
			if _, err = capabilityRef(prepared, "prepared_assets"); err == nil {
				err = writeDecision(readyPath, prepared)
				if errors.Is(err, os.ErrExist) {
					// A winner published a complete selection; never replace it.
					raw, err = readDecision(readyPath)
				}
			}
		}
	}
	if err == nil && raw != nil {
		err = decodeDecision(raw, &prepared)
	}
	if err != nil {
		return nil, nil, nil, err
	}
	ref, err := capabilityRef(prepared, "prepared_assets")
	if err != nil {
		return nil, nil, nil, err
	}
	record, err := artifact.ReadJSON[hfPlanRecord](ctx, store, ref, maxArtifact)
	if err != nil || !sameRecipeJSON(record.ParagraphEvidence, base.ParagraphEvidence) ||
		!sameRecipeJSON(record.CoverageInventory, base.CoverageInventory) || record.CaptionEvidence == nil || *record.CaptionEvidence != wait.Caption || record.Transcript != wait.Speech ||
		record.TemplateRule == nil || *record.TemplateRule != wait.Rule || record.Plan.SourceSHA256 != wait.Source {
		return nil, nil, nil, errors.New("prepared editorial assets do not bind the approved planning checkpoint")
	}
	if r.ProjectAuthor != nil && raw != nil {
		prepared, err = resumeReadingSelection(ctx, store, readyPath, prepared, ref, record, r, func() (productionValues, error) { return prepare.Execute(ctx, out["paragraph"]) })
		if err != nil {
			return nil, nil, nil, err
		}
	}
	var tailScope any = id
	if r.AuthorSourceTables {
		tailScope = []any{id, spokenTablePolicy, "compiled-audience-and-playback/v2", digest([]byte(spokenTableSkill))}
	}
	if r.ReadingRepair != nil {
		tailScope = []any{id, r.ReadingRepair}
	}
	tailID, err := videoProductionRunID("video-assets-ready-v7", after, prepared, tailScope)
	if err != nil {
		return nil, nil, nil, err
	}
	tail, tailVersions, err := executeBoundProductionDurable(ctx, after, "video", prepared, handlers, 45*time.Minute, db, tailID)
	if err != nil {
		return nil, nil, nil, err
	}
	out["prepare-assets"] = prepared
	d := prepare.Descriptor
	versions["prepare-assets"] = d.Domain + "/" + d.ID + "@" + d.Version
	for name, value := range tail {
		out[name], versions[name] = value, tailVersions[name]
	}
	return out, versions, nil, nil
}
