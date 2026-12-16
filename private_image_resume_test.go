package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestPrivateImageResumeDoesNotPermitAcquisition(t *testing.T) {
	c := fineAssetConfig{SceneOnly: true, Library: artifact.Ref{SHA256: strings.Repeat("a", 64), Size: 30, MediaType: "application/json"}}
	if !privateEditingImageOnly(c) || validateFineAssetConfig(c) != nil {
		t.Fatal("pure CAS image library rejected")
	}
	for _, change := range []func(*fineAssetConfig){
		func(x *fineAssetConfig) { x.CommonsUserAgent = "request" },
		func(x *fineAssetConfig) { x.Generate = true },
		func(x *fineAssetConfig) { x.Motion = true },
		func(x *fineAssetConfig) { x.Model = "local-embedding"; x.MaxCalls = 1 },
		func(x *fineAssetConfig) { x.ImageProvider = "images-api"; x.ImageMaxCalls = 1 },
	} {
		b := c
		change(&b)
		if privateEditingImageOnly(b) || validateFineAssetConfig(b) == nil {
			t.Fatal("mixed or acquiring route accepted")
		}
	}
}

func TestPrivateSceneFirstResponseContractCompilesFixedLayout(t *testing.T) {
	cue := videoingest.EditingCaption{StartFrame: 0, EndFrame: 60, Text: "前缀例示标签后缀"}
	batch := []sceneSlot{{StartFrame: 0, EndFrame: 60, Captions: []videoingest.EditingCaption{cue}}}
	plan := videoingest.EditingPlan{Frames: 60, Captions: batch[0].Captions, SceneImagesOnly: true}
	raw, _, err := buildRecoveredSceneRequest(map[string]any{"private_photo_contract": privateScenePlannerContract()}, plan, batch)
	if err != nil {
		t.Fatal(err)
	}
	var req struct {
		Contract struct {
			Example []sceneSlotDesign `json:"output_example"`
		} `json:"private_photo_contract"`
	}
	if err := json.Unmarshal(raw, &req); err != nil || len(req.Contract.Example) != 1 {
		t.Fatalf("actual request lacks complete typed example: %v", err)
	}
	// Model may give poor coordinates; layout is owned by the host in this mode.
	ds := req.Contract.Example
	ds[0].Presenter = videoingest.FullScenePresenter()
	ds[0].Layers[0].Box.Y = 200
	ds[0].Layers[0].MoveY = 100
	got, err := assembleSceneSlots(batch, ds)
	if err != nil {
		t.Fatal(err)
	}
	got.Scenes[0], err = videoingest.CompilePrivateSceneLayout(got.Scenes[0])
	if err != nil || !videoingest.PrivateScenePresenterClear(got.Scenes[0]) || validateTemplateSceneProgram(got, plan) != nil {
		t.Fatalf("example failed actual first-pass geometry: %v", err)
	}
	if got.Scenes[0].Layers[0].Graphic.Elements[0].Text != "例示标签" || got.Scenes[0].Layers[0].End != 60 {
		t.Fatal("host placement changed evidence or timing")
	}
	got.Scenes[0].Layers[0].Graphic.Elements[0].Kind = "arrow"
	if _, err := videoingest.CompilePrivateSceneLayout(got.Scenes[0]); err == nil {
		t.Fatal("unproved relationship accepted")
	}
}
