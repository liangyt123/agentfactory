package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/agentfactory/internal/strictyaml"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func transitionStill(t *testing.T, choice uint8, level png.CompressionLevel) fineassets.Placement {
	t.Helper()
	m := image.NewNRGBA(image.Rect(0, 0, 24, 24))
	for y := range 24 {
		for x := range 24 {
			m.SetNRGBA(x, y, color.NRGBA{R: choice, G: uint8(x * 9), B: uint8(y * 7), A: 255})
		}
	}
	var buf bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: level}).Encode(&buf, m); err != nil {
		t.Fatal(err)
	}
	return fineassets.Placement{SHA: digest(buf.Bytes()), JPEG: buf.Bytes()}
}

func transitionFixture(c int, start int64, keep, first, excerpt string) editorialTransition {
	clear := start
	return editorialTransition{Cue: &c, Anchor: excerpt, Clock: "cue", Keep: keep, First: first, Frame: &start, Clear: &clear}
}

func TestCompiledTransitionSupportsRealCutButRejectsInvisibleOrSoftCut(t *testing.T) {
	captions := []videoingest.EditingCaption{{StartFrame: 0, EndFrame: 60, Text: "先说甲公司的远期目标"}, {StartFrame: 60, EndFrame: 120, Text: "开始谈乙公司的经营表现"}}
	edit := videoingest.EditingPlan{Frames: 120, Captions: captions}
	clock := directorClock{Cues: captions}
	proof := transitionFixture(1, 60, "none", "return_to_presenter", "乙公司")
	p := paragraphVisualPlan{Project: &artifact.Ref{}, Beats: []paragraphVisualBeat{{FirstCue: 0, LastCue: 0, Visual: "required_images"}, {FirstCue: 1, LastCue: 1, Visual: "presenter"}},
		Joins: []paragraphJoin{{NextCue: 1, Kind: "cut", Reason: "新主体应该回到讲者", Transition: &proof}}}
	speaker := videoingest.FullScenePresenter()
	render := videoingest.SceneProgram{Scenes: []videoingest.Scene{
		{StartFrame: 0, EndFrame: 60, Presenter: speaker, Layers: []videoingest.SceneLayer{{Kind: "image", Asset: 1, Box: videoingest.SceneBox{W: 400, H: 240}}}},
		{StartFrame: 60, EndFrame: 120, Presenter: speaker},
	}}
	expect := func(want string) {
		t.Helper()
		e := checkEditorialJoins(&p, edit, render, clock)
		if want == "" && e != nil || want != "" && (e == nil || !strings.Contains(e.Error(), want)) {
			t.Fatalf("want %q got %v", want, e)
		}
	}
	expect("")
	old := render.Scenes[0].Layers
	render.Scenes[0].Layers = nil
	expect("did not realize cut")
	render.Scenes[0].Layers = old
	edit.PrivateImageRanges = []videoingest.PrivateImageRange{{Start: 0, End: 60, Asset: 1, ExhibitTiming: &videoingest.PrivateExhibitTiming{Exit: 6}}}
	expect("did not realize cut")
	edit.PrivateImageRanges = nil
	proof.Anchor = "后续不存在"
	expect("approved spoken excerpt")
	proof.Anchor = "乙公司"
	proof.Clock = "word"
	clock.Words = []sourceOnset{{Frame: 67, Text: "乙公司"}}
	expect("approved word onset")
	proof.Clock = "cue"
	p.Joins[0].Transition = nil
	expect("needs an exact trigger")
}

func TestCompiledTransitionKeepsSharedExhibitAndFirstActualState(t *testing.T) {
	captions := []videoingest.EditingCaption{{StartFrame: 0, EndFrame: 60, Text: "先问如何产生数据"}, {StartFrame: 60, EndFrame: 120, Text: "再看数据怎样写入"}}
	clock := directorClock{Cues: captions, Words: []sourceOnset{{Frame: 66, Text: "数据"}, {Frame: 69, Text: "怎样"}, {Frame: 70, Text: "写入"}}}
	tr := transitionFixture(1, 70, "exhibit_backdrop", "exhibit_state", "写入")
	tr.Clock = "word"
	p := paragraphVisualPlan{Project: &artifact.Ref{}, Beats: []paragraphVisualBeat{{FirstCue: 0, LastCue: 1, Visual: "required_progression", Family: "data-path", RevealCues: []int{0, 1}, Transitions: []editorialTransition{tr}}}}
	s0 := videoingest.Scene{StartFrame: 0, EndFrame: 70, Presenter: videoingest.SceneBox{X: 36, Y: 48, W: 154, H: 154, Radius: 77}, Background: "#101722", Layers: []videoingest.SceneLayer{{Kind: "image", Asset: 1, Box: videoingest.SceneBox{Y: 300, W: 680, H: 450}}}}
	s1 := s0
	s1.StartFrame, s1.EndFrame = 70, 120
	s1.Layers = append([]videoingest.SceneLayer{}, s0.Layers...)
	s1.Layers[0].Asset = 2
	program := videoingest.SceneProgram{Scenes: []videoingest.Scene{s0, s1}}
	plan := videoingest.EditingPlan{Frames: 120, Captions: captions, Assets: []fineassets.Placement{transitionStill(t, 75, png.BestCompression), transitionStill(t, 182, png.BestCompression)}, PrivateImageRanges: []videoingest.PrivateImageRange{
		{Asset: 1, Start: 0, End: 70, ExhibitGroup: "data-path", ExhibitInset: true, ExhibitTiming: &videoingest.PrivateExhibitTiming{Dwell: 10, Enter: 4, Stable: 106}},
		{Asset: 2, Start: 70, End: 120, ExhibitGroup: "data-path", ExhibitInset: true},
	}}
	check := func(want string) {
		t.Helper()
		e := checkEditorialJoins(&p, plan, program, clock)
		if want == "" && e != nil || want != "" && (e == nil || !strings.Contains(e.Error(), want)) {
			t.Fatalf("want %q got %v", want, e)
		}
	}
	check("")
	plan.PrivateImageRanges[1].ExhibitGroup = "unrelated"
	check("did not realize same_exhibit")
	plan.PrivateImageRanges[1].ExhibitGroup = "data-path"
	second := plan.Assets[1]
	plan.Assets[1] = plan.Assets[0]
	check("did not realize same_exhibit")
	plan.Assets[1] = transitionStill(t, 75, png.NoCompression)
	check("did not realize same_exhibit")
	plan.Assets[1] = second
	program.Scenes[1].Layers[0].Box.X = 10
	check("did not realize same_exhibit")
	program.Scenes[1].Layers[0].Box.X = 0
	plan.PrivateImageRanges[1].ExhibitTiming = &videoingest.PrivateExhibitTiming{Enter: 3}
	check("did not realize same_exhibit")
	plan.PrivateImageRanges[1].ExhibitTiming = nil
	check("")
}

func TestTransitionCannotUseStillsOrOneSidedClipAsPlayback(t *testing.T) {
	t0 := transitionFixture(1, 60, "none", "new_composition", "另一个主题")
	item := transitionIntent{"cut", "", &t0}
	for _, s := range []videoingest.Scene{{StartFrame: 10, EndFrame: 60}, {StartFrame: 60, EndFrame: 90}} {
		a, b, found := transitionReviewSpan(s, []transitionIntent{item}, 100)
		if a > 45 || b < 75 || len(found) != 1 {
			t.Fatalf("not both sides of actual seam: [%d,%d), found %v", a, b, found)
		}
	}
	v := []sceneVisualVerdict{cadencePassSceneFixture()}
	limitTransitionPlayback(v, map[int]bool{0: true}, nil)
	if v[0].Motion != "uncertain" || v[0].Continuity != "uncertain" || v[0].passed() {
		t.Fatal("a sheet became continuous review", v)
	}
	v[0] = cadencePassSceneFixture()
	limitTransitionPlayback(v, map[int]bool{0: true}, map[int]bool{0: true})
	if !v[0].passed() {
		t.Fatal("genuine review with correct media was rejected", v)
	}
}

func TestTransitionYAMLStrictlyUsesExistingJoinFields(t *testing.T) {
	raw := []byte("kind: cut\nnext_cue: 1\nreason: switch subjects\ntransition:\n  trigger_cue: 1\n  spoken_anchor: other\n  anchor_clock: cue\n  keep: none\n  first_visual_change: return_to_presenter\n  change_frame: 60\n  clear_frame: 60\n")
	var j paragraphJoin
	if err := strictyaml.Decode(raw, videoProjectLimit, &j); err != nil || j.Transition == nil || *j.Transition.Frame != 60 {
		t.Fatalf("YAML transition not decoded: %+v %v", j, err)
	}
	wrong := strings.Replace(string(raw), "clear_frame", "fade_frame", 1)
	if err := strictyaml.Decode([]byte(wrong), videoProjectLimit, &j); err == nil {
		t.Fatal("unknown transition field passed")
	}
}

func TestPresenterHoldRequiresActualCaptionChangeAndDuplicateImageIsNotCut(t *testing.T) {
	captions := []videoingest.EditingCaption{{StartFrame: 0, EndFrame: 60, Text: "首个问题"}, {StartFrame: 60, EndFrame: 120, Text: "下一个问题"}}
	plan := videoingest.EditingPlan{Frames: 120, Captions: captions}
	old := videoingest.SceneLayer{Kind: "image", Asset: 1, Box: videoingest.SceneBox{W: 300, H: 300}}
	renamed := old
	renamed.Asset = 2
	plan.Assets = []fineassets.Placement{{SHA: strings.Repeat("a", 64)}, {SHA: strings.Repeat("a", 64)}}
	if transitionLayersDiffer([]videoingest.SceneLayer{old}, []videoingest.SceneLayer{renamed}, plan) {
		t.Fatal("same image bytes in different slots were counted as a visual cut")
	}
	if yes, err := transitionCaptionChanged(plan, 60); err != nil || !yes {
		t.Fatal("real caption handoff not measured", err)
	}
	if yes, err := transitionCaptionChanged(plan, 70); err != nil || yes {
		t.Fatal("spoken word within same displayed caption became a caption handoff", err)
	}
}

func TestHardCutRequiresDecodedVisualChange(t *testing.T) {
	cues := []videoingest.EditingCaption{{StartFrame: 0, EndFrame: 60, Text: "A first point"}, {StartFrame: 60, EndFrame: 120, Text: "A different topic"}}
	plan := videoingest.EditingPlan{Frames: 120, Captions: cues, Assets: []fineassets.Placement{
		transitionStill(t, 36, png.BestCompression), transitionStill(t, 36, png.NoCompression),
	}}
	proof := transitionFixture(1, 60, "none", "new_composition", "different topic")
	p := paragraphVisualPlan{Project: &artifact.Ref{},
		Beats: []paragraphVisualBeat{{FirstCue: 0, LastCue: 0, Visual: "required_images"}, {FirstCue: 1, LastCue: 1, Visual: "required_images"}},
		Joins: []paragraphJoin{{NextCue: 1, Kind: "cut", Reason: "Second independent point", Transition: &proof}},
	}
	layer := videoingest.SceneLayer{Kind: "image", Asset: 1, Box: videoingest.SceneBox{W: 400, H: 240}}
	before := videoingest.Scene{StartFrame: 0, EndFrame: 60, Presenter: videoingest.FullScenePresenter(), Layers: []videoingest.SceneLayer{layer}}
	layer.Asset = 2
	after := videoingest.Scene{StartFrame: 60, EndFrame: 120, Presenter: before.Presenter, Layers: []videoingest.SceneLayer{layer}}
	s := videoingest.SceneProgram{Scenes: []videoingest.Scene{before, after}}
	if plan.Assets[0].SHA == plan.Assets[1].SHA {
		t.Fatal("test does not change the PNG encoding")
	}
	if err := checkEditorialJoins(&p, plan, s, directorClock{Cues: cues}); err == nil || !strings.Contains(err.Error(), "did not realize cut") {
		t.Fatalf("same pixels under a different digest were counted as a cut: %v", err)
	}
	plan.Assets[1] = transitionStill(t, 150, png.NoCompression)
	if err := checkEditorialJoins(&p, plan, s, directorClock{Cues: cues}); err != nil {
		t.Fatal(err)
	}
}
