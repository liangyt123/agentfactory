package main

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/videoingest"
)

func TestScenePlanningRequestIncludesApprovedTimelineAndGeometry(t *testing.T) {
	p := videoingest.EditingPlan{Frames: 300, Captions: []videoingest.EditingCaption{{StartFrame: 8, EndFrame: 55, Text: "先确认前提"}, {StartFrame: 160, EndFrame: 245, Text: "再解释事实"}}}
	slots := []sceneSlot{{StartFrame: 100, EndFrame: 160}, {StartFrame: 160, EndFrame: 250}}
	raw, spec, err := buildRecoveredSceneRequest(map[string]any{}, p, slots)
	if err != nil {
		t.Fatal(err)
	}
	var request struct {
		Cues  []videoingest.EditingCaption `json:"approved_cues"`
		Slots []struct {
			ID         int   `json:"slot_id"`
			StartFrame int64 `json:"start_frame"`
			EndFrame   int64 `json:"end_frame"`
		} `json:"slots"`
		Spec struct {
			Constraints videoingest.SceneGeometryLimits `json:"constraints"`
		} `json:"output_specification"`
	}
	if err := json.Unmarshal(raw, &request); err != nil || !reflect.DeepEqual(request.Cues, p.Captions) || len(request.Slots) != 2 || request.Slots[0].ID != 1 || request.Slots[0].StartFrame != 100 || request.Slots[1].ID != 2 || request.Slots[1].EndFrame != 250 || !reflect.DeepEqual(request.Spec.Constraints, spec.Constraints) {
		t.Fatal("planner payload drift", err)
	}
	slots[1].StartFrame++
	if _, _, err := buildRecoveredSceneRequest(map[string]any{}, p, slots); err == nil {
		t.Fatal("noncontiguous slots accepted")
	}
}

func TestScenePlanningContextBoundsLongApprovedTranscript(t *testing.T) {
	p := videoingest.EditingPlan{Frames: 120000}
	for i := range 1200 {
		start := int64(i * 100)
		p.Captions = append(p.Captions, videoingest.EditingCaption{StartFrame: start, EndFrame: start + 100, Text: strings.Repeat("合成", 12)})
	}
	slot := sceneSlot{StartFrame: 30000, EndFrame: 30100, Captions: p.Captions[300:301]}
	raw, _, err := buildRecoveredSceneRequest(map[string]any{}, p, []sceneSlot{slot})
	if err != nil || len(raw) > 20<<10 || !strings.Contains(string(raw), "additional global cues omitted") {
		t.Fatal("unbounded or unmarked approved context", len(raw), err)
	}
}
