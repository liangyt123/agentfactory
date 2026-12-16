package videoingest

import (
	"errors"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

const CaptionDisplayPolicy = "same-asr-segment-tail/v1"

type CaptionTailJoin struct {
	Earlier    int `json:"earlier"`
	BreakAfter int `json:"break_after"`
}
type DisplayCaption struct {
	EditingCaption
	BreakAfter int
}

func displayTailBreak(p EditingPlan, a, b EditingCaption) int {
	head, tail := []rune(a.Text), []rune(b.Text)
	if len(head) < 20 || len(tail) < 1 || len(tail) > 3 || a.EndFrame != b.StartFrame || b.EndFrame-b.StartFrame < 1 || b.EndFrame-b.StartFrame > 15 {
		return 0
	}
	if !unicode.Is(unicode.Han, head[len(head)-1]) {
		return 0
	}
	for _, r := range tail {
		if !unicode.Is(unicode.Han, r) {
			return 0
		}
	}
	// A short standalone sentence is never an orphan continuation.
	if a.Text != strings.TrimRight(a.Text, "。！？!?；;") || b.Text == "谢谢" || b.Text == "再见" {
		return 0
	}
	combined := append(head, tail...)
	cols := 17
	if strings.HasSuffix(p.Layout, "-large-caption") {
		cols = 13
	}
	center := len(combined) / 2
	for shift := 0; shift <= cols; shift++ {
		for _, cut := range []int{center - shift, center + shift} {
			if cut < 4 || cut > cols || len(combined)-cut < 4 || len(combined)-cut > cols {
				continue
			}
			if strings.ContainsRune("，。！？：；、,.!?:;)]）】", combined[cut]) || strings.ContainsRune("([（【", combined[cut-1]) {
				continue
			}
			if unicode.IsLetter(combined[cut-1]) && unicode.In(combined[cut-1], unicode.Latin) && unicode.In(combined[cut], unicode.Latin) {
				continue
			}
			if unicode.IsDigit(combined[cut-1]) || unicode.IsDigit(combined[cut]) {
				continue
			}
			return cut
		}
	}
	return 0
}

// Auto-join only exact neighboring intervals from one tracked ASR segment.
// Keep source quotes and logical caption times immutable.
func (p *EditingPlan) BindCaptionDisplay(s Speech) error {
	if len(p.CaptionTailJoins) != 0 {
		return errors.New("caption display layout already bound")
	}
	source := Source{SHA256: p.SourceSHA256, DurationMS: p.SourceDurationMS}
	if err := ValidateSpeech(s, source); err != nil {
		return err
	}
	tokens, err := CutTokens(s, source)
	if err != nil {
		return nil
	} // No exact word boundaries; retain both logical cues.

	for i, k := 0, 0; i+1 < len(p.Captions) && len(p.CaptionTailJoins) < 16; i++ {
		a, b := p.Captions[i], p.Captions[i+1]
		cut := displayTailBreak(*p, a, b)
		if cut == 0 {
			continue
		}
		for k+1 < len(tokens) && frameCeil(tokens[k+1].StartMS) < b.StartFrame {
			k++
		}
		if k+1 >= len(tokens) || tokens[k].Segment != tokens[k+1].Segment ||
			frameCeil(tokens[k].EndMS) != a.EndFrame || frameCeil(tokens[k+1].StartMS) != b.StartFrame {
			continue
		}
		origin := sort.Search(len(tokens), func(i int) bool { return frameCeil(tokens[i].StartMS) >= a.StartFrame })
		if origin >= len(tokens) || origin > k || frameCeil(tokens[origin].StartMS) != a.StartFrame || tokens[origin].Segment != tokens[k].Segment {
			continue
		}
		var tail strings.Builder
		hit := false
		for j := k + 1; j < len(tokens) && tokens[j].Segment == tokens[k].Segment; j++ {
			end := frameCeil(tokens[j].EndMS)
			if end > b.EndFrame {
				break
			}
			tail.WriteString(tokens[j].Text)
			if end == b.EndFrame {
				hit = true
				break
			}
		}
		if !hit || strings.TrimSpace(tail.String()) != b.Text || utf8.RuneCountInString(b.Text) > 3 {
			continue
		}
		p.CaptionTailJoins = append(p.CaptionTailJoins, CaptionTailJoin{i, cut})
		i++
	}
	_, err = p.DisplayCaptions()
	return err
}

func (p EditingPlan) DisplayCaptions() ([]DisplayCaption, error) {
	if len(p.CaptionTailJoins) > 16 {
		return nil, errors.New("too many caption-tail joins")
	}
	out := make([]DisplayCaption, 0, len(p.Captions))
	pending := p.CaptionTailJoins
	for i := 0; i < len(p.Captions); i++ {
		a := p.Captions[i]
		if len(pending) == 0 || i < pending[0].Earlier {
			out = append(out, DisplayCaption{EditingCaption: a})
			continue
		}
		j := pending[0]
		if i != j.Earlier || i+1 >= len(p.Captions) || j.BreakAfter <= 0 {
			return nil, errors.New("invalid caption-tail join index")
		}
		b := p.Captions[i+1]
		if displayTailBreak(p, a, b) != j.BreakAfter {
			return nil, errors.New("unbounded caption-tail layout")
		}
		out = append(out, DisplayCaption{EditingCaption{StartFrame: a.StartFrame, EndFrame: b.EndFrame, Text: a.Text + b.Text}, j.BreakAfter})
		pending = pending[1:]
		i++
	}
	if len(pending) > 0 {
		return nil, errors.New("unconsumed caption-tail join")
	}
	return out, nil
}
