package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

//go:embed tools/asr/window_review.py
var asrWindowScript []byte

const asrReviewReasonMaxBytes = 1200
const asrWindowBatchLimit = 64

type asrWindow struct {
	First   int   `json:"first_segment"`
	End     int   `json:"end_segment"`
	StartMS int64 `json:"start_ms"`
	EndMS   int64 `json:"end_ms"`
}
type asrHypothesis struct {
	Window      asrWindow                   `json:"window"`
	Alternative []videoingest.SpeechSegment `json:"alternative"`
}
type asrWindowVerdict struct {
	Window     int    `json:"window"`
	Choice     string `json:"choice"`
	Reason     string `json:"reason"`
	FocusWords []int  `json:"focus_words,omitempty"`
}

// The reviewer selects one program-issued plan, not an unbounded word list.
// Decisions on disk retain the resolved word IDs for existing replay logic.
type asrWindowChoice struct {
	Window int    `json:"window"`
	Choice string `json:"choice"`
	Reason string `json:"reason"`
	Focus  string `json:"focus_plan"`
}

type asrWindowFocusPlan struct {
	ID      string `json:"id"`
	Targets []int  `json:"word_ids"`
	Batches int    `json:"batches"`
}

func rankedASRFocusPlans(segs []videoingest.SpeechSegment) []asrWindowFocusPlan {
	type rank struct {
		id        int
		mandatory bool
		prob      float64
	}
	var candidates []rank
	for i, word := range speechWords(segs) {
		if word.End <= word.Start {
			continue
		}
		long := math.Round((word.End-word.Start)*1000) >= 1000
		candidates = append(candidates, rank{i, long, word.Probability})
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].mandatory != candidates[j].mandatory {
			return candidates[i].mandatory
		}
		return candidates[i].prob < candidates[j].prob
	})
	var required, flagged []int
	for _, w := range candidates {
		if w.mandatory {
			required = append(required, w.id)
		}
		if w.mandatory || w.prob > 0 && w.prob <= asrFocusLowConfidence {
			flagged = append(flagged, w.id)
		}
	}
	// Too many compulsory long tokens cannot be dropped just to satisfy the
	// budget. No offered plan means unresolved review, not implicit retain.
	if len(required) > maxGroupedASRFocusTargets {
		return nil
	}
	plans := []asrWindowFocusPlan{}
	add := func(id string, ids []int) {
		if len(ids) == 0 || len(ids) > maxGroupedASRFocusTargets {
			return
		}
		plans = append(plans, asrWindowFocusPlan{id, ids, (len(ids) + maxASRFocusTargets - 1) / maxASRFocusTargets})
	}
	top := append([]int(nil), required...)
	for _, w := range candidates {
		if len(top) >= maxASRFocusTargets {
			break
		}
		if !w.mandatory {
			top = append(top, w.id)
		}
	}
	add("priority", top)
	if len(flagged) > len(top) {
		add("all_flagged", flagged)
	}
	return plans
}

func asrChoiceWithFocus(c asrWindowChoice, plans []asrWindowFocusPlan) (asrWindowVerdict, error) {
	out := asrWindowVerdict{Window: c.Window, Choice: c.Choice, Reason: c.Reason}
	if c.Choice != "uncertain" {
		if c.Focus != "" {
			return out, errors.New("only uncertain ASR windows may select a focus plan")
		}
		return out, nil
	}
	for _, selected := range plans {
		if c.Focus == selected.ID && len(selected.Targets) > 0 {
			out.FocusWords = append([]int(nil), selected.Targets...)
			return out, nil
		}
	}
	return out, errors.New("uncertain window requires one offered focus plan")
}

type asrWindowEvidence struct {
	Base       artifact.Ref       `json:"base"`
	Hypotheses artifact.Ref       `json:"hypotheses"`
	Decisions  []asrWindowVerdict `json:"decisions"`
	Result     artifact.Ref       `json:"result"`
	Focus      []asrFocusReceipt  `json:"focus,omitempty"`
}

// A provider may collapse an accidental transcript repetition into one
// indivisible, low-confidence token. Recall the surrounding audio for
// independent recognition; never synthesize a character boundary or a cut.
func suspiciousRepeatedASRToken(t videoingest.CutToken) bool {
	if t.Score <= 0 || t.Score > asrFocusLowConfidence {
		return false
	}
	text := []rune(strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.IsPunct(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, t.Text))
	// Very long uncertain tokens also warrant independent review. Bound
	// the substring comparison on untrusted provider text.
	if len(text) > 128 {
		return true
	}
	for i := 0; i+4 <= len(text); i++ {
		for n := 2; i+2*n <= len(text); n++ {
			if string(text[i:i+n]) == string(text[i+n:i+2*n]) {
				return true
			}
		}
	}
	return false
}

// Detect suspicious timing or indivisible repeated text on the whole-file ledger. Expand to neighboring
// segment boundaries so the independent recognition sees the restart context.
// This is targeted recall, not proof that all other words were recognized.
func suspiciousASRWindows(s videoingest.Speech, source videoingest.Source) ([]asrWindow, error) {
	tokens, err := videoingest.CutTokens(s, source)
	if err != nil {
		return nil, err
	}
	marked := make([]bool, len(s.Segments))
	for i, t := range tokens {
		if t.EndMS-t.StartMS >= 1000 || suspiciousRepeatedASRToken(t) {
			marked[t.Segment] = true
		}
		if i > 0 && t.StartMS-tokens[i-1].EndMS >= 750 {
			marked[t.Segment] = true
			marked[tokens[i-1].Segment] = true
		}
	}
	expanded := make([]bool, len(marked))
	for i, v := range marked {
		if v {
			for j := max(0, i-1); j < min(len(marked), i+2); j++ {
				expanded[j] = true
			}
		}
	}
	out := []asrWindow{}
	for i := 0; i < len(expanded); {
		if !expanded[i] {
			i++
			continue
		}
		end := i + 1
		for end < len(expanded) && expanded[end] && s.Segments[end].End-s.Segments[i].Start <= 30 {
			end++
		}
		a, b := int64(math.Round(s.Segments[i].Start*1000)), int64(math.Round(s.Segments[end-1].End*1000))
		if b-a > 30000 || a < 0 || b > source.DurationMS || a >= b || len(out) >= 64 {
			return nil, errors.New("ASR review window exceeds bounds")
		}
		out = append(out, asrWindow{First: i, End: end, StartMS: a, EndMS: b})
		i = end
	}
	return out, nil
}

// Validate each alternative independently, including original media clock and
// adjacent segment boundaries. No host-supplied words or timestamps enter it.
func applyASRWindowReview(base videoingest.Speech, source videoingest.Source, windows []asrWindow, alternatives []asrHypothesis, decisions []asrWindowVerdict) (videoingest.Speech, error) {
	if len(windows) != len(alternatives) || len(windows) != len(decisions) {
		return base, errors.New("incomplete ASR window review")
	}
	out := base
	out.Segments = []videoingest.SpeechSegment{}
	cursor := 0
	for i, w := range windows {
		h, d := alternatives[i], decisions[i]
		if h.Window != w || d.Window != i || strings.TrimSpace(d.Reason) == "" || len(d.Reason) > asrReviewReasonMaxBytes || w.First < cursor || w.End <= w.First || w.End > len(base.Segments) {
			return base, errors.New("unbound ASR window review")
		}
		if d.Choice == "uncertain" {
			count := len(speechWords(base.Segments[w.First:w.End]))
			if len(d.FocusWords) == 0 || len(d.FocusWords) > maxGroupedASRFocusTargets {
				return base, errors.New("uncertain ASR window has no bounded focus word IDs")
			}
			seen := map[int]bool{}
			for _, id := range d.FocusWords {
				if id < 0 || id >= count || seen[id] {
					return base, errors.New("invalid uncertain ASR focus word IDs")
				}
				seen[id] = true
			}
		} else if len(d.FocusWords) > 0 {
			return base, errors.New("non-uncertain ASR verdict includes focus word IDs")
		}
		out.Segments = append(out.Segments, base.Segments[cursor:w.First]...)
		switch d.Choice {
		case "retain":
			out.Segments = append(out.Segments, base.Segments[w.First:w.End]...)
		case "replace":
			if len(h.Alternative) == 0 {
				return base, errors.New("empty alternate ASR cannot replace speech")
			}
			for _, seg := range h.Alternative {
				if seg.Start*1000 < float64(w.StartMS)-0.001 || seg.End*1000 > float64(w.EndMS)+0.001 {
					return base, errors.New("alternate ASR outside review window")
				}
				for _, word := range seg.Words {
					if word.Start*1000 < float64(w.StartMS)-0.001 || word.End*1000 > float64(w.EndMS)+0.001 {
						return base, errors.New("alternate word outside review window")
					}
				}
			}
			out.Segments = append(out.Segments, h.Alternative...)
		default:
			return base, errors.New("ASR window review uncertain")
		}
		cursor = w.End
	}
	out.Segments = append(out.Segments, base.Segments[cursor:]...)
	if _, err := videoingest.CutTokens(out, source); err != nil {
		return base, err
	}
	return out, nil
}

func reviewOriginalASR(ctx context.Context, store artifact.Store, p *decisionProvider, python, model, path, root string, source videoingest.Source, baseRef artifact.Ref) (artifact.Ref, artifact.Ref, error) {
	var empty artifact.Ref
	base, err := artifact.ReadJSON[videoingest.Speech](ctx, store, baseRef, maxArtifact)
	if err != nil {
		return empty, empty, err
	}
	windows, err := suspiciousASRWindows(base, source)
	if err != nil {
		return empty, empty, err
	}
	if len(windows) == 0 {
		return baseRef, empty, nil
	}
	dir := filepath.Join(root, "original-asr-review")
	alternatives, err := recognizeASRWindows(ctx, python, model, path, dir, base, windows, asrWindowBatchLimit)
	if err != nil {
		return empty, empty, err
	}
	if len(alternatives) != len(windows) {
		return empty, empty, errors.New("incomplete independent ASR coverage")
	}
	altRef, err := saveJSON(ctx, store, alternatives)
	if err != nil {
		return empty, empty, err
	}
	batches, err := parallelDecisions(ctx, p, (len(windows)+3)/4, func(ctx context.Context, batch int) ([]asrWindowVerdict, error) {
		i := batch * 4
		end := min(i+4, len(windows))
		input := []map[string]any{}
		focusPlans := make([][]asrWindowFocusPlan, end-i)
		for j := i; j < end; j++ {
			w := windows[j]
			if alternatives[j].Window != w {
				return nil, errors.New("ASR window identity mismatch")
			}
			focusPlans[j-i] = rankedASRFocusPlans(base.Segments[w.First:w.End])
			input = append(input, map[string]any{"window": j, "range": w, "original": base.Segments[w.First:w.End], "original_word_ids": focusWordInput(base.Segments[w.First:w.End]), "independent": alternatives[j].Alternative, "offered_focus_plans": focusPlans[j-i]})
		}
		contract := decisionSpecification{Schema: "agentfactory.decision-spec/v1", OutputKind: "asr_window_verdicts", Constraints: map[string]any{"window_ids_in_order": cueNumbers(i, end), "choice_values": []string{"retain", "replace", "uncertain"}, "uncertain_requires_one_offered_focus_plan_id": true, "focus_targets_per_local_batch": maxASRFocusTargets, "reason_max_bytes": asrReviewReasonMaxBytes}}
		raw, err := decisionInput(map[string]any{"windows": input}, contract)
		if err != nil || len(raw) > 180<<10 {
			return nil, errors.New("ASR review prompt exceeds budget")
		}
		prompt := "Compare the whole-file ASR and independent short-window ASR hypotheses. Prefer the hypothesis that preserves all utterances, including false starts and repeated takes (do NOT edit speech yet). Check missing unique facts, numbers, negation and clipped window-edge words. A longer hypothesis is not automatically better. Select retain or replace the ENTIRE window only if supported by the two measured hypotheses; uncertain if neither is reliable. For an uncertain window pick exactly one offered_focus_plans ID in focus_plan; select all_flagged only when the broader listed evidence is necessary. The host partitions probe work; never write a list of word IDs. If no independent hypothesis is supplied, do not guess a replacement. Non-uncertain items must use an empty focus_plan. Do not invent text or claim to hear audio. Return a result array only, e.g. [{\"window\":0,\"choice\":\"retain\",\"reason\":\"Original preserves the wording.\",\"focus_plan\":\"\"}]. Use the assigned IDs in order, no items wrapper. INPUT:\n" + string(raw)
		r, err := decideJSON(ctx, p, "asr-window-review", prompt, func(r []asrWindowChoice) error {
			if len(r) != end-i {
				return errors.New("missing window verdict")
			}
			for k, d := range r {
				if d.Window != i+k || strings.TrimSpace(d.Reason) == "" || len(d.Reason) > asrReviewReasonMaxBytes || (d.Choice != "retain" && d.Choice != "replace" && d.Choice != "uncertain") {
					return errors.New("invalid window verdict")
				}
				resolved, err := asrChoiceWithFocus(d, focusPlans[k])
				if err != nil {
					return err
				}
				if d.Choice == "uncertain" {
					if _, err := groupedFocusASRWindows(base, windows[i+k], resolved.FocusWords); err != nil {
						return err
					}
				}
			}
			return nil
		}, contract)
		if err != nil {
			return nil, err
		}
		out := make([]asrWindowVerdict, 0, len(r))
		for k, choice := range r {
			d, err := asrChoiceWithFocus(choice, focusPlans[k])
			if err != nil {
				return nil, err
			}
			out = append(out, d)
		}
		return out, nil
	})
	if err != nil {
		return empty, empty, err
	}
	decisions := []asrWindowVerdict{}
	for _, batch := range batches {
		decisions = append(decisions, batch...)
	}
	// Keep measured hypotheses immutable. Fused alternatives are derived only
	// from explicit source-bound focus decisions.
	selected := append([]asrHypothesis{}, alternatives...)
	resolved := append([]asrWindowVerdict{}, decisions...)
	type focusJob struct {
		window  int
		first   int
		end     int
		reason  string
		targets []int
	}
	jobs := []focusJob{}
	probes := []asrWindow{}
	for i, d := range decisions {
		if d.Choice != "uncertain" {
			continue
		}
		focused, err := groupedFocusASRWindows(base, windows[i], d.FocusWords)
		if err != nil {
			return empty, empty, err
		}
		jobs = append(jobs, focusJob{window: i, first: len(probes), end: len(probes) + len(focused), reason: d.Reason, targets: append([]int{}, d.FocusWords...)})
		probes = append(probes, focused...)
	}
	// Group all independent focus probes into bounded ASR calls rather than
	// loading the model and decoding the source for each uncertain parent.
	measured := []asrHypothesis{}
	for i := 0; i < len(probes); i += asrWindowBatchLimit {
		end := min(i+asrWindowBatchLimit, len(probes))
		out, err := recognizeASRWindows(ctx, python, model, path, filepath.Join(root, fmt.Sprintf("asr-focus-batch-%02d", i/asrWindowBatchLimit)), base, probes[i:end], asrWindowBatchLimit)
		if err != nil {
			return empty, empty, err
		}
		if len(out) != end-i {
			return empty, empty, errors.New("incomplete focus batch coverage")
		}
		for j, h := range out {
			if h.Window != probes[i+j] {
				return empty, empty, errors.New("focus batch window differs")
			}
		}
		measured = append(measured, out...)
	}
	type focusResult struct {
		fused   []videoingest.SpeechSegment
		receipt asrFocusReceipt
	}
	fusions, err := parallelDecisions(ctx, p, len(jobs), func(ctx context.Context, i int) (focusResult, error) {
		j := jobs[i]
		fused, receipt, err := resolveASRFocus(ctx, store, p, base, source, windows[j.window], j.window, j.reason, j.targets, measured[j.first:j.end])
		return focusResult{fused: fused, receipt: receipt}, err
	})
	if err != nil {
		return empty, empty, err
	}
	receipts := []asrFocusReceipt{}
	for i, f := range fusions {
		window := jobs[i].window
		receipts = append(receipts, f.receipt)
		selected[window].Alternative = f.fused
		resolved[window].Choice = "replace"
		resolved[window].FocusWords = nil
	}
	revised, err := applyASRWindowReview(base, source, windows, selected, resolved)
	if err != nil {
		return empty, empty, err
	}
	ref, err := saveJSON(ctx, store, revised)
	if err != nil {
		return empty, empty, err
	}
	e, err := saveJSON(ctx, store, asrWindowEvidence{Base: baseRef, Hypotheses: altRef, Decisions: decisions, Result: ref, Focus: receipts})
	return ref, e, err
}

func recognizeASRWindows(ctx context.Context, python, model, path, dir string, base videoingest.Speech, windows []asrWindow, batchSize int) ([]asrHypothesis, error) {
	if len(windows) == 0 || batchSize < 1 || batchSize > asrWindowBatchLimit {
		return nil, errors.New("ASR windows or batch size exceed configured bounds")
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		return nil, err
	}
	for name, data := range map[string][]byte{"faster_whisper_asr.py": roughCutASRScript, "window_review.py": asrWindowScript} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			return nil, err
		}
	}
	if err := writeLocalVideoJSON(filepath.Join(dir, "base.json"), base); err != nil {
		return nil, err
	}
	if err := writeLocalVideoJSON(filepath.Join(dir, "windows.json"), windows); err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, python, filepath.Join(dir, "window_review.py"), "--source", path, "--model-dir", model, "--base", filepath.Join(dir, "base.json"), "--windows", filepath.Join(dir, "windows.json"), "--output", filepath.Join(dir, "alternatives.json"), "--language", base.Language, "--batch-size", fmt.Sprint(batchSize))
	cmd.Env = append(os.Environ(), "HF_HUB_OFFLINE=1", "TRANSFORMERS_OFFLINE=1")
	log, err := os.OpenFile(filepath.Join(dir, "review.log"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return nil, err
	}
	cmd.Stdout, cmd.Stderr = log, log
	if err := errors.Join(cmd.Run(), log.Close()); err != nil {
		return nil, fmt.Errorf("independent ASR review failed: %w", err)
	}
	var alternatives []asrHypothesis
	if err := decodeCutFile(filepath.Join(dir, "alternatives.json"), &alternatives); err != nil {
		return nil, err
	}
	return alternatives, nil
}
