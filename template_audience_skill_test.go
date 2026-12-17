package main

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/agentfactory/finevisual"
	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

// A real fixed-rule scene-planning request through the production host
// file handoff and validator, with a synthetic offline reply, no LLM or render.
func TestAudienceSkillReachesFormerlyReservedSlotsThroughProductionDecision(t *testing.T) {
	audienceSkillDecisionFixture(t, "那先进封装呢是因为单颗芯片性能逼近极限", "必须通过2.5D和3D的堆叠来提升算力",
		[]sourceOnset{{46, "单"}, {55, "颗"}, {61, "芯"}, {69, "片"}, {79, "性能逼近极限"}, {144, "2."}, {153, "5"}, {159, "D"}, {167, "和"}, {176, "3"}, {184, "D"}, {190, "的堆底来提升算力"}}, true)
}

func TestAudienceSkillDispatchesDifferentTopicsWithNoTemplateTerms(t *testing.T) {
	for _, f := range []struct {
		name, intro, continuation string
	}{
		{"germination", "种子先吸水，外壳慢慢软化", "随后胚根伸出，向下生长"},
		{"dye", "植物染色先把叶片泡软", "然后小火加热，让颜色进入水里"},
	} {
		t.Run(f.name, func(t *testing.T) {
			audienceSkillDecisionFixture(t, f.intro, f.continuation, []sourceOnset{{8, f.intro}, {130, f.continuation}}, false)
		})
	}
}

func audienceSkillDecisionFixture(t *testing.T, cueA, cueB string, onsets []sourceOnset, legacyOwned bool) {
	t.Helper()
	ctx := context.Background()
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	targetSHA, referenceSHA := strings.Repeat("a", 64), strings.Repeat("b", 64)
	p := videoingest.EditingPlan{
		SchemaVersion: videoingest.EditingPlanSchema, SourceSHA256: targetSHA, SourceDurationMS: 8167,
		FPS: 30, Frames: 245, Width: 720, Height: 1280, Layout: "full",
		Captions: []videoingest.EditingCaption{{StartFrame: 0, EndFrame: 117, Text: cueA}, {StartFrame: 117, EndFrame: 245, Text: cueB}},
	}
	var words []videoingest.SpeechWord
	for _, word := range onsets {
		words = append(words, videoingest.SpeechWord{Start: float64(word.Frame) / 30, End: float64(word.Frame+3) / 30, Text: word.Text})
	}
	speech, err := saveJSON(ctx, store, videoingest.Speech{SchemaVersion: "agentfactory.asr/v1", SourceSHA256: targetSHA, DurationMS: 8167,
		Provider: "synthetic", Model: "synthetic", Language: "zh", Segments: []videoingest.SpeechSegment{{End: 8.16, Text: cueA + cueB, Words: words}}})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := saveJSON(ctx, store, templateReference{
		Rhythm: finevisual.Rhythm{SourceSHA: referenceSHA, Samples: 6},
		Cuts:   videoingest.HyperFramesMeasurement{SourceSHA256: referenceSHA}, ShotFrames: 117,
		Failures: []sceneFailureHint{{Case: "PRIVATE_PROFILE_HOLDOUT"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	selection, err := templaterules.Register(ctx, filepath.Join(t.TempDir(), "rules.sqlite"), templaterules.Version{
		Name: "synthetic", Version: "1", TemplateSHA256: referenceSHA,
		Evidence: templaterules.Ref{SHA256: profile.SHA256, Size: profile.Size, MediaType: profile.MediaType},
		Rule: templaterules.Rule{Policy: templaterules.Policy, MedianShotFrames: 117,
			Mechanisms: []templaterules.Mechanism{{Role: "explain", Structure: "presenter-with-graphic", Progression: "reveal-when-supported"}},
			Details:    []templaterules.Detail{{Attribute: "continuity", Value: "stable-graphic-anchor", Stills: []int{17}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := saveJSON(ctx, store, ruleEvidence{Profile: profile, Selection: selection})
	if err != nil {
		t.Fatal(err)
	}
	record := hfPlanRecord{Plan: p, TemplateRule: &resolved, Transcript: speech}

	var before hfPlanRecord
	if legacyOwned {
		legacy := &decisionProvider{kind: "external"}
		before, err = buildTemplateScenes(ctx, store, record, profile, legacy)
		if err != nil || legacy.counter.Load() != 0 || len(before.Plan.SceneProgram.Scenes) != 2 ||
			len(before.Plan.SceneProgram.Scenes[0].Layers) == 0 || len(before.Plan.SceneProgram.Scenes[1].Layers) == 0 {
			t.Fatalf("legacy fixture must use its two host-owned slots, got %v", err)
		}
	}

	cfg, err := newDecisionProvider("external", 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	cfg.directorSkill = true
	if err = cfg.bind(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	request := filepath.Join(cfg.root, "000001-scene-planning", "request.json")
	host := make(chan error, 1)
	go func() {
		respond := func() error {
			raw, err := waitDecisionSubmitRequest(request)
			if err != nil {
				return err
			}
			var packet decisionRequest
			if err := decodeDecision(raw, &packet); err != nil {
				return err
			}
			if !strings.HasPrefix(packet.Prompt, audienceDirectorPromptPrefix(true)) || packet.Purpose != "scene-planning" || len(packet.Attachments) != 0 {
				return fmt.Errorf("fixed-rule decision did not embed the exact Skill or attached private data")
			}
			for _, required := range []string{"rhythm-plan/v1", "audience-director/v2", "stable-graphic-anchor"} {
				if !strings.Contains(packet.Prompt, required) {
					return fmt.Errorf("actual request omitted %q", required)
				}
			}
			for _, hidden := range []string{"PRIVATE_PROFILE_HOLDOUT", referenceSHA, profile.SHA256, "still_ids", "template_sha256", "observed_patterns", "private_evidence", "prior_development_failures"} {
				if strings.Contains(packet.Prompt, hidden) {
					return fmt.Errorf("actual request leaked %q", hidden)
				}
			}
			_, input, ok := strings.Cut(packet.Prompt, "INPUT:\n")
			var context struct {
				Workflow   templaterules.WorkflowSkill  `json:"template_workflow_skill"`
				Policy     string                       `json:"storyboard_policy"`
				RuleDigest string                       `json:"rule_digest"`
				Approved   []videoingest.EditingCaption `json:"approved_cues"`
				Assets     []json.RawMessage            `json:"staged_assets"`
				Objectives []audienceParagraph          `json:"paragraph_objectives"`
				Slots      []struct {
					ID int `json:"slot_id"`
					sceneSlot
				} `json:"slots"`
			}
			if !ok || json.Unmarshal([]byte(input), &context) != nil || context.Policy != audienceSkillStoryboardPolicy ||
				context.RuleDigest != selection.Digest || context.Workflow.Schema != templaterules.WorkflowSkillSchema || context.Workflow.RuleSHA256 != selection.Digest || len(context.Workflow.Routes) != len(selection.Rule.Mechanisms) || len(context.Approved) != 2 || context.Approved[0].Text != cueA ||
				context.Approved[1].Text != cueB || context.Assets == nil || len(context.Assets) != 0 || len(context.Objectives) == 0 ||
				len(context.Slots) != 2 || context.Slots[0].ID != 1 || context.Slots[0].StartFrame != 0 ||
				context.Slots[0].EndFrame != 117 || context.Slots[1].ID != 2 || context.Slots[1].StartFrame != 117 || context.Slots[1].EndFrame != 245 {
				return fmt.Errorf("Skill did not receive the same source slots, approved narration or empty asset set: %#v", context)
			}
			submit := func(body string) error {
				return runDecisionSubmit([]string{"-request", request, "-request-sha256", digest(raw), "-reviewer", "offline-synthetic-fixture"}, strings.NewReader(body))
			}
			one := strings.TrimSuffix(strings.TrimPrefix(scenePlannerNoLayerExample, "["), "]")
			two := strings.Replace(one, `"slot_id":1`, `"slot_id":2`, 1)
			if err := submit("[" + one + "," + strings.Replace(two, `"slot_id":2`, `"slot_id":2,"handoff_reason":"unsupported output field"`, 1) + "]"); err == nil {
				return fmt.Errorf("untyped invented handoff field was accepted")
			}
			return submit("[" + one + "," + two + "]")
		}
		err := respond()
		if err != nil {
			cancel()
		}
		host <- err
	}()
	result, err := buildTemplateScenes(runCtx, store, record, profile, cfg)
	if hostErr := <-host; hostErr != nil {
		t.Fatal(hostErr)
	}
	if err != nil || cfg.counter.Load() != 1 || len(result.Plan.SceneProgram.Scenes) != 2 ||
		len(result.Plan.SceneProgram.Scenes[0].Layers) != 0 || len(result.Plan.SceneProgram.Scenes[1].Layers) != 0 {
		t.Fatalf("typed Skill fallback did not reach a valid source-bound program: %v", err)
	}
	e, err := artifact.ReadJSON[templateSceneEvidence](ctx, store, *result.SceneEvidence, maxArtifact)
	if err != nil || e.StoryboardPolicy != audienceSkillStoryboardPolicy {
		t.Fatalf("new source-bound plan omitted Skill policy: %v %+v", err, e)
	}
	if legacyOwned {
		if _, err := replayTemplateScenes(ctx, store, record, *before.SceneEvidence); err != nil {
			t.Fatalf("legacy storyboard no longer replays: %v", err)
		}
		if _, err := replayTemplateScenes(ctx, store, result, *before.SceneEvidence); err == nil {
			t.Fatal("Skill result can silently substitute a legacy storyboard")
		}
	}
	if result.DirectorPolicy != audienceSkillStoryboardPolicy {
		t.Fatal("Skill result did not bind the actual editing plan")
	}
	if _, err := replayTemplateScenes(ctx, store, record, *result.SceneEvidence); err == nil {
		t.Fatal("Skill result accepted on a non-opted-in plan")
	}
}

func TestDirectorSkillPromptRevisionIsOptIn(t *testing.T) {
	legacy := audienceDirectorPromptPrefix(false)
	revised := audienceDirectorPromptPrefix(true)
	mechanicalSuffix := func(prefix, instructions string) string {
		t.Helper()
		if !strings.HasPrefix(prefix, instructions+"\n") {
			t.Fatal("scene planner did not load the selected director contract verbatim")
		}
		return strings.TrimPrefix(prefix, instructions+"\n")
	}
	if legacy == revised {
		t.Fatal("opt-in Skill did not select a different contract")
	}
	if shared := mechanicalSuffix(legacy, audienceDirectorInstruction); !strings.HasSuffix(mechanicalSuffix(revised, editorialRhythmSkillInstruction+"\n"+audienceDirectorSkillInstruction), shared) {
		t.Fatal("Skill revision altered a shared preflight or asset evidence contract")
	}
}

func TestDirectorSkillStagedImageExampleUsesProductionContract(t *testing.T) {
	var designs []sceneSlotDesign
	if err := decodeDecision([]byte(audienceDirectorImageExample), &designs); err != nil {
		t.Fatal(err)
	}
	program, err := assembleSceneSlots([]sceneSlot{{StartFrame: 0, EndFrame: 48}}, designs)
	if err != nil {
		t.Fatal(err)
	}
	plan := videoingest.EditingPlan{Frames: 48, Assets: []fineassets.Placement{{Query: fineassets.Query{Start: 0, End: 48}}}}
	if err := program.Validate(plan); err != nil {
		t.Fatal(err)
	}
	if err := checkAudiencePreRender(program.Scenes[0]); err != nil {
		t.Fatal(err)
	}
	plan.Assets[0].End = 47
	if err := program.Validate(plan); err == nil {
		t.Fatal("example could be submitted for an expired asset")
	}
}
