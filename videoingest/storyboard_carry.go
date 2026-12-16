package videoingest

import (
	"strings"
	"unicode/utf8"
)

// StoryboardCarry is host-derived against an approved word clock. The
// planner only authors SceneProgram and cannot write this side ledger.
type StoryboardCarry struct {
	Cue   int    `json:"cue"`
	Start int64  `json:"start"`
	End   int64  `json:"end"`
	Text  string `json:"text"`
}

func (p EditingPlan) allowsStoryboardCarry(c StoryboardCarry) bool {
	if len(p.StoryboardCarries) > 600 || c.Cue < 0 || c.Cue >= len(p.Captions) || c.End > p.Frames || c.End <= c.Start {
		return false
	}
	q := p.Captions[c.Cue]
	if c.Start < q.StartFrame || c.Start > q.EndFrame+300 || c.End > q.EndFrame+300 || q.Text == c.Text || !strings.Contains(q.Text, c.Text) || utf8.RuneCountInString(c.Text) < 2 || utf8.RuneCountInString(c.Text) > 13 {
		return false
	}
	for _, v := range p.StoryboardCarries {
		if v == c {
			return true
		}
	}
	return false
}

func (p EditingPlan) allowsStoryboardText(start, end int64, text string) bool {
	for _, c := range p.StoryboardCarries {
		if c.Start == start && c.End == end && c.Text == text && p.allowsStoryboardCarry(c) {
			return true
		}
	}
	return false
}
