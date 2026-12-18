package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

// A completed planning checkpoint is reusable only for the exact independently
// reverified roughcut and automatically verified subtitles. The old scene evidence
// is replayed under its original policy. Only deterministic, source-timed
// classification scenes are replaced; no old render or acceptance is reused.
func resumeEditingCheckpoint(ctx context.Context, store artifact.Store, resources productionResources, priorRef artifact.Ref, inputs productionValues, title, layout string) (artifact.Ref, error) {
	var empty artifact.Ref
	if resources.TemplateProfile == nil {
		return empty, errors.New("editing resume requires a verified template and automatically verified captions")
	}
	prior, err := artifact.ReadJSON[hfPlanRecord](ctx, store, priorRef, maxArtifact)
	if err != nil {
		return empty, fmt.Errorf("read editing checkpoint: %w", err)
	}
	if prior.SchemaVersion != "agentfactory.hyperframes-plan/v1" || prior.Media == nil || prior.CaptionEvidence == nil ||
		prior.CaptionTextEvidence != nil || prior.SceneEvidence == nil || prior.Plan.SceneProgram == nil {
		return empty, errors.New("editing checkpoint lacks automated, rendered-media-bound planning evidence")
	}
	skill := resources.TemplateModel != nil && resources.TemplateModel.directorSkill
	if err := checkEditingResumeSkillPolicy(resources, prior, skill); err != nil {
		return empty, err
	}
	m, err := capabilityRef(inputs, "media")
	if err != nil || m != *prior.Media {
		return empty, errors.New("editing checkpoint media differs from reverified roughcut")
	}
	transcript, err := capabilityRef(inputs, "transcript")
	if err != nil || transcript != prior.Transcript {
		return empty, errors.New("editing checkpoint transcript differs from reverified roughcut")
	}
	if prior.Plan.Title != title || prior.Plan.Layout != layout {
		return empty, errors.New("editing checkpoint title or layout differs from requested inputs")
	}
	_, source, _, _, err := loadCompositionMediaFromRoots(ctx, store, resources.mediaRoots(), m)
	if err != nil {
		return empty, err
	}
	base, err := compileHFPlan(ctx, store, source, transcript, &m, title, layout)
	if err != nil {
		return empty, err
	}
	receipt, err := artifact.ReadJSON[captionDecisionEvidence](ctx, store, *prior.CaptionEvidence, maxArtifact)
	if err != nil || (resources.SourceOnlyCaptions && (receipt.Schema != sourceCaptionProjectionSchema || receipt.OriginalProjection == nil || resources.SourceCaptionRef == nil || receipt.OriginalProjection.SourceEvidence != *resources.SourceCaptionRef)) ||
		(!resources.SourceOnlyCaptions && (receipt.Schema != captionAutomationSchema || receipt.Automation == nil)) {
		return empty, errors.New("editing resume requires automatic caption evidence; resume from the exact accepted roughcut to regenerate it")
	}
	base, err = replayCaptionDecision(ctx, store, base, *prior.CaptionEvidence)
	if err != nil || !sameRecipeJSON(base.Plan.Captions, prior.Plan.Captions) {
		return empty, errors.New("editing checkpoint captions differ from exact automated caption evidence")
	}
	if skill {
		// Verify the old full binding before discarding its storyboard. The
		// original accepted roughcut + captions survive; replacing source-
		// timed visuals can never preserve the previous approval.
		ev, err := artifact.ReadJSON[templateSceneEvidence](ctx, store, *prior.SceneEvidence, maxArtifact)
		if err != nil || ev.Reference != *resources.TemplateProfile || ev.StoryboardPolicy != audienceSkillStoryboardPolicy {
			return empty, errors.New("director Skill checkpoint has incompatible reference or scene policy")
		}
		if err := verifyHFPlanForRender(ctx, store, prior, source); err != nil {
			return empty, err
		}
		approved, err := editorialPlanForReplay(ctx, store, prior)
		if err != nil {
			return empty, err
		}
		if approved != nil && resources.ParagraphPlan == nil {
			if resources.FineAssets == nil {
				return priorRef, nil
			}
			resources.ParagraphPlan = prior.ParagraphEvidence
		}
		if resources.FineAssets != nil {
			cfg := *resources.FineAssets
			cfg.SceneOnly = true
			resources.FineAssets = &cfg
		}
		base, err = prepareParagraphAndAssets(ctx, store, base, resources)
		if err != nil {
			return empty, err
		}
		base, err = storyboardFromPreparedAssets(ctx, store, base, resources)
		if err != nil {
			return empty, err
		}
		if base.DirectorPolicy != audienceSkillStoryboardPolicy || base.CaptionEvidence == nil ||
			*base.CaptionEvidence != *prior.CaptionEvidence || !sameRecipeJSON(base.Plan.Captions, prior.Plan.Captions) {
			return empty, errors.New("fresh director Skill scene planning changed caption or policy binding")
		}
		if err := verifyHFPlanForRender(ctx, store, base, source); err != nil {
			return empty, err
		}
		return saveJSON(ctx, store, base)
	}
	if resources.FineAssets != nil {
		cfg := *resources.FineAssets
		if !privateEditingImageOnly(cfg) || resources.TemplateRule == nil ||
			(prior.TemplateRule != nil && *resources.TemplateRule == *prior.TemplateRule) {
			return empty, errors.New("editing asset replacement requires a different fixed template rule and an explicit private image library only")
		}
		cfg.SceneOnly = true
		base, err = buildFineAssetPlan(ctx, store, base, cfg)
		if err != nil {
			return empty, err
		}
	} else if prior.AssetEvidence != nil {
		base, err = replayFineAssets(ctx, store, base, *prior.AssetEvidence)
		if err != nil {
			return empty, err
		}
	}
	if resources.TemplateRule != nil {
		if prior.TemplateRule != nil && *resources.TemplateRule == *prior.TemplateRule {
			ev, err := artifact.ReadJSON[templateSceneEvidence](ctx, store, *prior.SceneEvidence, maxArtifact)
			if err != nil || ev.Reference != *resources.TemplateProfile {
				return empty, errors.New("fixed rule checkpoint has wrong reference evidence")
			}
			if err = verifyHFPlanForRender(ctx, store, prior, source); err != nil {
				return empty, err
			}
			if ev.StoryboardPolicy == audienceStoryboardPolicyV1 {
				return refreshFixedAudienceLayout(ctx, store, base, prior, ev, *resources.TemplateRule)
			}
			return priorRef, nil
		}
		// Only approved source-side inputs are replayed. The selected rule may
		// refer to a different analysis; no old storyboard or its verdict is read.
		if resources.TemplateModel == nil {
			return empty, errors.New("fixed template rule production requires an authorized decision provider")
		}
		base.TemplateRule = resources.TemplateRule
		base, err = buildTemplateScenes(ctx, store, base, *resources.TemplateProfile, resources.TemplateModel)
		if err != nil {
			return empty, err
		}
		return saveJSON(ctx, store, base)
	}
	e, err := artifact.ReadJSON[templateSceneEvidence](ctx, store, *prior.SceneEvidence, maxArtifact)
	if err != nil || e.Reference != *resources.TemplateProfile || !sameRecipeJSON(e.Program, *prior.Plan.SceneProgram) {
		return empty, errors.New("editing checkpoint scenes differ from bound program or template")
	}
	if _, err := replayTemplateScenes(ctx, store, base, *prior.SceneEvidence); err != nil {
		return empty, err
	}
	// An already refreshed checkpoint can be reused idempotently without a
	// chain of recursively nested evidence.
	sceneRef := *prior.SceneEvidence
	if e.RefreshFrom == nil {
		profile, err := artifact.ReadJSON[templateReference](ctx, store, e.Reference, maxArtifact)
		if err != nil {
			return empty, err
		}
		program, _, err := refreshVerifiedBranches(ctx, store, base, profile, e.Program)
		if err != nil {
			return empty, err
		}
		e = templateSceneEvidence{Reference: e.Reference, Base: e.Base, Program: program, Model: e.Model,
			DisplayPolicy: videoingest.CaptionDisplayPolicy, StoryboardPolicy: sourceBranchPolicy,
			TimingPolicy: directorTimingPolicy, Mechanisms: usedSceneMechanisms(program), RefreshFrom: &sceneRef}
		next, err := saveJSON(ctx, store, e)
		if err != nil {
			return empty, err
		}
		sceneRef = next
	}
	fresh, err := replayTemplateScenes(ctx, store, base, sceneRef)
	if err != nil {
		return empty, err
	}
	return saveJSON(ctx, store, fresh)
}

func checkEditingResumeSkillPolicy(resources productionResources, prior hfPlanRecord, skill bool) error {
	if !skill {
		if prior.DirectorPolicy != "" {
			return errors.New("director Skill checkpoint cannot be reused as default planning")
		}
		return nil
	}
	if prior.DirectorPolicy != audienceSkillStoryboardPolicy || prior.ReplicaApproval != nil ||
		prior.TemplateRule == nil || resources.TemplateRule == nil || *prior.TemplateRule != *resources.TemplateRule {
		return errors.New("director Skill editing recovery requires the exact original fixed rule and director policy")
	}
	if resources.FineAssets != nil && !privateEditingImageOnly(*resources.FineAssets) {
		return errors.New("director Skill editing asset replacement requires a pre-staged private image library only")
	}
	return nil
}

const videoResumeFixedRuleFile = "resolved-template-rule-ref.json"

// A prior run's pointer is not permission to trust its CAS bytes. The caller
// has just resolved and reverified the current rule. Only compare the exact
// private, immutable rule and analysis references, never an untrusted name.
func validateDirectorResumeRule(resume videoResumeSelection, current artifact.Ref, rule ruleEvidence) error {
	bad := errors.New("director Skill resume must use the identical fixed rule and complete analysis")
	prior, err := readVideoTemplateCheckpoint(resume.TemplateProfile)
	if err != nil || prior.Stage != "profile" || prior.TemplateSHA != rule.Selection.TemplateSHA256 || prior.Profile != rule.Profile {
		return bad
	}
	var ref artifact.Ref
	raw, err := readVideoResumeFile(filepath.Join(resume.Root, videoResumeFixedRuleFile))
	if errors.Is(err, os.ErrNotExist) {
		// Compatibility with a stopped run produced before the early pointer
		// existed. A missing report cannot stand in for that evidence.
		raw, err = readVideoResumeFile(filepath.Join(resume.Root, "run.json"))
		var report struct {
			Rule *artifact.Ref `json:"resolved_template_rule"`
		}
		if err != nil || json.Unmarshal(raw, &report) != nil || report.Rule == nil {
			return bad
		}
		ref = *report.Rule
	} else if err != nil || json.Unmarshal(raw, &ref) != nil {
		return bad
	}
	if ref != current || ref.Validate() != nil {
		return bad
	}
	return nil
}

func refreshVerifiedBranches(ctx context.Context, store artifact.Store, base hfPlanRecord, profile templateReference, old videoingest.SceneProgram) (videoingest.SceneProgram, []videoingest.StoryboardCarry, error) {
	var empty videoingest.SceneProgram
	clock, err := loadDirectorClock(ctx, store, base)
	if err != nil {
		return empty, nil, err
	}
	slots := templateSlotsWithCadence(base.Plan, profile.ShotFrames, profile.ShotCadence)
	if len(slots) != len(old.Scenes) {
		return empty, nil, errors.New("editing checkpoint slot count differs from current measured timing")
	}
	out := videoingest.SceneProgram{Scenes: append([]videoingest.Scene(nil), old.Scenes...)}
	for i, s := range slots {
		if old.Scenes[i].StartFrame != s.StartFrame || old.Scenes[i].EndFrame != s.EndFrame {
			return empty, nil, errors.New("editing checkpoint slot timing differs from measured source")
		}
	}
	var carry []videoingest.StoryboardCarry
	// Resolve only ordered-pair improvements; numeric/editorial shots outside
	// those intervals remain exactly as previously validated.
	overwritten := map[int]bool{}
	measured := clock.storyboard(measuredStoryboardPolicy, slots)
	for _, ep := range clock.orderedPairs() {
		for i, s := range slots {
			if _, ok := measured[i]; ok || overwritten[i] || s.StartFrame >= ep.B2.Until || s.EndFrame <= ep.Overview.First {
				continue
			}
			if shot, ok := clock.branchProjection(s, ep); ok {
				out.Scenes[i] = shot.Scene
				carry = append(carry, shot.Carry...)
				overwritten[i] = true
			}
		}
	}
	return out, carry, nil
}

// Upgrade only deterministic layout slots after the caller has verified the
// complete old plan on the real source. Neither the model slots nor the rule
// version, source clock, captions, or acceptance results are substituted.
func refreshFixedAudienceLayout(ctx context.Context, store artifact.Store, base, prior hfPlanRecord, e templateSceneEvidence, ruleRef artifact.Ref) (artifact.Ref, error) {
	var empty artifact.Ref
	if e.StoryboardPolicy != audienceStoryboardPolicyV1 || prior.TemplateRule == nil || *prior.TemplateRule != ruleRef || prior.Plan.SceneProgram == nil {
		return empty, errors.New("layout refresh requires an exact audience v1 checkpoint")
	}
	rule, err := readRuleResolution(ctx, store, ruleRef)
	if err != nil || rule.Profile != e.Reference {
		return empty, errors.New("layout refresh rule differs from prior analysis")
	}
	clock, err := loadDirectorClock(ctx, store, base)
	if err != nil {
		return empty, err
	}
	slots := templateSlotsWithCadence(base.Plan, rule.Selection.Rule.MedianShotFrames, nil)
	if len(slots) != len(prior.Plan.SceneProgram.Scenes) {
		return empty, errors.New("layout refresh would change scene coverage")
	}
	past := clock.audienceStoryboardForPolicy(slots, rule.Selection.Rule, audienceStoryboardPolicyV1)
	new := clock.audienceStoryboardForPolicy(slots, rule.Selection.Rule, audienceStoryboardPolicy)
	program := videoingest.SceneProgram{Scenes: append([]videoingest.Scene(nil), prior.Plan.SceneProgram.Scenes...)}
	for i, old := range past {
		replacement, ok := new[i]
		if !ok || !sameRecipeJSON(old.Scene, program.Scenes[i]) {
			return empty, errors.New("layout refresh cannot replace an unverified scene")
		}
		program.Scenes[i] = replacement.Scene
	}
	for i := range new {
		if _, ok := past[i]; !ok {
			return empty, errors.New("layout refresh cannot claim a model-owned scene")
		}
	}
	base.TemplateRule = &ruleRef
	e.Program = program
	e.StoryboardPolicy = audienceStoryboardPolicy
	e.Mechanisms = usedSceneMechanisms(program)
	evidence, err := saveJSON(ctx, store, e)
	if err != nil {
		return empty, err
	}
	out, err := replayTemplateScenes(ctx, store, base, evidence)
	if err != nil {
		return empty, err
	}
	return saveJSON(ctx, store, out)
}
