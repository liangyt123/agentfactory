package main

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
)

func exclusionPhrase(t string) bool {
	if strings.ContainsAny(t, "?？") || strings.Contains(t, "而不是") {
		return false
	}
	for _, bad := range []string{"不仅", "不只是", "不单是", "不是只有", "如果", "假如", "并不是说", "也不是"} {
		if strings.Contains(t, bad) {
			return false
		}
	}
	for _, p := range []string{"不是", "并非", "不在于", "不在", "不取决于"} {
		if i := strings.Index(t, p); i >= 0 && utf8.RuneCountInString(t[i+len(p):]) >= 2 {
			return true
		}
	}
	return false
}

func replacementStart(t string) string {
	t = strings.TrimLeftFunc(t, func(r rune) bool { return unicode.IsPunct(r) || unicode.IsSpace(r) })
	for _, m := range []string{"而是", "真正", "关键在于", "答案是"} {
		if strings.HasPrefix(t, m) {
			return m
		}
	}
	return ""
}

// Distinct from directorClock.window: an exact rhetorical connective can be
// a whole separate cue, but never a synthetic or ambiguous timestamp.
func exactRhetoricalOnset(c directorClock, q videoingest.EditingCaption, span string) (int64, bool) {
	var b strings.Builder
	var clock []int64
	want := normalizedOnset(span)
	if want == "" || strings.Count(normalizedOnset(q.Text), want) != 1 {
		return 0, false
	}
	for _, w := range c.Words {
		if w.Frame >= q.EndFrame {
			break
		}
		if w.Frame < q.StartFrame {
			continue
		}
		t := normalizedOnset(w.Text)
		b.WriteString(t)
		for range len(t) {
			clock = append(clock, w.Frame)
		}
	}
	text := b.String()
	i := strings.Index(text, want)
	if i < 0 || i != strings.LastIndex(text, want) {
		return 0, false
	}
	return clock[i], true
}

// An explicit turn can live in its own cue before the verified answer. A
// forward pointer is not itself the answer or allowed emphasis text.
func rhetoricalTurnAndAnswer(cues []videoingest.EditingCaption, i int) (turn, answer videoingest.EditingCaption, marker, label string) {
	q := cues[i]
	turn, answer = q, q
	for _, m := range []string{"而是", "真正", "关键在于", "答案是"} {
		if left, right, ok := strings.Cut(q.Text, m); ok && exclusionPhrase(left) {
			marker, label = m, rhetoricalCaptionTail(right)
			break
		}
	}
	if marker == "" {
		if !exclusionPhrase(q.Text) || i+1 >= len(cues) || cues[i+1].StartFrame-q.EndFrame > 30 {
			return q, q, "", ""
		}
		turn, answer = cues[i+1], cues[i+1]
		text := strings.TrimLeftFunc(turn.Text, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsPunct(r) })
		marker = replacementStart(text)
		if marker == "" {
			return q, q, "", ""
		}
		label = rhetoricalCaptionTail(strings.TrimPrefix(text, marker))
	}
	if strings.ContainsAny(answer.Text, "?？") {
		return q, q, "", ""
	}
	if strings.Contains(label, "另一件事") || strings.Contains(label, "另一个问题") || label == "" {
		j := i + 1
		if turn.StartFrame != q.StartFrame {
			j++
		}
		if j >= len(cues) || cues[j].StartFrame-turn.EndFrame > 30 {
			return q, q, "", ""
		}
		answer = cues[j]
		right, ok := strings.CutPrefix(answer.Text, "答案是")
		if !ok {
			right, ok = strings.CutPrefix(answer.Text, "其实是")
		}
		if !ok {
			return q, q, "", ""
		}
		label = rhetoricalCaptionTail(right)
	}
	return turn, answer, marker, label
}

// The existing independent coverage marks the host question as captions,
// not a second graphic or a new evidence beat.
func derivePresenterQuestion(c directorClock, inv filmCoverageInventory) (videoingest.PresenterQuestion, error) {
	var out videoingest.PresenterQuestion
	for _, i := range inv.Items {
		if i.Channel != "caption" || !strings.Contains(i.Need, "提问") || i.Cue < 1 || i.Cue >= len(c.Cues)-1 {
			continue
		}
		q := c.Cues[i.Cue]
		if !strings.ContainsAny(q.Text, "？?") && !strings.Contains(q.Text, "哪里") && !strings.Contains(q.Text, "什么") && !strings.Contains(q.Text, "为何") {
			continue
		}
		onset, ok := exactRhetoricalOnset(c, q, i.Anchor)
		if !ok || onset-q.StartFrame > 3 || q.EndFrame != c.Cues[i.Cue+1].StartFrame || !out.Empty() {
			return out, fmt.Errorf("question lacks one approved spoken onset and exact adjacent answer")
		}
		from := max(c.Cues[i.Cue-1].EndFrame, onset-18)
		if onset-from < 6 {
			return out, fmt.Errorf("question's verified preceding pause has no room for the native backdrop to recede")
		}
		out = videoingest.PresenterQuestion{Cue: i.Cue, Anchor: i.Anchor, From: from, Onset: onset, Until: q.EndFrame}
	}
	if out.Empty() {
		return out, fmt.Errorf("missing independently reviewed presenter question")
	}
	return out, nil
}

func rhetoricalCaptionTail(s string) string {
	if i := strings.IndexAny(s, "，。；！？,.!?;"); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

func rhetoricalMaterialOverlap(p videoingest.EditingPlan, start, end int64) bool {
	for _, w := range p.PrivateImageRanges {
		if w.Start < end && w.End > start && !w.RhetoricalInset {
			return true
		}
	}
	for _, w := range p.SourceTables {
		// Tables can occupy presenter framing; do not trample their graph.
		for _, state := range w.Rows {
			if state.Reveal < end && state.Until > start {
				return true
			}
		}
	}
	return false
}

func deriveRhetoricalObligations(rule templaterules.Rule, c directorClock, p videoingest.EditingPlan, priority ...bool) ([]videoingest.RhetoricalPresentation, error) {
	r := rule.RhetoricalPresentation
	if !r.Executable() {
		return nil, nil
	}
	pal := rule.Style.PaletteFor(templaterules.RevealAccent)
	if pal == nil || !pal.Safe() {
		return nil, fmt.Errorf("exclude_then_reveal lacks its witnessed emphasis color")
	}
	var out []videoingest.RhetoricalPresentation
	for i := 0; i < len(c.Cues); i++ {
		q := c.Cues[i]
		turnCue, q2, marker, label := rhetoricalTurnAndAnswer(c.Cues, i)
		if marker == "" {
			continue
		}
		// A measured project keeps independent subject labels short. Do not
		// invent an ellipsis when the evidence doesn't isolate a readable word.
		if strings.ContainsAny(label, "0123456789%％") || directorUncertainty.MatchString(label) || !videoingest.RhetoricalLabelValid(label) {
			continue
		}
		if !r.PresenterOnly() && rhetoricalMaterialOverlap(p, q.StartFrame, q2.EndFrame) {
			continue
		}
		turn, tOK := exactRhetoricalOnset(c, turnCue, marker)
		reveal, rOK := exactRhetoricalOnset(c, q2, label)
		if !tOK || !rOK || turn >= reveal {
			return nil, fmt.Errorf("exclude_then_reveal cue %d: connective or answer lacks an independent unambiguous source word", i)
		}
		push := min(int64(r.PushFrames), reveal-turn-1)
		hold := int64(12) + 2*readingUnits(label)
		// Preserve the full stable reading budget before copying the source
		// action's wall-clock duration onto a shorter target utterance.
		enter := min(int64(r.EnterFrames), q2.EndFrame-reveal-hold)
		wordAccent := len(priority) == 1 && priority[0] && editorialRecoveryRule(rule) && r.PresenterOnly()
		if wordAccent {
			hold = max(hold, r.ReferenceHoldFrames)
			enter = 0 // First fully legible frame is the word onset, not a second delayed beat.
		}
		if push < 2 || wordAccent && q2.EndFrame-reveal < hold || !wordAccent && enter < min(6, int64(r.EnterFrames)) {
			return nil, fmt.Errorf("exclude_then_reveal cue %d: insufficient independent frames for camera/reveal/reading [%d,%d,%d)", i, turn, reveal, q2.EndFrame)
		}
		if len(out) > 0 && q.StartFrame <= out[len(out)-1].Exit {
			return nil, fmt.Errorf("overlapping exclude_then_reveal cues at %d", i)
		}
		out = append(out, videoingest.RhetoricalPresentation{Cue: i, Exclusion: q.StartFrame, Turn: turn, Return: reveal, Exit: q2.EndFrame,
			Push: push, Enter: enter, Hold: hold, WordAccent: wordAccent, Scale: r.ScalePercent, Label: label, Palette: *pal, PresenterOnly: r.PresenterOnly()})
	}
	return out, nil
}

func bindRhetoricalObligations(r *hfPlanRecord, c directorClock, rule *ruleEvidence, priority ...bool) error {
	r.Plan.RhetoricalPresentation = nil
	if rule == nil {
		return nil
	}
	var err error
	r.Plan.RhetoricalPresentation, err = deriveRhetoricalObligations(rule.Selection.Rule, c, r.Plan, priority...)
	if err != nil {
		return err
	}
	if err := r.Plan.ValidatePresenterOnlyRhetoric(); err != nil {
		return err
	}
	return r.Plan.ValidateRhetoricalEvidencePair()
}

func checkRhetoricalHandoff(rule templaterules.Rule, c directorClock, p videoingest.EditingPlan, priority ...bool) error {
	wanted, err := deriveRhetoricalObligations(rule, c, p, priority...)
	if err != nil {
		return err
	}
	if !slices.Equal(wanted, p.RhetoricalPresentation) {
		return fmt.Errorf("exclude_then_reveal missing, appended or changed after independent director handoff: expected %d obligations, got %d", len(wanted), len(p.RhetoricalPresentation))
	}
	return p.ValidatePresenterOnlyRhetoric()
}

type directorPresenterComposition struct {
	Mechanism string                               `json:"composition"`
	Witness   string                               `json:"template_evidence_sha256"`
	Beats     []videoingest.RhetoricalPresentation `json:"word_anchored_beats"`
}

func directorPresentation(rule templaterules.Rule, beats []videoingest.RhetoricalPresentation) *directorPresenterComposition {
	if !rule.RhetoricalPresentation.PresenterOnly() || len(beats) == 0 {
		return nil
	}
	return &directorPresenterComposition{Mechanism: templaterules.PresenterOnlyRhetorical,
		Witness: rule.RhetoricalPresentation.Evidence.SHA256, Beats: beats}
}

func bindRhetoricalParagraph(record *hfPlanRecord, clock directorClock, rule *ruleEvidence, p *paragraphVisualPlan) error {
	if err := bindRhetoricalObligations(record, clock, rule, p != nil && p.PresenterQuestion != nil); err != nil {
		return err
	}
	if p != nil && rule != nil && !sameRecipeJSON(p.PresenterComposition, directorPresentation(rule.Selection.Rule, record.Plan.RhetoricalPresentation)) {
		return fmt.Errorf("exclude_then_reveal director YAML omitted or changed the independently witnessed presenter-only composition")
	}
	return nil
}
