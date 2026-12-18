package main

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/liangyt123/agentfactory/videoingest"
)

// Protect concrete quantities; a Han numeral inside an ordinary expression
// is not automatically a monetary fact. It still requires acoustic support.
// Keep boundaries: 4 followed by 017 is not 40.17.
var captionAmount = regexp.MustCompile(`[+−-]?[0-9]+(?:\.[0-9]+)?[十百千万亿]*%?|[零〇一二三四五六七八九十百千万亿两点]+(?:美元|人民币|港币|欧元|英镑|日元|元|吨|公里|米|千克|小时|分钟|季度|季|周|秒|年|月|日|倍|百分点|基点|成|%)|[零〇一二三四五六七八九两][零〇一二三四五六七八九十百千万亿两点]*[百千万亿]`)

func amountsAgree(a, b string) bool {
	return slices.Equal(captionAmount.FindAllString(a, -1), captionAmount.FindAllString(b, -1))
}

type captionLetter struct {
	char                    rune
	start, end, probability float64
}

func captionLetters(c videoingest.EditingCaption, segments []videoingest.SpeechSegment) []captionLetter {
	var out []captionLetter
	for _, s := range segments {
		if s.WordTimingFallback || s.End*30 < float64(c.StartFrame) || s.Start*30 > float64(c.EndFrame) {
			continue
		}
		for _, w := range s.Words {
			mid := (w.Start + w.End) * 15
			if mid < float64(c.StartFrame) || mid >= float64(c.EndFrame) {
				continue
			}
			for _, r := range automationText(w.Text) {
				out = append(out, captionLetter{r, w.Start, w.End, w.Probability})
			}
		}
	}
	return out
}
func lettersText(t []captionLetter) string {
	var b strings.Builder
	for _, l := range t {
		b.WriteRune(l.char)
	}
	return b.String()
}

// Changed runs are derived from a monotonic longest common subsequence.
// On captions (<=28 scalars) the table is tiny. The general input is bounded
// before allocating; ambiguous matches are rejected by the timed anchors.
type captionEdit struct{ a, b, c, d int }

func captionEdits(a, b []rune) []captionEdit {
	n, m := len(a), len(b)
	d := make([][]int, n+1)
	for i := range d {
		d[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				d[i][j] = 1 + d[i+1][j+1]
			} else {
				d[i][j] = max(d[i+1][j], d[i][j+1])
			}
		}
	}
	var out []captionEdit
	i, j := 0, 0
	for i < n || j < m {
		if i < n && j < m && a[i] == b[j] {
			i++
			j++
			continue
		}
		p, q := i, j
		for i < n || j < m {
			if i < n && j < m && a[i] == b[j] {
				break
			}
			if j >= m || i < n && d[i+1][j] >= d[i][j+1] {
				i++
			} else {
				j++
			}
		}
		out = append(out, captionEdit{p, i, q, j})
	}
	return out
}

// Every changed span must be witnessed at its actual acoustic position,
// with a neighboring lexical anchor. A word recognized elsewhere in the cue
// cannot authorize a correction. Unchanged text is backed by the two source
// hypotheses, not demanded verbatim from the noisier focused decoder.
func captionEditsHeard(raw, candidate string, clock, focus []captionLetter) bool {
	a, b := []rune(raw), []rune(candidate)
	if len(a) == 0 || len(b) == 0 || len(a) > 128 || len(b) > 128 || (lettersText(clock) != raw && lettersText(clock) != candidate) {
		return false
	}
	edits := captionEdits(a, b)
	if len(edits) == 0 {
		return false
	}
	position := 0
	for _, e := range edits {
		left, right := e.c, e.d
		if e.a > 0 && left > 0 && a[e.a-1] == b[left-1] {
			left--
		}
		if e.b < len(a) && right < len(b) && a[e.b] == b[right] {
			right++
		}
		if (left == e.c && right == e.d) || (e.c == e.d && (left == e.c || right == e.d)) {
			return false
		}
		first, last := max(0, min(e.a, len(clock)-1)), max(0, min(e.b-1, len(clock)-1))
		if left < e.c {
			first = max(0, e.a-1)
		}
		if right > e.d {
			last = min(len(clock)-1, e.b)
		}
		if lettersText(clock) == candidate {
			first, last = max(0, min(left, len(clock)-1)), max(0, min(right-1, len(clock)-1))
		}
		lo, hi := clock[first].start-.22, clock[last].end+.22
		at := -1
		for k := max(0, position-2); k+right-left <= len(focus); k++ {
			ok := true
			for t, r := range b[left:right] {
				w := focus[k+t]
				mid := (w.start + w.end) / 2
				changed := left+t >= e.c && left+t < e.d || e.c == e.d
				if mid < lo || mid > hi || r != w.char || changed && w.probability <= asrFocusLowConfidence {
					ok = false
					break
				}
			}
			if ok {
				if at >= 0 {
					return false
				}
				at = k
			}
		}
		if at < 0 {
			return false
		}
		position = at + right - left
	}
	return true
}

func criticalFocusContradiction(raw, original, selected, focus string) bool {
	if !amountsAgree(raw, original) || !amountsAgree(selected, focus) {
		return true
	}
	// Avoid losing a negation, currency or period in an otherwise highly similar cue.
	return !slices.Equal(captionCriticalMarkers.FindAllString(selected, -1), captionCriticalMarkers.FindAllString(focus, -1))
}

func confirmedByCaptionProbe(c videoingest.EditingCaption, raw, original, selected string, probe asrHypothesis, clock []captionLetter) bool {
	words := captionLetters(c, probe.Alternative)
	focus := lettersText(words)
	if focus == "" || !amountsAgree(raw, original) {
		return false
	}
	if focus == selected {
		return true
	}
	if criticalFocusContradiction(raw, original, selected, focus) {
		return false
	}
	switch {
	case raw == original || selected == original:
		return captionEditsHeard(raw, selected, clock, words)
	case selected == raw:
		return captionEditsHeard(original, selected, clock, words)
	default:
		return false // Neither coarse hypothesis corroborates the proposed changed spans.
	}
}

// One genuine automatic retry from the same immutable audio but with the
// neighboring speech context removed. No synthetic hypothesis or guessed time.
func captionRecoveryWindows(plan videoingest.EditingPlan, conflict *automatedCaptionUnresolved) []asrWindow {
	var out []asrWindow
	for _, f := range conflict.Conflicts {
		if f.Reason == "numeric_value_changed" {
			continue
		} // retry cannot authorize a changed material amount
		c := plan.Captions[f.Cue]
		lo := c.StartFrame * 1000 / 30
		hi := min(plan.SourceDurationMS, (c.EndFrame*1000+29)/30)
		if hi > lo {
			out = append(out, asrWindow{First: f.Cue, End: f.Cue + 1, StartMS: lo, EndMS: hi})
		}
	}
	return out
}

// Drop an uncorroborated final hesitation only when it was added by the text
// reviewer, not present in the measured base, and the entire remaining
// candidate is heard in this cue. Do not remove question or polarity markers.
func focusWithoutAddedFiller(c videoingest.EditingCaption, raw, selected, display string, probe asrHypothesis) (string, bool) {
	spoken := lettersText(captionLetters(c, probe.Alternative))
	if spoken == "" || raw == selected {
		return "", false
	}
	for _, suffix := range []string{"啊", "呃", "嗯"} {
		if !strings.HasSuffix(selected, suffix) || strings.HasSuffix(raw, suffix) || strings.TrimSuffix(selected, suffix) != spoken {
			continue
		}
		body := strings.TrimRightFunc(display, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsPunct(r) })
		if !strings.HasSuffix(body, suffix) {
			continue
		}
		return strings.TrimSuffix(body, suffix) + display[len(body):], true
	}
	return "", false
}
