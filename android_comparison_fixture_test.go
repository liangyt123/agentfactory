package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/liangyt123/agentfactory/finevisual"
	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

// Build the approved comparison through the existing Go path. Only the
// androidTest APK receives the inputs. No observation from this owned fixture
// is evidence about a private or commercial reference, or skill promotion.
func TestAndroidComparisonRenderFixture(t *testing.T) {
	out := os.Getenv("AF_ANDROID_COMPARISON_DIR")
	if out == "" {
		t.Skip("emulator fixture export is opt-in")
	}
	ctx := context.Background()
	root := t.TempDir()
	if err := os.MkdirAll(out, 0700); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
		t.Helper()
		if b, err := exec.Command("ffmpeg", append([]string{"-nostdin", "-v", "error"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("generate owned fixture: %v: %s", err, b)
		}
	}
	video := filepath.Join(root, "video.mp4")
	audio := filepath.Join(root, "audio.aac")
	src := filepath.Join(out, "comparison-input.mp4")
	refVideo := filepath.Join(root, "comparison-reference.mp4")
	// 192 video frames and 300 AAC frames both last 6.4s. An ADTS round
	// trip makes zero-based integer AAC packets without a priming edit list.
	run("-f", "lavfi", "-i", "testsrc2=s=720x1280:r=30", "-frames:v", "192", "-c:v", "libx264", "-preset", "ultrafast",
		"-threads", "2", "-g", "30", "-bf", "0", "-pix_fmt", "yuv420p", video)
	run("-f", "lavfi", "-i", "sine=frequency=370:sample_rate=48000", "-frames:a", "300", "-c:a", "aac", "-b:a", "96k", "-f", "adts", audio)
	run("-i", video, "-i", audio, "-map", "0:v:0", "-map", "1:a:0", "-c", "copy", src)
	run("-f", "lavfi", "-i", "color=c=0x142633:s=160x288:r=30:d=6.4", "-vf",
		"drawbox=x=48:y=44:w=80:h=48:color=0xA0682A:t=fill,drawbox=x=56:y=114:w=52:h=10:color=0xF0EBCF:t=fill:enable='between(t,1,2.9)',drawbox=x=65:y=130:w=52:h=10:color=0xF0EBCF:t=fill:enable='between(t,3,4.9)'",
		"-an", "-c:v", "libx264", "-qp", "0", "-threads", "1", refVideo)
	identity, frames, err := videoingest.InspectEditingSource(ctx, src, videoingest.FFmpegToolchain{})
	if err != nil || frames != 192 {
		t.Fatalf("inspect normalized comparison source: %d %v", frames, err)
	}
	refBytes, err := os.ReadFile(refVideo)
	if err != nil {
		t.Fatal(err)
	}
	referenceSHA := digest(refBytes)
	store, err := artifact.NewFilesystem(filepath.Join(root, "cas"), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	save := func(v any) artifact.Ref {
		t.Helper()
		ref, e := saveJSON(ctx, store, v)
		if e != nil {
			t.Fatal(e)
		}
		return ref
	}

	// Decode the separately authored reference; require the subject center
	// to agree across the two condition views and the label position to differ.
	samples := func(x, y, frame string) []byte {
		t.Helper()
		filter := "select=eq(n\\," + frame + "),crop=2:2:" + x + ":" + y
		b, err := exec.Command("ffmpeg", "-nostdin", "-v", "error", "-i", refVideo, "-vf", filter,
			"-frames:v", "1", "-f", "rawvideo", "-pix_fmt", "rgb24", "pipe:1").Output()
		if err != nil || len(b) != 12 {
			t.Fatalf("read owned reference witness: %v, %d bytes", err, len(b))
		}
		return b
	}
	firstSubject, secondSubject := samples("80", "60", "60"), samples("80", "60", "120")
	firstLabel, secondLabel := samples("80", "116", "60"), samples("80", "116", "120")
	if !bytes.Equal(firstSubject, secondSubject) || bytes.Equal(firstLabel, secondLabel) {
		t.Fatal("authored reference does not show the intended invariant subject and changed label")
	}
	kind := templaterules.PatternSameObject
	observation := save(map[string]any{"fixture_scope": "owned-test-only",
		"subject_pixels":   []string{digest(firstSubject), digest(secondSubject)},
		"condition_pixels": []string{digest(firstLabel), digest(secondLabel)}})
	support := save(observedPatternReceipt{Schema: observedPatternReceiptSchema, TemplateSHA: referenceSHA,
		Kind: templaterules.SupportOriginal, PatternIDs: []string{kind}, Observation: observation})
	manifest := save(observedPatternManifest{Schema: observedPatternManifestSchema, TemplateSHA: referenceSHA,
		Items: []observedPatternItem{{ID: kind, Supports: []observedPatternSupport{{Level: templaterules.SupportOriginal, Evidence: support}}}}})
	observed, err := projectObservedPatterns(ctx, store, manifest, referenceSHA)
	if err != nil {
		t.Fatal(err)
	}
	profile := save(templateReference{Rhythm: finevisual.Rhythm{SourceSHA: referenceSHA, Samples: 4},
		Cuts: videoingest.HyperFramesMeasurement{SourceSHA256: referenceSHA}, ShotFrames: 60})
	version := templaterules.Version{Name: "owned-comparison-fixture", Version: "1", TemplateSHA256: referenceSHA,
		Evidence: templaterules.Ref{SHA256: profile.SHA256, Size: profile.Size, MediaType: profile.MediaType},
		Rule: templaterules.Rule{Policy: templaterules.Policy, MedianShotFrames: 60, Observed: observed,
			Mechanisms: []templaterules.Mechanism{{Role: "compare", Structure: "presenter-with-graphic", Progression: "reveal-when-supported"}}}}
	db := filepath.Join(root, "owned-rules.db")
	resolved, err := templaterules.Register(ctx, db, version)
	if err != nil {
		t.Fatal(err)
	}
	resolved, err = templaterules.Resolve(ctx, db, templaterules.Selection{Name: version.Name, Version: version.Version})
	if err != nil {
		t.Fatal(err)
	}
	rule := save(ruleEvidence{Profile: profile, Selection: resolved})
	words := []string{"同一只馆藏木箱", "冷库保持恒温", "展厅温度变化", "回到讲者解释"}
	audioCue := videoingest.Speech{SchemaVersion: "agentfactory.asr/v1", SourceSHA256: identity.SHA256,
		DurationMS: identity.DurationMS, Provider: "owned-test-script", Model: "explicit-fixture-clock", Language: "zh"}
	for i, words := range words {
		a, b := []float64{0.1, 1, 3, 5}[i], []float64{0.9, 2.85, 4.85, 6.2}[i]
		audioCue.Segments = append(audioCue.Segments, videoingest.SpeechSegment{Start: a, End: b, Text: words,
			Words: []videoingest.SpeechWord{{Start: a, End: b, Text: words}}})
	}
	record, err := compileHFPlan(ctx, store, src, save(audioCue), nil, "", "full")
	if err != nil || len(record.Plan.Captions) != len(words) {
		t.Fatalf("compile normalized Go editing plan: %v", err)
	}
	capSHA, err := renderIdentityJSON(record.Plan.Captions)
	if err != nil {
		t.Fatal(err)
	}
	graphic := &videoingest.SceneGraphic{Elements: []videoingest.SceneGraphicElement{
		{Kind: "rect", X: 70, Y: 150, Width: 850, Height: 680, Color: "#A0682A"},
		{Kind: "rect", X: 120, Y: 380, Width: 760, Height: 95, Color: "#C18F43"},
	}}
	subject := save(graphic)
	cue := func(i int) narrativePresentationCue { return narrativePresentationCue{Cue: i, Quote: words[i]} }
	approval := replicaComparisonApproval{Schema: comparisonReplicaSchema, Scope: editorialScope{Active: []string{"comparison"}},
		SourceSHA: identity.SHA256, CaptionSHA: capSHA, ReferenceSHA: referenceSHA, RuleSHA: resolved.Digest,
		SubjectSHA: subject.SHA256, SubjectGraphic: &subject, ObservationID: kind, Common: cue(0), Release: cue(3),
		First:  replicaComparisonCondition{Cue: cue(1), Label: "冷库", Action: "from_right"},
		Second: replicaComparisonCondition{Cue: cue(2), Label: "展厅", Action: "from_below"},
		Policy: save(editorialRules{Version: productionEditorialRuleSchema, CaptionSafeY: 1000, WarningMaxFrames: 18}),
	}
	approved := save(approval)
	record.TemplateRule = &rule
	record.ReplicaApproval = &approved
	record, err = buildTemplateScenes(ctx, store, record, profile, nil)
	if err != nil {
		t.Fatal(err)
	}
	binding, err := verifyAndBindHFPlanForRender(ctx, store, record, src)
	if err != nil || binding.ReplicaComparison == nil || binding.RegisteredRuleSHA != resolved.Digest {
		t.Fatalf("replay same-object comparison proof: %#v %v", binding, err)
	}
	plan, err := videoingest.CompileComparisonRaster(record.Plan)
	if err != nil {
		t.Fatal(err)
	}
	unsupported := record.Plan
	changed := append([]videoingest.Scene(nil), unsupported.SceneProgram.Scenes...)
	changed[len(changed)-1].BackdropBlur = 4
	unsupported.SceneProgram = &videoingest.SceneProgram{Scenes: changed}
	if _, err := videoingest.CompileComparisonRaster(unsupported); err == nil {
		t.Fatal("unsupported flash reached approved comparison raster")
	}
	raster := save(plan)
	compiled := save(record.Plan)
	ledger := map[string]string{"scope": "owned-test-only", "planner": "host-go",
		"pattern": kind, "source_sha256": identity.SHA256, "reference_sha256": referenceSHA,
		"compiled_plan_sha256": compiled.SHA256, "raster_sha256": raster.SHA256,
		"rule_sha256": resolved.Digest, "approval_sha256": approved.SHA256, "program_sha256": binding.ProgramSHA}
	raw, err := readProductionBlob(ctx, store, raster, maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "comparison-plan.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	body, err := json.MarshalIndent(ledger, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "comparison-plan-proof.json"), body, 0600); err != nil {
		t.Fatal(err)
	}
	t.Logf("compiled and replayed %s: %s (%d frames)", kind, raster.SHA256, frames)
}
