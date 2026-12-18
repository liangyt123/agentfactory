package main

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/liangyt123/agentfactory/videoingest"
)

// Editorial intent is structured independently of renderer instructions. The
// exact cue and verified asset determine when and what the host can reveal.
type paragraphAudience struct {
	Before  string           `json:"before"`
	Insight string           `json:"understand"`
	Keep    string           `json:"keep_until_cut"`
	Moments []audienceMoment `json:"moments"`
}

type audienceMoment struct {
	CoverageIDs  []string            `json:"coverage_ids,omitempty"`
	ProjectProof *projectMomentProof `json:"project_proof,omitempty"`
	Cue          int                 `json:"cue"`
	Anchor       string              `json:"spoken_anchor"`
	Treatment    string              `json:"treatment"`
	Readable     string              `json:"readable_text,omitempty"`
}

func exactBriefAnchor(text, excerpt string) bool {
	return excerpt != "" && excerpt == strings.TrimSpace(excerpt) &&
		utf8.RuneCountInString(excerpt) <= 24 && strings.Count(text, excerpt) == 1
}

func audienceHasCaptionTail(b paragraphVisualBeat) bool {
	if b.Visual != "required_progression" || b.Audience == nil || len(b.Audience.Moments) < 3 || len(b.RevealCues) == 0 {
		return false
	}
	x := b.Audience.Moments[len(b.Audience.Moments)-1]
	return x.Treatment == "caption_tail" && x.Cue == b.LastCue && b.RevealCues[len(b.RevealCues)-1]+1 == b.LastCue
}

// Early focus-only floor for planning and illustrations. A composed source
// scene additionally needs the locked full-field and visible-caption budget
// after motion and placement are known (see validateSourceReading).
func briefReadFrames(m audienceMoment) int64 {
	base := int64(30)
	if m.Treatment == "diagram" {
		base = 42
	}
	n := int64(utf8.RuneCountInString(m.Readable))
	return base + 2*max(0, n-4)
}

func validateParagraphAudience(required bool, b paragraphVisualBeat, cues []videoingest.EditingCaption) error {
	a := b.Audience
	if a == nil {
		if required {
			return errors.New("missing audience state, intended understanding and reading handoff")
		}
		return nil
	}
	if !editorialReason(a.Before, 140) || !editorialReason(a.Insight, 140) ||
		!editorialReason(a.Keep, 140) || a.Before == a.Insight || len(a.Moments) == 0 || len(a.Moments) > 12 {
		return errors.New("audience entry, new insight, hold and bounded moments must be explicit")
	}
	images := map[int]paragraphImageSlot{}
	for _, s := range b.ImageSlots {
		images[s.Cue] = s
	}
	matched, prev := 0, b.FirstCue-1
	var priorEvidence *paragraphImageSlot
	for i, m := range a.Moments {
		if m.Cue <= prev || m.Cue > b.LastCue || !exactBriefAnchor(cues[m.Cue].Text, m.Anchor) {
			return fmt.Errorf("moment at cue %d is not ordered or bound to a unique approved spoken excerpt", m.Cue)
		}
		prev = m.Cue
		switch m.Treatment {
		case "presenter":
			if _, reserved := images[m.Cue]; m.Readable != "" || reserved {
				return fmt.Errorf("presenter moment at cue %d cannot replace planned imagery or invent text", m.Cue)
			}
		case "evidence":
			slot, ok := images[m.Cue]
			if b.Visual != "required_images" || !ok || (slot.Use == standaloneDiagramUse || slot.Use == licensedPhoto) || m.Readable == "" {
				return fmt.Errorf("evidence moment at cue %d needs its planned asset and reading text", m.Cue)
			}
			priorEvidence = &slot
			matched++
		case "retained_evidence":
			if priorEvidence == nil || priorEvidence.HoldThrough == nil ||
				m.Cue > *priorEvidence.HoldThrough || m.Readable != "" {
				return fmt.Errorf("cue %d cannot claim existing evidence stays visible without a matching hold", m.Cue)
			}
		case licensedPhoto:
			slot, ok := images[m.Cue]
			if b.Visual != "required_images" || !ok || slot.Use != licensedPhoto || m.Readable == "" {
				return fmt.Errorf("photo at cue %d needs its separately approved non-factual subject", m.Cue)
			}
			matched++
		case "diagram":
			slot, single := images[m.Cue]
			standalone := b.Visual == "required_images" && single && slot.Use == standaloneDiagramUse
			sequence := b.Visual == "required_progression" && matched < len(b.RevealCues) && b.RevealCues[matched] == m.Cue
			if (!standalone && !sequence) || m.Readable == "" {
				return fmt.Errorf("diagram at cue %d needs its ordered required reveal and readable text", m.Cue)
			}
			matched++
		case "caption_tail":
			if !audienceHasCaptionTail(b) || i != len(a.Moments)-1 || m.Readable != "" {
				return errors.New("caption-only ending must retain the last diagram without adding copy or crossing a cue")
			}
		default:
			return fmt.Errorf("unsupported audience moment at cue %d", m.Cue)
		}
		if m.Treatment == "evidence" || m.Treatment == "diagram" || m.Treatment == licensedPhoto {
			if m.Readable != strings.TrimSpace(m.Readable) || utf8.RuneCountInString(m.Readable) > 28 {
				return fmt.Errorf("cue %d: identify one short visual reading target", m.Cue)
			}
			end := m.Cue
			if m.Treatment == "diagram" && i == len(a.Moments)-2 && audienceHasCaptionTail(b) {
				end = b.LastCue
			}
			if slot, ok := images[m.Cue]; ok && slot.HoldThrough != nil {
				if *slot.HoldThrough <= m.Cue || *slot.HoldThrough > b.LastCue {
					return fmt.Errorf("cue %d: evidence hold leaves its approved beat", m.Cue)
				}
				end = *slot.HoldThrough
			}
			if got, want := cues[end].EndFrame-cues[m.Cue].StartFrame, briefReadFrames(m); got < want {
				return fmt.Errorf("cue %d: new %s has at most %d frames, needs %d; merge or retain prior illustration", m.Cue, m.Treatment, got, want)
			}
		}
	}
	if matched != len(b.ImageSlots)+len(b.RevealCues) {
		return errors.New("each required visual must have one explicit audience moment")
	}
	return nil
}

// Recheck approved, actual windows after word-span placement, rather than
// relying on caption duration or the brief's requested minimum.
type unboundFocus struct{ cue int }

func (u unboundFocus) Error() string {
	return fmt.Sprintf("cue %d: required visible text does not bind to the locked evidence display", u.cue)
}
func sourceShowsFocus(e *videoingest.SourceEvidenceScene, focus string) bool {
	if focus == "" {
		return false
	}
	fields := []string{e.Title, e.Value, e.Metric, e.Period, e.Context}
	if e.Job == videoingest.EvidenceCompare {
		fields = append(fields, e.PriorPeriod)
	}
	for _, f := range fields {
		if strings.Contains(f, focus) {
			return true
		}
	}
	return false
}
func validateRenderedBriefWindows(p *paragraphVisualPlan, cues []videoingest.EditingCaption, windows []privateCarryWindow) error {
	if p == nil {
		return nil
	}
	lookup := make(map[int]privateCarryWindow, len(windows))
	for _, w := range windows {
		lookup[w.Cue] = w
	}
	for _, b := range p.Beats {
		if b.Audience == nil {
			continue
		}
		for _, m := range b.Audience.Moments {
			if m.Treatment != "diagram" && m.Treatment != "evidence" && m.Treatment != licensedPhoto {
				continue
			}
			w, ok := lookup[m.Cue]
			got := w.End - w.Start
			if w.Timing != nil {
				got -= w.Timing.Enter + w.Timing.Exit
			}
			if !ok || w.Start < cues[m.Cue].StartFrame || got < briefReadFrames(m) {
				return fmt.Errorf("cue %d: stable %s reading window %d frames is shorter than %d; merge or rebalance before rendering", m.Cue, m.Treatment, got, briefReadFrames(m))
			}
			if m.Treatment == licensedPhoto && (w.Photo == nil || w.Photo.Subject != m.Readable) {
				return unboundFocus{m.Cue}
			}
			if m.Treatment == "evidence" && p.EvidenceStudy != nil && w.SourceEvidence == nil {
				return fmt.Errorf("cue %d: reading expectation lacks matching source evidence", m.Cue)
			}
			if m.Treatment == "evidence" && w.SourceEvidence != nil {
				e := w.SourceEvidence
				if !sourceShowsFocus(e, m.Readable) {
					return unboundFocus{m.Cue}
				}
			}
		}
	}
	return nil
}
