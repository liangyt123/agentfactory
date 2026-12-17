package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/finevisual"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestReplicaComparisonActualCompileBindAndProductionHandler(t *testing.T) {
	for _, x := range []string{"ffmpeg", "ffprobe"} {
		if _, e := exec.LookPath(x); e != nil {
			t.Skip(x)
		}
	}
	ctx := context.Background()
	root := t.TempDir()
	dir := filepath.Join(root, "roughcut-fixture", "export")
	if e := os.MkdirAll(dir, 0700); e != nil {
		t.Fatal(e)
	}
	source := filepath.Join(dir, "roughcut.mp4")
	if b, e := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=c=gray:s=96x160:r=30", "-f", "lavfi", "-i", "sine=frequency=370:sample_rate=48000", "-t", "6", "-c:v", "libx264", "-threads", "1", "-c:a", "aac", source).CombinedOutput(); e != nil {
		t.Fatalf("create isolated synthetic source: %v %s", e, b)
	}
	if e := os.WriteFile(filepath.Join(dir, "roughcut.srt"), []byte("fixture"), 0600); e != nil {
		t.Fatal(e)
	}
	id, _, e := videoingest.InspectEditingSource(ctx, source, videoingest.FFmpegToolchain{})
	if e != nil {
		t.Fatal(e)
	}
	casDir := t.TempDir()
	store, e := artifact.NewFilesystem(casDir, maxArtifact)
	if e != nil {
		t.Fatal(e)
	}
	save := func(v any) artifact.Ref {
		t.Helper()
		x, e := saveJSON(ctx, store, v)
		if e != nil {
			t.Fatal(e)
		}
		return x
	}
	x := roughCutExport{}
	x.Receipt.VideoSHA256 = id.SHA256
	x.Receipt.SubtitleSHA256 = digest([]byte("fixture"))
	mr := save(compositionMedia{SchemaVersion: "agentfactory.rendered-media/v1", Export: save(x), Directory: "roughcut-fixture/export", VideoSHA256: x.Receipt.VideoSHA256, SubtitleSHA256: x.Receipt.SubtitleSHA256})
	q := []string{"同一只馆藏木箱", "冷库保持恒温", "展厅温度变化", "回到讲者解释"}
	start := []float64{0, 1, 3, 5}
	end := []float64{1, 3, 5, 6}
	s := videoingest.Speech{SchemaVersion: "agentfactory.asr/v1", SourceSHA256: id.SHA256, DurationMS: id.DurationMS, Provider: "synthetic", Model: "synthetic", Language: "zh"}
	for i, v := range q {
		s.Segments = append(s.Segments, videoingest.SpeechSegment{Start: start[i], End: end[i], Text: v, Words: []videoingest.SpeechWord{{Start: start[i], End: end[i], Text: v}}})
	}
	orig, e := compileHFPlan(ctx, store, source, save(s), &mr, "", "full")
	if e != nil {
		t.Fatal(e)
	}
	if len(orig.Plan.Captions) != 4 {
		t.Fatalf("fixture failed to retain independent cue boundaries: %#v", orig.Plan.Captions)
	}
	reference := strings.Repeat("b", 64)
	profile := save(templateReference{Rhythm: finevisual.Rhythm{SourceSHA: reference, Samples: 6}, Cuts: videoingest.HyperFramesMeasurement{SourceSHA256: reference}, ShotFrames: 60})
	baseDigest, e := sceneBaseDigest(orig)
	if e != nil {
		t.Fatal(e)
	}
	mainGraphic := &videoingest.SceneGraphic{Elements: []videoingest.SceneGraphicElement{
		{Kind: "rect", X: 70, Y: 150, Width: 850, Height: 680, Color: "#634421"},
		{Kind: "rect", X: 120, Y: 380, Width: 760, Height: 95, Color: "#C18F43"},
	}}
	makeProgram := func(variant string) videoingest.SceneProgram {
		p := videoingest.SceneProgram{}
		for i := range q {
			scene := videoingest.Scene{StartFrame: int64(start[i] * 30), EndFrame: int64(end[i] * 30), Presenter: videoingest.SceneBox{X: 20, Y: 535, W: 230, H: 425}, Background: "#142633"}
			if i == 3 {
				scene.Presenter = videoingest.FullScenePresenter()
			} else {
				g := mainGraphic
				if variant == "changed-prop" && i == 2 {
					copyGraphic := *g
					copyGraphic.Elements = append([]videoingest.SceneGraphicElement{}, g.Elements...)
					copyGraphic.Elements[1].X++
					g = &copyGraphic
				}
				scene.Layers = append(scene.Layers, videoingest.SceneLayer{Kind: "infographic", Box: videoingest.SceneBox{X: 220, Y: 175, W: 360, H: 300}, Color: "#634421", Graphic: g})
				if i == 1 || i == 2 {
					v := videoingest.SceneLayer{Kind: "text", Color: "#E9E3CE", Box: videoingest.SceneBox{X: 410, Y: 540, W: 242, H: 72, Entry: 6}, Text: "冷库", MoveX: 12}
					if i == 2 {
						v.Text = "展厅"
						v.MoveX = 0
						v.MoveY = 14
						if variant == "color-only" {
							v.MoveX = 12
							v.MoveY = 0
							v.Color = "#FF8167"
						}
					}
					if variant != "missing-condition" || i == 1 {
						scene.Layers = append(scene.Layers, v)
					}
				}
			}
			p.Scenes = append(p.Scenes, scene)
		}
		return p
	}
	sceneRecord := func(variant string) hfPlanRecord {
		p := makeProgram(variant)
		r := orig
		r.Plan.SceneProgram = &p
		r.SceneEvidence = new(artifact.Ref)
		*r.SceneEvidence = save(templateSceneEvidence{Reference: profile, Base: baseDigest, Program: p, Model: "synthetic compiler fixture", Mechanisms: usedSceneMechanisms(p)})
		return r
	}
	sha, e := renderIdentityJSON(mainGraphic)
	if e != nil {
		t.Fatal(e)
	}
	captions, e := renderIdentityJSON(orig.Plan.Captions)
	if e != nil {
		t.Fatal(e)
	}
	cue := func(i int) narrativePresentationCue { return narrativePresentationCue{Cue: i, Quote: q[i]} }
	a := replicaComparisonApproval{Schema: comparisonReplicaSchema, Policy: save(editorialRules{Version: productionEditorialRuleSchema, CaptionSafeY: 1000, WarningMaxFrames: 18}), Scope: editorialScope{Active: []string{"comparison"}}, SourceSHA: id.SHA256, CaptionSHA: captions, ReferenceSHA: reference, SubjectSHA: sha,
		Common: cue(0), First: replicaComparisonCondition{Cue: cue(1), Label: "冷库"}, Second: replicaComparisonCondition{Cue: cue(2), Label: "展厅"}, Release: cue(3)}
	approval := save(a)
	path := func(name string, v artifact.Ref) string {
		t.Helper()
		b, _ := json.Marshal(v)
		p := filepath.Join(root, name)
		if e := os.WriteFile(p, b, 0600); e != nil {
			t.Fatal(e)
		}
		return p
	}
	initial := save(sceneRecord("valid"))
	var out bytes.Buffer
	if e := runReplicaComparisonBind([]string{"-source", source, "-from", path("original.json", initial), "-approval", path("comparison.json", approval), "-artifacts", casDir}, &out); e != nil {
		t.Fatalf("valid trusted compiler comparison not admitted: %v", e)
	}
	var bound artifact.Ref
	if e := json.Unmarshal(out.Bytes(), &bound); e != nil {
		t.Fatal(e)
	}
	calls := 0
	hook := func(_ context.Context, _ videoingest.HyperFrames, _ videoingest.FFmpegToolchain, _ videoingest.EditingPlan, _, _ string) (videoingest.HyperFramesReceipt, error) {
		calls++
		return videoingest.HyperFramesReceipt{}, nil
	}
	invoke := func(plan, required artifact.Ref) (productionValues, error) {
		for _, h := range applicationProductionCatalog(store, productionResources{OutputRoot: root, HFExecutable: "not-invoked", hfRenderer: hook, ReplicaApproval: &required}) {
			if h.Descriptor.ID == "hyperframes_render" {
				x, e := capabilityOutput("editing_plan", plan)
				if e != nil {
					return nil, e
				}
				return h.Execute(ctx, x)
			}
		}
		t.Fatal("actual renderer node missing")
		return nil, nil
	}
	done, e := invoke(bound, approval)
	if e != nil || calls != 1 {
		t.Fatalf("bound comparison did not reach actual handler output: %v %d", e, calls)
	}
	rr, e := capabilityRef(done, "render")
	if e != nil {
		t.Fatal(e)
	}
	receipt, e := artifact.ReadJSON[hfRenderRecord](ctx, store, rr, maxArtifact)
	if e != nil || receipt.Binding == nil || receipt.Binding.ReplicaComparison == nil || len(receipt.Binding.ReplicaComparison.Windows) != 3 {
		t.Fatalf("render receipt omitted verified comparison projection: %v %#v", e, receipt.Binding)
	}
	for _, bad := range []string{"changed-prop", "color-only", "missing-condition"} {
		r := sceneRecord(bad)
		r.ReplicaApproval = &approval
		if _, e := invoke(save(r), approval); e == nil || calls != 1 {
			t.Fatalf("%s reached actual renderer: %v", bad, e)
		}
	}
	if _, e := invoke(initial, approval); e == nil || calls != 1 {
		t.Fatal("unbound prior render defeated operator replica mode")
	}
	wrongPolicy := a
	wrongPolicy.Policy = save(editorialRules{Version: "agentfactory.editorial-preflight/v2", CaptionSafeY: 1000, WarningMaxFrames: 18})
	wrongRef := save(wrongPolicy)
	wrongPlan := sceneRecord("valid")
	wrongPlan.ReplicaApproval = &wrongRef
	if _, e := invoke(save(wrongPlan), wrongRef); e == nil || calls != 1 {
		t.Fatal("wrong editorial policy reached render")
	}

	approvedGraphic := save(mainGraphic)
	freshApproval := a
	freshApproval.SubjectGraphic = &approvedGraphic
	freshApproval.First.Action = "from_right"
	freshApproval.Second.Action = "from_below"
	freshApproved := save(freshApproval)
	fresh := orig
	fresh.ReplicaApproval = &freshApproved
	fresh, e = buildTemplateScenes(ctx, store, fresh, profile, nil)
	if e != nil {
		t.Fatalf("fresh approved input did not reach trusted storyboard compiler without fallback: %v", e)
	}
	freshEvidence, e := artifact.ReadJSON[templateSceneEvidence](ctx, store, *fresh.SceneEvidence, maxArtifact)
	if e != nil || freshEvidence.StoryboardPolicy != replicaComparisonStoryboardPolicy {
		t.Fatalf("missing specific compiler policy: %v", e)
	}
	if _, e := invoke(save(fresh), freshApproved); e != nil || calls != 2 {
		t.Fatalf("fresh trusted program failed production replay: %v %d", e, calls)
	}
	freshEvidence.Program.Scenes[2].Layers[1].MoveY++
	changedEvidence := save(freshEvidence)
	fresh.SceneEvidence = &changedEvidence
	fresh.Plan.SceneProgram = &freshEvidence.Program
	if _, e := invoke(save(fresh), freshApproved); e == nil || calls != 2 {
		t.Fatal("edit to independently approved direction bypassed host replay")
	}

	a.First.Cue.Quote = "no-match; new topic"
	different := save(a)
	r := sceneRecord("valid")
	r.ReplicaApproval = &different
	if _, e := invoke(save(r), different); e == nil || !strings.Contains(e.Error(), "no-match") || calls != 2 {
		t.Fatalf("untriggered second input reached renderer: %v", e)
	}
}

func TestReplicaLongPresenterSlotsAreSeamlessAndCaptionSafe(t *testing.T) {
	cues := []videoingest.EditingCaption{{StartFrame: 890, EndFrame: 920}}
	slots, err := replicaPresenterSlots(cues, 0, 931)
	if err != nil || len(slots) != 2 {
		t.Fatalf("partition: %#v %v", slots, err)
	}
	a, b := slots[0], slots[1]
	if a.StartFrame != 0 || a.EndFrame != 890 || b.StartFrame != a.EndFrame || b.EndFrame != 931 ||
		a.Presenter != videoingest.FullScenePresenter() || a.Presenter != b.Presenter ||
		a.Background != b.Background || len(a.Layers) != 0 || len(b.Layers) != 0 ||
		a.PresenterContinuity != nil || b.PresenterContinuity != nil || a.FlashFrames != 0 || b.FlashFrames != 0 {
		t.Fatalf("should be contiguous unanimated presenter at a caption boundary: %#v", slots)
	}
	if _, err := replicaPresenterSlots([]videoingest.EditingCaption{{StartFrame: 0, EndFrame: 920}}, 0, 940); err == nil {
		t.Fatal("must not partition through an unsupported caption longer than a slot")
	}
}
