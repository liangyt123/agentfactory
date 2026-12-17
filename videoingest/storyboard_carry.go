package videoingest

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// StoryboardCarry is host-derived against an approved word clock. The
// planner only authors SceneProgram and cannot write this side ledger.
type StoryboardCarry struct {
	Cue   int    `json:"cue"`
	Start int64  `json:"start"`
	End   int64  `json:"end"`
	Kind  string `json:"host_kind,omitempty"`
	Text  string `json:"text"`
}

const StoryboardDateCarry = "verified-report-date"

var verifiedReportDate = regexp.MustCompile(`^[零一二三四五六七八九]{4}年[一二三四五六七八九十]{1,2}月末$`)

func (p EditingPlan) allowsStoryboardCarry(c StoryboardCarry) bool {
	if len(p.StoryboardCarries) > 600 || c.Cue < 0 || c.Cue >= len(p.Captions) || c.End > p.Frames || c.End <= c.Start {
		return false
	}
	q := p.Captions[c.Cue]
	limit := int64(300)
	if c.Kind != "" {
		if c.Kind != StoryboardDateCarry || !verifiedReportDate.MatchString(c.Text) {
			return false
		}
		limit = 360
	}
	if c.Start < q.StartFrame || c.Start > q.EndFrame+300 || c.End > q.EndFrame+limit || q.Text == c.Text || !strings.Contains(q.Text, c.Text) || utf8.RuneCountInString(c.Text) < 2 || utf8.RuneCountInString(c.Text) > 13 {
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
