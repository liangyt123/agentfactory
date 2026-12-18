package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/liangyt123/agentfactory/templaterules"
)

const videoWorkflowStateFile = "step-harbor-state.json"
const videoWorkflowDatabaseFile = "step-harbor-video.sqlite"
const videoWorkflowStateSchema = "agentfactory.video-step-harbor-state/v2"

type videoWorkflowState struct {
	Schema string `json:"schema"`
	Root   string `json:"root"`
}

// videoWorkflowDatabase keeps the durable StepHarbor ledger in the original
// run directory across fresh-output resume runs. The output run only records
// this explicit pointer; media access remains separately confined to the
// current run and its declared resume ancestors.
func videoWorkflowDatabase(outputRoot, resumeRoot string) (string, error) {
	stateRoot := outputRoot
	if resumeRoot != "" {
		var err error
		stateRoot, err = videoResumeWorkflowRoot(resumeRoot)
		if err != nil {
			return "", err
		}
	}
	info, err := os.Lstat(stateRoot)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("durable StepHarbor state root must be an existing real directory")
	}
	resolved, err := filepath.EvalSymlinks(stateRoot)
	if err != nil || resolved != stateRoot {
		return "", errors.New("durable StepHarbor state root is not canonical")
	}
	state := videoWorkflowState{Schema: videoWorkflowStateSchema, Root: stateRoot}
	if err := writeLocalVideoJSON(filepath.Join(outputRoot, videoWorkflowStateFile), state); err != nil {
		return "", err
	}
	return filepath.Join(stateRoot, videoWorkflowDatabaseFile), nil
}

// An interrupted resume may have published its startup identity but not
// its state pointer. Do not silently fork a new ledger in that directory.
func videoResumeWorkflowRoot(resumeRoot string) (string, error) {
	roots, err := videoResumeMediaRoots(resumeRoot)
	if err != nil {
		return "", err
	}
	for _, root := range roots {
		raw, err := readVideoResumeFile(filepath.Join(root, videoWorkflowStateFile))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("read durable StepHarbor state pointer: %w", err)
		}
		if err == nil {
			var state videoWorkflowState
			dec := json.NewDecoder(bytes.NewReader(raw))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&state); err != nil || (state.Schema != videoWorkflowStateSchema && state.Schema != "agentfactory.video-step-harbor-state/v1") || !filepath.IsAbs(state.Root) || filepath.Clean(state.Root) != state.Root {
				return "", errors.New("invalid durable StepHarbor state pointer")
			}
			if state.Schema == videoWorkflowStateSchema {
				return state.Root, nil
			}
			root = state.Root
		}
		// An existing v1 or unidentified ledger lacks the resource bindings
		// needed to distinguish reuse from a new external effect.
		if _, statErr := os.Lstat(filepath.Join(root, videoWorkflowDatabaseFile)); !errors.Is(statErr, os.ErrNotExist) {
			return "", errors.New("prior StepHarbor ledger lacks a verified planning identity; reconcile prior effects before starting a new run")
		}
		if err == nil {
			return root, nil
		}
	}
	return roots[0], nil
}

func videoProductionRunID(name string, proposal recipeProposal, request productionValues, scope any) (string, error) {
	raw, err := json.Marshal(struct {
		Schema   string           `json:"schema"`
		Name     string           `json:"name"`
		Proposal recipeProposal   `json:"proposal"`
		Request  productionValues `json:"request"`
		Scope    any              `json:"scope"`
	}{Schema: "agentfactory.video-production-run/v1", Name: name, Proposal: proposal, Request: request, Scope: scope})
	if err != nil {
		return "", err
	}
	return name + "-" + digest(raw)[:32], nil
}

// Scope durable planning to the original database owner, not the current
// output directory. The handler also reads planning inputs outside the DAG
// request. Bind them even when unset, so old underspecified keys cannot match.
func videoTemplatePlanningRunID(database string, proposal recipeProposal, inputs productionValues, scope map[string]any, resources productionResources) (string, error) {
	if !filepath.IsAbs(database) || filepath.Base(database) != videoWorkflowDatabaseFile {
		return "", errors.New("invalid video planning database path")
	}
	identity := make(map[string]any, len(scope)+1)
	for key, value := range scope {
		identity[key] = value
	}
	identity["output_root"] = filepath.Dir(database)
	identity["planning_schema"] = videoWorkflowStateSchema
	identity["fine_assets"] = resources.FineAssets
	identity["caption_preflight"] = resources.CaptionPreflight
	identity["caption_resolution"] = resources.CaptionResolution
	if resources.ProjectAuthor != nil {
		identity["native_project_author"] = resources.ProjectAuthor
		identity["native_project_author_skill"] = digest([]byte(nativeDirectorYAMLSkill + "\x00" + filmCoverageSkill))
		if resources.ProjectDB != "" {
			identity["native_project_database"] = resources.ProjectDB
		}
	}
	if resources.ProjectCoverage != nil {
		identity["independent_project_coverage"] = resources.ProjectCoverage
	}
	identity["asr_model_dir"] = resources.ASRModel
	identity["asr_python"] = resources.ASRPython
	if resources.TemplateRule != nil && resources.ReplicaApproval == nil && resources.ObservedReveal == nil {
		identity["audience_director_prompt_sha256"] = digest([]byte(audienceDirectorInstruction))
		if resources.TemplateModel != nil && resources.TemplateModel.directorSkill {
			identity["storyboard_policy"] = audienceSkillStoryboardPolicy
			identity["paragraph_plan"] = resources.ParagraphPlan
			prompt := paragraphDecisionPrompt()
			if skills := resources.TemplateModel.paragraphSkill; skills != "" {
				prompt = skills + strings.TrimPrefix(prompt, paragraphPlanningSkill)
			}
			identity["paragraph_skill_sha256"] = digest([]byte(prompt))
			identity["template_workflow_schema"] = templaterules.WorkflowSkillSchema
			identity["audience_director_prompt_sha256"] = digest([]byte(
				audienceDirectorPromptPrefix(true) + scenePlannerVisualInstruction + compactSceneFallbackInstruction))
		}
	}
	if provider := resources.TemplateModel; provider != nil && provider.bridge != nil {
		identity["decision_bridge_sha256"] = provider.bridge.configDigest
	}
	return videoProductionRunID("video-template-plan", proposal, inputs, identity)
}
