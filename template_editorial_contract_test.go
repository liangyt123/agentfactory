package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
)

func TestEditorialRecipeBlocksMissingPictureAndJoin(t *testing.T) {
	edit := videoingest.EditingPlan{Frames: 180, SourceSHA256: strings.Repeat("a", 64), Captions: []videoingest.EditingCaption{
		{Text: "Where does the flow begin?", StartFrame: 0, EndFrame: 60},
		{Text: "The intake diverts to the filter", StartFrame: 60, EndFrame: 120},
		{Text: "The outlet returns to the reservoir", StartFrame: 120, EndFrame: 180},
	}, Assets: []fineassets.Placement{{ID: "flow", Query: fineassets.Query{Start: 60, End: 120, Text: "The intake diverts to the filter"}}}}
	clock, err := captionClockSHA(edit.Captions)
	if err != nil {
		t.Fatal(err)
	}
	p := paragraphVisualPlan{Schema: paragraphEditorialSchema, SourceSHA: edit.SourceSHA256, RuleSHA: strings.Repeat("b", 64), CaptionSHA: clock,
		Beats: []paragraphVisualBeat{
			{FirstCue: 0, LastCue: 0, Goal: "Pose the question", Reason: "Let the presenter ask it directly", Visual: "presenter"},
			{FirstCue: 1, LastCue: 1, Goal: "Make the first connection visible", Reason: "The direction must be seen to be understood", Visual: "required_images", ImageSlots: []paragraphImageSlot{{Cue: 1, Purpose: "Show intake directing flow to the filter", MinHold: 24, Use: "explanation"}}},
			{FirstCue: 2, LastCue: 2, Goal: "Return to the presenter for the takeaway", Reason: "The conclusion is a spoken recap", Visual: "presenter"},
		}, Joins: []paragraphJoin{{NextCue: 1, Kind: "reveal_exhibit", Reason: "Release the diagram at the spoken direction"}, {NextCue: 2, Kind: "cut", Reason: "Return to the presenter for the takeaway"}}}
	if err := validateParagraphVisualPlan(p, edit, p.RuleSHA); err != nil {
		t.Fatal(err)
	}
	wrong := p
	wrong.Joins = nil
	if validateParagraphVisualPlan(wrong, edit, p.RuleSHA) == nil {
		t.Fatal("join omitted successfully")
	}
	wrong = p
	wrong.Beats = append([]paragraphVisualBeat(nil), p.Beats...)
	wrong.Beats[1].Visual = "optional_visual"
	if validateParagraphVisualPlan(wrong, edit, p.RuleSHA) == nil {
		t.Fatal("v2 accepted the optional visual fallback")
	}
	if _, err := compileEditorialWindows(p, edit, nil, nil); err == nil {
		t.Fatal("required image accepted without approval")
	}
	if _, err := compileEditorialWindows(p, edit, nil, map[int]int64{1: 97}); err == nil {
		t.Fatal("image was allowed only 23 frames")
	}
	windows, err := compileEditorialWindows(p, edit, nil, map[int]int64{1: 93})
	if err != nil || len(windows) != 1 || windows[0].Start != 93 {
		t.Fatal(windows, err)
	}
	if _, err := compileEditorialWindows(p, edit, []privateCarryWindow{{Family: "unrequested"}}, map[int]int64{1: 93}); err == nil {
		t.Fatal("unrequested approved family entered")
	}
	slots := editorialCutSlots([]sceneSlot{{StartFrame: 0, EndFrame: 180}}, &p, edit.Captions)
	got, res, rr, err := reservePrivateCarry(slots, edit.Captions, windows, nil)
	if err != nil {
		t.Fatal(err)
	}
	edit.PrivateImageRanges = rr
	s := videoingest.SceneProgram{}
	for i, slot := range got {
		if ref, ok := res[i]; ok {
			s.Scenes = append(s.Scenes, ref.Scene)
		} else {
			s.Scenes = append(s.Scenes, videoingest.Scene{StartFrame: slot.StartFrame, EndFrame: slot.EndFrame, Presenter: videoingest.FullScenePresenter()})
		}
	}
	if err := checkEditorialJoins(&p, edit, s); err != nil {
		t.Fatal(err)
	}
	s.Scenes[1].Layers = nil
	if checkEditorialJoins(&p, edit, s) == nil {
		t.Fatal("renderer-facing plan silently omitted intended reveal")
	}
}

func TestEditorialVisualFloorRetainsPresenterOnlyTemplates(t *testing.T) {
	p := paragraphVisualPlan{Schema: paragraphEditorialSchema, Beats: []paragraphVisualBeat{{Visual: "presenter"}}}
	r := templaterules.Rule{Mechanisms: []templaterules.Mechanism{{Role: "establish", Structure: "presenter"}}}
	if err := requireEditorialVisualFloor(p, r); err != nil {
		t.Fatal(err)
	}
	r.Mechanisms = append(r.Mechanisms, templaterules.Mechanism{Role: "explain", Structure: "presenter-with-graphic"})
	if requireEditorialVisualFloor(p, r) == nil {
		t.Fatal("visual template was entirely downgraded")
	}
	if requireEditorialVisualFloor(paragraphVisualPlan{Schema: "agentfactory.paragraph-visual-plan/v1"}, r) == nil {
		t.Fatal("new production accepted old permissive recipe")
	}
}

func TestEditorialPixelsRejectSixObscuredFlashFrames(t *testing.T) {
	size := editorialPixelW * editorialPixelH * 3
	rgb := bytes.Repeat([]byte{41}, size)
	x := []videoingest.PrivateImageRange{{Asset: 1, Start: 1281, End: 1310}}
	if err := checkEditorialDecodedFrames(bytes.NewReader(bytes.Repeat(rgb, 29)), x, [][]byte{rgb}, false); err != nil {
		t.Fatal(err)
	}
	obscured := append(bytes.Repeat([]byte{233}, size*6), bytes.Repeat(rgb, 23)...)
	if err := checkEditorialDecodedFrames(bytes.NewReader(obscured), x, [][]byte{rgb}, false); err == nil || !strings.Contains(err.Error(), "1281") {
		t.Fatal("lost visual passed", err)
	}
}

func TestRealChipEditorialHooks(t *testing.T) {
	fixture := os.Getenv("AF_EDITORIAL_CHIP_PLAN")
	if fixture == "" {
		t.Skip("no private fixture")
	}
	var edit videoingest.EditingPlan
	raw, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &edit); err != nil {
		t.Fatal(err)
	}
	if len(edit.Captions) != 18 || edit.Frames != 1742 {
		t.Fatal("unexpected chip source")
	}
	clock, err := captionClockSHA(edit.Captions)
	if err != nil {
		t.Fatal(err)
	}
	p := paragraphVisualPlan{Schema: paragraphEditorialSchema, SourceSHA: edit.SourceSHA256, CaptionSHA: clock, RuleSHA: strings.Repeat("b", 64), Beats: []paragraphVisualBeat{{FirstCue: 0, LastCue: 17, Goal: "Let the audience follow the industry story", Reason: "Supposedly every line fits the speaker", Visual: "presenter"}}}
	r := templaterules.Rule{Mechanisms: []templaterules.Mechanism{{Role: "explain", Structure: "presenter-with-graphic"}}}
	if err := validateParagraphVisualPlan(p, edit, p.RuleSHA); err != nil {
		t.Fatal(err)
	}
	if requireEditorialVisualFloor(p, r) == nil {
		t.Fatal("unchanged 58-second all-presenter negative passed")
	}
	if video := os.Getenv("AF_EDITORIAL_CHIP_RENDER"); video != "" {
		if err := verifyEditorialImagePixels(context.Background(), video, edit); err != nil {
			t.Fatal(err)
		}
	}
}
