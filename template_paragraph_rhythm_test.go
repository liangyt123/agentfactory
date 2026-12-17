package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestParagraphProductionRequestUsesVerifiedReferenceCadence(t *testing.T) {
	ctx := context.Background()
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	cadence := templaterules.Cadence{Samples: 176, P25Frames: 59, P75Frames: 163, P90Frames: 239}
	rule, err := templaterules.Register(ctx, filepath.Join(t.TempDir(), "template.sqlite"), templaterules.Version{
		Name: "reference", Version: "1", TemplateSHA256: strings.Repeat("b", 64),
		Evidence: templaterules.Ref{SHA256: strings.Repeat("c", 64), Size: 1, MediaType: "application/json"},
		Rule: templaterules.Rule{Policy: templaterules.Policy, MedianShotFrames: 98, Cadence: &cadence,
			Mechanisms: []templaterules.Mechanism{{Role: "explain", Structure: "full-graphic", Progression: "reveal-when-supported"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	model, err := newDecisionProvider("external", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := model.bind(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	model.singleAttempt = true
	var received bool
	model.bridge = &decisionBridge{slots: make(chan struct{}, 1)}
	model.bridge.text = func(_ context.Context, path, hash string) (json.RawMessage, error) {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var req decisionRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			return nil, err
		}
		instructions, input, ok := strings.Cut(req.Prompt, "INPUT:\n")
		var data struct {
			Landmarks []editorialStoryCue         `json:"narrative_source_landmarks"`
			Median    int64                       `json:"reference_median_shot_frames"`
			Cadence   templaterules.Cadence       `json:"reference_sustained_cadence"`
			Skill     templaterules.WorkflowSkill `json:"template_workflow_skill"`
		}
		if !ok || !strings.Contains(instructions, editorialRhythmSkillInstruction) || !strings.Contains(instructions, "name: agentfactory-video-story") || json.Unmarshal([]byte(input), &data) != nil ||
			len(data.Landmarks) != 2 || data.Landmarks[0].Index != 0 || data.Landmarks[1].Index != 1 || data.Landmarks[1].Excerpt != "Now the same case connects" ||
			data.Median != 98 || data.Cadence != cadence || len(data.Skill.Routes) != 1 ||
			data.Skill.Routes[0].Structure != "full-graphic" || data.Skill.RuleSHA256 != rule.Digest {
			return nil, fmt.Errorf("paragraph author did not receive the exact registered reference route and cadence")
		}
		received = true
		result := json.RawMessage(`{"beats":[{"first_cue":0,"last_cue":1,"goal":"Show how the same object changes","visual_reason":"Keep the same case visible while revealing its new connection","visual":"required_progression","family":"fixture","reveal_cues":[0,1],"min_hold_frames":24,"full_graphic":true}],"joins":[]}`)
		return json.Marshal(decisionResponse{Schema: "agentfactory.external-decision-response/v1", RequestSHA256: hash, Reviewer: "fixture", Result: result})
	}
	plan, err := decideParagraphVisualPlan(ctx, store, hfPlanRecord{Plan: videoingest.EditingPlan{
		SourceSHA256: strings.Repeat("a", 64), Captions: []videoingest.EditingCaption{
			{StartFrame: 0, EndFrame: 60, Text: "The first state opens"}, {StartFrame: 60, EndFrame: 120, Text: "Now the same case connects"},
		},
	}}, ruleEvidence{Selection: rule}, productionResources{TemplateModel: model})
	if err != nil || !received || len(plan.Beats) != 1 || !plan.Beats[0].FullGraphic {
		t.Fatalf("real paragraph handoff did not compile: %v", err)
	}
}
