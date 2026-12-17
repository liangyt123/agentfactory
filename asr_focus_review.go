package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const asrFocusLowConfidence = 0.65
const maxASRFocusProbes = 16
const maxASRFocusTargets = maxASRFocusProbes / 4
const maxGroupedASRFocusTargets = 16
const historicalTightASRContext = "tight-context/v1"

// Focus probes straddle a suspicious long or low-confidence word with
// different context. Simply shortening the entire window can still hide a
// restarted phrase.
func focusASRWindows(base videoingest.Speech, w asrWindow, targetIDs ...int) ([]asrWindow, error) {
	return focusASRWindowsForReplay(base, w, "", targetIDs...)
}

func focusASRWindowsForReplay(base videoingest.Speech, w asrWindow, version string, targetIDs ...int) ([]asrWindow, error) {
	if version != "" && version != historicalTightASRContext {
		return nil, errors.New("unknown historical ASR focus context version")
	}
	if w.First < 0 || w.End <= w.First || w.End > len(base.Segments) || w.StartMS < 0 || w.EndMS <= w.StartMS {
		return nil, errors.New("invalid focus parent")
	}
	if len(targetIDs) > maxASRFocusTargets {
		return nil, fmt.Errorf("ASR focus supports at most %d explicit target words", maxASRFocusTargets)
	}
	out := []asrWindow{}
	seen := map[asrWindow]bool{}
	type target struct {
		word videoingest.SpeechWord
	}
	longTargets := []target{}
	uncertainTargets := []target{}
	for _, seg := range base.Segments[w.First:w.End] {
		for _, word := range seg.Words {
			a, b := int64(math.Round(word.Start*1000)), int64(math.Round(word.End*1000))
			long := b-a >= 1000
			if long {
				longTargets = append(longTargets, target{word: word})
			} else if word.Probability > 0 && word.Probability <= asrFocusLowConfidence {
				uncertainTargets = append(uncertainTargets, target{word: word})
			}
		}
	}
	targets := longTargets
	if len(targetIDs) > 0 {
		allWords := speechWords(base.Segments[w.First:w.End])
		targets = nil
		seenTargets := map[int]bool{}
		for _, id := range targetIDs {
			if id < 0 || id >= len(allWords) || seenTargets[id] {
				return nil, errors.New("invalid focus target word IDs")
			}
			seenTargets[id] = true
			targets = append(targets, target{word: allWords[id]})
		}
	} else if len(targets) == 0 {
		sort.SliceStable(uncertainTargets, func(i, j int) bool {
			return uncertainTargets[i].word.Probability < uncertainTargets[j].word.Probability
		})
		if len(uncertainTargets) > maxASRFocusTargets {
			uncertainTargets = uncertainTargets[:maxASRFocusTargets]
		}
		targets = uncertainTargets
	}
	for _, target := range targets {
		word := target.word
		a, b := int64(math.Round(word.Start*1000)), int64(math.Round(word.End*1000))
		if b <= a {
			continue
		}
		mid := (a + b) / 2
		contexts := [4][2]int64{{a - 1800, mid + 150}, {mid - 150, b + 2200}, {a - 1800, b - 200}, {a + 200, b + 2200}}
		if version == historicalTightASRContext {
			contexts[2] = [2]int64{a - 800, b + 1500}
		}
		for _, bounds := range contexts {
			f := asrWindow{First: w.First, End: w.End, StartMS: max(w.StartMS, bounds[0]), EndMS: min(w.EndMS, bounds[1])}
			if f.EndMS-f.StartMS < 500 || f.EndMS-f.StartMS > 12000 || seen[f] {
				continue
			}
			seen[f] = true
			out = append(out, f)
		}
	}
	if len(out) == 0 || len(out) > maxASRFocusProbes {
		return nil, errors.New("uncertain ASR has no bounded long-word or low-confidence focus probes")
	}
	return out, nil
}

// Keep the local probe budget fixed per group. Larger selected plans are
// explicitly partitioned without dropping any of their requested words.
func groupedFocusASRWindows(base videoingest.Speech, w asrWindow, ids []int) ([]asrWindow, error) {
	if len(ids) > maxGroupedASRFocusTargets {
		return nil, errors.New("focus plan exceeds grouped ASR budget; inspect smaller windows")
	}
	if len(ids) <= maxASRFocusTargets {
		return focusASRWindows(base, w, ids...)
	}
	var all []asrWindow
	seenIDs := map[int]bool{}
	seenWindows := map[asrWindow]bool{}
	for i := 0; i < len(ids); i += maxASRFocusTargets {
		group := ids[i:min(i+maxASRFocusTargets, len(ids))]
		for _, id := range group {
			if seenIDs[id] {
				return nil, errors.New("duplicate word in grouped ASR focus plan")
			}
			seenIDs[id] = true
		}
		probes, err := focusASRWindows(base, w, group...)
		if err != nil {
			return nil, err
		}
		for _, probe := range probes {
			if !seenWindows[probe] {
				seenWindows[probe] = true
				all = append(all, probe)
			}
		}
	}
	return all, nil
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
	Window         int              `json:"window"`
	ContextVersion string           `json:"focus_context_version,omitempty"`
	Targets        []int            `json:"target_word_ids,omitempty"`
	Probes         artifact.Ref     `json:"probes"`
	Decision       asrFocusDecision `json:"decision"`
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
func fuseASRFocus(base videoingest.Speech, source videoingest.Source, w asrWindow, probes []asrHypothesis, d asrFocusDecision, targetIDs ...int) ([]videoingest.SpeechSegment, error) {
	return fuseASRFocusForReplay(base, source, w, probes, d, "", targetIDs...)
}

func fuseASRFocusForReplay(base videoingest.Speech, source videoingest.Source, w asrWindow, probes []asrHypothesis, d asrFocusDecision, version string, targetIDs ...int) ([]videoingest.SpeechSegment, error) {
	if version != "" && version != historicalTightASRContext {
		return nil, errors.New("unknown historical ASR focus context version")
	}
	if d.Status != "resolved" || strings.TrimSpace(d.Reason) == "" || len(d.Reason) > 1200 || len(d.Patches) == 0 || len(d.Patches) > 16 {
		return nil, errors.New("ASR focus unresolved")
	}
	if w.First < 0 || w.End <= w.First || w.End > len(base.Segments) {
		return nil, errors.New("invalid focus parent")
	}
	original := base.Segments[w.First:w.End]
	words := speechWords(original)
	var expected []asrWindow
	var err error
	if version == historicalTightASRContext {
		expected, err = focusASRWindowsForReplay(base, w, version, targetIDs...)
	} else {
		expected, err = groupedFocusASRWindows(base, w, targetIDs)
	}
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
	resolvedTargets := map[int]bool{}
	for _, p := range d.Patches {
		if p.First < cursor || p.End <= p.First || p.End > len(words) || p.End-p.First > 80 || len(p.Parts) == 0 || len(p.Parts) > 8 {
			return nil, errors.New("invalid fusion patch")
		}
		suspicious := false
		for _, v := range words[p.First:p.End] {
			suspicious = suspicious || math.Round((v.End-v.Start)*1000) >= 1000 || v.Probability > 0 && v.Probability <= asrFocusLowConfidence
		}
		coversTarget := false
		for _, id := range targetIDs {
			if p.First <= id && id < p.End {
				coversTarget = true
				resolvedTargets[id] = true
			}
		}
		if !suspicious && !coversTarget {
			return nil, errors.New("focus patch does not cover a suspicious or requested word")
		}
		copyOriginal(cursor, p.First)
		var selected []videoingest.SpeechWord
		measuredPart := false
		for _, part := range p.Parts {
			var ws []videoingest.SpeechWord
			if part.Probe == -1 && version == historicalTightASRContext {
				if part.First < p.First || part.End > p.End {
					return nil, errors.New("focus anchor outside patched original words")
				}
				for _, id := range targetIDs {
					if part.First <= id && id < part.End {
						return nil, errors.New("focus anchor cannot copy a disputed target")
					}
				}
				ws = words
			} else {
				if part.Probe < 0 || part.Probe >= len(probes) {
					return nil, errors.New("unknown focus probe")
				}
				measuredPart = true
				ws = speechWords(probes[part.Probe].Alternative)
			}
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
		if !measuredPart {
			return nil, errors.New("focus patch requires independently measured speech")
		}
		if math.Abs(selected[0].Start-words[p.First].Start) > .300 || math.Abs(selected[len(selected)-1].End-words[p.End-1].End) > .300 {
			return nil, errors.New("focus replacement shifts word boundary too far")
		}
		cursor = p.End
	}
	for _, id := range targetIDs {
		if id < 0 || id >= len(words) || !resolvedTargets[id] {
			return nil, errors.New("focus fusion left a requested word unresolved")
		}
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

func resolveASRFocus(ctx context.Context, store artifact.Store, p *decisionProvider, base videoingest.Speech, source videoingest.Source, w asrWindow, window int, reason string, targetIDs []int, probes []asrHypothesis) ([]videoingest.SpeechSegment, asrFocusReceipt, error) {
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
	raw, err := decisionInput(map[string]any{"window": window, "uncertainty_reason": reason, "target_word_ids": targetIDs, "original": focusWordInput(base.Segments[w.First:w.End]), "probes": input}, contract)
	if err != nil || len(raw) > 180<<10 {
		return nil, receipt, errors.New("focus review exceeds budget")
	}
	prompt := "Resolve only the disputed or merged speech identified by uncertainty_reason and target_word_ids, using the measured overlapping ASR probes. Preserve false starts and repetitions for later semantic editing. Use only exact original and probe word IDs, never invent text or times. Keep unaffected original words unchanged. For each contiguous patch of original word IDs (first inclusive,end_exclusive), choose ordered parts of probe words (probe,first,end_exclusive). Every requested target word must be covered by a patch. Replacement must preserve unique spoken content, fit the original time interval within 300ms, have no overlapping words, and resolve every long word in the window. Homophones remain ASR hypotheses, not proof. If evidence is insufficient return status uncertain with no patches. Do not claim to hear audio. Return JSON {status:resolved|uncertain,reason,patches:[{first,end_exclusive,parts:[{probe,first,end_exclusive}]}]}. INPUT:\n" + string(raw)
	d, err := decideJSON[asrFocusDecision](ctx, p, "asr-focus-fusion", prompt, func(d asrFocusDecision) error {
		if d.Status == "uncertain" && strings.TrimSpace(d.Reason) != "" && len(d.Reason) <= 1200 && len(d.Patches) == 0 {
			return nil
		}
		_, err := fuseASRFocus(base, source, w, probes, d, targetIDs...)
		return err
	}, contract)
	if err != nil {
		return nil, receipt, err
	}
	receipt = asrFocusReceipt{Window: window, Targets: append([]int{}, targetIDs...), Probes: ref, Decision: d}
	out, err := fuseASRFocus(base, source, w, probes, d, targetIDs...)
	if err != nil {
		return nil, receipt, fmt.Errorf("window %d: %w", window, err)
	}
	return out, receipt, nil
}
