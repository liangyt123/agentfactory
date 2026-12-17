package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const paragraphEditorialSchema = "agentfactory.paragraph-visual-plan/v2"

// This is the reviewed handoff from editorial planning, not an approval to
// display media. The existing private carry, exact captions and word proofs
// determine what the renderer may show.
type paragraphVisualPlan struct {
	Schema     string                `json:"schema"`
	SourceSHA  string                `json:"source_sha256"`
	CaptionSHA string                `json:"caption_clock_sha256"`
	RuleSHA    string                `json:"resolved_rule_sha256"`
	Beats      []paragraphVisualBeat `json:"beats"`
	Joins      []paragraphJoin       `json:"joins,omitempty"`
}

type paragraphVisualBeat struct {
	FirstCue    int                  `json:"first_cue"`
	LastCue     int                  `json:"last_cue"`
	Goal        string               `json:"goal"`
	Reason      string               `json:"visual_reason,omitempty"`
	ImageSlots  []paragraphImageSlot `json:"image_slots,omitempty"`
	Visual      string               `json:"visual"`
	Family      string               `json:"family,omitempty"`
	RevealCues  []int                `json:"reveal_cues,omitempty"`
	MinHold     int64                `json:"min_hold_frames,omitempty"`
	FullGraphic bool                 `json:"full_graphic,omitempty"`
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
			return fmt.Errorf("%s: approvals missing for one or more exhibit stages; stop before scene planning", prefix)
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
		if end := ws[len(ws)-1].End; end != cues[b.LastCue].EndFrame {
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
