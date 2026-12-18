package main

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/liangyt123/agentfactory/productioncycle"
	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

// A failed global metric is not a diagnosis. Only emit observations where
// the approved narration clock, template, paragraph and measured render meet.
type skillOptGap struct {
	FirstCue    int      `json:"first_cue"`
	LastCue     int      `json:"last_cue"`
	StartFrame  int64    `json:"start_frame"`
	EndFrame    int64    `json:"end_frame"`
	SampleCount int      `json:"reviewed_frame_samples"`
	Relevance   string   `json:"rendered_visual_relevance"`
	CueExcerpt  []string `json:"approved_cue_excerpt"`
}

type skillOptEvidence struct {
	Schema     string                      `json:"schema"`
	SourceSHA  string                      `json:"source_sha256"`
	SkillSHA   string                      `json:"skill_sha256"`
	CaptionSHA string                      `json:"caption_clock_sha256"`
	VideoSHA   string                      `json:"video_sha256"`
	Workflow   templaterules.WorkflowSkill `json:"template_workflow"`
	Gaps       []skillOptGap               `json:"presenter_only_relevance_gaps"`
}

func skillOptGaps(record hfPlanRecord, p paragraphVisualPlan, attempt templateFineAttempt) []skillOptGap {
	if record.Plan.SceneProgram == nil || !attempt.Visual.Passed {
		return nil
	}
	var result []skillOptGap
	for _, verdict := range attempt.Editorial {
		// If a visual is already planned, a relevant image is already compiled,
		// or only motion/pixels/audio failed, this is not a paragraph omission.
		if verdict.Relevance != "repair" || len(verdict.Samples) == 0 || verdict.Sound != "pass" ||
			verdict.Scene < 0 || verdict.Scene >= len(record.Plan.SceneProgram.Scenes) {
			continue
		}
		scene := record.Plan.SceneProgram.Scenes[verdict.Scene]
		if len(scene.Layers) != 0 {
			continue
		}
		for _, beat := range p.Beats {
			if beat.Visual != "presenter" {
				continue
			}
			first, last := beat.FirstCue, beat.LastCue
			if first < 0 || last >= len(record.Plan.Captions) || first > last {
				continue
			}
			lo, hi := record.Plan.Captions[first].StartFrame, record.Plan.Captions[last].EndFrame
			if lo <= scene.StartFrame && scene.EndFrame <= hi {
				var excerpt []string
				for _, cue := range record.Plan.Captions[first : last+1] {
					text := strings.TrimSpace(cue.Text)
					if text != "" && cue.StartFrame < scene.EndFrame && scene.StartFrame < cue.EndFrame {
						if len([]rune(text)) <= 180 {
							excerpt = append(excerpt, text)
						}
						if len(excerpt) == 2 {
							break
						}
					}
				}
				if len(excerpt) != 0 {
					result = append(result, skillOptGap{first, last, scene.StartFrame, scene.EndFrame, len(verdict.Samples), verdict.Relevance, excerpt})
				}
				break
			}
		}
		if len(result) == 4 {
			break
		}
	}
	return result
}

func writeSkillOptEvidence(ctx context.Context, store artifact.Store, r productionResources, sourceSHA string, report productioncycle.Report) error {
	model := r.TemplateModel
	if model == nil || !model.paragraphSkillAccepted.Load() || r.TemplateRule == nil || report.Status == "holdout_passed" {
		return nil
	}
	rule, err := readRuleResolution(ctx, store, *r.TemplateRule)
	if err != nil {
		return err
	}
	workflow, err := templaterules.CompileWorkflowSkill(rule.Selection)
	if err != nil {
		return err
	}
	supportsVisual := false
	for _, route := range workflow.Routes {
		supportsVisual = supportsVisual || route.OnMissing == "block_selected_visual_and_source"
	}
	if !supportsVisual {
		return nil
	}
	result, ok := latestEditorialFailure(report)
	if !ok {
		return nil
	}
	attempt, err := artifact.ReadJSON[templateFineAttempt](ctx, store, result.Receipt, maxArtifact)
	if err != nil {
		return err
	}
	if attempt.Plan != result.Candidate || attempt.EditorialStatus == editorialNotRunObjectiveFailure || len(attempt.Editorial) == 0 ||
		attempt.Rhythm.SourceSHA != attempt.Visual.VideoSHA || !canonicalEditorialHash(attempt.Visual.VideoSHA) {
		return nil
	}
	record, err := artifact.ReadJSON[hfPlanRecord](ctx, store, attempt.Plan, maxArtifact)
	if err != nil {
		return err
	}
	if record.TemplateRule == nil || *record.TemplateRule != *r.TemplateRule {
		return nil
	}
	p, err := readParagraphVisualPlan(ctx, store, record, &rule)
	if err != nil {
		return err
	}
	if p == nil || p.SourceSHA != attempt.Visual.SourceSHA {
		return nil
	}
	gaps := skillOptGaps(record, *p, attempt)
	if len(gaps) == 0 {
		return nil
	}
	return writeLocalVideoJSON(filepath.Join(r.OutputRoot, "skillopt-evidence.json"), skillOptEvidence{
		Schema: "agentfactory.skillopt-evidence/v1", SourceSHA: sourceSHA,
		SkillSHA: digest([]byte(model.paragraphSkill)), CaptionSHA: p.CaptionSHA,
		VideoSHA: attempt.Visual.VideoSHA, Workflow: workflow, Gaps: gaps,
	})
}

func latestEditorialFailure(report productioncycle.Report) (productioncycle.Verification, bool) {
	if len(report.Attempts) == 0 {
		return productioncycle.Verification{}, false
	}
	latest := report.Attempts[len(report.Attempts)-1]
	if latest.Suite != report.Development || latest.Candidate != report.Current {
		return productioncycle.Verification{}, false
	}
	passed := make(map[string]bool, len(latest.Cases))
	for _, check := range latest.Cases {
		passed[check.ID] = check.Passed
	}
	editorial, reviewed := passed["editorial_av"]
	// Legacy reports used the numeric gate. Current fixed-rule reports use
	// the evidence case; either requires that independent review ran.
	measured, usesEvidence := passed["rhythm_evidence"]
	legacy, usesScreen := passed["rhythm_screen"]
	if usesEvidence == usesScreen {
		return latest, false
	}
	return latest, (measured || legacy) && passed["sampled_visual"] && reviewed && !editorial
}
