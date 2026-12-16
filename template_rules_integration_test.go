package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/finevisual"
	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestTemplateRuleRegistrationAndProductionResolve(t *testing.T) {
	ctx := context.Background()
	cas := t.TempDir()
	store, err := artifact.NewFilesystem(cas, maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	put := func(s, mt string) artifact.Ref {
		t.Helper()
		r, e := store.Put(ctx, strings.NewReader(s), mt)
		if e != nil {
			t.Fatal(e)
		}
		return r
	}
	still := put("synthetic still bytes", "image/jpeg")
	sheet := put("synthetic motion sheet bytes", "image/jpeg")
	sound := put("synthetic sound bytes", "audio/wav")
	refSHA := strings.Repeat("a", 64)
	p := templateReference{Rhythm: finevisual.Rhythm{SourceSHA: refSHA, Samples: 19}, Cuts: videoingest.HyperFramesMeasurement{SourceSHA256: refSHA, Observation: json.RawMessage(`{"ok":true}`)}, ShotFrames: 80, ShotCadence: []int64{45, 80, 130, 100, 90}, Visual: &templateVisualStudy{SourceSHA: refSHA, ReviewProtocol: "template-finding-review/v1"}, Motion: &templateMotionStudy{SourceSHA: refSHA, ReviewProtocol: "template-finding-review/v1", AudioStatus: "reviewed"}}
	ids := []int{}
	proof := func(i int) templateFindingReview {
		return templateFindingReview{Round: 1, Finding: i, Status: "reviewed", DecisionID: "000007-template-review", RequestSHA256: strings.Repeat("1", 64), ResponseSHA256: strings.Repeat("2", 64), Reviewer: "synthetic-test-host", ConclusionVerdict: "adequate", UncertaintyVerdict: "not_applicable", Reason: "Synthetic response used to verify plumbing."}
	}
	for i := 0; i < 18; i++ {
		p.Visual.Stills = append(p.Visual.Stills, templateStill{Frame: int64(i) * 25, Image: still})
		ids = append(ids, i)
	}
	p.Visual.Findings = []visualFinding{{Samples: ids, Observation: "US bond amounts; presenter centered left of text. The same layout persists.", Transfer: "Source topic must not become a new video fact", Applicability: []string{"presenter-with-graphics"}, Status: "reviewed"}}
	p.Visual.ReviewHistory = []templateFindingReview{proof(0)}
	for i := 0; i < 6; i++ {
		start := int64(i * 120)
		var frames []int64
		for j := 0; j < 16; j++ {
			frames = append(frames, start+int64(j)*120/16)
		}
		p.Motion.Clips = append(p.Motion.Clips, motionClip{StartFrame: start, EndFrame: start + 120, SampleFrames: frames, FrameSheet: sheet, Audio: sound})
		p.Motion.Findings = append(p.Motion.Findings, motionFinding{Sample: i, Motion: "Only a sampled sequence", Sound: "Synthetic sound evidence", Status: "reviewed"})
		p.Motion.ReviewHistory = append(p.Motion.ReviewHistory, proof(i))
	}
	analysis := t.TempDir()
	if err = saveTemplateRuleAnalysisStage(ctx, store, analysis, "profile", refSHA, p); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(t.TempDir(), "rules.sqlite")
	args := []string{"-artifacts", cas, "-template-rule-db", db, "-template-rule", "demo@1", "-analysis", filepath.Join(analysis, videoResumeTemplateProfileFile)}
	if err = runTemplateRules("template-rule-register", args); err != nil {
		t.Fatal(err)
	}
	ref, resolved, err := resolveTemplateRuleProduction(ctx, store, db, "demo@1")
	if err != nil {
		t.Fatal(err)
	}
	got, err := readRuleResolution(ctx, store, ref)
	if err != nil || got.Selection.Digest != resolved.Selection.Digest {
		t.Fatalf("read persisted resolve result: %+v %v", got, err)
	}
	rule := resolved.Selection.Rule
	if rule.Cadence == nil || rule.Cadence.P25Frames != 80 || rule.Cadence.P75Frames != 100 || len(rule.Details) < 1 {
		t.Fatalf("did not retain cadence and evidence-bound detail: %+v", rule)
	}
	plan := videoingest.EditingPlan{Captions: []videoingest.EditingCaption{{StartFrame: 0, EndFrame: 45, Text: "这里讨论种子吸水"}, {StartFrame: 45, EndFrame: 100, Text: "随后伸出胚根"}}}
	out, _ := json.Marshal(audienceContext(resolved, plan, []sceneSlot{{StartFrame: 0, EndFrame: 100}}))
	if strings.Contains(string(out), "US bond") || strings.Contains(string(out), "Source topic") || !strings.Contains(string(out), "stable-graphic-anchor") {
		t.Fatalf("rule details not limited to transferable structures: %s", out)
	}
	if _, _, err = resolveTemplateRuleProduction(ctx, store, db, "demo@2"); err == nil {
		t.Fatal("unknown version resolved")
	}
	if err = os.WriteFile(filepath.Join(cas, sound.SHA256), []byte("wrong wave"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err = resolveTemplateRuleProduction(ctx, store, db, "demo@1"); err == nil {
		t.Fatal("version resolved despite corrupted WAV")
	}
}

func TestAudiencePackagingStatesFollowApprovedClock(t *testing.T) {
	c := directorClock{Cues: []videoingest.EditingCaption{
		{StartFrame: 0, EndFrame: 117, Text: "那先进封装呢是因为单颗芯片性能逼近极限"},
		{StartFrame: 117, EndFrame: 245, Text: "必须通过2.5D和3D的堆叠来提升算力"},
	}, Words: []sourceOnset{{46, "单"}, {55, "颗"}, {61, "芯"}, {69, "片"}, {79, "性能逼近极限"}, {144, "2."}, {153, "5"}, {159, "D"}, {167, "和"}, {176, "3"}, {184, "D"}, {190, "的堆底来提升算力"}}}
	rule := templaterules.Rule{Mechanisms: []templaterules.Mechanism{{Role: "explain", Structure: "presenter-with-graphic", Progression: "reveal-when-supported"}}}
	slots := []sceneSlot{{StartFrame: 0, EndFrame: 117}, {StartFrame: 117, EndFrame: 245}}
	result := c.audienceStoryboard(slots, rule)
	if len(result) != 2 {
		t.Fatalf("expected two original scenes: %+v", result)
	}
	prog := videoingest.SceneProgram{Scenes: []videoingest.Scene{result[0].Scene, result[1].Scene}}
	if err := validateTemplateSceneProgram(prog, videoingest.EditingPlan{FPS: 30, Frames: 245, Captions: c.Cues}); err != nil {
		t.Fatal(err)
	}
	geom := map[int][]videoingest.SceneGraphicElement{}
	text := map[int]string{}
	for _, s := range prog.Scenes {
		for _, l := range s.Layers {
			at := int(s.StartFrame) + l.Delay
			if l.Graphic != nil {
				geom[at] = l.Graphic.Elements
			}
			if l.Text != "" {
				text[at] = l.Text
			}
		}
	}
	if len(geom[46]) != 2 || len(geom[144]) != 3 || len(geom[176]) != 3 || text[144] != "2.5D" || text[176] != "3D" ||
		geom[144][1].Y != geom[144][2].Y || geom[176][1].X != geom[176][2].X || geom[176][1].Y == geom[176][2].Y {
		t.Fatalf("wrong word-timed layouts: %v %v", geom, text)
	}
	for _, bad := range []directorClock{
		{Cues: c.Cues, Words: c.Words[:8]},
		{Cues: []videoingest.EditingCaption{c.Cues[0], {StartFrame: 117, EndFrame: 245, Text: "不能通过2.5D和3D的堆叠来提升算力"}}, Words: c.Words},
		{Cues: []videoingest.EditingCaption{{StartFrame: 0, EndFrame: 117, Text: "先种下种子"}, {StartFrame: 117, EndFrame: 245, Text: "随后胚根伸出"}}, Words: c.Words},
	} {
		if len(bad.audienceStoryboard(slots, rule)) != 0 {
			t.Fatal("unsupported subject, missing clock or negation produced packaging diagram")
		}
	}
}

func TestAudienceParagraphsAdaptToDifferentSubject(t *testing.T) {
	p := videoingest.EditingPlan{Captions: []videoingest.EditingCaption{{StartFrame: 0, EndFrame: 30, Text: "来看一颗种子"}, {StartFrame: 57, EndFrame: 123, Text: "种子先吸水"}, {StartFrame: 123, EndFrame: 177, Text: "随后胚根伸出"}, {StartFrame: 177, EndFrame: 231, Text: "然后出现第一片叶子"}, {StartFrame: 260, EndFrame: 312, Text: "最后总结一下"}}}
	got := audienceParagraphs(p, []sceneSlot{{StartFrame: 75, EndFrame: 170}})
	if len(got) != 1 || got[0].Start != 57 || got[0].End != 231 || len(got[0].Cues) != 3 || !strings.Contains(got[0].Objective, "one evidenced state") {
		t.Fatalf("bad cross-slot source paragraph: %+v", got)
	}
	p.Captions[2].Text = "有些种子没有伸出胚根"
	got = audienceParagraphs(p, []sceneSlot{{StartFrame: 75, EndFrame: 170}})
	if strings.Contains(got[0].Objective, "one evidenced state") {
		t.Fatalf("negation received positive process summary: %+v", got)
	}
}

func TestFixedRuleSurvivesActualRenderPreflightAndRejectsSubstitution(t *testing.T) {
	ctx := context.Background()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg required to verify the real render preflight")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe required to verify the real render preflight")
	}
	source := filepath.Join(t.TempDir(), "source.mp4")
	if b, err := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=c=gray:s=96x160:r=30", "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000", "-t", "6", "-c:v", "libx264", "-threads", "1", "-c:a", "aac", source).CombinedOutput(); err != nil {
		t.Fatalf("create fixture: %v: %s", err, b)
	}
	id, _, err := videoingest.InspectEditingSource(ctx, source, videoingest.FFmpegToolchain{})
	if err != nil {
		t.Fatal(err)
	}
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	words := []videoingest.SpeechWord{{End: 1, Text: "本季"}, {Start: 1, End: 2, Text: "交付率稳在"}, {Start: 2, End: 3, Text: "17%"}, {Start: 3, End: 6, Text: "随后复查"}}
	speech, err := saveJSON(ctx, store, videoingest.Speech{SchemaVersion: "agentfactory.asr/v1", SourceSHA256: id.SHA256, DurationMS: id.DurationMS, Provider: "synthetic", Model: "synthetic", Language: "zh", Segments: []videoingest.SpeechSegment{{End: 6, Text: "本季交付率稳在17%随后复查", Words: words}}})
	if err != nil {
		t.Fatal(err)
	}
	base, err := compileHFPlan(ctx, store, source, speech, nil, "", "full")
	if err != nil {
		t.Fatal(err)
	}
	refSHA := strings.Repeat("b", 64)
	profile, err := saveJSON(ctx, store, templateReference{Rhythm: finevisual.Rhythm{SourceSHA: refSHA, Samples: 6}, Cuts: videoingest.HyperFramesMeasurement{SourceSHA256: refSHA}, ShotFrames: 180})
	if err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(t.TempDir(), "rules.sqlite")
	getRef := func(version string) artifact.Ref {
		t.Helper()
		r, e := templaterules.Register(ctx, db, templaterules.Version{Name: "source", Version: version, TemplateSHA256: refSHA, Evidence: templaterules.Ref{SHA256: profile.SHA256, Size: profile.Size, MediaType: profile.MediaType}, Rule: templaterules.Rule{Policy: templaterules.Policy, MedianShotFrames: 180, Mechanisms: []templaterules.Mechanism{{Role: "explain", Structure: "presenter-with-graphic", Progression: "reveal-when-supported"}}}})
		if e != nil {
			t.Fatal(e)
		}
		out, e := saveJSON(ctx, store, ruleEvidence{Profile: profile, Selection: r})
		if e != nil {
			t.Fatal(e)
		}
		return out
	}
	a, b := getRef("1"), getRef("2")
	base.TemplateRule = &a
	cfg := &decisionProvider{kind: "external", root: t.TempDir()}
	edited, err := buildTemplateScenes(ctx, store, base, profile, cfg)
	if err != nil || cfg.counter.Load() != 0 {
		t.Fatalf("host fixture storyboard: %v", err)
	}
	if err = verifyHFPlanForRender(ctx, store, edited, source); err != nil {
		t.Fatalf("identical rule rejected before rendering: %v", err)
	}
	bad := edited
	bad.TemplateRule = &b
	if err = verifyHFPlanForRender(ctx, store, bad, source); err == nil {
		t.Fatal("render accepted valid but different version")
	}
	evidence, err := artifact.ReadJSON[templateSceneEvidence](ctx, store, *edited.SceneEvidence, maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	evidence.Program.Scenes[0].Layers[1].Delay--
	tref, err := saveJSON(ctx, store, evidence)
	if err != nil {
		t.Fatal(err)
	}
	bad = edited
	bad.SceneEvidence = &tref
	bad.Plan.SceneProgram = &evidence.Program
	if err = verifyHFPlanForRender(ctx, store, bad, source); err == nil {
		t.Fatal("render accepted earlier reveal despite the same rule")
	}
}

func TestControlledGraphicNeverIntersectsPresenterOrCaptionZone(t *testing.T) {
	ep := processStages{
		Intro: directorWindow{First: 9, Until: 45, Text: "单颗芯片"},
		Side:  directorWindow{First: 51, Until: 100, Text: "2.5D"},
		Stack: directorWindow{First: 78, Until: 100, Text: "3D"},
	}
	slot := sceneSlot{StartFrame: 0, EndFrame: 110}
	old, ok := projectPackaging(slot, ep, audienceStoryboardPolicyV1)
	if !ok || old.Scene.Presenter.W != 720 || old.Scene.Presenter.H != 1280 {
		t.Fatal("historical policy must remain byte-replayable")
	}
	fresh, ok := projectPackaging(slot, ep, audienceStoryboardPolicy)
	if !ok {
		t.Fatal("current canvas unexpectedly fell back")
	}
	limits := videoingest.SceneGeometryContract()
	zones, fit := explainerZones(limits)
	if !fit {
		t.Fatal("default presenter/graphic zones absent")
	}
	box := zones.Presenter
	last := fresh.Scene.PresenterMotion[len(fresh.Scene.PresenterMotion)-1]
	if last.At != int(ep.Intro.First) || last.Scale >= 100 || last.Scale < 50 {
		t.Fatal("did not finish smooth accommodation at the evidenced reveal")
	}
	// Reconstruct the actual scaled presenter bounds, including rounded scale.
	activeBottom := limits.CanvasHeight/2 + last.Y + (limits.CanvasHeight*last.Scale+199)/200
	if activeBottom > zones.Panel.Y {
		t.Fatal("first card appears during presenter movement")
	}
	if box.H < limits.CanvasHeight/2 || box.W < limits.CanvasWidth/2 {
		t.Fatalf("presenter viewport reduced to small inset: %+v", box)
	}
	if got := box.W*limits.CanvasHeight - box.H*limits.CanvasWidth; got <= -limits.CanvasHeight || got >= limits.CanvasHeight {
		t.Fatalf("portrait crop changed aspect: %+v", box)
	}
	position := map[string][]videoingest.SceneBox{}
	for _, l := range fresh.Scene.Layers {
		if l.Box.Y < box.Y+box.H || l.Box.Y+l.Box.H > limits.LayerMaxY {
			t.Fatalf("%s intersects face/presenter or caption area: %+v", l.Kind, l.Box)
		}
		position[l.Kind] = append(position[l.Kind], l.Box)
	}
	for kind, boxes := range position {
		if len(boxes) != 3 || boxes[0] != boxes[1] || boxes[1] != boxes[2] {
			t.Fatalf("%s moved anchor between reveals: %v", kind, boxes)
		}
	}
	clear := limits
	clear.LayerMaxY = limits.MinBoxSize * 4
	if _, ok := explainerZones(clear); ok {
		t.Fatal("cramped frame should remain presenter-only")
	}
	for i, l := range fresh.Scene.Layers {
		prev := old.Scene.Layers[i]
		if l.Delay != prev.Delay || l.End != prev.End || l.Text != prev.Text {
			t.Fatal("layout correction changed speech-bound timing or labels")
		}
	}
}
