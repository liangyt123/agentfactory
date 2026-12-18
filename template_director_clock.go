package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

var directorUncertainty = regexp.MustCompile(`不|没有|并非|尚未|可能|是否|假设|据说|传闻|[?？]`)

var qualifiedAmount = regexp.MustCompile(`(?:超过|不低于|不少于|高于|低于|不足|接近|大约|约|超|近|至少|至多)[0-9]+(?:[.][0-9]+)?[%％]?`)
var forwardTarget = regexp.MustCompile(`预计|预期|预测|未来|目标|计划|明年|未达到`)

// Avoid treating the introductory enumerator “一” in “一个是…” as
// a part of an unrelated quantity; keep every explicit measured value.
var directorQuantities = regexp.MustCompile(`[0-9]+(?:[.][0-9]+)?[%％]?|[零〇一二三四五六七八九十百千万亿两]+(?:元|度|倍|个百分点|毫米|公里|吨|％|%)`)

const directorTimingPolicy = "approved-word-window/v1"
const directorLabelLag int64 = 6
const directorLabelHold int64 = 6

type sourceOnset struct {
	Frame int64
	Text  string
}
type directorClock struct {
	tableOnsets map[int]spokenRowOnset
	Cues        []videoingest.EditingCaption
	Words       []sourceOnset
}
type directorWindow struct {
	Cue   int    `json:"cue_id"`
	Word  int    `json:"word_id"`
	Text  string `json:"approved_excerpt"`
	First int64  `json:"first_frame"`
	Last  int64  `json:"last_frame"`
	Until int64  `json:"end_exclusive"`
}

func loadDirectorClock(ctx context.Context, store artifact.Store, r hfPlanRecord) (directorClock, error) {
	speech, err := captionSpeechForPlanning(ctx, store, r)
	if err != nil {
		return directorClock{}, err
	}
	return newDirectorClock(r.Plan, speech)
}

func newDirectorClock(plan videoingest.EditingPlan, s videoingest.Speech) (directorClock, error) {
	c := directorClock{Cues: plan.Captions}
	if err := videoingest.ValidateSpeech(s, videoingest.Source{SHA256: plan.SourceSHA256, DurationMS: plan.SourceDurationMS}); err != nil {
		return c, err
	}
	for _, a := range s.Segments {
		if a.WordTimingFallback {
			continue
		}
		for _, w := range a.Words {
			frame := int64(math.Ceil(w.Start*30 - 1e-8))
			if frame < 0 || frame >= plan.Frames {
				continue
			}
			if len(c.Words) >= 60000 {
				return directorClock{}, errors.New("approved word clock exceeds bounds")
			}
			c.Words = append(c.Words, sourceOnset{frame, w.Text})
		}
	}
	sort.SliceStable(c.Words, func(i, j int) bool { return c.Words[i].Frame < c.Words[j].Frame })
	return c, nil
}

func normalizedOnset(t string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.IsPunct(r) && !strings.ContainsRune("-%％．.", r) {
			return -1
		}
		return unicode.ToLower(r)
	}, t)
}

func (c directorClock) window(cue int, text string, start, end int64) (directorWindow, bool) {
	q := c.Cues[cue]
	v := directorWindow{Cue: cue, Text: text}
	if text == "" || standaloneDirectorOperator(text) || q.Text == text || !strings.Contains(q.Text, text) || directorUncertainty.MatchString(q.Text) && !directorUncertainty.MatchString(text) {
		return v, false
	}
	want := normalizedOnset(text)
	if want == "" || strings.Count(normalizedOnset(q.Text), want) != 1 {
		return v, false
	}
	index := sort.Search(len(c.Words), func(i int) bool { return c.Words[i].Frame >= q.StartFrame })
	var raw strings.Builder
	var byteWord []int
	for i := index; i < len(c.Words) && c.Words[i].Frame < q.EndFrame; i++ {
		token := normalizedOnset(c.Words[i].Text)
		raw.WriteString(token)
		for range len(token) {
			byteWord = append(byteWord, i)
		}
	}
	words := raw.String()
	first := strings.Index(words, want)
	if first < 0 || first != strings.LastIndex(words, want) {
		return v, false
	}
	if i := strings.IndexFunc(want, unicode.IsDigit); i >= 0 {
		for _, amount := range qualifiedAmount.FindAllString(q.Text, -1) {
			if !strings.Contains(text, amount) {
				return v, false
			}
		}
		if forwardTarget.MatchString(q.Text) && !forwardTarget.MatchString(text) {
			return v, false
		}
		right := first + len(want)
		if !slices.Equal(directorQuantities.FindAllString(q.Text, -1), directorQuantities.FindAllString(text, -1)) || i == 0 && first > 0 && strings.ContainsAny(words[first-1:first], "0123456789.-") || right < len(words) && strings.ContainsAny(words[right:right+1], "0123456789.%") {
			return v, false
		}
		first += i
	}
	v.Word = byteWord[first]
	onset := c.Words[v.Word].Frame
	v.First = max(start, onset)
	v.Until = min(end, q.EndFrame)
	v.Last = min(v.Until-directorLabelHold, onset+directorLabelLag)
	return v, v.First <= v.Last
}

func (c directorClock) windows(slots []sceneSlot) []directorWindow {
	out := []directorWindow{}
	for _, slot := range slots {
		for i, q := range c.Cues {
			if q.StartFrame >= slot.EndFrame || q.EndFrame <= slot.StartFrame {
				continue
			}
			cursor := sort.Search(len(c.Words), func(k int) bool { return c.Words[k].Frame >= max(q.StartFrame, slot.StartFrame) })
			for ; cursor < len(c.Words) && c.Words[cursor].Frame < min(q.EndFrame, slot.EndFrame); cursor++ {
				w := c.Words[cursor]
				win, ok := c.window(i, strings.TrimSpace(w.Text), slot.StartFrame, slot.EndFrame)
				if ok && win.Word == cursor {
					out = append(out, win)
				}
			}
		}
	}
	return out
}

func (c directorClock) check(s videoingest.Scene) error {
	for _, l := range s.Layers {
		start := s.StartFrame + int64(l.Delay)
		end := s.EndFrame
		if l.End != 0 {
			end = s.StartFrame + int64(l.End)
		}
		labels := []string{l.Text}
		if l.Graphic != nil {
			separators := 0
			for _, e := range l.Graphic.Elements {
				if e.Kind == "line" {
					separators++
				}
				if e.Kind == "arrow" || e.Kind == "line" && (e.Height != 0 || e.Width <= 0 || separators > 1) {
					return errors.New("director rejects ungrounded relation or trend mark")
				}
				labels = append(labels, e.Text)
			}
		}
		if len(l.Keyframes) > 0 || l.Box.Entry != 0 {
			for _, text := range labels {
				if text != "" {
					return errors.New("director labels must be static on the approved window")
				}
			}
		}
		for _, text := range labels {
			if text == "" {
				continue
			}
			ok := false
			for i, q := range c.Cues {
				if q.StartFrame > start {
					break
				}
				if q.EndFrame <= start {
					continue
				}
				win, found := c.window(i, text, s.StartFrame, s.EndFrame)
				if found && start >= win.First && start <= win.Last && end <= win.Until && end-start >= directorLabelHold {
					ok = true
					break
				}
			}
			if !ok {
				return fmt.Errorf("shot %d label lacks an on-time verified word window; adjust the label or keep a clean presenter shot", s.StartFrame)
			}
		}
	}
	return nil
}
