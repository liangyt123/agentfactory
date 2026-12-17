package main

import (
	"context"
	"errors"
	"strings"
	"unicode"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

type captionHypothesis struct {
	Cue            int    `json:"cue"`
	Actual         string `json:"output_asr"`
	Original       string `json:"projected_original_asr"`
	SourceWords    []int  `json:"source_word_ids"`
	CrossesEdge    bool   `json:"word_crosses_cue_edge"`
	Classification string `json:"classification"`
}

type captionHypotheses struct {
	Schema                string              `json:"schema_version"`
	Base                  string              `json:"base_plan_sha256"`
	Media                 artifact.Ref        `json:"media"`
	Transcript            artifact.Ref        `json:"output_transcript"`
	Original              artifact.Ref        `json:"original_transcript"`
	Approval              artifact.Ref        `json:"approval"`
	Items                 []captionHypothesis `json:"items"`
	UnassignedSourceWords []int               `json:"unassigned_source_word_ids"`
}

func comparableCaption(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.IsPunct(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, s)
}

// Compare the two independently measured ASR hypotheses at the actual output
// clock. Overlap is evidence, not permission to change speech or cue timing.
// Words crossing a cue edge are explicitly flagged rather than split.
func alignCaptionHypotheses(cues []videoingest.EditingCaption, tokens []videoingest.CutToken, ids []int) ([]captionHypothesis, []int, error) {
	if len(tokens) != len(ids) || len(cues) == 0 {
		return nil, nil, errors.New("invalid caption alignment inputs")
	}
	out := make([]captionHypothesis, len(cues))
	for i, c := range cues {
		if c.StartFrame < 0 || c.EndFrame <= c.StartFrame || i > 0 && c.StartFrame < cues[i-1].EndFrame {
			return nil, nil, errors.New("invalid caption clock")
		}
		out[i] = captionHypothesis{Cue: i, Actual: c.Text, SourceWords: []int{}}
	}
	unassigned := []int{}
	j := 0
	for k, t := range tokens {
		a, b := t.StartMS*30, t.EndMS*30
		for j < len(cues) && cues[j].EndFrame*1000 <= a {
			j++
		}
		best, bestOverlap := -1, int64(0)
		for i := j; i < len(cues) && cues[i].StartFrame*1000 < b; i++ {
			n := min(b, cues[i].EndFrame*1000) - max(a, cues[i].StartFrame*1000)
			if n > bestOverlap {
				best, bestOverlap = i, n
			}
		}
		if best < 0 {
			unassigned = append(unassigned, ids[k])
			continue
		}
		h := &out[best]
		h.CrossesEdge = h.CrossesEdge || a < cues[best].StartFrame*1000 || b > cues[best].EndFrame*1000
		h.SourceWords = append(h.SourceWords, ids[k])
		h.Original += t.Text
	}
	for i := range out {
		h := &out[i]
		h.Original = strings.TrimSpace(h.Original)
		switch {
		case h.Original == "":
			h.Classification = "no_aligned_original"
		case comparableCaption(h.Actual) == comparableCaption(h.Original):
			h.Classification = "asr_agrees_not_audio_verified"
		default:
			h.Classification = "asr_disagrees"
		}
	}
	return out, unassigned, nil
}

func measureCaptionHypotheses(ctx context.Context, store artifact.Store, record hfPlanRecord, export roughCutExport) (captionHypotheses, error) {
	var out captionHypotheses
	if record.Media == nil || record.Plan.SourceSHA256 != export.Receipt.VideoSHA256 {
		return out, errors.New("caption hypotheses require bound roughcut media")
	}
	base, err := captionBaseDigest(record)
	if err != nil {
		return out, err
	}
	plan, approval, err := loadCutDecisionInputs(ctx, store, export.Plan, export.Approval)
	if err != nil {
		return out, err
	}
	tokens, ids, err := projectedRetakeTokens(plan, approval)
	if err != nil {
		return out, err
	}
	items, unassigned, err := alignCaptionHypotheses(record.Plan.Captions, tokens, ids)
	if err != nil {
		return out, err
	}
	return captionHypotheses{Schema: "agentfactory.caption-hypotheses/v1", Base: base, Media: *record.Media, Transcript: record.Transcript, Original: plan.Transcript, Approval: export.Approval, Items: items, UnassignedSourceWords: unassigned}, nil
}
