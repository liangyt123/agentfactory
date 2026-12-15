package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/liangyt123/agentfactory/videoingest"
)

// decisionSpecification describes the current capability contract supplied
// alongside task evidence. Domain validators remain the source of acceptance.
type decisionSpecification struct {
	Schema              string   `json:"schema"`
	OutputKind          string   `json:"output_kind"`
	RequiredInputFields []string `json:"required_input_fields,omitempty"`
	Constraints         any      `json:"constraints"`
}

// decisionInput carries task data and contract under separate keys. Values are
// constructed by the caller from the selected capability and exact task.
func decisionInput(data map[string]any, spec decisionSpecification) ([]byte, error) {
	if len(data) == 0 || validateDecisionSpecification(spec) != nil {
		return nil, errors.New("invalid decision specification")
	}
	for _, field := range spec.RequiredInputFields {
		value, exists := data[field]
		if !exists || value == nil {
			return nil, fmt.Errorf("missing required decision input %q", field)
		}
	}
	if _, exists := data["output_specification"]; exists {
		return nil, errors.New("reserved decision specification key")
	}
	copyMap := make(map[string]any, len(data)+1)
	for k, v := range data {
		copyMap[k] = v
	}
	copyMap["output_specification"] = spec
	return json.Marshal(copyMap)
}

// decisionOutputSpecification is an informational type shape generated from
// the result type. Domain limits and cross-field rules remain in the request
// and validator. An unavailable shape is reported rather than guessed.
type decisionOutputSpecification struct {
	Schema string          `json:"schema"`
	Shape  json.RawMessage `json:"shape,omitempty"`
	Status string          `json:"status"`
	Note   string          `json:"note"`
}

func outputSpecification[T any]() *decisionOutputSpecification {
	out := &decisionOutputSpecification{Schema: "agentfactory.go-output-shape/v1", Status: "unavailable", Note: "Go JSON type shape only. Domain constraints and evidence requirements in the task and validator remain authoritative."}
	schema, err := jsonschema.For[T](nil)
	if err != nil {
		return out
	}
	raw, err := json.Marshal(schema)
	if err != nil || len(raw) > 24<<10 {
		return out
	}
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return out
	}
	clearInferredRequired(value, false)
	raw, err = json.Marshal(value)
	if err != nil {
		return out
	}
	out.Shape = raw
	out.Status = "available"
	return out
}

// Go's decoder does not require fields without omitempty. Do not present
// inferred required lists as domain requirements.
func clearInferredRequired(value any, propertyMap bool) {
	switch v := value.(type) {
	case map[string]any:
		if !propertyMap {
			delete(v, "required")
		}
		for k, child := range v {
			clearInferredRequired(child, k == "properties" || k == "$defs" || k == "definitions")
		}
	case []any:
		for _, child := range v {
			clearInferredRequired(child, false)
		}
	}
}

// Preserve an exact pre-specification request when resuming a legacy
// file-based handoff. New decisions receive the current specification.
func compatibleDecisionBytes(path string, request decisionRequest, indent bool) ([]byte, error) {
	marshal := func(v decisionRequest) ([]byte, error) {
		if indent {
			return json.MarshalIndent(v, "", "  ")
		}
		return json.Marshal(v)
	}
	current, err := marshal(request)
	if err != nil {
		return nil, err
	}
	old, readErr := readDecision(path)
	if errors.Is(readErr, os.ErrNotExist) {
		return current, nil
	}
	if readErr != nil {
		return nil, readErr
	}
	// Execution metadata is observational, not part of semantic request identity.
	stable := request
	if stable.Context != nil {
		c := *stable.Context
		c.Execution = nil
		stable.Context = &c
	}
	var oldRequest decisionRequest
	if decodeDecision(old, &oldRequest) == nil {
		if oldRequest.Context != nil {
			c := *oldRequest.Context
			c.Execution = nil
			oldRequest.Context = &c
		}
		stableRaw, stableErr := marshal(stable)
		oldStableRaw, oldErr := marshal(oldRequest)
		if stableErr == nil && oldErr == nil && bytes.Equal(oldStableRaw, stableRaw) {
			return old, nil
		}
	}
	withoutContext := request
	withoutContext.Context = nil
	expected, err := marshal(withoutContext)
	if err != nil {
		return nil, err
	}
	if bytes.Equal(old, expected) {
		return old, nil
	}
	legacy := withoutContext
	legacy.OutputSpecification = nil
	expected, err = marshal(legacy)
	if err != nil {
		return nil, err
	}
	if bytes.Equal(old, expected) {
		return old, nil
	}
	return current, nil
}

func withOutputSpecification[T any](request decisionRequest) decisionRequest {
	request.OutputSpecification = outputSpecification[T]()
	if request.Context == nil {
		request.Context = newDecisionContext(request.Purpose)
	}
	return request
}

func cueNumbers(first, end int) []int {
	ids := make([]int, 0, end-first)
	for i := first; i < end; i++ {
		ids = append(ids, i)
	}
	return ids
}

func captionSpecification(ids []int) decisionSpecification {
	return decisionSpecification{
		Schema:     "agentfactory.decision-spec/v1",
		OutputKind: "caption_verdicts",
		Constraints: map[string]any{
			"cue_ids_in_order":                       ids,
			"max_caption_runes":                      videoingest.CaptionMaxRunes,
			"status_values":                          []string{captionStatusRetain, captionStatusCorrect, captionStatusUncertain},
			"reason_max_bytes":                       captionReasonMaxBytes,
			"before_must_equal_input":                true,
			"correct_requires_changed_text":          true,
			"changed_text_preserves_numeric_tokens":  true,
			"uncertain_may_keep_best_text_candidate": true,
		},
	}
}

func captionAudioReviewSpecification(ids []int) decisionSpecification {
	spec := captionSpecification(ids)
	spec.RequiredInputFields = []string{"offset", "cues", "audio_start_frame", "context"}
	constraints := spec.Constraints.(map[string]any)
	constraints["uncertain_preserves_reviewed_text"] = true
	constraints["uncertain_may_keep_best_text_candidate"] = false
	return spec
}

func captionPreflightSpecification(ids []int) decisionSpecification {
	spec := captionSpecification(ids)
	spec.OutputKind = "caption_text_preflight"
	spec.RequiredInputFields = []string{"first", "end_exclusive", "context"}
	return spec
}

func captionResolutionSpecification(ids []int) decisionSpecification {
	spec := captionSpecification(ids)
	spec.OutputKind = "caption_focused_resolution"
	spec.RequiredInputFields = []string{"ordered_tasks"}
	return spec
}
