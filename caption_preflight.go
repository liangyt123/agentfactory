package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

// Text reconciliation is a draft, not proof of listening or permission to
// render. The actual editorial audio gate remains independent.
type captionPreflight struct {
	Schema         string                 `json:"schema_version"`
	Base           string                 `json:"base_plan_sha256"`
	Hypotheses     artifact.Ref           `json:"hypotheses"`
	Draft          []captionVerdict       `json:"draft"`
	Probes         []asrHypothesis        `json:"focused_asr"`
	Normalizations []captionNormalization `json:"normalizations,omitempty"`
}

func captionProbeWindows(plan videoingest.EditingPlan, items []captionVerdict) ([]asrWindow, error) {
	if err := validateCaptionTextVerdicts(plan.Captions, 0, items); err != nil {
		return nil, err
	}
	windows := []asrWindow{}
	texts := make([]string, len(items))
	for i, v := range items {
		texts[i] = v.After
		if v.Status == "uncertain" {
			c := plan.Captions[i]
			a := max(int64(0), c.StartFrame*1000/30-800)
			b := min(plan.SourceDurationMS, (c.EndFrame*1000+29)/30+800)
			if b <= a || b-a > 30000 {
				return nil, errors.New("caption focus budget exceeded")
			}
			windows = append(windows, asrWindow{First: i, End: i + 1, StartMS: a, EndMS: b})
		}
	}
	if _, err := videoingest.ApplyCaptionText(plan, texts); err != nil {
		return nil, err
	}
	return windows, nil
}

func validateCaptionPreflight(record hfPlanRecord, h captionHypotheses, e captionPreflight) error {
	base, err := captionBaseDigest(record)
	if err != nil || e.Schema != "agentfactory.caption-preflight/v1" || e.Base != base || h.Base != base || h.Transcript != record.Transcript || len(h.Items) != len(record.Plan.Captions) {
		return errors.New("caption preflight base mismatch")
	}
	windows, err := captionProbeWindows(record.Plan, e.Draft)
	if err != nil || len(windows) != len(e.Probes) {
		return errors.New("caption preflight focus coverage mismatch")
	}
	if err := validateCaptionTextVerdicts(record.Plan.Captions, 0, e.Draft); err != nil {
		return err
	}
	if err := validateCaptionNormalizations(e.Draft, e.Normalizations); err != nil {
		return err
	}
	// Legacy checkpoints recorded proposals that the old normalizer discarded.
	// Replay the model's candidate; the current editorial decision owns wording.
	for _, event := range e.Normalizations {
		if event.OriginalStatus != "" {
			continue
		}
		if event.Cue < 0 || event.Cue >= len(e.Draft) || e.Draft[event.Cue].Cue != event.Cue ||
			e.Draft[event.Cue].Before != event.Kept || e.Draft[event.Cue].After != event.Kept ||
			event.Proposed == "" {
			return errors.New("invalid legacy caption proposal evidence")
		}
		e.Draft[event.Cue].After = event.Proposed
		e.Draft[event.Cue].Status = captionStatusUncertain
	}
	if err := validateCaptionTextVerdicts(record.Plan.Captions, 0, e.Draft); err != nil {
		return err
	}
	return validateCaptionASRWindows(windows, e.Probes)
}

func validateCaptionASRWindows(windows []asrWindow, probes []asrHypothesis) error {
	if len(windows) != len(probes) {
		return errors.New("caption focus coverage mismatch")
	}
	for i, p := range probes {
		w := windows[i]
		if p.Window != w {
			return errors.New("caption focus window differs")
		}
		last := float64(w.StartMS) / 1000
		for _, s := range p.Alternative {
			if math.IsNaN(s.Start) || math.IsNaN(s.End) || s.Start < last || s.End <= s.Start || s.End*1000 > float64(w.EndMS)+.001 {
				return errors.New("caption focus segment outside measured window")
			}
			last = s.End
			wordEnd := s.Start
			for _, word := range s.Words {
				if math.IsNaN(word.Start) || math.IsNaN(word.End) || word.Start+0.001 < wordEnd || word.End > s.End+0.001 || word.Start*1000 < float64(w.StartMS)-.001 || word.End*1000 > float64(w.EndMS)+.001 || word.End <= word.Start {
					return errors.New("caption focus word outside measured window")
				}
				wordEnd = word.End
			}
		}
	}
	return nil
}

func loadCaptionPreflight(ctx context.Context, store artifact.Store, record hfPlanRecord, h captionHypotheses, ref artifact.Ref) (captionPreflight, error) {
	e, err := artifact.ReadJSON[captionPreflight](ctx, store, ref, maxArtifact)
	if err != nil {
		return e, err
	}
	prior, err := artifact.ReadJSON[captionHypotheses](ctx, store, e.Hypotheses, maxArtifact)
	if err != nil || !sameRecipeJSON(prior, h) {
		return e, errors.New("caption preflight hypotheses changed")
	}
	return e, validateCaptionPreflight(record, h, e)
}

func buildCaptionPreflight(ctx context.Context, store artifact.Store, p *decisionProvider, record hfPlanRecord, h captionHypotheses, source, root, python, model string) (captionPreflight, artifact.Ref, error) {
	var empty artifact.Ref
	e := captionPreflight{Schema: "agentfactory.caption-preflight/v1", Base: h.Base, Draft: []captionVerdict{}, Probes: []asrHypothesis{}}
	base, err := captionBaseDigest(record)
	if err != nil || base != h.Base || h.Transcript != record.Transcript || len(h.Items) != len(record.Plan.Captions) {
		return e, empty, errors.New("caption preflight input mismatch")
	}
	identity, err := videoingest.RoughCutSource(ctx, source, videoingest.FFmpegToolchain{})
	if err != nil || identity.SHA256 != record.Plan.SourceSHA256 {
		return e, empty, errors.New("caption preflight source changed")
	}
	e.Hypotheses, err = saveJSON(ctx, store, h)
	if err != nil {
		return e, empty, err
	}
	ctx, closeStage := p.textStage(ctx)
	defer closeStage()
	// Review even agreeing ASR hypotheses: both can misrecognize domain terms.
	cues := record.Plan.Captions
	for i := 0; i < len(cues); {
		end, input, err := captionBatch(p, i, len(cues), 24, func(end int) ([]byte, error) {
			return decisionInput(map[string]any{"first": i, "end_exclusive": end, "context": h.Items[max(0, i-5):min(len(cues), end+5)]}, captionPreflightSpecification(cueNumbers(i, end)))
		})
		if err != nil {
			return e, empty, err
		}
		if len(input) > 180<<10 {
			return e, empty, fmt.Errorf("caption preflight cue batch %d..%d exceeds budget: %d bytes", i, end, len(input))
		}
		fmt.Fprintf(os.Stderr, "Caption text preflight batch: cues=%d..%d payload=%d bytes\n", i, end, len(input))
		var bound []captionVerdict
		prompt := "Text-only caption calibration: inspect every cue, including agreeing ASR hypotheses. Propose contextually supported spelling and domain terminology corrections without rewriting or fact-checking the speaker. Keep numbers, negations and meaning unchanged. If confidence is insufficient, mark uncertain but preserve the best textual candidate in after; focused ASR will receive both the raw ASR and this candidate. Use the unchanged original in after only when there is no defensible candidate. Retain means no obvious text issue, NOT verified audio. Correct and uncertain are text candidates only, not audio approval. Do not claim to have heard speech. Return every cue in [first,end_exclusive). " + captionChoiceOutput + " Respect output_specification for cue IDs and maximum text length. INPUT:\n" + string(input)
		_, err = decideJSON(ctx, p, "caption-text-preflight", prompt, func(r []captionChoice) error {
			bound, err = bindCaptionChoices(cues, cueNumbers(i, end), r)
			if err != nil {
				return err
			}
			candidate := append([]captionVerdict(nil), bound...)
			normalizeCaptionVerdicts(cues[i:end], i, candidate)
			return validateCaptionTextVerdicts(cues[i:end], i, candidate)
		}, captionPreflightSpecification(cueNumbers(i, end)))
		if err != nil {
			return e, empty, err
		}
		e.Normalizations = append(e.Normalizations, normalizeCaptionVerdicts(cues[i:end], i, bound)...)
		e.Draft = append(e.Draft, bound...)
		i = end
	}
	windows, err := captionProbeWindows(record.Plan, e.Draft)
	if err != nil {
		return e, empty, err
	}
	fmt.Fprintf(os.Stderr, "Caption focused ASR windows: count=%d batch_size=%d\n", len(windows), asrWindowBatchLimit)
	if len(windows) > 0 {
		speech, err := artifact.ReadJSON[videoingest.Speech](ctx, store, record.Transcript, maxArtifact)
		if err != nil {
			return e, empty, err
		}
		e.Probes, err = recognizeASRWindows(ctx, python, model, source, filepath.Join(root, "caption-focused-asr"), speech, windows, asrWindowBatchLimit)
		if err != nil {
			return e, empty, err
		}
	}
	if err := validateCaptionPreflight(record, h, e); err != nil {
		path := filepath.Join(root, "caption-preflight-rejected.json")
		if writeErr := writeLocalVideoJSON(path, e); writeErr != nil {
			return e, empty, errors.Join(err, fmt.Errorf("persist rejected caption preflight: %w", writeErr))
		}
		return e, empty, fmt.Errorf("%w (candidate evidence: %s)", err, path)
	}
	after, err := videoingest.RoughCutSource(ctx, source, videoingest.FFmpegToolchain{})
	if err != nil || after != identity {
		return e, empty, errors.New("caption preflight source changed")
	}
	ref, err := saveJSON(ctx, store, e)
	return e, ref, err
}
