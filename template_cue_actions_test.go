package main

import (
	"errors"
	"github.com/liangyt123/agentfactory/videoingest"
	"image/png"
	"strings"
	"testing"
)

func TestCueActionsCompileA01WithoutNewScene(t *testing.T) {
	const sub = "解释推理后端采用什么存储"
	at := func(i int) *int { return &i }
	cues := []videoingest.EditingCaption{{StartFrame: 0, EndFrame: 60, Text: "数据带来储存需求"}, {StartFrame: 60, EndFrame: 110, Text: "用的不是普通硬盘"}, {StartFrame: 110, EndFrame: 155, Text: "而是高端闪存"}, {StartFrame: 155, EndFrame: 185, Text: "而且这仍在同一条链路"}}
	clock := directorClock{Cues: cues, Words: []sourceOnset{{Frame: 60, Text: "不是"}, {Frame: 63, Text: "普通"}, {Frame: 69, Text: "硬盘"}, {Frame: 110, Text: "而是"}, {Frame: 124, Text: "高端闪存"}}}
	edit := videoingest.EditingPlan{Frames: 185, Captions: cues}
	for i := range 3 {
		a := transitionStill(t, uint8(i*75+30), png.BestCompression)
		a.ID = []string{"inference-layout", "ordinary-drive", "flash-device"}[i]
		edit.Assets = append(edit.Assets, a)
	}
	ref := func(i int) *cueLayerRef { return &cueLayerRef{ID: edit.Assets[i].ID, SHA: edit.Assets[i].SHA} }
	inv := filmCoverageInventory{CueIntents: []cueVisualIntent{
		{at(0), cueScene, "数据", sub, "diagram"}, {at(1), cueReplace, "不是普通", sub, "diagram"}, {at(2), cueReplace, "而是", sub, "diagram"}, {at(3), cueContinue, "而且", sub, ""}},
		Items: []filmCoverageItem{{Cue: 0, Anchor: "数据", Channel: "diagram", Need: "呈现数据的流向"}, {Cue: 1, Anchor: "不是普通", Channel: "diagram", Need: "切换为被否定对象"}, {Cue: 2, Anchor: "而是", Channel: "diagram", Need: "用新素材指出真实目标"}},
	}
	p := &paragraphVisualPlan{CueActions: []cueVisualAction{
		{cueVisualIntent: inv.CueIntents[0], Clock: "cue", Keep: "none", In: ref(0), MinStable: 42, Exit: "next_layer"},
		{cueVisualIntent: inv.CueIntents[1], Clock: "word", Keep: "exhibit_backdrop", Out: ref(0), In: ref(1), MinStable: 42, Exit: "next_layer"},
		{cueVisualIntent: inv.CueIntents[2], Clock: "word", Keep: "exhibit_backdrop", Out: ref(1), In: ref(2), MinStable: 42, Exit: "approved_hold"},
		{cueVisualIntent: inv.CueIntents[3], Clock: "cue", Keep: "current_visual", Exit: "unchanged"},
	}}
	w := []privateCarryWindow{
		{Cue: 0, Asset: 1, AssetSHA: edit.Assets[0].SHA, Start: 0, End: 60, ExhibitGroup: "inference", ExhibitInset: true, Timing: &videoingest.PrivateExhibitTiming{Dwell: 8, Enter: 4, Stable: 173}},
		{Cue: 1, Asset: 2, AssetSHA: edit.Assets[1].SHA, Start: 60, End: 110, ExhibitGroup: "inference", ExhibitInset: true},
		{Cue: 2, Asset: 3, AssetSHA: edit.Assets[2].SHA, Start: 110, End: 185, ExhibitGroup: "inference", ExhibitInset: true},
	}
	compile := func(ws []privateCarryWindow) error { return compileCueActions(p, edit, clock, ws) }
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(validateCueOutline(inv, cues))
	must(bindCueActions(*p, inv))
	must(compile(w))
	adjusted, locked, ranges, err := reservePrivateCarry([]sceneSlot{{StartFrame: 0, EndFrame: 185}}, cues, w, nil)
	must(err)
	prog := videoingest.SceneProgram{}
	for i := range adjusted {
		found, ok := locked[i]
		if !ok {
			t.Fatalf("window %d not compiled as reserved footage", i)
		}
		prog.Scenes = append(prog.Scenes, found.Scene)
	}
	edit.PrivateImageRanges = ranges
	must(checkCompiledCueActions(p, edit, prog, clock))
	p.Beats = []paragraphVisualBeat{{FirstCue: 0, LastCue: 3, Visual: "required_progression", Family: "inference", RevealCues: []int{0, 1, 2}}}
	events, err := intendedTransitions(p, &edit)
	must(err)
	if len(events) != 2 || *events[1].Evidence.Frame != 110 || *events[1].Evidence.Clear != 110 {
		t.Fatalf("same-scene change was not derived from the actual compiled visual, got %v", events)
	}
	must(checkCompiledTransitions(p, edit, prog, clock))

	// Old shipped failure: the negated disk stays on screen, even at the solution.
	old := append([]privateCarryWindow{}, w[:2]...)
	old[1].End = 185
	old[1].ExhibitGroup = "inference"
	var missing *missingEditorialAssets
	if err := compile(old); err == nil || !errors.As(err, &missing) {
		t.Fatalf("old stale state permitted: %v", err)
	}
	if err := compile(w[:2]); err == nil || !errors.As(err, &missing) {
		t.Fatalf("missing material advanced: %v", err)
	}
	short := append([]privateCarryWindow{}, w...)
	short[2].End = 150
	if err := compile(short); err == nil || !strings.Contains(err.Error(), "needs 42 stable frames") {
		t.Fatalf("too-short state advanced: %v", err)
	}
	missingPlan := *p
	missingPlan.CueActions = missingPlan.CueActions[:2]
	if bindCueActions(missingPlan, inv) == nil {
		t.Fatal("director dropped the whole positive beat")
	}
	imposter := prog.Scenes[2]
	imposter.StartFrame = 155
	imposter.FlashFrames = 8
	prog.Scenes[2].EndFrame = 155
	prog.Scenes = append(prog.Scenes, imposter)
	if err := checkCompiledCueActions(p, edit, prog, clock); err == nil || !strings.Contains(err.Error(), "continuation") {
		t.Fatalf("ordinary connector added an effect: %v", err)
	}
}

func TestCueReplacementThroughOrdinaryContinuation(t *testing.T) {
	subject := "解释当前设备如何工作"
	a, b, c := 0, 1, 2
	cues := []videoingest.EditingCaption{{StartFrame: 0, EndFrame: 50, Text: "观察旧的设备"}, {StartFrame: 50, EndFrame: 80, Text: "但是先看它怎样运行"}, {StartFrame: 80, EndFrame: 130, Text: "接下来采用新的设备"}}
	intents := []cueVisualIntent{{&a, cueScene, "旧的设备", subject, "diagram"}, {&b, cueContinue, "但是", subject, ""}, {&c, cueReplace, "采用新的设备", subject, "diagram"}}
	inv := filmCoverageInventory{CueIntents: intents, Items: []filmCoverageItem{{Cue: 0, Anchor: "旧的设备", Channel: "diagram", Need: "解释旧设备的作用"}, {Cue: 2, Anchor: "采用新的设备", Channel: "diagram", Need: "显示新设备的工作"}}}
	if err := validateCueOutline(inv, cues); err != nil {
		t.Fatal(err)
	}
	if !authorizedCueGap(0, 2, intents) {
		t.Fatal("valid preservation gap rejected")
	}
	x, y := strings.Repeat("a", 64), strings.Repeat("b", 64)
	old, new := &cueLayerRef{ID: "old-device", SHA: x}, &cueLayerRef{ID: "new-device", SHA: y}
	p := paragraphVisualPlan{CueActions: []cueVisualAction{
		{cueVisualIntent: intents[0], Clock: "word", Keep: "none", In: old, MinStable: 42, Exit: "next_layer"},
		{cueVisualIntent: intents[1], Clock: "cue", Keep: "current_visual", Exit: "unchanged"},
		{cueVisualIntent: intents[2], Clock: "word", Keep: "exhibit_backdrop", Out: old, In: new, MinStable: 42, Exit: "cue_end"},
	}}
	if err := bindCueActions(p, inv); err != nil {
		t.Fatal(err)
	}
	inv.CueIntents[1].Subject = "另一个不相干主题"
	if authorizedCueGap(0, 2, inv.CueIntents) || validateCueOutline(inv, cues) == nil {
		t.Fatal("unrelated subject cannot carry the old exhibit across it")
	}
}
