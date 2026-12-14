package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

// Focus probes straddle a suspicious long word with different context.
// Simply shortening the entire window can still hide a restarted phrase.
func focusASRWindows(base videoingest.Speech, w asrWindow) ([]asrWindow, error) {
	if w.First < 0 || w.End <= w.First || w.End > len(base.Segments) || w.StartMS < 0 || w.EndMS <= w.StartMS {
		return nil, errors.New("invalid focus parent")
	}
	out := []asrWindow{}
	seen := map[asrWindow]bool{}
	for _, seg := range base.Segments[w.First:w.End] {
		for _, word := range seg.Words {
			a, b := int64(math.Round(word.Start*1000)), int64(math.Round(word.End*1000))
			if b-a < 1000 {
				continue
			}
			mid := (a + b) / 2
			for _, bounds := range [][2]int64{{a - 1800, mid + 150}, {mid - 150, b + 2200}, {a - 1800, b - 200}, {a + 200, b + 2200}} {
				f := asrWindow{First: w.First, End: w.End, StartMS: max(w.StartMS, bounds[0]), EndMS: min(w.EndMS, bounds[1])}
				if f.EndMS-f.StartMS < 500 || f.EndMS-f.StartMS > 12000 || seen[f] {
					continue
				}
				seen[f] = true
				out = append(out, f)
			}
		}
	}
	if len(out) == 0 || len(out) > 16 {
		return nil, errors.New("uncertain ASR has no bounded long-word focus probes")
	}
	return out, nil
}

type asrFocusSpan struct {
	Probe int `json:"probe"`
	First int `json:"first"`
	End   int `json:"end_exclusive"`
}
type asrFocusPatch struct {
	First int            `json:"first"`
	End   int            `json:"end_exclusive"`
	Parts []asrFocusSpan `json:"parts"`
}
type asrFocusDecision struct {
	Status  string          `json:"status"`
	Reason  string          `json:"reason"`
	Patches []asrFocusPatch `json:"patches"`
}
type asrFocusReceipt struct {
	Window   int              `json:"window"`
	Probes   artifact.Ref     `json:"probes"`
	Decision asrFocusDecision `json:"decision"`
}

func speechWords(segs []videoingest.SpeechSegment) []videoingest.SpeechWord {
	out := []videoingest.SpeechWord{}
	for _, s := range segs {
		out = append(out, s.Words...)
	}
	return out
}

// Only combine actual measured words, never invent text, interpolate a
// timestamp or silently replace unaffected speech. The reviewer owns the
// semantic choice; these checks are necessary but not acoustic proof.
func fuseASRFocus(base videoingest.Speech, source videoingest.Source, w asrWindow, probes []asrHypothesis, d asrFocusDecision) ([]videoingest.SpeechSegment, error) {
	if d.Status != "resolved" || strings.TrimSpace(d.Reason) == "" || len(d.Reason) > 1200 || len(d.Patches) == 0 || len(d.Patches) > 16 {
		return nil, errors.New("ASR focus unresolved")
	}
	if w.First < 0 || w.End <= w.First || w.End > len(base.Segments) {
		return nil, errors.New("invalid focus parent")
	}
	original := base.Segments[w.First:w.End]
	words := speechWords(original)
	expected, err := focusASRWindows(base, w)
	if err != nil || len(expected) != len(probes) {
		return nil, errors.New("focus probe coverage differs")
	}
	for i, p := range probes {
		if p.Window != expected[i] {
			return nil, errors.New("focus probe identity differs")
		}
		for _, v := range speechWords(p.Alternative) {
			if v.Start*1000 < float64(p.Window.StartMS)-.001 || v.End*1000 > float64(p.Window.EndMS)+.001 {
				return nil, errors.New("focus word outside probe")
			}
		}
	}
	// Preserve original segment breaks when copying untouched words; start a
	// separate segment for each selected probe part so retakes stay visible.
	out := []videoingest.SpeechSegment{}
	add := func(ws []videoingest.SpeechWord) {
		if len(ws) == 0 {
			return
		}
		var text strings.Builder
		for _, v := range ws {
			text.WriteString(v.Text)
		}
		out = append(out, videoingest.SpeechSegment{Start: ws[0].Start, End: ws[len(ws)-1].End, Text: strings.TrimSpace(text.String()), Words: append([]videoingest.SpeechWord{}, ws...)})
	}
	copyOriginal := func(a, b int) {
		offset := 0
		for _, s := range original {
			end := offset + len(s.Words)
			l, r := max(a, offset), min(b, end)
			if l < r {
				add(words[l:r])
			}
			offset = end
		}
	}
	cursor := 0
	for _, p := range d.Patches {
		if p.First < cursor || p.End <= p.First || p.End > len(words) || p.End-p.First > 80 || len(p.Parts) == 0 || len(p.Parts) > 8 {
			return nil, errors.New("invalid fusion patch")
		}
		long := false
		for _, v := range words[p.First:p.End] {
			long = long || math.Round((v.End-v.Start)*1000) >= 1000
		}
		if !long {
			return nil, errors.New("focus patch does not cover suspicious word")
		}
		copyOriginal(cursor, p.First)
		var selected []videoingest.SpeechWord
		for _, part := range p.Parts {
			if part.Probe < 0 || part.Probe >= len(probes) {
				return nil, errors.New("unknown focus probe")
			}
			ws := speechWords(probes[part.Probe].Alternative)
			if part.First < 0 || part.End <= part.First || part.End > len(ws) {
				return nil, errors.New("invalid focus span")
			}
			chunk := ws[part.First:part.End]
			for _, v := range chunk {
				if math.Round((v.End-v.Start)*1000) >= 1000 || len(selected) > 0 && v.Start < selected[len(selected)-1].End {
					return nil, errors.New("unresolved long or overlapping focus word")
				}
				selected = append(selected, v)
			}
			add(chunk)
		}
		if math.Abs(selected[0].Start-words[p.First].Start) > .300 || math.Abs(selected[len(selected)-1].End-words[p.End-1].End) > .300 {
			return nil, errors.New("focus replacement shifts word boundary too far")
		}
		cursor = p.End
	}
	copyOriginal(cursor, len(words))
	// Every anomalous long word must be resolved, not merely one of them.
	for _, v := range speechWords(out) {
		if math.Round((v.End-v.Start)*1000) >= 1000 {
			return nil, errors.New("long word remains in uncertain window")
		}
	}
	candidate := base
	candidate.Segments = append(append(append([]videoingest.SpeechSegment{}, base.Segments[:w.First]...), out...), base.Segments[w.End:]...)
	if _, err := videoingest.CutTokens(candidate, source); err != nil {
		return nil, err
	}
	return out, nil
}

func focusWordInput(segs []videoingest.SpeechSegment) []map[string]any {
	out := []map[string]any{}
	for i, w := range speechWords(segs) {
		out = append(out, map[string]any{"i": i, "text": w.Text, "start": w.Start, "end": w.End})
	}
	return out
}

func resolveASRFocus(ctx context.Context, store artifact.Store, p *decisionProvider, base videoingest.Speech, source videoingest.Source, w asrWindow, window int, probes []asrHypothesis) ([]videoingest.SpeechSegment, asrFocusReceipt, error) {
	var receipt asrFocusReceipt
	ref, err := saveJSON(ctx, store, probes)
	if err != nil {
		return nil, receipt, err
	}
	input := []map[string]any{}
	for i, h := range probes {
		input = append(input, map[string]any{"probe": i, "range": h.Window, "words": focusWordInput(h.Alternative)})
	}
	contract := decisionSpecification{Schema: "agentfactory.decision-spec/v1", OutputKind: "asr_focus_decision", Constraints: map[string]any{"probe_ids": cueNumbers(0, len(probes)), "status_values": []string{"resolved", "uncertain"}, "uncertain_requires_empty_patches": true}}
	raw, err := decisionInput(map[string]any{"window": window, "original": focusWordInput(base.Segments[w.First:w.End]), "probes": input}, contract)
	if err != nil || len(raw) > 180<<10 {
		return nil, receipt, errors.New("focus review exceeds budget")
	}
	prompt := "Resolve the missing or merged speech around long words using the measured overlapping ASR probes. Preserve false starts and repetitions for later semantic editing. Use only exact original and probe word IDs, never invent text or times. Keep unaffected original words unchanged. For each contiguous patch of original word IDs (first inclusive,end_exclusive), choose ordered parts of probe words (probe,first,end_exclusive). Every patch must include an original long word, and its replacement must preserve unique spoken content, fit the original time interval within 300ms, have no overlapping words and no unresolved long word. All long words in this uncertain window must be resolved. Homophones remain ASR hypotheses, not proof. If evidence is insufficient return status uncertain. Do not claim to hear audio. Return JSON {status:resolved|uncertain,reason,patches:[{first,end_exclusive,parts:[{probe,first,end_exclusive}]}]}. INPUT:\n" + string(raw)
	d, err := decideJSON[asrFocusDecision](ctx, p, "asr-focus-fusion", prompt, func(d asrFocusDecision) error {
		if d.Status == "uncertain" && strings.TrimSpace(d.Reason) != "" && len(d.Reason) <= 1200 && len(d.Patches) == 0 {
			return nil
		}
		_, err := fuseASRFocus(base, source, w, probes, d)
		return err
	}, contract)
	if err != nil {
		return nil, receipt, err
	}
	receipt = asrFocusReceipt{Window: window, Probes: ref, Decision: d}
	out, err := fuseASRFocus(base, source, w, probes, d)
	if err != nil {
		return nil, receipt, fmt.Errorf("window %d: %w", window, err)
	}
	return out, receipt, nil
}
