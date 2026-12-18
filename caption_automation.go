package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/liangyt123/agentfactory/internal/captionorthography"
	"github.com/liangyt123/agentfactory/internal/studioengine"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const captionAutomationSchema = studioengine.AutomatedCaptionEvidenceSchema

type captionAutomationEvidence struct {
	Hypotheses artifact.Ref    `json:"aligned_asr_hypotheses"`
	Preflight  artifact.Ref    `json:"text_preflight"`
	Resolution artifact.Ref    `json:"focused_text_resolution"`
	RetryASR   []asrHypothesis `json:"isolated_retry_asr,omitempty"`
	ExtraASR   []asrHypothesis `json:"additional_focused_asr,omitempty"`
}

type automatedCaptionConflict struct {
	Cue    int    `json:"cue"`
	Reason string `json:"reason"`
}

type automatedCaptionUnresolved struct {
	Conflicts []automatedCaptionConflict `json:"conflicts"`
}

func (e *automatedCaptionUnresolved) Error() string {
	return fmt.Sprintf("caption_automation_unresolved: %v", e.Conflicts)
}

// Presentation punctuation may change, but decimal marks, arithmetic signs
// and percentages are not ignored when comparing recognized speech.
func automationText(s string) string {
	return strings.Map(func(r rune) rune {
		r = captionorthography.Fold(r)
		if r >= '０' && r <= '９' {
			return '0' + r - '０'
		}
		if r == '％' {
			return '%'
		}
		if r == '．' {
			return '.'
		}
		if unicode.IsSpace(r) || (unicode.IsPunct(r) && !strings.ContainsRune(".%+-", r)) {
			return -1
		}
		return unicode.ToLower(r)
	}, s)
}

var captionCriticalMarkers = regexp.MustCompile(`非gaap|归母净利润|归属净利润|净利润|毛利率|利用率|同比|环比|否定|季度|不是|没有|并非|否认|不含|不能|未达|无|不|未|非|负|[+−-]|美元|人民币|港元|港币|日元|欧元|英镑|亿元|万元|元|百分比|百分点|基点|倍|千克|公里|小时|分钟|秒|[a-z]+(-[a-z]+)?`)

func sameCriticalCaption(a, b string) bool {
	return amountsAgree(a, b) &&
		slices.Equal(captionCriticalMarkers.FindAllString(a, -1), captionCriticalMarkers.FindAllString(b, -1))
}

// Agreement on an unrecognized homophone is not contradictory evidence of an
// explicit period qualifier. Permit an insertion only if the entire candidate
// was independently recognized inside this cue and the earlier hypotheses
// stated neither alternate period. Never replace known units or polarity.
func addsPreviouslyUnrecognizedPeriod(raw, candidate string) bool {
	a := captionCriticalMarkers.FindAllString(raw, -1)
	b := captionCriticalMarkers.FindAllString(candidate, -1)
	if slices.Contains(a, "环比") || slices.Contains(a, "同比") || len(b) != len(a)+1 {
		return false
	}
	for i, token := range b {
		if (token == "环比" || token == "同比") && slices.Equal(a[:i], b[:i]) && slices.Equal(a[i:], b[i+1:]) {
			return true
		}
	}
	return false
}

func captionAutomationNeedsFocus(c videoingest.EditingCaption, h captionHypothesis, v captionVerdict) bool {
	a, o, candidate := automationText(c.Text), automationText(h.Original), automationText(v.After)
	return v.Status == captionStatusUncertain || o == "" || (a != o || candidate != a) && candidate != o ||
		!sameCriticalCaption(a, o) || !sameCriticalCaption(a, candidate)
}

func captionAutomationWindows(plan videoingest.EditingPlan, h captionHypotheses, d captionPreflight, r captionResolution) ([]asrWindow, error) {
	already := make(map[int]bool, len(d.Probes))
	for _, p := range d.Probes {
		already[p.Window.First] = true
	}
	v := append([]captionVerdict(nil), r.Verdicts...)
	for i, c := range plan.Captions {
		if !already[i] && captionAutomationNeedsFocus(c, h.Items[i], v[i]) {
			v[i].Status = captionStatusUncertain
		} else if v[i].Status == captionStatusUncertain {
			v[i].Status = captionStatusCorrect
			if v[i].Before == v[i].After {
				v[i].Status = captionStatusRetain
			}
		}
	}
	return captionProbeWindows(plan, v)
}

func chooseAutomatedCaptions(plan videoingest.EditingPlan, h captionHypotheses, d captionPreflight, r captionResolution, extra []asrHypothesis) ([]captionVerdict, error) {
	return chooseCaptionEvidence(plan, h, d, r, extra, nil, videoingest.Speech{})
}
func chooseCaptionEvidence(plan videoingest.EditingPlan, h captionHypotheses, d captionPreflight, r captionResolution, extra, retry []asrHypothesis, speech videoingest.Speech) ([]captionVerdict, error) {
	if len(plan.Captions) == 0 || len(h.Items) != len(plan.Captions) || len(r.Verdicts) != len(plan.Captions) {
		return nil, errors.New("caption automation requires full cue coverage")
	}
	w, err := captionAutomationWindows(plan, h, d, r)
	if err != nil || validateCaptionASRWindows(w, extra) != nil {
		return nil, errors.New("caption automation focused ASR is not bound to the requested cue windows")
	}
	probes := make(map[int]asrHypothesis, len(d.Probes)+len(extra))
	for _, p := range d.Probes {
		probes[p.Window.First] = p
	}
	for _, p := range extra {
		probes[p.Window.First] = p
	}
	var first *automatedCaptionUnresolved
	if len(retry) > 0 {
		_, err := chooseCaptionEvidence(plan, h, d, r, extra, nil, speech)
		if !errors.As(err, &first) || validateCaptionASRWindows(captionRecoveryWindows(plan, first), retry) != nil {
			return nil, errors.New("caption retry not bound to the unresolved original cue")
		}
	}
	retries := map[int]asrHypothesis{}
	for _, p := range retry {
		retries[p.Window.First] = p
	}
	out := append([]captionVerdict(nil), r.Verdicts...)
	var conflicts []automatedCaptionConflict
	for i, c := range plan.Captions {
		hyp, v := h.Items[i], out[i]
		raw, original, selected := automationText(c.Text), automationText(hyp.Original), automationText(v.After)
		if hyp.Cue != i || hyp.Actual != c.Text || v.Cue != i || (len(hyp.SourceWords) == 0 && original != "") {
			return nil, errors.New("caption automation lost exact source word binding")
		}
		clock := captionLetters(c, speech.Segments)
		if retry, ok := retries[i]; ok {
			if measured, ok := focusWithoutAddedFiller(c, raw, selected, v.After, retry); ok {
				v.After = measured
				out[i].After = measured
				selected = automationText(measured)
			}
		}
		heard := confirmedByCaptionProbe(c, raw, original, selected, probes[i], clock)
		if retry, ok := retries[i]; ok && !heard {
			heard = confirmedByCaptionProbe(c, raw, original, selected, retry, clock)
		}

		why := ""
		switch {
		case !amountsAgree(raw, selected):
			why = "numeric_value_changed"
		case !sameCriticalCaption(raw, selected) && (!heard || !addsPreviouslyUnrecognizedPeriod(raw, selected) || original != raw):
			why = "unit_polarity_metric_or_entity_conflict"
		case captionAutomationNeedsFocus(c, hyp, v) && !heard:
			why = "focused_asr_did_not_confirm_selected_text"
		case selected != raw && selected != original && !heard:
			why = "unsupported_wording_or_entity"
		case selected == raw && original != raw && !heard:
			why = "source_and_output_asr_disagree"
		}
		if why != "" {
			conflicts = append(conflicts, automatedCaptionConflict{i, why})
			continue
		}
		out[i].Status, out[i].Reason = captionStatusCorrect, "source-aligned automatic transcript reconciliation"
		if v.After == c.Text {
			out[i].Status = captionStatusRetain
		}
	}
	if len(conflicts) != 0 {
		return nil, &automatedCaptionUnresolved{Conflicts: conflicts}
	}
	return out, nil
}

func readCaptionAutomationInputs(ctx context.Context, store artifact.Store, record hfPlanRecord, h captionHypotheses, preflight, resolution artifact.Ref) (captionPreflight, captionResolution, error) {
	d, err := loadCaptionPreflight(ctx, store, record, h, preflight)
	if err != nil {
		return d, captionResolution{}, err
	}
	r, err := loadCaptionResolution(ctx, store, record.Plan, d, preflight, resolution)
	return d, r, err
}

func buildAutomatedCaptionDecision(ctx context.Context, store artifact.Store, record hfPlanRecord, h captionHypotheses, preflight, resolution artifact.Ref, source, root, python, model string) (hfPlanRecord, error) {
	base, err := captionBaseDigest(record)
	if err != nil {
		return record, err
	}
	identity, err := videoingest.RoughCutSource(ctx, source, videoingest.FFmpegToolchain{})
	if err != nil || identity.SHA256 != record.Plan.SourceSHA256 {
		return record, errors.New("caption automation source changed")
	}
	d, r, err := readCaptionAutomationInputs(ctx, store, record, h, preflight, resolution)
	if err != nil {
		return record, err
	}
	w, err := captionAutomationWindows(record.Plan, h, d, r)
	if err != nil {
		return record, err
	}
	ev := captionAutomationEvidence{Hypotheses: d.Hypotheses, Preflight: preflight, Resolution: resolution}
	speech, err := artifact.ReadJSON[videoingest.Speech](ctx, store, record.Transcript, maxArtifact)
	if err != nil {
		return record, err
	}
	if speech.SourceSHA256 != identity.SHA256 {
		return record, errors.New("caption transcript is not bound to actual roughcut")
	}
	if len(w) > 0 {
		ev.ExtraASR, err = recognizeASRWindows(ctx, python, model, source, filepath.Join(root, "caption-automation-focused-asr"), speech, w, asrWindowBatchLimit)
		if err != nil {
			return record, err
		}
	}
	verdicts, err := chooseCaptionEvidence(record.Plan, h, d, r, ev.ExtraASR, nil, speech)
	var first *automatedCaptionUnresolved
	if errors.As(err, &first) {
		windows := captionRecoveryWindows(record.Plan, first)
		if len(windows) > 0 {
			ev.RetryASR, err = recognizeASRWindows(ctx, python, model, source, filepath.Join(root, "caption-automation-retry-asr"), speech, windows, asrWindowBatchLimit)
			if err != nil {
				return record, err
			}
			verdicts, err = chooseCaptionEvidence(record.Plan, h, d, r, ev.ExtraASR, ev.RetryASR, speech)
		}
	}
	if after, err := videoingest.RoughCutSource(ctx, source, videoingest.FFmpegToolchain{}); err != nil || after != identity {
		return record, errors.New("caption automation source changed during focused ASR")
	}

	if err != nil {
		var conflict *automatedCaptionUnresolved
		if errors.As(err, &conflict) {
			blocked := struct {
				Schema    string                     `json:"schema"`
				Source    string                     `json:"source_sha256"`
				Evidence  captionAutomationEvidence  `json:"automation"`
				Conflicts []automatedCaptionConflict `json:"conflicts"`
			}{captionAutomationSchema, identity.SHA256, ev, conflict.Conflicts}
			if writeErr := writeLocalVideoJSON(filepath.Join(root, "caption-automation-blocked.json"), blocked); writeErr != nil {
				return record, errors.Join(err, writeErr)
			}
		}
		return record, err
	}
	ref, err := saveJSON(ctx, store, captionDecisionEvidence{Schema: captionAutomationSchema, SourceSHA: identity.SHA256, Transcript: record.Transcript, Base: base, Verdicts: verdicts, Automation: &ev})
	if err != nil {
		return record, err
	}
	return replayCaptionDecision(ctx, store, record, ref)
}

func replayAutomatedCaptionDecision(ctx context.Context, store artifact.Store, record hfPlanRecord, e captionDecisionEvidence) error {
	if e.Schema != captionAutomationSchema || e.Automation == nil || record.Media == nil {
		return errors.New("invalid automatic caption provenance")
	}
	media, err := artifact.ReadJSON[compositionMedia](ctx, store, *record.Media, maxArtifact)
	if err != nil || media.SchemaVersion != "agentfactory.rendered-media/v1" || media.VideoSHA256 != record.Plan.SourceSHA256 {
		return errors.New("caption automation rendered-media proof mismatch")
	}
	export, err := artifact.ReadJSON[roughCutExport](ctx, store, media.Export, maxArtifact)
	if err != nil || export.Receipt.SubtitleSHA256 != media.SubtitleSHA256 {
		return errors.New("caption automation export proof mismatch")
	}
	h, err := measureCaptionHypotheses(ctx, store, record, export)
	if err != nil {
		return err
	}
	a := e.Automation
	d, r, err := readCaptionAutomationInputs(ctx, store, record, h, a.Preflight, a.Resolution)
	if err != nil {
		return err
	}
	if d.Hypotheses != a.Hypotheses {
		return errors.New("caption automation hypotheses changed")
	}
	speech, err := artifact.ReadJSON[videoingest.Speech](ctx, store, record.Transcript, maxArtifact)
	if err != nil || speech.SourceSHA256 != record.Plan.SourceSHA256 {
		return errors.New("caption replay transcript clock mismatch")
	}
	verdicts, err := chooseCaptionEvidence(record.Plan, h, d, r, a.ExtraASR, a.RetryASR, speech)
	if err != nil {
		return err
	}
	if !sameRecipeJSON(verdicts, e.Verdicts) {
		return errors.New("caption automation outcome differs from immutable evidence")
	}
	return nil
}
