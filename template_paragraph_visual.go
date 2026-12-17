package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const paragraphVisualSchema = "agentfactory.paragraph-visual-plan/v1"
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
	FirstCue   int                  `json:"first_cue"`
	LastCue    int                  `json:"last_cue"`
	Goal       string               `json:"goal"`
	Reason     string               `json:"visual_reason,omitempty"`
	ImageSlots []paragraphImageSlot `json:"image_slots,omitempty"`
	Visual     string               `json:"visual"`
	Family     string               `json:"family,omitempty"`
	RevealCues []int                `json:"reveal_cues,omitempty"`
	MinHold    int64                `json:"min_hold_frames,omitempty"`
}

func readParagraphVisualPlan(ctx context.Context, store artifact.Store, r hfPlanRecord, e fineAssetEvidence, rule *ruleEvidence) (*paragraphVisualPlan, error) {
	ref := r.ParagraphEvidence
	if ref == nil {
		ref = e.ParagraphPlan // Legacy receipts stored the plan with staged images.
	} else if e.ParagraphPlan != nil && *ref != *e.ParagraphPlan {
		return nil, errors.New("paragraph and asset evidence disagree")
	}
	if ref == nil {
		return nil, nil
	}
	if rule == nil || r.ParagraphEvidence != nil && (r.DirectorPolicy != audienceSkillStoryboardPolicy || r.ReplicaApproval != nil) {
		return nil, errors.New("paragraph visual plan requires the exact fixed template and director policy")
	}
	p, err := readPrivateCarryJSON[paragraphVisualPlan](ctx, store, *ref, 32<<10)
	if err != nil {
		return nil, err
	}
	if err = validateParagraphVisualPlan(p, r.Plan, rule.Selection.Digest); err != nil {
		return nil, err
	}
	return &p, nil
}

func validateParagraphVisualPlan(p paragraphVisualPlan, edit videoingest.EditingPlan, rule string) error {
	want, err := captionClockSHA(edit.Captions)
	if err != nil || (p.Schema != paragraphVisualSchema && p.Schema != paragraphEditorialSchema) || p.CaptionSHA != want ||
		p.SourceSHA != edit.SourceSHA256 || !canonicalEditorialHash(p.SourceSHA) ||
		p.RuleSHA != rule || !canonicalEditorialHash(rule) || len(p.Beats) == 0 || len(p.Beats) > 150 {
		return errors.New("paragraph visual plan must bind the exact source, caption clock and rule version")
	}
	if p.Schema == paragraphEditorialSchema {
		return validateEditorialParagraphStructure(p, edit.Captions)
	}
	if len(p.Joins) != 0 {
		return errors.New("legacy paragraph plans cannot declare production joins")
	}
	next := 0
	seen := map[string]bool{}
	for _, b := range p.Beats {
		if b.Reason != "" || len(b.ImageSlots) != 0 {
			return errors.New("legacy paragraph plan cannot declare production asset slots")
		}
		if b.FirstCue != next || b.LastCue < next || b.LastCue >= len(edit.Captions) ||
			strings.TrimSpace(b.Goal) != b.Goal || utf8.RuneCountInString(b.Goal) < 2 || utf8.RuneCountInString(b.Goal) > 160 {
			return errors.New("paragraph beats must give a viewer goal and cover every target cue once")
		}
		next = b.LastCue + 1
		switch b.Visual {
		case "presenter_ok", "optional_visual":
			if b.Family != "" || len(b.RevealCues) != 0 || b.MinHold != 0 {
				return errors.New("non-required paragraph cannot claim a required image family or reveal")
			}
		case "required_progression":
			if !privateCarryID.MatchString(b.Family) || seen[b.Family] || len(b.RevealCues) < 2 || len(b.RevealCues) > 8 ||
				b.MinHold < 12 || b.MinHold > 180 {
				return errors.New("required progression needs an approved family, ordered stages and a reading-time bound")
			}
			seen[b.Family] = true
			prev := b.FirstCue - 1
			for _, q := range b.RevealCues {
				if q <= prev || q > b.LastCue {
					return errors.New("required visual reveals must be ordered inside the paragraph")
				}
				prev = q
			}
		default:
			return errors.New("choose presenter_ok, optional_visual or required_progression for every beat")
		}
	}
	if next != len(edit.Captions) {
		return errors.New("paragraph visual plan omits target cues")
	}
	return nil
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
