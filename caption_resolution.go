package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

// Caption resolution is deliberately a text/ASR draft, never an auditory
// acceptance receipt. Retain unresolved cues and expose their identifiers.
type captionResolution struct {
	Schema         string                 `json:"schema_version"`
	Preflight      artifact.Ref           `json:"preflight"`
	Verdicts       []captionVerdict       `json:"verdicts"`
	Uncertain      []int                  `json:"uncertain_cues"`
	Normalizations []captionNormalization `json:"normalizations,omitempty"`
}

func applyCaptionResolution(plan videoingest.EditingPlan, draft captionPreflight, choices []captionVerdict) ([]captionVerdict, []int, error) {
	if err := validateCaptionTextVerdicts(plan.Captions, 0, draft.Draft); err != nil {
		return nil, nil, err
	}
	out := append([]captionVerdict{}, draft.Draft...)
	uncertain := []int{}
	j := 0
	for i, v := range out {
		if v.Status != "uncertain" {
			continue
		}
		if j >= len(choices) || j >= len(draft.Probes) || draft.Probes[j].Window.First != i {
			return nil, nil, errors.New("incomplete caption resolution")
		}
		n := choices[j]
		if err := validateCaptionTextVerdicts(plan.Captions[i:i+1], i, []captionVerdict{n}); err != nil {
			return nil, nil, err
		}
		if n.Status == "uncertain" {
			uncertain = append(uncertain, i)
		}
		out[i] = n
		j++
	}
	if j != len(choices) || j != len(draft.Probes) {
		return nil, nil, errors.New("unexpected caption resolution choice")
	}
	texts := make([]string, len(out))
	for i, v := range out {
		texts[i] = v.After
	}
	if _, err := videoingest.ApplyCaptionText(plan, texts); err != nil {
		return nil, nil, err
	}
	return out, uncertain, nil
}

// Replay the exact preflight and resolution; only previously disputed cues
// may change. This remains a draft, not the final audio review.
func loadCaptionResolution(ctx context.Context, store artifact.Store, plan videoingest.EditingPlan, draft captionPreflight, preflightRef, ref artifact.Ref) (captionResolution, error) {
	e, err := artifact.ReadJSON[captionResolution](ctx, store, ref, maxArtifact)
	if err != nil || e.Schema != "agentfactory.caption-resolution/v1" || e.Preflight != preflightRef || len(e.Verdicts) != len(plan.Captions) || len(draft.Draft) != len(plan.Captions) {
		return e, errors.New("caption resolution evidence mismatch")
	}
	if err := validateCaptionNormalizations(e.Verdicts, e.Normalizations); err != nil {
		return e, err
	}
	for _, event := range e.Normalizations {
		if event.Cue < 0 || event.Cue >= len(e.Verdicts) {
			continue
		}
		e.Verdicts[event.Cue].After = event.Proposed
		e.Verdicts[event.Cue].Status = captionStatusUncertain
	}
	choices := []captionVerdict{}
	for i, v := range draft.Draft {
		if v.Status == "uncertain" {
			choices = append(choices, e.Verdicts[i])
		}
	}
	got, uncertain, err := applyCaptionResolution(plan, draft, choices)
	if err != nil || !sameRecipeJSON(got, e.Verdicts) || !sameRecipeJSON(uncertain, e.Uncertain) {
		return e, errors.New("caption resolution differs from replay")
	}
	return e, nil
}

func resolveCaptionPreflight(ctx context.Context, store artifact.Store, p *decisionProvider, record hfPlanRecord, h captionHypotheses, ref artifact.Ref, root string) (artifact.Ref, error) {
	var empty artifact.Ref
	draft, err := loadCaptionPreflight(ctx, store, record, h, ref)
	if err != nil {
		return empty, err
	}
	ctx, closeStage := p.textStage(ctx)
	defer closeStage()
	choices := []captionVerdict{}
	for i := 0; i < len(draft.Probes); {
		end, raw, err := captionBatch(p, i, len(draft.Probes), 6, func(end int) ([]byte, error) {
			input := []map[string]any{}
			shared := []captionHypothesis{}
			seen := map[int]bool{}
			for _, probe := range draft.Probes[i:end] {
				j := probe.Window.First
				item := map[string]any{"cue": j, "original_asr": draft.Draft[j].Before, "text_candidate": draft.Draft[j], "focused_asr": probe}
				context := h.Items[max(0, j-2):min(len(h.Items), j+3)]
				if p.acpText() {
					ids := []int{}
					for _, cue := range context {
						ids = append(ids, cue.Cue)
						if !seen[cue.Cue] {
							shared = append(shared, cue)
							seen[cue.Cue] = true
						}
					}
					item["context_cue_ids"] = ids
				} else {
					item["context"] = context
					item["hypotheses"] = h.Items[j]
				}
				input = append(input, item)
			}
			ids := make([]int, 0, end-i)
			for _, probe := range draft.Probes[i:end] {
				ids = append(ids, probe.Window.First)
			}
			data := map[string]any{"ordered_tasks": input}
			if p.acpText() {
				data["hypotheses_by_cue"] = shared
			}
			return decisionInput(data, captionResolutionSpecification(ids))
		})
		if err != nil || len(raw) > 180<<10 {
			return empty, errors.New("caption resolution prompt exceeds budget")
		}
		type result struct {
			Items []captionVerdict `json:"items"`
		}
		prompt := "Resolve only the disputed subtitle cues using the raw output ASR, prior text candidate, and measured original/output/focused ASR hypotheses. This is text/ASR evidence, not auditory verification. Correct obvious contextual homophones or preserve the best supported textual candidate. Preserve spoken meaning, numbers and negation; do not infer missing facts or invent speaker names. If independently recognized text and context remain inconclusive, use uncertain; after must still contain the best textual candidate, which may be the raw output ASR only when no defensible correction exists. Return JSON {items:[{cue,before,after,status:retain|correct|uncertain,reason}]} in supplied order; before exactly the raw output_asr, respect output_specification for cue IDs and maximum text length. Explain evidence rather than claiming to hear audio. INPUT:\n" + string(raw)
		r, err := decideJSON[result](ctx, p, "caption-focused-resolution", prompt, func(r result) error {
			if len(r.Items) != end-i {
				return errors.New("missing caption resolution choices")
			}
			for k, v := range r.Items {
				j := draft.Probes[i+k].Window.First
				v = r.Items[k]
				if err := validateCaptionTextVerdicts(record.Plan.Captions[j:j+1], j, []captionVerdict{v}); err != nil {
					return err
				}
				texts := make([]string, len(record.Plan.Captions))
				for l, c := range record.Plan.Captions {
					texts[l] = c.Text
				}
				texts[j] = v.After
				if _, err := videoingest.ApplyCaptionText(record.Plan, texts); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return empty, err
		}
		choices = append(choices, r.Items...)
		i = end
	}
	verdicts, uncertain, err := applyCaptionResolution(record.Plan, draft, choices)
	if err != nil {
		return empty, err
	}
	e := captionResolution{Schema: "agentfactory.caption-resolution/v1", Preflight: ref, Verdicts: verdicts, Uncertain: uncertain}
	out, err := saveJSON(ctx, store, e)
	if err != nil {
		return empty, err
	}
	if err := writeLocalVideoJSON(filepath.Join(root, "caption-resolution.json"), e); err != nil {
		return empty, err
	}
	if err := writeLocalVideoJSON(filepath.Join(root, "caption-resolution-ref.json"), out); err != nil {
		return empty, err
	}
	var srt strings.Builder
	clock := func(frame int64) string {
		ms := (frame*1000 + 15) / 30
		return fmt.Sprintf("%02d:%02d:%02d,%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
	}
	for i, c := range record.Plan.Captions {
		fmt.Fprintf(&srt, "%d\n%s --> %s\n%s\n\n", i+1, clock(c.StartFrame), clock(c.EndFrame), verdicts[i].After)
	}
	if err := os.WriteFile(filepath.Join(root, "caption-draft-not-approved.srt"), []byte(srt.String()), 0600); err != nil {
		return empty, err
	}
	return out, nil
}

// captionTextEvidence preserves the reviewed text and its source-bound
// hypotheses without presenting it as audio verification.
type captionTextEvidence struct {
	Schema     string       `json:"schema"`
	Preflight  artifact.Ref `json:"preflight"`
	Resolution artifact.Ref `json:"resolution"`
}

func replayCaptionTextDecision(ctx context.Context, store artifact.Store, record hfPlanRecord, ref artifact.Ref) (hfPlanRecord, error) {
	e, err := artifact.ReadJSON[captionTextEvidence](ctx, store, ref, maxArtifact)
	if err != nil || e.Schema != "agentfactory.caption-text-evidence/v1" {
		return record, errors.New("invalid caption text evidence")
	}
	draft, err := artifact.ReadJSON[captionPreflight](ctx, store, e.Preflight, maxArtifact)
	if err != nil {
		return record, err
	}
	h, err := artifact.ReadJSON[captionHypotheses](ctx, store, draft.Hypotheses, maxArtifact)
	if err != nil {
		return record, err
	}
	draft, err = loadCaptionPreflight(ctx, store, record, h, e.Preflight)
	if err != nil {
		return record, err
	}
	resolution, err := loadCaptionResolution(ctx, store, record.Plan, draft, e.Preflight, e.Resolution)
	if err != nil {
		return record, err
	}
	texts := make([]string, len(resolution.Verdicts))
	for i, v := range resolution.Verdicts {
		texts[i] = v.After
	}
	record.Plan, err = videoingest.ApplyCaptionText(record.Plan, texts)
	if err != nil {
		return record, err
	}
	record.CaptionTextEvidence = &ref
	return record, nil
}
func applyCaptionTextDecision(ctx context.Context, store artifact.Store, record hfPlanRecord, preflight, resolution artifact.Ref) (hfPlanRecord, error) {
	ref, err := saveJSON(ctx, store, captionTextEvidence{Schema: "agentfactory.caption-text-evidence/v1", Preflight: preflight, Resolution: resolution})
	if err != nil {
		return record, err
	}
	return replayCaptionTextDecision(ctx, store, record, ref)
}
