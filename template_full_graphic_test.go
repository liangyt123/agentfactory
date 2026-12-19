package main

import (
	"bytes"
	"image"
	"image/jpeg"
	"testing"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
)

func TestFullGraphicNeedsExactRuleAndRevealProof(t *testing.T) {
	cues := []videoingest.EditingCaption{{StartFrame: 0, EndFrame: 50}, {StartFrame: 50, EndFrame: 100}}
	beat := paragraphVisualBeat{FirstCue: 0, LastCue: 1, Goal: "Show the causal change", Reason: "Keep the comparison dominant", Family: "proof", Visual: "required_progression", RevealCues: []int{0, 1}, MinHold: 24, FullGraphic: true}
	p := paragraphVisualPlan{Beats: []paragraphVisualBeat{beat}}
	exact := templaterules.Mechanism{Role: "explain", Structure: "full-graphic", Progression: "reveal-when-supported"}
	for _, rule := range []templaterules.Rule{{}, {Mechanisms: []templaterules.Mechanism{{Role: "explain", Structure: "presenter-with-graphic", Progression: "reveal-when-supported"}}}, {Mechanisms: []templaterules.Mechanism{{Role: "compare", Structure: "full-graphic", Progression: "reveal-when-supported"}}}} {
		if requireFullGraphicTemplate(p, rule) == nil {
			t.Fatal("wrong mechanism authorizes a takeover")
		}
	}
	if err := requireFullGraphicTemplate(p, templaterules.Rule{Mechanisms: []templaterules.Mechanism{exact}}); err != nil {
		t.Fatal(err)
	}
	if err := validateEditorialParagraphStructure(p, cues); err != nil {
		t.Fatal(err)
	}
	unrelated := beat
	unrelated.Visual = "presenter"
	unrelated.Family, unrelated.RevealCues, unrelated.MinHold = "", nil, 0
	if validateEditorialParagraphStructure(paragraphVisualPlan{Beats: []paragraphVisualBeat{unrelated}}, cues) == nil {
		t.Fatal("non-progression can select full graphic")
	}

	edit := videoingest.EditingPlan{Frames: 100, Captions: cues, Assets: []fineassets.Placement{{SHA: "one"}, {SHA: "two"}}}
	carry := []privateCarryWindow{{Family: "proof", Cue: 0, Asset: 1, AssetSHA: "one", Start: 10, End: 60}, {Family: "proof", Cue: 1, Asset: 2, AssetSHA: "two", Start: 60, End: 100}}
	for _, invalid := range []map[int]int64{{1: 10}, {1: 10, 2: 61}} {
		if _, err := compileEditorialWindows(p, edit, carry, invalid); err == nil {
			t.Fatal("missing or misaligned reveal authorizes a takeover")
		}
	}
	w, err := compileEditorialWindows(p, edit, carry, map[int]int64{1: 10, 2: 60})
	if err != nil || !w[0].FullGraphic || !w[1].FullGraphic || carry[0].FullGraphic {
		t.Fatalf("takeover does not preserve the original approval: %v %v", w, err)
	}
	_, scenes, ranges, err := reservePrivateCarry([]sceneSlot{{StartFrame: 0, EndFrame: 100}}, cues, w, nil)
	if err != nil || len(scenes) != 2 || len(ranges) != 2 {
		t.Fatalf("takeover projection failed: %v", err)
	}
	for i, r := range ranges {
		s := scenes[i+1].Scene
		if !r.FullGraphic || r.Start != carry[i].Start || r.End != carry[i].End || s.Layers[0].Asset != carry[i].Asset ||
			s.Layers[0].Box != videoingest.PrivateFullGraphicBox() || s.FlashFrames != 0 {
			t.Fatalf("unexpected projection: %+v %+v", r, s)
		}
	}
}

func TestFullGraphicEditorialPixelChecksUseBothExactCrops(t *testing.T) {
	var jpegBytes bytes.Buffer
	if err := jpeg.Encode(&jpegBytes, image.NewRGBA(image.Rect(0, 0, 576, 300)), nil); err != nil {
		t.Fatal(err)
	}
	p := videoingest.EditingPlan{Frames: 20, Assets: []fineassets.Placement{{JPEG: jpegBytes.Bytes()}, {JPEG: jpegBytes.Bytes()}},
		PrivateImageRanges: []videoingest.PrivateImageRange{{Asset: 1, Start: 1, End: 4}, {Asset: 2, Start: 4, End: 7, FullGraphic: true}}}
	groups, err := editorialPixelChecks(p)
	fixed, _ := videoingest.PrivateScenePhotoBoxes()
	if err != nil || groups[0].box != fixed || groups[1].box != videoingest.PrivateFullGraphicBox() {
		t.Fatalf("wrong pixel geometry: %v", err)
	}
	for i, want := range []string{"between(n,1,3)", "between(n,4,6)"} {
		g := groups[i]
		if len(g.pred) != 1 || g.pred[0] != want || len(g.refs) != 1 || len(g.ranges) != 1 {
			t.Fatalf("different half-open proof: %+v", g.pred)
		}
		if err := checkEditorialDecodedFrames(bytes.NewReader(bytes.Repeat(g.refs[0], 3)), g.ranges, g.refs, false); err != nil {
			t.Fatal(err)
		}
		failed := bytes.Repeat(g.refs[0], 3)
		copy(failed[len(g.refs[0]):], bytes.Repeat([]byte{255}, len(g.refs[0])))
		if checkEditorialDecodedFrames(bytes.NewReader(failed), g.ranges, g.refs, false) == nil {
			t.Fatal("middle-frame obstruction accepted")
		}
	}
	p.PrivateImageRanges[1].Hero = true
	if _, err = editorialPixelChecks(p); err == nil {
		t.Fatal("hero still cannot bypass the editorial verifier")
	}
}

func TestEditorialPhotoProofUsesTheExactSpatialPhotoCrop(t *testing.T) {
	var raw bytes.Buffer
	if err := jpeg.Encode(&raw, image.NewRGBA(image.Rect(0, 0, 576, 300)), nil); err != nil {
		t.Fatal(err)
	}
	spatial := &videoingest.PhotoStage{Spatial: true}
	legacy := &videoingest.PhotoStage{}
	p := videoingest.EditingPlan{Frames: 20, Assets: []fineassets.Placement{{JPEG: raw.Bytes()}, {JPEG: raw.Bytes()}},
		PrivateImageRanges: []videoingest.PrivateImageRange{
			{Asset: 1, Start: 1, End: 4, Stage: spatial},
			{Asset: 2, Start: 4, End: 7, Stage: legacy},
		}}
	groups, err := editorialPixelChecks(p)
	full, _ := spatial.Boxes()
	small, _ := legacy.Boxes()
	if err != nil || len(groups) != 2 || groups[0].box != full || groups[1].box != small || full.W != 720 || full == small {
		t.Fatalf("distinct verified projection crops required: %+v, %v", groups, err)
	}
}
