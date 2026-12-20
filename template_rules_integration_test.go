package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/fineassets"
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
	t.Run("frozen library separates learning and production", func(t *testing.T) {
		targetRoot := t.TempDir()
		prodDB := filepath.Join(targetRoot, "transfer.sqlite")
		var output bytes.Buffer
		if err := runTemplateFreeze([]string{"-db", db, "-artifacts", cas, "-out", prodDB, "-rules", "demo@1"}, &output); err != nil {
			t.Fatal(err)
		}
		var lease struct {
			Pin string `json:"release_sha256"`
		}
		if err := json.Unmarshal(output.Bytes(), &lease); err != nil {
			t.Fatal(err)
		}
		active, err := bindFrozenTemplate(ctx, prodDB, lease.Pin, "demo@1")
		if err != nil {
			t.Fatal(err)
		}
		target, err := artifact.NewFilesystem(filepath.Join(targetRoot, "empty-cas"), maxArtifact)
		if err != nil {
			t.Fatal(err)
		}
		token, got, err := resolveTemplateRuleProduction(active, target, prodDB, "demo@1")
		if err != nil || got.Selection.Digest != resolved.Selection.Digest {
			t.Fatalf("native DAG did not resolve from empty target CAS: %v", err)
		}
		p, err := artifact.ReadJSON[templateReference](ctx, target, got.Profile, maxArtifact)
		if err != nil || p.Rhythm.Samples != 19 || p.ShotFrames != 80 || p.Visual != nil || p.Motion != nil || p.LearningWiki != nil || len(p.ShotCadence)+len(p.Rhythm.Windows) != 0 || string(p.Cuts.Observation) != "null" {
			t.Fatalf("wrong bounded production profile: %+v %v", p, err)
		}
		if _, err = readRuleResolution(ctx, target, token); err == nil {
			t.Fatal("frozen receipt trusted without its external release pin")
		}
		if _, err = bindFrozenTemplate(ctx, prodDB, strings.Repeat("1", 64), "demo@1"); err == nil {
			t.Fatal("wrong release accepted")
		}
		if _, err = bindFrozenTemplate(ctx, prodDB, lease.Pin, "demo@2"); err == nil {
			t.Fatal("unfrozen version accepted")
		}
		before := m1Must(os.ReadFile(prodDB))(t)
		projectAlias := filepath.Join(targetRoot, "alias.sqlite")
		if err := os.Link(prodDB, projectAlias); err != nil {
			t.Fatal(err)
		}
		for _, p := range []string{prodDB, projectAlias} {
			if err := runHyperFrames("hyperframes-inspect", []string{
				"-artifacts", filepath.Join(targetRoot, "empty-cas"), "-template-rule-db", prodDB,
				"-template-rule", "demo@1", "-frozen-template-sha256", lease.Pin, "-project-db", p,
			}); err == nil || !strings.Contains(err.Error(), "separate regular file") {
				t.Fatalf("replay accepted the release as its project DB: %v", err)
			}
		}
		s := templaterules.Selection{Name: "target", Version: "1"}
		if _, err := templaterules.RegisterProjectYAML(ctx, prodDB, s, []byte("example: target\n")); err == nil || !strings.Contains(err.Error(), "release is read-only") {
			t.Fatalf("SQLite writer accepted project in a sealed library: %v", err)
		}
		if after := m1Must(os.ReadFile(prodDB))(t); !bytes.Equal(before, after) {
			t.Fatal("rejected mutation changed the frozen file")
		}
		conn, err := sql.Open("sqlite", prodDB)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		var body []byte
		if err = conn.QueryRow("SELECT body FROM template_release_yaml").Scan(&body); err != nil {
			t.Fatal(err)
		}
		bad := bytes.Replace(body, []byte(`"sample_count": 19`), []byte(`"sample_count": 20`), 1)
		if bytes.Equal(body, bad) {
			t.Fatal("mutation did not alter the aggregate")
		}
		if _, err = conn.Exec("UPDATE template_release_yaml SET body=?,sha256=?", bad, digest(bad)); err != nil {
			t.Fatal(err)
		}
		if _, err = bindFrozenTemplate(ctx, prodDB, lease.Pin, "demo@1"); err == nil {
			t.Fatal("tampered aggregate and recomputed row hash accepted")
		}

		// Optional public example: freeze anew from the synthetic learning fixture.
		// Never export the scratch database deliberately corrupted above.
		if dir := os.Getenv("AF_SQLITE_EXAMPLE_OUT"); dir != "" {
			if !filepath.IsAbs(dir) {
				t.Fatal("AF_SQLITE_EXAMPLE_OUT must be a new absolute directory")
			}
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err) // existing paths, including symlinks, must not be reused
			}
			exampleDB := filepath.Join(dir, "rules.sqlite")
			var receipt bytes.Buffer
			if err := runTemplateFreeze([]string{"-db", db, "-artifacts", cas, "-out", exampleDB, "-rules", "demo@1"}, &receipt); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(receipt.Bytes(), output.Bytes()) {
				t.Fatal("rebuilding the synthetic release changed its logical pin")
			}
			active, err := bindFrozenTemplate(ctx, exampleDB, lease.Pin, "demo@1")
			if err != nil {
				t.Fatal(err)
			}
			isolated, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
			if err != nil {
				t.Fatal(err)
			}
			_, readBack, err := resolveTemplateRuleProduction(active, isolated, exampleDB, "demo@1")
			if err != nil || readBack.Selection.Digest != resolved.Selection.Digest {
				t.Fatalf("exported fixture did not resolve in an empty CAS: %v", err)
			}
			if err := os.WriteFile(filepath.Join(dir, "release.sha256"), []byte(lease.Pin+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
			t.Logf("verified demo@1 in a fresh CAS; release_sha256=%s", lease.Pin)
		}
	})
	rule := resolved.Selection.Rule
	if len(rule.QualityChecks) != 1 || rule.QualityChecks[0] != templaterules.QualityFactImageSpokenAnchor {
		t.Fatalf("reviewed explanatory graphics did not register a closed SQLite quality check: %+v", rule.QualityChecks)
	}
	legacy := resolved.Selection.Version
	legacy.Name = "legacy-demo"
	legacy.Rule.QualityChecks = nil
	legacyResolved, err := templaterules.Register(ctx, db, legacy)
	if err != nil {
		t.Fatal(err)
	}
	_, replayedLegacy, err := resolveTemplateRuleProduction(ctx, store, db, "legacy-demo@1")
	if err != nil || replayedLegacy.Selection.Digest != legacyResolved.Digest || len(replayedLegacy.Selection.Rule.QualityChecks) != 0 {
		t.Fatalf("legacy rule must keep its immutable digest and policy: %+v %v", replayedLegacy, err)
	}
	badLegacy := legacy
	badLegacy.Name = "bad-legacy"
	badLegacy.Rule.MedianShotFrames++
	if _, err := templaterules.Register(ctx, db, badLegacy); err != nil {
		t.Fatal(err)
	}
	if _, _, err = resolveTemplateRuleProduction(ctx, store, db, "bad-legacy@1"); err == nil {
		t.Fatal("legacy quality compatibility masked an unrelated rule change")
	}

	strictPlan := hfPlanRecord{TemplateRule: &ref, Plan: videoingest.EditingPlan{Assets: []fineassets.Placement{{ID: "needs-proof"}}}}
	if _, err := assetRevealLimits(ctx, store, strictPlan, directorClock{}); err == nil {
		t.Fatal("resolved SQLite quality check permits an image without approval")
	}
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
	// A new observed version must use the actual SQLite writer and verified
	// resolver. Nothing about the test clip is promoted or sent to the director.
	idsForObservations := []string{templaterules.PatternSameObject, templaterules.PatternCommentary, templaterules.PatternSplit, templaterules.PatternReveal, templaterules.PatternPresenterRelease}
	makeProof := func(level string, ids []string) artifact.Ref {
		proof := put(`{"synthetic_fixture":"`+level+`","no_real_world_claim":true}`, "application/json")
		descriptor, e := saveJSON(ctx, store, observedPatternReceipt{Schema: observedPatternReceiptSchema, TemplateSHA: refSHA, Kind: level, PatternIDs: ids, Observation: proof})
		if e != nil {
			t.Fatal(e)
		}
		return descriptor
	}
	rf := makeProof(templaterules.SupportOriginal, idsForObservations)
	manual := makeProof(templaterules.SupportManual, idsForObservations[:1])
	compiler := makeProof(templaterules.SupportCompiler, idsForObservations[:1])
	m := observedPatternManifest{Schema: observedPatternManifestSchema, TemplateSHA: refSHA}
	for _, id := range idsForObservations {
		x := observedPatternItem{ID: id, Supports: []observedPatternSupport{{Level: templaterules.SupportOriginal, Evidence: rf}}}
		if id == templaterules.PatternSameObject {
			x.Supports = append(x.Supports, observedPatternSupport{Level: templaterules.SupportManual, Evidence: manual}, observedPatternSupport{Level: templaterules.SupportCompiler, Evidence: compiler})
		}
		m.Items = append(m.Items, x)
	}
	manifest := filepath.Join(t.TempDir(), "observed.json")
	fn := func(m observedPatternManifest) {
		t.Helper()
		buf, e := json.Marshal(m)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(manifest, buf, 0600); e != nil {
			t.Fatal(e)
		}
	}
	fn(m)
	storeArgs := []string{"-artifacts", cas, "-template-rule-db", db, "-template-rule", "demo@observed1", "-base-rule", "demo@1", "-observed-manifest", manifest}
	var saved bytes.Buffer
	if e := runObservedRuleStore("template-rule-add-observations", storeArgs, &saved); e != nil {
		t.Fatal(e)
	}
	_, observed, e := resolveTemplateRuleProduction(ctx, store, db, "demo@observed1")
	if e != nil || observed.Selection.Rule.Observed == nil || len(observed.Selection.Rule.Observed.Items) != 5 {
		t.Fatalf("observed version not resolved %#v %v", observed, e)
	}
	var proofOfRow templaterules.Resolved
	if e = json.Unmarshal(saved.Bytes(), &proofOfRow); e != nil || proofOfRow.Digest != observed.Selection.Digest {
		t.Fatal("registered output does not match persisted version", e)
	}
	for _, it := range observed.Selection.Rule.Observed.Items {
		if it.Stage != "candidate_only" || it.RealProduction != "not_verified" || it.BlindTransfer != "not_verified" {
			t.Fatalf("implicit promotion: %#v", it)
		}
		if it.ID == templaterules.PatternSameObject && len(it.Support) != 3 {
			t.Fatal("lost the support strata")
		}
	}
	if before, e := templaterules.Resolve(ctx, db, templaterules.Selection{Name: "demo", Version: "1"}); e != nil || before.Digest != resolved.Selection.Digest || before.Rule.Observed != nil {
		t.Fatal("base rule version changed", e)
	}
	var readback bytes.Buffer
	if e := runObservedRuleStore("template-rule-inspect", []string{"-artifacts", cas, "-template-rule-db", db, "-template-rule", "demo@observed1"}, &readback); e != nil || !strings.Contains(readback.String(), observed.Selection.Digest) {
		t.Fatal("actual inspection did not read observed row", e)
	}
	public, _ := json.Marshal(audienceContext(observed, plan, []sceneSlot{{StartFrame: 0, EndFrame: 100}}))
	if strings.Contains(string(public), templaterules.PatternSameObject) || strings.Contains(string(public), m.Items[0].Supports[0].Evidence.SHA256) {
		t.Fatal("private candidate hints reached the director")
	}
	wrong := m
	wrong.TemplateSHA = strings.Repeat("c", 64)
	fn(wrong)
	storeArgs[5] = "demo@wrong-source"
	if e := runObservedRuleStore("template-rule-add-observations", storeArgs, io.Discard); e == nil {
		t.Fatal("observations from a different original attached")
	}
	wrong = m
	wrong.Items = append([]observedPatternItem(nil), m.Items...)
	wrong.Items[0].Supports = []observedPatternSupport{{Level: templaterules.SupportCompiler, Evidence: compiler}}
	fn(wrong)
	storeArgs[5] = "demo@fixture-only"
	if e := runObservedRuleStore("template-rule-add-observations", storeArgs, io.Discard); e == nil {
		t.Fatal("fixture promoted to original observation")
	}
	if e := os.WriteFile(filepath.Join(cas, compiler.SHA256), []byte("changed fixture proof"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, _, e := resolveTemplateRuleProduction(ctx, store, db, "demo@observed1"); e == nil {
		t.Fatal("observed version resolved with altered proof")
	}
	if _, _, e := resolveTemplateRuleProduction(ctx, store, db, "demo@1"); e != nil {
		t.Fatal("corrupted optional research proof should not change the original rule", e)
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
	result := c.audienceStoryboardForPolicy(slots, rule, audienceStoryboardPolicy)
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
		if len(bad.audienceStoryboardForPolicy(slots, rule, audienceStoryboardPolicy)) != 0 {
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
	root := t.TempDir()
	mediaDir := filepath.Join(root, "roughcut-fixture", "export")
	if err := os.MkdirAll(mediaDir, 0700); err != nil {
		t.Fatal(err)
	}
	srcBytes, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mediaDir, "roughcut.mp4"), srcBytes, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mediaDir, "roughcut.srt"), []byte("test fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	x := roughCutExport{}
	x.Receipt.VideoSHA256 = id.SHA256
	x.Receipt.SubtitleSHA256 = digest([]byte("test fixture"))
	export, err := saveJSON(ctx, store, x)
	if err != nil {
		t.Fatal(err)
	}
	media, err := saveJSON(ctx, store, compositionMedia{SchemaVersion: "agentfactory.rendered-media/v1", Export: export, Directory: "roughcut-fixture/export", VideoSHA256: x.Receipt.VideoSHA256, SubtitleSHA256: x.Receipt.SubtitleSHA256})
	if err != nil {
		t.Fatal(err)
	}
	base, err := compileHFPlan(ctx, store, source, speech, &media, "", "full")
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
	called := 0
	hook := func(_ context.Context, _ videoingest.HyperFrames, _ videoingest.FFmpegToolchain, p videoingest.EditingPlan, _, _ string) (videoingest.HyperFramesReceipt, error) {
		called++
		if p.SceneProgram == nil {
			t.Fatal("renderer missing verified scene program")
		}
		return videoingest.HyperFramesReceipt{}, nil
	}
	handlers := applicationProductionCatalog(store, productionResources{OutputRoot: root, HFExecutable: "not-invoked", hfRenderer: hook})
	var invoke func(context.Context, productionValues) (productionValues, error)
	for _, h := range handlers {
		if h.Descriptor.ID == "hyperframes_render" {
			invoke = h.Execute
			if h.Descriptor.Version != "v16" {
				t.Fatal("wrong render contract version")
			}
		}
	}
	if invoke == nil {
		t.Fatal("production render handler missing")
	}
	check := func(record hfPlanRecord, allowed bool) {
		t.Helper()
		ref, e := saveJSON(ctx, store, record)
		if e != nil {
			t.Fatal(e)
		}
		in, e := capabilityOutput("editing_plan", ref)
		if e != nil {
			t.Fatal(e)
		}
		prior := called
		out, e := invoke(ctx, in)
		if !allowed {
			if e == nil || called != prior {
				t.Fatalf("bad artifact reached renderer: %v", e)
			}
			return
		}
		if e != nil || called != prior+1 {
			t.Fatalf("valid artifact did not reach renderer: %v", e)
		}
		renderRef, e := capabilityRef(out, "render")
		if e != nil {
			t.Fatal(e)
		}
		receipt, e := artifact.ReadJSON[hfRenderRecord](ctx, store, renderRef, maxArtifact)
		if e != nil || receipt.Binding == nil || receipt.BindingSHA == "" || receipt.Binding.ReferenceSHA != refSHA || receipt.Binding.Profile == nil || *receipt.Binding.Profile != profile {
			t.Fatalf("render omitted input rule identity %v %#v", e, receipt.Binding)
		}
		if e := verifyHFOutputBinding(ctx, store, ref, record, receipt); e != nil {
			t.Fatal(e)
		}
		receipt.Binding.AssetsSHA = strings.Repeat("f", 64)
		if e := verifyHFOutputBinding(ctx, store, ref, record, receipt); e == nil {
			t.Fatal("candidate review accepted substituted asset binding")
		}

	}
	check(edited, true)
	rawBase := base
	rawBase.TemplateRule = nil
	raw, err := buildTemplateScenes(ctx, store, rawBase, profile, cfg)
	if err != nil {
		t.Fatal(err)
	}
	check(raw, true)

	bad := edited
	bad.TemplateRule = &b
	if err = verifyHFPlanForRender(ctx, store, bad, source); err == nil {
		t.Fatal("render accepted valid but different version")
	}
	check(bad, false)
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
	check(bad, false)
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
