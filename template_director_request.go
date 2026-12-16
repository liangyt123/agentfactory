package main

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/liangyt123/agentfactory/videoingest"
)

// Supply the approved script and precise assigned slots. The request's
// geometry is generated from the renderer; no duplicate constant table.
func buildRecoveredSceneRequest(input map[string]any, p videoingest.EditingPlan, batch []sceneSlot) ([]byte, decisionSpecification, error) {
	spec := decisionSpecification{Schema: "agentfactory.decision-spec/v1", OutputKind: "scene_slot_designs", RequiredInputFields: []string{"slots", "approved_cues"}, Constraints: videoingest.SceneGeometryContract()}
	if len(batch) == 0 {
		return nil, spec, errors.New("missing scene assignment")
	}
	if input["source_timing_policy"] != nil {
		spec.RequiredInputFields = append(spec.RequiredInputFields, "source_timing_policy", "approved_speech_sha256", "local_label_windows")
		spec.Constraints = struct {
			videoingest.SceneGeometryLimits
			MinimumHold int64 `json:"min_label_hold_frames"`
			MaximumLag  int64 `json:"max_label_lag_frames"`
		}{videoingest.SceneGeometryContract(), directorLabelHold, directorLabelLag}
	}
	for i, s := range batch {
		if s.StartFrame < 0 || s.EndFrame <= s.StartFrame || s.EndFrame > p.Frames || i > 0 && s.StartFrame != batch[i-1].EndFrame {
			return nil, spec, errors.New("invalid scene assignment")
		}
	}
	type assignment struct {
		SlotID int `json:"slot_id"`
		sceneSlot
	}
	assigned := make([]assignment, len(batch))
	for i, slot := range batch {
		assigned[i] = assignment{SlotID: i + 1, sceneSlot: slot}
	}
	input["slots"] = assigned
	// Keep the production request reducible when the script alone would
	// exceed the total envelope. The local slots always retain exact cues.
	const globalCueBudget = 12 << 10
	rawCues, err := json.Marshal(p.Captions)
	if err != nil {
		return nil, spec, err
	}
	if len(rawCues) <= globalCueBudget {
		input["approved_cues"] = p.Captions
		input["approved_cues_scope"] = "complete"
	} else {
		excerpt := []videoingest.EditingCaption{}
		for _, cue := range p.Captions {
			if cue.StartFrame >= batch[len(batch)-1].EndFrame+120 || cue.EndFrame <= batch[0].StartFrame-120 {
				continue
			}
			excerpt = append(excerpt, cue)
		}
		local, err := json.Marshal(excerpt)
		if err != nil {
			return nil, spec, err
		}
		if len(local) > globalCueBudget {
			excerpt = excerpt[:0]
		}
		input["approved_cues"] = excerpt
		input["approved_cues_scope"] = "local excerpt; additional global cues omitted"
	}
	raw, err := decisionInput(input, spec)
	return raw, spec, err
}

// The model describes the image. The host owns scene order, the final
// SceneProgram wrapper, and both ends of each scene's time interval.
type sceneSlotDesign struct {
	SlotID          int                      `json:"slot_id"`
	Presenter       videoingest.SceneBox     `json:"presenter"`
	Background      string                   `json:"background"`
	Layers          []videoingest.SceneLayer `json:"layers"`
	BackdropBlur    int                      `json:"backdrop_blur,omitempty"`
	PresenterMotion []videoingest.SceneKey   `json:"presenter_motion,omitempty"`
}

func assembleSceneSlots(batch []sceneSlot, designs []sceneSlotDesign) (videoingest.SceneProgram, error) {
	if len(batch) == 0 || len(designs) != len(batch) {
		return videoingest.SceneProgram{}, fmt.Errorf("scene count mismatch: expected %d assigned slots, received %d", len(batch), len(designs))
	}
	out := videoingest.SceneProgram{Scenes: make([]videoingest.Scene, len(batch))}
	seen := make([]bool, len(batch))
	for _, d := range designs {
		i := d.SlotID - 1
		if d.SlotID < 1 || i >= len(batch) {
			return videoingest.SceneProgram{}, fmt.Errorf("scene slot ID %d not assigned (expected 1..%d)", d.SlotID, len(batch))
		}
		if seen[i] {
			return videoingest.SceneProgram{}, fmt.Errorf("scene slot ID %d duplicated", d.SlotID)
		}
		seen[i] = true
		s := batch[i]
		out.Scenes[i] = videoingest.Scene{
			StartFrame: s.StartFrame, EndFrame: s.EndFrame, Presenter: d.Presenter,
			Background: d.Background, Layers: d.Layers, BackdropBlur: d.BackdropBlur,
			PresenterMotion: d.PresenterMotion,
		}
	}
	return out, nil
}
