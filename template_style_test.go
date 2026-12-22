package main

import (
	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"strings"
	"testing"
)

func TestStyleObservedCutAndEditorialMotionAreDistinct(t *testing.T) {
	p := templateReference{Visual: &templateVisualStudy{Stills: make([]templateStill, 2), Findings: []visualFinding{{Status: "uncertain", Samples: []int{0}, Observation: "dark text on light"}, {Status: "reviewed", Samples: []int{1}, Observation: "light text on dark and subject footage replaces presenter"}}}, Motion: &templateMotionStudy{Clips: []motionClip{{SampleFrames: []int64{320, 390}}}, Findings: []motionFinding{{Status: "reviewed", Motion: "circular portrait hard cut to full-frame presenter"}}}}
	s, e := projectTemplateStyle(p)
	if e != nil || s.Palette == nil || !s.Palette.Safe() || s.Palette.Still != 1 || s.Asset == nil || s.Continuity == nil || s.Continuity.Mode != "cut" {
		t.Fatalf("%+v %v", s, e)
	}
	if e = styleHandoffOverride(s); e != nil || s.Continuity.Origin != "editorial-override" || s.Continuity.Frames != 6 {
		t.Fatalf("%+v %v", s, e)
	}
	if _, e = projectTemplateStyle(templateReference{}); e == nil {
		t.Fatal("unsupported style")
	}
}
func TestStyledStoryCompilesTakeoverAndSafeSinglePresenter(t *testing.T) {
	c := directorClock{Cues: []videoingest.EditingCaption{{StartFrame: 0, EndFrame: 117, Text: "那先进封装是因为单颗芯片性能逼近极限"}, {StartFrame: 117, EndFrame: 245, Text: "必须通过2.5D和3D的堆叠来提升算力"}}, Words: []sourceOnset{{46, "单"}, {55, "颗"}, {61, "芯"}, {69, "片"}, {79, "性能逼近极限"}, {144, "2."}, {153, "5"}, {159, "D"}, {167, "和"}, {176, "3"}, {184, "D"}, {190, "的堆叠来提升算力"}}}
	p := videoingest.EditingPlan{SchemaVersion: videoingest.EditingPlanSchema, SourceSHA256: strings.Repeat("c", 64), SourceDurationMS: 10000, Frames: 300, FPS: 30, Width: 720, Height: 1280, Layout: "full", Captions: c.Cues}
	r := templaterules.Rule{MedianShotFrames: 117, Mechanisms: []templaterules.Mechanism{{Role: "explain", Structure: "presenter-with-graphic", Progression: "reveal-when-supported"}}, Style: &templaterules.Style{Asset: &templaterules.AssetRule{Role: "subject-evidence", Trigger: "exact-approved-phrase", Missing: "presenter"}, Palette: &templaterules.Palette{Background: "#808080", Body: "#888888", Primary: "#888888", Accent: "#888888"}, Continuity: &templaterules.Continuity{Mode: "eased", Origin: "editorial-override", Frames: 6, Role: "same-presenter-circle"}}}
	slots := templateDirectorSlots(p, r, c, styledStoryboardPolicy)
	reserved := c.styledStoryboard(slots, r)
	if len(reserved) != len(slots) {
		t.Fatalf("wrong coverage %d/%d", len(reserved), len(slots))
	}
	returnMotion := reserved[len(slots)-1].Scene.PresenterContinuity
	if reserved[1].Scene.StartFrame != 46 || reserved[1].Scene.PresenterContinuity == nil || returnMotion == nil || reserved[1].Scene.Layers[0].Delay != 6 {
		t.Fatal(reserved)
	}
	p.SceneProgram = &videoingest.SceneProgram{}
	for i := range slots {
		p.SceneProgram.Scenes = append(p.SceneProgram.Scenes, reserved[i].Scene)
	}
	page, e := videoingest.CompileHyperFrames(p)
	if e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(page, `data-asset-role="subject-evidence"`) || !strings.Contains(page, `color:#E5EEF4`) || strings.Contains(page, "示意图") || !strings.Contains(page, `data-illustration="true"`) || strings.Count(page, `src="assets/presenter.mp4"`) != 1 {
		t.Fatal("asset, contrast fallback, or single presenter missing")
	}
	p.SceneProgram.Scenes[len(slots)-1].PresenterContinuity.From.X++
	if _, e = videoingest.CompileHyperFrames(p); e == nil {
		t.Fatal("renderer accepted nonadjacent geometry")
	}
	for _, bad := range []directorClock{
		{Cues: c.Cues},
		{Cues: []videoingest.EditingCaption{c.Cues[0], {StartFrame: 117, EndFrame: 245, Text: "不能通过2.5D和3D的堆叠来提升算力"}}, Words: c.Words},
		{Cues: []videoingest.EditingCaption{{StartFrame: 0, EndFrame: 117, Text: "先种下种子"}, {StartFrame: 117, EndFrame: 245, Text: "随后胚根伸出"}}, Words: c.Words},
	} {
		if len(bad.styledStoryboard(slots, r)) != 0 {
			t.Fatal("ungrounded takeover")
		}
	}
}

func TestStyleRecognizesActualObservationShapeWithoutInventingMotion(t *testing.T) {
	p := templateReference{Visual: &templateVisualStudy{Stills: make([]templateStill, 6), Findings: []visualFinding{
		{Status: "reviewed", Samples: []int{0}, Observation: "No pale label is visible; the image does not use a stable dark field and headline and smaller labels."},
		{Status: "reviewed", Samples: []int{1}, Observation: "A stable dark field and axis geometry; headline and smaller labels coexist."},
		{Status: "reviewed", Samples: []int{2}, Observation: "A full-frame central mechanism image remains the dominant evidence; the presenter is a circular inset."},
		{Status: "reviewed", Samples: []int{3}, Observation: "A full-frame presenter dominates the image. No explanatory overlay appears in these stills."},
	}}, Motion: &templateMotionStudy{Clips: []motionClip{{SampleFrames: []int64{280, 300}}}, Findings: []motionFinding{{Status: "uncertain", Motion: "Circle expands to full-frame presenter."}}}}
	s, e := projectTemplateStyle(p)
	if e != nil || s.Palette == nil || s.Palette.Still != 1 || s.Asset == nil || s.Asset.Still != 2 || s.Continuity == nil || s.Continuity.Mode != "cut" || s.Continuity.Origin != "safe-default" || s.Continuity.Motion != -1 {
		t.Fatalf("%+v %v", s, e)
	}
	if e = styleHandoffOverride(s); e != nil || s.Continuity.Motion != -1 || s.Continuity.Origin != "editorial-override" {
		t.Fatalf("%+v %v", s, e)
	}
}
