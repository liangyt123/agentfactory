package main

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const paragraphEditorialSchema = "agentfactory.paragraph-visual-plan/v2"

// This is the reviewed handoff from editorial planning, not an approval to
// display media. The existing private carry, exact captions and word proofs
// determine what the renderer may show.
type paragraphVisualPlan struct {
	PresenterQuestion    *videoingest.PresenterQuestion `json:"word_bound_presenter_question,omitempty"`
	PresenterLocalGrade  *videoingest.PresenterGrade    `json:"source_bound_presenter_local_grade,omitempty"`
	PresenterComposition *directorPresenterComposition  `json:"rhetorical_presenter_composition,omitempty"`
	RhetoricalLayout     *directorRhetoricalLayout      `json:"rhetorical_layout,omitempty"`
	LocalDirector        string                         `json:"private_local_director,omitempty"`
	SourcePresentation   string                         `json:"source_presentation,omitempty"`
	SpokenTables         []projectSpokenTable           `json:"spoken_tables,omitempty"`
	CoverageInventory    *artifact.Ref                  `json:"film_coverage_inventory,omitempty"`
	ProjectEntry         *templaterules.YAMLRecord      `json:"project_sqlite_row,omitempty"`
	Project              *artifact.Ref                  `json:"project_yaml,omitempty"`
	EvidenceStudy        *artifact.Ref                  `json:"evidence_study_rule,omitempty"`
	Schema               string                         `json:"schema"`
	SourceSHA            string                         `json:"source_sha256"`
	CaptionSHA           string                         `json:"caption_clock_sha256"`
	RuleSHA              string                         `json:"resolved_rule_sha256"`
	CueActions           []cueVisualAction              `json:"cue_actions,omitempty"`
	Beats                []paragraphVisualBeat          `json:"beats"`
	Joins                []paragraphJoin                `json:"joins,omitempty"`
}

type paragraphVisualBeat struct {
	Transitions  []editorialTransition `json:"progression_transitions,omitempty"`
	Audience     *paragraphAudience    `json:"audience,omitempty"`
	FirstCue     int                   `json:"first_cue"`
	LastCue      int                   `json:"last_cue"`
	Goal         string                `json:"goal"`
	Reason       string                `json:"visual_reason,omitempty"`
	ImageSlots   []paragraphImageSlot  `json:"image_slots,omitempty"`
	Visual       string                `json:"visual"`
	Family       string                `json:"family,omitempty"`
	RevealCues   []int                 `json:"reveal_cues,omitempty"`
	MinHold      int64                 `json:"min_hold_frames,omitempty"`
	FullGraphic  bool                  `json:"full_graphic,omitempty"`
	ExhibitInset bool                  `json:"exhibit_inset_progression,omitempty"`
}

func readParagraphVisualPlan(ctx context.Context, store artifact.Store, r hfPlanRecord, rule *ruleEvidence) (*paragraphVisualPlan, error) {
	ref := r.ParagraphEvidence
	if ref == nil {
		if r.DirectorPolicy == audienceSkillStoryboardPolicy {
			return nil, errors.New("director checkpoint lacks the current paragraph plan; start a fresh run")
		}
		return nil, nil
	}
	if rule == nil || r.DirectorPolicy != audienceSkillStoryboardPolicy || r.ReplicaApproval != nil {
		return nil, errors.New("paragraph visual plan requires the exact fixed template and director policy")
	}
	p, err := readPrivateCarryJSON[paragraphVisualPlan](ctx, store, *ref, 32<<10)
	if err != nil {
		return nil, err
	}
	if err = validateParagraphVisualPlan(p, r.Plan, rule.Selection.Digest); err != nil {
		return nil, err
	}
	if p.EvidenceStudy != nil || p.Project != nil {
		if _, err := bindYAMLParagraph(ctx, store, p, rule.Selection.Name+"@"+rule.Selection.Version.Version); err != nil {
			return nil, err
		}
		if _, _, err := verifyParagraphCoverage(ctx, store, r, p); err != nil {
			return nil, err
		}
	}
	if p.EvidenceStudy != nil {
		layout, err := readRuleResolution(ctx, store, *p.EvidenceStudy)
		if err != nil || layout.Selection.TemplateSHA256 != rule.Selection.TemplateSHA256 ||
			layout.Selection.Rule.EvidenceStudy == nil {
			return nil, errors.New("paragraph evidence layout is absent or belongs to another original template")
		}
		// Require the exact witnessed derivative; the narration keeps its
		// original resolved rule, source and caption identity.
		q := layout.Selection.Rule.EvidenceStudy
		if rel := runtimeRelease(ctx); rel != nil {
			rr := rel.rules[layout.Selection.Name+"@"+layout.Selection.Version.Version]
			t := rule.Selection.Rule.ExhibitTiming
			if t == nil || rr.entry.TimingBasis != t.Evidence.SHA256 {
				return nil, errors.New("frozen layout witness does not corroborate the active timing basis")
			}
		} else {
			observed, err := replaySourceEvidenceStudy(ctx, store, q.Witness, rule.Selection.TemplateSHA256)
			t := rule.Selection.Rule.ExhibitTiming
			study, receiptErr := readPrivateCarryJSON[sourceEvidenceStudy](ctx, store, narrativeArtifact(q.Witness), 4096)
			if err != nil || receiptErr != nil || !sameRecipeJSON(observed, q) || t == nil || study.Timing != narrativeArtifact(t.Evidence) {
				return nil, errors.New("paragraph evidence layout does not reproduce the production template's exact observed timing basis")
			}
		}
	}
	if err := requireFullGraphicTemplate(p, rule.Selection.Rule); err != nil {
		return nil, err
	}
	return &p, nil
}

func requireFullGraphicTemplate(p paragraphVisualPlan, rule templaterules.Rule) error {
	for _, beat := range p.Beats {
		if !beat.FullGraphic {
			continue
		}
		for _, m := range rule.Mechanisms {
			if m == (templaterules.Mechanism{Role: "explain", Structure: "full-graphic", Progression: "reveal-when-supported"}) {
				return nil
			}
		}
		return errors.New("full_graphic requires a verified explain/full-graphic/reveal-when-supported template route")
	}
	return nil
}

func validateParagraphVisualPlan(p paragraphVisualPlan, edit videoingest.EditingPlan, rule string) error {
	want, err := captionClockSHA(edit.Captions)
	if err != nil || p.Schema != paragraphEditorialSchema || p.CaptionSHA != want ||
		p.SourceSHA != edit.SourceSHA256 || !canonicalEditorialHash(p.SourceSHA) ||
		p.RuleSHA != rule || !canonicalEditorialHash(rule) || len(p.Beats) == 0 || len(p.Beats) > 150 {
		return errors.New("paragraph visual plan must bind the exact source, caption clock and rule version")
	}
	return validateEditorialParagraphStructure(p, edit.Captions)
}

// windows are independently word/image-approved and checked against placements
// by compilePrivateCarry. Check the whole paragraph, not a density of cuts.
func checkRequiredParagraphWindows(p *paragraphVisualPlan, cues []videoingest.EditingCaption, windows []privateCarryWindow) error {
	if p == nil {
		return nil
	}
	byFamily := make(map[string][]privateCarryWindow)
	for _, w := range windows {
		byFamily[w.Family] = append(byFamily[w.Family], w)
	}
	for _, b := range p.Beats {
		if b.Visual != "required_progression" {
			continue
		}
		ws := byFamily[b.Family]
		prefix := fmt.Sprintf("required paragraph visual for cues %d–%d (%s)", b.FirstCue, b.LastCue, b.Family)
		if len(ws) != len(b.RevealCues) {
			if len(ws) > len(b.RevealCues) {
				return fmt.Errorf("%s: too many approved stages", prefix)
			}
			var missing []int
			for _, cue := range b.RevealCues {
				if !slices.ContainsFunc(ws, func(w privateCarryWindow) bool { return w.Cue == cue }) {
					missing = append(missing, cue)
				}
			}
			return &missingEditorialAssets{missing}
		}
		for i, w := range ws {
			if w.Cue != b.RevealCues[i] || w.Start < cues[w.Cue].StartFrame ||
				w.Start >= cues[w.Cue].EndFrame || (i > 0 && ws[i-1].End != w.Start) {
				return fmt.Errorf("%s: approved stages do not form the required same-family continuous exhibit", prefix)
			}
			if w.End-w.Start < b.MinHold {
				return fmt.Errorf("%s: approved stage at cue %d is too short to read", prefix, w.Cue)
			}
		}
		last := ws[len(ws)-1]
		var tail *documentaryField
		if audienceHasCaptionTail(b) {
			x := b.Audience.Moments[len(b.Audience.Moments)-1]
			tail = &documentaryField{Cue: x.Cue, Excerpt: x.Anchor}
		}
		if !sameRecipeJSON(tail, last.CaptionTail) {
			return fmt.Errorf("%s: caption-only tail lacks matching independent approval", prefix)
		}
		if end := last.End; end != cues[b.LastCue].EndFrame {
			return fmt.Errorf("%s: approved exhibit does not hold through the exact closing cue", prefix)
		}
	}
	return nil
}

func (p *paragraphVisualPlan) contextFor(cues []videoingest.EditingCaption, batch []sceneSlot) []paragraphVisualBeat {
	if p == nil || len(batch) == 0 {
		return nil
	}
	first, last := batch[0].StartFrame, batch[len(batch)-1].EndFrame
	var out []paragraphVisualBeat
	for _, b := range p.Beats {
		if cues[b.FirstCue].StartFrame < last && cues[b.LastCue].EndFrame > first {
			out = append(out, b)
		}
	}
	return out
}
