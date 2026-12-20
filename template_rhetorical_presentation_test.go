package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/liangyt123/stepharbor/plugins/artifact"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
)

func rhetoricalTestRule() templaterules.Rule {
	learned := templaterules.RhetoricalWitness{State: "learned", Windows: []templaterules.RhetoricalWindow{{First: 810, End: 830}}}
	return templaterules.Rule{
		Style: &templaterules.Style{SceneColors: &templaterules.SceneColors{Reveal: "#EF7058"}},
		RhetoricalPresentation: &templaterules.RhetoricalPresentation{
			Kind: templaterules.ExcludeThenReveal, Evidence: templaterules.Ref{SHA256: strings.Repeat("a", 64), Size: 10, MediaType: "application/json"},
			Trigger: learned, Camera: learned, Label: learned, Dwell: learned, Exit: learned, Color: learned, Source: learned,
			Parallel:   templaterules.RhetoricalWitness{State: "not_applicable", Reason: "ordinary parallel comparison does not exclude one answer"},
			PushFrames: 6, ScalePercent: 126, EnterFrames: 9, ReferenceHoldFrames: 54,
		},
	}
}

func rhetoricalTestClock() directorClock {
	return directorClock{Cues: []videoingest.EditingCaption{
		{StartFrame: 2, EndFrame: 36, Text: "舞台真正的中心不是灯光"},
		{StartFrame: 38, EndFrame: 102, Text: "而是观众反应"},
	}, Words: []sourceOnset{{39, "而是"}, {53, "观众"}, {55, "反应"}}}
}

func TestRhetoricIndependentDirectorHandoff(t *testing.T) {
	r, c := rhetoricalTestRule(), rhetoricalTestClock()
	p := videoingest.EditingPlan{Captions: c.Cues, Frames: 108}
	if e := r.RhetoricalPresentation.Validate(); e != nil {
		t.Fatal(e)
	}
	want, e := deriveRhetoricalObligations(r, c, p)
	if e != nil || len(want) != 1 {
		t.Fatalf("positive held-out topic: %v, %v", want, e)
	}
	got := want[0]
	if got.Exclusion != 2 || got.Turn != 39 || got.Return != 53 || got.Exit != 102 || got.Push != 6 || got.Enter != 9 || got.Hold != 20 || got.Scale != 126 || got.Label != "观众反应" {
		t.Fatalf("unexpected cue witnesses: %+v", got)
	}
	if checkRhetoricalHandoff(r, c, p) == nil {
		t.Fatal("no declarations must not be accepted")
	}
	p.RhetoricalPresentation = want
	if e := checkRhetoricalHandoff(r, c, p); e != nil {
		t.Fatal(e)
	}
	for name, mutate := range map[string]func(*videoingest.RhetoricalPresentation){
		"missing zoom":       func(x *videoingest.RhetoricalPresentation) { x.Push = 0 },
		"missing large text": func(x *videoingest.RhetoricalPresentation) { x.Label = "" },
		"wrong exit":         func(x *videoingest.RhetoricalPresentation) { x.Exit++ },
	} {
		t.Run(name, func(t *testing.T) {
			q := p
			q.RhetoricalPresentation = slices.Clone(q.RhetoricalPresentation)
			mutate(&q.RhetoricalPresentation[0])
			if checkRhetoricalHandoff(r, c, q) == nil {
				t.Fatal("omission passed")
			}
		})
	}
	for _, text := range []string{"灯光和舞台有两个灯架", "不只是灯光", "如果不是灯光", "是灯光吗？"} {
		q := c
		q.Cues = slices.Clone(c.Cues)
		q.Cues[0].Text = text
		actual, e := deriveRhetoricalObligations(r, q, p)
		if e != nil || len(actual) != 0 {
			t.Fatalf("weak/parallel %q: %v %v", text, actual, e)
		}
	}
	q := c
	q.Words = nil
	if _, e := deriveRhetoricalObligations(r, q, p); e == nil {
		t.Fatal("cue-only time substituted for missing audio words")
	}
	r.RhetoricalPresentation = nil
	if a, e := deriveRhetoricalObligations(r, c, p); e != nil || len(a) != 0 {
		t.Fatalf("legacy changed %v %v", a, e)
	}
	r2 := rhetoricalTestRule()
	r2.RhetoricalPresentation.ScalePercent = 119
	r2.RhetoricalPresentation.PushFrames = 4
	r2.RhetoricalPresentation.EnterFrames = 7
	actual, e := deriveRhetoricalObligations(r2, c, p)
	if e != nil || len(actual) != 1 || actual[0].Scale != 119 || actual[0].Push != 4 || actual[0].Enter != 7 {
		t.Fatalf("changed reference calibration ignored %v %v", actual, e)
	}
	q2 := p
	q2.PrivateImageRanges = []videoingest.PrivateImageRange{{Start: 26, End: 90, Asset: 1}}
	if a, e := deriveRhetoricalObligations(r2, c, q2); e != nil || len(a) != 0 {
		t.Fatalf("trusted locked materials were overwritten %v %v", a, e)
	}
}

func TestRhetoricPresenterReservation(t *testing.T) {
	slots := []sceneSlot{{StartFrame: 0, EndFrame: 35}, {StartFrame: 35, EndFrame: 68}, {StartFrame: 68, EndFrame: 104}, {StartFrame: 104, EndFrame: 140}}
	oblig := []videoingest.RhetoricalPresentation{{Turn: 39, Exit: 102}}
	source := map[int]reservedStoryboardShot{0: {}, 3: {}}
	got, e := reserveRhetoricalPresenter(slots, source, oblig)
	if e != nil || len(got) != 4 || len(source) != 2 || got[1].Scene.Presenter != videoingest.FullScenePresenter() || got[2].Scene.Presenter != videoingest.FullScenePresenter() {
		t.Fatalf("trusted reservations: %v %v", got, e)
	}
	source[2] = reservedStoryboardShot{}
	if _, err := reserveRhetoricalPresenter(slots, source, oblig); err == nil {
		t.Fatal("overwrote a locked source scene")
	}
}
func TestRhetoricSeparatePivotAndExactAnswer(t *testing.T) {
	r := rhetoricalTestRule()
	c := directorClock{Cues: []videoingest.EditingCaption{
		{StartFrame: 5, EndFrame: 40, Text: "问题不在作品数量"},
		{StartFrame: 42, EndFrame: 67, Text: "真正在变的是另一件事"},
		{StartFrame: 69, EndFrame: 130, Text: "答案是观众结构"},
	}, Words: []sourceOnset{{44, "真正"}, {70, "答案是"}, {78, "观众结构"}}}
	got, e := deriveRhetoricalObligations(r, c, videoingest.EditingPlan{Captions: c.Cues, Frames: 132})
	if e != nil || len(got) != 1 || got[0].Return != 78 || got[0].Turn != 44 || got[0].Label != "观众结构" {
		t.Fatalf("separate reviewed turn and actual answer: %v %v", got, e)
	}
	c.Cues = c.Cues[:2]
	got, e = deriveRhetoricalObligations(r, c, videoingest.EditingPlan{Captions: c.Cues, Frames: 132})
	if e != nil || len(got) != 0 {
		t.Fatalf("forward pointer must not be displayed as answer: %v %v", got, e)
	}
}
func TestNativeRhetoricalPresentationDecodedMP4(t *testing.T) {
	entry, node := os.Getenv("AF_RHETORIC_HF_ENTRY"), os.Getenv("AF_RHETORIC_NODE")
	source := os.Getenv("AF_RHETORIC_TEST_VIDEO")
	if entry == "" || node == "" || source == "" {
		t.Skip("requires pinned native renderer and approved test backing video")
	}
	ctx := context.Background()
	s, frames, e := videoingest.InspectEditingSource(ctx, source, videoingest.FFmpegToolchain{})
	if e != nil {
		t.Fatal(e)
	}
	c := rhetoricalTestClock()
	p := videoingest.EditingPlan{SchemaVersion: videoingest.EditingPlanSchema, SourceSHA256: s.SHA256, SourceDurationMS: s.DurationMS, Frames: frames, FPS: 30, Width: 720, Height: 1280, Layout: "full", Captions: c.Cues,
		SceneProgram: &videoingest.SceneProgram{Scenes: []videoingest.Scene{{StartFrame: 0, EndFrame: frames, Presenter: videoingest.FullScenePresenter(), Background: "#101722"}}},
	}
	r := rhetoricalTestRule()
	p.RhetoricalPresentation, e = deriveRhetoricalObligations(r, c, p)
	if e != nil || len(p.RhetoricalPresentation) != 1 {
		t.Fatalf("no utterance obligation: %v", e)
	}
	if e = p.Validate(); e != nil {
		t.Fatal(e)
	}
	h := videoingest.HyperFrames{Executable: node, Entry: entry}
	dir := os.Getenv("AF_RHETORIC_TEST_KEEP")
	if dir == "" {
		dir = t.TempDir()
	}
	output := filepath.Join(dir, "positive")
	receipt, e := videoingest.RenderHyperFrames(ctx, h, videoingest.FFmpegToolchain{}, p, source, output)
	if e != nil {
		t.Fatalf("native positive: %v; %s", e, receipt.Status)
	}
	if e = verifyRenderedRhetoric(ctx, filepath.Join(output, "final.mp4"), source, p); e != nil {
		t.Fatal(e)
	}
	t.Logf("decoded good native MP4: %d frames, %s", frames, receipt.Status)
	// Independent negative: keep native camera/audio, erase only the test
	// emphasis at the decoded artifact level. Never used in production.
	missingLabel := filepath.Join(t.TempDir(), "missing-label.mp4")
	b := p.RhetoricalPresentation[0].Box()
	filter := fmt.Sprintf("drawbox=x=%d:y=%d:w=%d:h=%d:color=0x181818:t=fill", b.X, b.Y, b.W, b.H)
	if raw, e := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-i", filepath.Join(output, "final.mp4"), "-vf", filter, "-c:v", "libx264", "-crf", "17", "-threads", "2", "-c:a", "copy", missingLabel).CombinedOutput(); e != nil {
		t.Fatalf("encode controlled missing-label negative: %v %s", e, raw)
	}
	if e = verifyRenderedRhetoric(ctx, missingLabel, source, p); e == nil || !strings.Contains(e.Error(), "label missing") {
		t.Fatalf("missing decoded label not rejected precisely: %v", e)
	}
	t.Logf("decoded missing-label negative: %v", e)

	mutant := p
	mutant.RhetoricalPresentation = nil
	output = filepath.Join(dir, "no-mechanism")
	if _, e = videoingest.RenderHyperFrames(ctx, h, videoingest.FFmpegToolchain{}, mutant, source, output); e != nil {
		t.Fatal(e)
	}
	err := verifyRenderedRhetoric(ctx, filepath.Join(output, "final.mp4"), source, p)
	if err == nil || !strings.Contains(err.Error(), "camera mismatch") {
		t.Fatalf("missing zoom was not rejected: %v", err)
	}
	t.Logf("decoded missing-zoom negative: %v", err)
}

func TestApprovedChipRhetoricalScopeReplay(t *testing.T) {
	cas, record, db, pin, selector := os.Getenv("AF_RHETORIC_REAL_CAS"), os.Getenv("AF_RHETORIC_REAL_RECORD"), os.Getenv("AF_RHETORIC_REAL_RULES"), os.Getenv("AF_RHETORIC_REAL_PIN"), os.Getenv("AF_RHETORIC_REAL_SELECTOR")
	if cas == "" || record == "" || db == "" || pin == "" || selector == "" {
		t.Skip("requires the private exact original roughcut clock and frozen selector")
	}
	ctx := t.Context()
	ctx, e := bindFrozenTemplate(ctx, db, pin, selector)
	if e != nil {
		t.Fatal(e)
	}
	store, e := artifact.NewFilesystem(cas, maxArtifact)
	if e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(record)
	if e != nil {
		t.Fatal(e)
	}
	var r hfPlanRecord
	if e = json.Unmarshal(raw, &r); e != nil {
		t.Fatal(e)
	}
	c, e := loadDirectorClock(ctx, store, r)
	if e != nil {
		t.Fatal(e)
	}
	rr := runtimeRelease(ctx).rules[selector].rule.Rule
	if !rr.RhetoricalPresentation.Executable() {
		t.Fatal("exact frozen selector did not activate the learned mechanism")
	}
	q := r.Plan
	// Exact original asset evidence stays intact. The two presentational
	// approaches differ: this already approved branch is material-led.
	got, e := deriveRhetoricalObligations(rr, c, q)
	if e != nil {
		t.Fatal(e)
	}
	for _, b := range got {
		if b.Exclusion < q.Captions[5].StartFrame {
			t.Fatal("material-led comparison was silently recut")
		}
	}
	for i := 3; i <= 4; i++ {
		t.Logf("bound original cue %d [%d,%d): %s", i, c.Cues[i].StartFrame, c.Cues[i].EndFrame, c.Cues[i].Text)
	}
	for _, w := range c.Words {
		if w.Frame >= c.Cues[4].StartFrame && w.Frame < c.Cues[4].EndFrame {
			t.Logf("source word at f%d: %s", w.Frame, w.Text)
		}
	}
	// Counterfactual only: independent proof that the same narration would
	// be recognized for a fresh presenter-led decision; never rendered or
	// treated as authorization to discard an actual locked material.
	c.Cues = c.Cues[:5]
	q.Captions = c.Cues
	q.PrivateImageRanges = nil
	q.SourceTables = nil
	got, e = deriveRhetoricalObligations(rr, c, q)
	if e != nil || len(got) != 1 {
		t.Fatalf("clean alternative source-derived obligation unavailable: %v %v", got, e)
	}
	t.Logf("presenter-led counterfactual only: turn f%d, answer f%d, exit f%d; entrance %d frames, hold %d frames; original locked plan unchanged", got[0].Turn, got[0].Return, got[0].Exit, got[0].Enter, got[0].Hold)
}

func TestRhetoricalInsetBindsExactWordAnchoredPair(t *testing.T) {
	r, c := rhetoricalTestRule(), rhetoricalTestClock()
	c.Words = append([]sourceOnset{{15, "不是"}, {22, "灯光"}}, c.Words...)
	first, second := strings.Repeat("c", 64), strings.Repeat("d", 64)
	p := videoingest.EditingPlan{Captions: c.Cues, Frames: 108,
		Assets: []fineassets.Placement{{ID: "first-material", SHA: first}, {ID: "second-material", SHA: second}}}
	a := rhetoricalInsetApproval{HeadTop: 304, Exit: 102, Photos: []privateCarryReveal{
		{Cue: 0, Claim: "不是灯光", Anchor: "不是灯光", FirstWord: 0, LastWord: 1, Frame: 15, ID: "first-material", SHA: first},
		{Cue: 1, Claim: "而是观众反应", Anchor: "而是观众反应", FirstWord: 2, LastWord: 4, Frame: 39, ID: "second-material", SHA: second},
	}}
	layout, err := planRhetoricalInset(&a, r, c, p)
	if err != nil || layout.PhotoBox != videoingest.RhetoricalEvidenceInsetBox() || layout.Beat.Turn != 39 || layout.Beat.Return != 53 || layout.ReferenceSHA != r.RhetoricalPresentation.Evidence.SHA256 {
		t.Fatalf("new signed layout: %v, %v", layout, err)
	}
	for name, change := range map[string]func(*rhetoricalInsetApproval){
		"unsafe head lane":     func(x *rhetoricalInsetApproval) { x.HeadTop = 200 },
		"photo early":          func(x *rhetoricalInsetApproval) { x.Photos[1].Frame-- },
		"photo late":           func(x *rhetoricalInsetApproval) { x.Exit++ },
		"unknown actual bytes": func(x *rhetoricalInsetApproval) { x.Photos[1].SHA = strings.Repeat("f", 64) },
		"discard photo":        func(x *rhetoricalInsetApproval) { x.Photos = x.Photos[:1] },
	} {
		t.Run(name, func(t *testing.T) {
			q := a
			q.Photos = slices.Clone(q.Photos)
			change(&q)
			if _, e := planRhetoricalInset(&q, r, c, p); e == nil {
				t.Fatal("unsafe or changed authorization passed")
			}
		})
	}
}

func TestRhetoricalProjectionReplayBindsInputsNotPreviouslyDerivedFrames(t *testing.T) {
	ref := artifact.Ref{SHA256: strings.Repeat("a", 64), Size: 5, MediaType: "application/json"}
	rec := hfPlanRecord{ParagraphEvidence: &ref}
	first, err := sceneBaseDigest(rec)
	if err != nil {
		t.Fatal(err)
	}
	rec.Plan.RhetoricalPresentation = []videoingest.RhetoricalPresentation{{Turn: 393, Return: 411, Exit: 438}}
	second, err := sceneBaseDigest(rec)
	if err != nil || first != second {
		t.Fatalf("previously derived frames should be rebuilt, not alter the replay base: %s %s %v", first, second, err)
	}
	ref.SHA256 = strings.Repeat("b", 64)
	modified, err := sceneBaseDigest(rec)
	if err != nil || first == modified {
		t.Fatal("changed original director input did not invalidate scene evidence")
	}
}

func TestRhetoricPresenterOnlyConfinesCompetitionToWitnessedNarrative(t *testing.T) {
	rule, clock := rhetoricalTestRule(), rhetoricalTestClock()
	rule.RhetoricalPresentation.Composition = &templaterules.RhetoricalWitness{
		State: "learned", Reason: templaterules.PresenterOnlyRhetorical, Windows: rule.RhetoricalPresentation.Trigger.Windows,
	}
	p := videoingest.EditingPlan{Captions: clock.Cues, Frames: 108}
	beats, err := deriveRhetoricalObligations(rule, clock, p)
	if err != nil || len(beats) != 1 || !beats[0].PresenterOnly {
		t.Fatalf("expected unsupported layers to be barred for this structure: %v %v", beats, err)
	}
	p.RhetoricalPresentation = beats
	p.PrivateImageRanges = []videoingest.PrivateImageRange{{Start: 102, End: 108}}
	if err := checkRhetoricalHandoff(rule, clock, p); err != nil {
		t.Fatalf("unrelated following fact can keep its evidence: %v", err)
	}
	p.PrivateImageRanges = []videoingest.PrivateImageRange{{Start: 24, End: 39, Asset: 1, RhetoricalInset: true}, {Start: 39, End: 102, Asset: 2, RhetoricalInset: true}}
	if err := checkRhetoricalHandoff(rule, clock, p); err == nil || !strings.Contains(err.Error(), "competing image") {
		t.Fatalf("legacy hanging photos must fail, got %v", err)
	}
	p.PrivateImageRanges = nil
	p.SceneProgram = &videoingest.SceneProgram{Scenes: []videoingest.Scene{{StartFrame: 2, EndFrame: 102, Presenter: videoingest.FullScenePresenter(),
		Layers: []videoingest.SceneLayer{{Kind: "image", Box: videoingest.RhetoricalEvidenceInsetBox()}}}}}
	if err := checkRhetoricalHandoff(rule, clock, p); err == nil || !strings.Contains(err.Error(), "competing scene composition") {
		t.Fatalf("opaque fallback in scene program must fail, got %v", err)
	}
	clock.Cues[0].Text = "舞台场景包括观众和灯光"
	w, e := deriveRhetoricalObligations(rule, clock, p)
	if e != nil || len(w) != 0 {
		t.Fatalf("ordinary parallel must not receive this rule: %+v %v", w, e)
	}
	rule.RhetoricalPresentation.Composition.Windows = []templaterules.RhetoricalWindow{{First: 810, End: 812}}
	if e := rule.RhetoricalPresentation.Validate(); e == nil {
		t.Fatal("composition must cover exact verified template phases")
	}
}

func TestRhetoricProtectedCameraTileRejectsCornerImageButNotAnswer(t *testing.T) {
	a := make([]byte, rhetoricalW*rhetoricalH*3)
	b := slices.Clone(a)
	if got, _, _ := rhetoricalCleanTile(a, b, 1, nil); got != 0 {
		t.Fatalf("clean presenter pixel residual: %v", got)
	}
	cover := func(box videoingest.SceneBox) {
		for y := box.Y / 4; y < (box.Y+box.H)/4; y++ {
			for x := box.X / 4; x < (box.X+box.W)/4; x++ {
				i := (y*rhetoricalW + x) * 3
				b[i], b[i+1], b[i+2] = 255, 111, 73
			}
		}
	}
	box := (videoingest.RhetoricalPresentation{}).Box()
	cover(box)
	if got, _, _ := rhetoricalCleanTile(a, b, 1, &box); got != 0 {
		t.Fatalf("authorized answer must not incur competing image: %v", got)
	}
	cover(videoingest.RhetoricalEvidenceInsetBox())
	if got, _, _ := rhetoricalCleanTile(a, b, 1, &box); got < 100 {
		t.Fatalf("former inset measurable above licensed compression residual, got %v", got)
	}
}
