// Package fineedit implements bounded, deterministic transcript-based editorial
// heuristics. It never generates new claims, calls a model, or reads remote assets.
package fineedit

import (
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"
)

const Schema = "agentfactory.fineedit-discourse/v1"
const window = int64(180) // six seconds at the pinned 30fps

type Cue struct {
	Start, End int64
	Text       string
}
type Opportunity struct {
	Cue   Cue
	Kind  string
	Score int
}
type Assessment struct {
	Schema        string `json:"schema"`
	Opportunities int    `json:"opportunities"`
	Matched       int    `json:"matched"`
	Missing       int    `json:"missing"`
	LowValue      int    `json:"low_value"`
	TooShort      int    `json:"too_short"`
	Loss          int    `json:"loss"`
}

var number = regexp.MustCompile(`[0-9]+(?:[.,，．][0-9]+)*(?:%|％|万|亿|兆|元|美元|倍|年|月|日|秒|分钟|小时|bps)?`)
var ordinal = regexp.MustCompile(`^(首先|其次|最后|第一|第二|第三|第四|一是|二是|三是|其一|其二|first\b|second\b|finally\b)`)

// These cues are explicitly lexical, not a claim of deep semantic understanding.
func classify(text string) (string, int) {
	s := strings.ToLower(strings.TrimSpace(text))
	n := utf8.RuneCountInString(s)
	if n < 5 || n > 28 {
		return "", 0
	}
	contains := func(parts ...string) bool {
		for _, p := range parts {
			if strings.Contains(s, p) {
				return true
			}
		}
		return false
	}
	switch {
	case contains("关键是", "结论是", "这意味着", "因此", "所以", "换句话说", "总之", "in conclusion", "therefore", "this means"):
		return "conclusion", 4
	case contains("但是", "然而", "相反", "并不", "不是", "区别", "but ", "however", "whereas"):
		return "contrast", 3
	case strings.HasSuffix(s, "？") || strings.HasSuffix(s, "?") || contains("为什么", "怎么办", "如何", "what if", "why ", "how "):
		return "question", 3
	case ordinal.MatchString(s):
		return "sequence", 3
	case number.MatchString(s):
		return "quantity", 2
	}
	return "", 0
}

func validate(frames int64, cues []Cue) error {
	if frames < 30 || frames > 54000 || len(cues) == 0 || len(cues) > 6000 {
		return errors.New("invalid editorial cue bounds")
	}
	var last int64
	for _, c := range cues {
		if c.Start < last || c.End <= c.Start || c.End > frames || !utf8.ValidString(c.Text) || strings.TrimSpace(c.Text) == "" || utf8.RuneCountInString(c.Text) > 28 {
			return errors.New("invalid editorial cue")
		}
		last = c.End
	}
	return nil
}

// One high-value verbatim cue per time window, deterministically ranked.
// A weak cue cannot crowd out a later stronger cue within the same window.
func Opportunities(frames int64, captions []Cue) ([]Opportunity, error) {
	if err := validate(frames, captions); err != nil {
		return nil, err
	}
	out := []Opportunity{}
	var bucket int64 = -1
	for _, c := range captions {
		kind, score := classify(c.Text)
		if score == 0 || c.End-c.Start < 15 || frames-c.Start < 60 {
			continue
		}
		x := Opportunity{c, kind, score}
		b := c.Start / window
		if b != bucket {
			out = append(out, x)
			bucket = b
			continue
		}
		if score > out[len(out)-1].Score {
			out[len(out)-1] = x
		}
	}
	return out, nil
}

// Reading allowance is an uncalibrated initial engineering heuristic, not
// measured literacy. At least two seconds; longer captions receive more time.
func readingFrames(text string) int64 {
	n := int64(utf8.RuneCountInString(text))
	return max(60, min(120, (n*30+8)/9+15))
}

func Plan(frames int64, captions []Cue) ([]Cue, error) {
	opportunities, err := Opportunities(frames, captions)
	if err != nil {
		return nil, err
	}
	out := []Cue{}
	for i, x := range opportunities {
		c := x.Cue
		end := min(frames, c.Start+readingFrames(c.Text))
		if i+1 < len(opportunities) {
			end = min(end, opportunities[i+1].Cue.Start-15)
		}
		// Do not flash a card if the next cue is too close. Never shift a
		// quote earlier than the speech which grounds it.
		if end-c.Start < readingFrames(c.Text) {
			continue
		}
		out = append(out, Cue{c.Start, end, c.Text})
	}
	return out, nil
}

// Assess the same source-bound opportunity set for legacy and new profiles.
// Each card must start on its exact caption, not just repeat text from elsewhere.
func Assess(frames int64, captions, cards []Cue) (Assessment, error) {
	a := Assessment{Schema: Schema}
	opportunities, err := Opportunities(frames, captions)
	if err != nil {
		return a, err
	}
	if len(cards) > 300 {
		return a, errors.New("too many editorial cards")
	}
	byStart := map[int64]Cue{}
	for _, c := range captions {
		byStart[c.Start] = c
	}
	wanted := map[int64]bool{}
	for _, o := range opportunities {
		wanted[o.Cue.Start] = true
	}
	a.Opportunities = len(wanted)
	var last int64
	for _, c := range cards {
		source, ok := byStart[c.Start]
		if !ok || source.Text != c.Text || c.Start < last || c.End <= c.Start || c.End > frames {
			return a, errors.New("card lacks exact source cue or overlaps")
		}
		last = c.End
		if wanted[c.Start] {
			a.Matched++
		} else {
			a.LowValue++
		}
		if c.End-c.Start < readingFrames(c.Text) {
			a.TooShort++
		}
	}
	a.Missing = a.Opportunities - a.Matched
	a.Loss = a.Missing + a.LowValue + a.TooShort
	return a, nil
}
