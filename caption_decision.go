package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"unicode/utf8"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const (
	captionStatusRetain    = "retain"
	captionStatusCorrect   = "correct"
	captionStatusUncertain = "uncertain"
	captionReasonMaxBytes  = 1000
)

type captionVerdict struct {
	Cue    int    `json:"cue"`
	Before string `json:"before"`
	After  string `json:"after"`
	Status string `json:"status"`
	Reason string `json:"reason"`
}

// Caption text copied into durable evidence comes from the immutable input,
// not the model response. Cue remains an explicit choice-to-evidence binding.
type captionChoice struct {
	Cue    *int   `json:"cue"`
	After  string `json:"after,omitempty"`
	Status string `json:"status"`
	Reason string `json:"reason"`
}

const captionChoiceOutput = `Return the result as an array (no items object), e.g. [{"cue":0,"status":"retain","reason":"No supported correction."}]. Copy the assigned cue IDs in order; do not return before. Omit after for retain; the host keeps the original. Supply after only when proposing corrected or uncertain candidate text. `

func bindCaptionChoices(captions []videoingest.EditingCaption, ids []int, choices []captionChoice) ([]captionVerdict, error) {
	if len(ids) == 0 || len(ids) != len(choices) {
		return nil, errors.New("incomplete caption choices")
	}
	out := make([]captionVerdict, len(ids))
	for k, id := range ids {
		c := choices[k]
		if id < 0 || id >= len(captions) || c.Cue == nil || *c.Cue != id {
			return nil, fmt.Errorf("caption choice %d must refer to assigned cue %d", k+1, id)
		}
		before, after := captions[id].Text, c.After
		if c.Status == captionStatusRetain {
			if after != "" && after != before {
				return nil, fmt.Errorf("caption retain choice %d proposes a conflicting correction", id)
			}
			after = before
		} else if c.Status == captionStatusUncertain && after == "" {
			after = before
		}
		out[k] = captionVerdict{Cue: id, Before: before, After: after, Status: c.Status, Reason: c.Reason}
	}
	return out, nil
}

type captionNormalization struct {
	Cue            int    `json:"cue"`
	Proposed       string `json:"proposed_text"`
	Kept           string `json:"kept_text"`
	OriginalStatus string `json:"original_status"`
	Reason         string `json:"reason"`
}

// Validate caption shape locally. Editorial wording and numeric interpretation
// belong to the source-bound LLM decision, not a lexical number filter.
func normalizeCaptionVerdicts(cues []videoingest.EditingCaption, offset int, items []captionVerdict) []captionNormalization {
	return nil
}

func validateCaptionNormalizations(items []captionVerdict, events []captionNormalization) error {
	seen := map[int]bool{}
	for _, e := range events {
		if e.Cue < 0 || e.Cue >= len(items) {
			return fmt.Errorf("caption normalization cue %d outside verdicts (count=%d)", e.Cue, len(items))
		}
		// Earlier caption-preflight artifacts recorded the proposal separately
		// but left it in After while marking the verdict uncertain. Accept that
		// candidate-bearing form for replay: uncertainty is still preserved and
		// the later focused-ASR/resolution gate decides whether it can proceed.
		legacyUncertainCandidate := e.OriginalStatus == captionStatusUncertain &&
			items[e.Cue].After == e.Proposed
		if seen[e.Cue] || e.Proposed == "" || e.Kept == "" || e.Proposed == e.Kept || e.Reason == "" ||
			items[e.Cue].Cue != e.Cue || (items[e.Cue].After != e.Kept && !legacyUncertainCandidate) ||
			items[e.Cue].Before != e.Kept || items[e.Cue].Status != captionStatusUncertain {
			return fmt.Errorf("invalid caption normalization evidence for cue %d (status=%s verdict=%d/%d proposed_empty=%t kept_empty=%t duplicate=%t)",
				e.Cue, items[e.Cue].Status, items[e.Cue].Cue, e.Cue, e.Proposed == "", e.Kept == "", seen[e.Cue])
		}
		if e.OriginalStatus == captionStatusCorrect {
			if videoingest.CaptionNumbersPreserved(e.Kept, e.Proposed) {
				return errors.New("caption normalization does not bind a numeric violation")
			}
		} else if e.OriginalStatus != captionStatusRetain && e.OriginalStatus != captionStatusUncertain {
			return errors.New("invalid normalized caption status")
		}
		seen[e.Cue] = true
	}
	return nil
}

type captionDecisionEvidence struct {
	OriginalProjection *sourceCaptionBinding      `json:"original_projection,omitempty"`
	Schema             string                     `json:"schema,omitempty"`
	Automation         *captionAutomationEvidence `json:"automation,omitempty"`
	SourceSHA          string                     `json:"source_sha256"`
	Transcript         artifact.Ref               `json:"transcript"`
	Base               string                     `json:"base_plan_sha256"`
	Verdicts           []captionVerdict           `json:"verdicts"`
}

func captionBaseDigest(record hfPlanRecord) (string, error) {
	if record.CaptionEvidence != nil || record.CaptionTextEvidence != nil || record.AssetEvidence != nil || record.SceneEvidence != nil {
		return "", errors.New("caption decision base must precede other revisions")
	}
	raw, err := json.Marshal(record)
	if err != nil {
		return "", err
	}
	return digest(raw), nil
}

func validateCaptionVerdicts(cues []videoingest.EditingCaption, offset int, items []captionVerdict) error {
	return validateCaptionVerdictsMode(cues, offset, items, false)
}

// Text-only calibration can retain an unverified candidate even when its
// status is uncertain. Audio review uses the stricter validator above, where
// uncertain means preserve the exact text supplied for listening.
func validateCaptionTextVerdicts(cues []videoingest.EditingCaption, offset int, items []captionVerdict) error {
	return validateCaptionVerdictsMode(cues, offset, items, true)
}

func validateCaptionVerdictsMode(cues []videoingest.EditingCaption, offset int, items []captionVerdict, textOnly bool) error {
	if len(items) != len(cues) {
		return errors.New("caption review must cover each cue")
	}
	for i, v := range items {
		if v.Cue != offset+i || v.Before != cues[i].Text || strings.TrimSpace(v.Reason) == "" || len(v.Reason) > captionReasonMaxBytes ||
			!utf8.ValidString(v.After) || strings.TrimSpace(v.After) == "" || utf8.RuneCountInString(v.After) > videoingest.CaptionMaxRunes || strings.ContainsAny(v.After, "\r\n") {
			return errors.New("unbound or invalid caption review")
		}
		switch v.Status {
		case captionStatusRetain:
			if v.After != v.Before {
				return errors.New("retain cannot change caption")
			}
		case captionStatusUncertain:
			if !textOnly && v.After != v.Before {
				return fmt.Errorf("caption cue %d is uncertain; preserve original text exactly (before=%q after=%q)", v.Cue, v.Before, v.After)
			}
		case captionStatusCorrect:
			if v.After == v.Before {
				return errors.New("no-op caption correction")
			}
		default:
			return errors.New("unknown caption decision")
		}
	}
	return nil
}

func replayCaptionDecision(ctx context.Context, store artifact.Store, record hfPlanRecord, ref artifact.Ref) (hfPlanRecord, error) {
	e, err := artifact.ReadJSON[captionDecisionEvidence](ctx, store, ref, maxArtifact)
	if err != nil {
		return record, err
	}
	base, err := captionBaseDigest(record)
	if err != nil || e.Base != base || e.SourceSHA != record.Plan.SourceSHA256 || e.Transcript != record.Transcript ||
		validateCaptionVerdicts(record.Plan.Captions, 0, e.Verdicts) != nil {
		return record, errors.New("caption evidence is not bound to original ASR plan")
	}
	if e.Schema == sourceCaptionProjectionSchema {
		if e.Automation != nil || e.OriginalProjection == nil {
			return record, errors.New("invalid original caption projection receipt")
		}
		verdicts, err := sourceCaptionVerdicts(ctx, store, record, *e.OriginalProjection)
		if err != nil || !sameRecipeJSON(verdicts, e.Verdicts) {
			return record, errors.New("caption evidence differs from original-word projection")
		}
	} else if e.OriginalProjection != nil {
		return record, errors.New("unexpected caption provenance format")
	} else if e.Schema != "" || e.Automation != nil {
		if err := replayAutomatedCaptionDecision(ctx, store, record, e); err != nil {
			return record, err
		}
	}
	texts := make([]string, len(e.Verdicts))
	for i, v := range e.Verdicts {
		if v.Status == "uncertain" {
			return record, errors.New("uncertain caption blocks production")
		}
		texts[i] = v.After
	}
	record.Plan, err = videoingest.ApplyCaptionText(record.Plan, texts)
	if err != nil {
		return record, err
	}
	record.CaptionEvidence = &ref
	return record, nil
}

// Extract actual audio for source seam and final/reference media quality
// checks. Caption automation never creates an auditory decision request.
func captionAudio(ctx context.Context, source string, start, end int64) ([]byte, error) {
	if start < 0 || end <= start || end-start > 1800 {
		return nil, errors.New("invalid caption audio window")
	}
	a, duration := fmt.Sprintf("%.6f", float64(start)/30), fmt.Sprintf("%.6f", float64(end-start)/30)
	cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-xerror", "-nostdin", "-protocol_whitelist", "file,pipe",
		"-ss", a, "-i", source, "-t", duration, "-map", "0:a:0", "-vn", "-ac", "1", "-ar", "16000", "-c:a", "pcm_s16le", "-f", "wav", "pipe:1")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	raw, err := cmd.Output()
	if err != nil || len(raw) < 100 || len(raw) > 2<<20 {
		return nil, errors.New("caption audio extraction failed")
	}
	return raw, nil
}
