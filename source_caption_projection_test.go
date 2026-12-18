package main

import (
	"context"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func sourceProjectionFixture(t *testing.T) (videoingest.RoughCutPlan, videoingest.Speech, videoingest.Source, videoingest.CutApproval) {
	t.Helper()
	src := videoingest.Source{SHA256: "input", DurationMS: 20000}
	target := videoingest.Source{SHA256: "output", DurationMS: 19000}
	orig := videoingest.Speech{SchemaVersion: "agentfactory.asr/v1", SourceSHA256: src.SHA256, DurationMS: src.DurationMS, Provider: "fixture-asr", Model: "pinned", Language: "zh",
		Segments: []videoingest.SpeechSegment{{Start: 1, End: 7, Text: "先说，弃词。然后说，最后。", Words: []videoingest.SpeechWord{
			{Start: 1, End: 2, Text: "先说，", Probability: .93},
			{Start: 2, End: 3, Text: "弃词。", Probability: .4},
			{Start: 5, End: 6, Text: "然后说，", Probability: .82},
			{Start: 6.5, End: 7, Text: "最后。", Probability: .83},
		}}}}
	toks, err := videoingest.CutTokens(orig, src)
	if err != nil {
		t.Fatal(err)
	}
	plan := videoingest.RoughCutPlan{SchemaVersion: "agentfactory.roughcut-plan/v1", Source: src, Tokens: toks,
		Candidates: []videoingest.CutCandidate{{ID: "cut", Kind: "retake", Range: videoingest.CutRange{StartMS: 2000, EndMS: 3000}, Tokens: []int{1}, Compare: []int{2}}}}
	return plan, orig, target, videoingest.CutApproval{IDs: []string{"cut"}}
}

func TestOriginalCaptionProjectionKeepsWordIDsAndSplitsAtCut(t *testing.T) {
	plan, orig, target, approval := sourceProjectionFixture(t)
	d := sourceCaptionDecision{Edits: []sourceCaptionEdit{{ID: 2, Before: "然后说，", After: "然后说。"}}, Uncertain: []int{1}}
	s, ids, err := projectOriginalCaptionWords(plan, approval, target, orig, d)
	if err != nil {
		t.Fatal(err)
	}
	if s.Provider != projectionProvider || !reflect.DeepEqual(ids, []int{0, 2, 3}) || len(s.Segments) != 2 ||
		s.Segments[0].End != 2 || s.Segments[1].Start != 4 || s.Segments[1].End != 6 || s.Segments[1].Words[0].Text != "然后说。" || s.Segments[1].Words[1].Start != 5.5 {
		t.Fatalf("wrong source mapping: %v %+v", ids, s)
	}
	// A factual doubt about audio removed in the exact edit does not
	// incorrectly block a retained cue; a retained token must be resolved.
	plan.Tokens[2].Score = .5
	orig.Segments[0].Words[2].Probability = .5
	d.Edits = []sourceCaptionEdit{}
	d.Uncertain = []int{2}
	if _, _, err := projectOriginalCaptionWords(plan, approval, target, orig, d); err == nil {
		t.Fatal("material ambiguity silently accepted")
	}
}

func TestOriginalCaptionProjectionRejectsForgedSourceAndBadCut(t *testing.T) {
	plan, orig, target, approval := sourceProjectionFixture(t)
	d := sourceCaptionDecision{Edits: []sourceCaptionEdit{}, Uncertain: []int{}}
	wrong := plan
	wrong.Tokens = append([]videoingest.CutToken{}, plan.Tokens...)
	wrong.Tokens[0].StartMS++
	if _, _, err := projectOriginalCaptionWords(wrong, approval, target, orig, d); err == nil {
		t.Fatal("forged source time accepted")
	}
	wrong = plan
	wrong.Candidates = append([]videoingest.CutCandidate{}, plan.Candidates...)
	wrong.Candidates[0].Range.EndMS = 5500
	if _, _, err := projectOriginalCaptionWords(wrong, approval, target, orig, d); err == nil {
		t.Fatal("cut through retained word accepted")
	}
	wrong = plan
	wrong.Source.SHA256 = "different"
	if _, _, err := projectOriginalCaptionWords(wrong, approval, target, orig, d); err == nil {
		t.Fatal("stale original ASR accepted")
	}
}

func TestSourceCaptionWordDecisionChecksConfidenceCriticalFieldsAndIDs(t *testing.T) {
	for _, tc := range []struct {
		before, after string
		confidence    float64
		want          bool
	}{
		{"在", "再", .51, true}, {"國", "国", .99, true}, {"還，", "还。", .91, true}, {"在", "再", .92, false}, {"运派", "硬盘", .51, false},
		{"40.17万亿美元", "40.71万亿美元", .4, false}, {"32.4万亿美元", "32.4万元", .4, false},
		{"17.5%", "175%", .4, false}, {"2026二季度", "2026三季度", .4, false}, {"不", "步", .5, false}, {"美联储", "美联署", .39, false},
		{"马", "马云", .4, false}, {"在", "再见", .4, false}, {"甲", "家", .42, false},
	} {
		t.Run(tc.before+"-"+tc.after, func(t *testing.T) {
			tokens := []videoingest.CutToken{{Index: 0, Text: tc.before, Score: tc.confidence}}
			d := sourceCaptionDecision{Edits: []sourceCaptionEdit{{ID: 0, Before: tc.before, After: tc.after, Reason: "Original context supports an ordinary word."}}, Uncertain: []int{}}
			if _, err := sourceCaptionEdits(tokens, 0, 1, d); (err == nil) != tc.want {
				t.Fatalf("want=%t err=%v", tc.want, err)
			}
			d.Edits[0].ID = 1
			if _, err := sourceCaptionEdits(tokens, 0, 1, d); err == nil {
				t.Fatal("foreign source ID accepted")
			}
		})
	}
}

func TestOriginalCaptionCapabilityExcludesSecondRecognizer(t *testing.T) {
	cat := applicationProductionCatalog(nil, productionResources{Source: "source", OutputRoot: "run", ASRPython: "never_call_python", ASRModel: "never_load_again", HFExecutable: "renderer_not_invoked", SourceOnlyCaptions: true})
	graph, err := localVideoGraph(cat)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, s := range graph.Steps {
		if s.ID == "reasr" {
			found = true
			if s.CapabilityID != "roughcut_project_original" {
				t.Fatal("graph still asks for downstream recognition")
			}
		}
	}
	if !found {
		t.Fatal("missing projection")
	}
	for _, h := range cat {
		if h.Descriptor.ID == "roughcut_reasr" {
			t.Fatal("provider is still registered in source-only mode")
		}
	}
}

func TestOriginalCaptionProjectionUsesSampleClockNotVideoRounding(t *testing.T) {
	plan, orig, target, approval := sourceProjectionFixture(t)
	plan.Policy.RepairRetakeBoundaries = true
	plan.SourceReview = &artifact.Ref{SHA256: strings.Repeat("a", 64), MediaType: "application/json", Size: 1}
	plan.Candidates[0].Range.EndMS = 3023
	plan.Tokens[2].StartMS = 3024
	orig.Segments[0].Words[2].Start = 3.024
	edl, err := videoingest.BuildRoughCutEDL(plan, approval.IDs)
	if err != nil || len(edl.Keep) != 2 || edl.Keep[1].AudioSource == nil {
		t.Fatalf("fixture failed to build sample clock: %+v %v", edl, err)
	}
	d := sourceCaptionDecision{Edits: []sourceCaptionEdit{}, Uncertain: []int{}}
	s, ids, err := projectOriginalCaptionWords(plan, approval, target, orig, d)
	if err != nil || len(ids) != 3 || len(s.Segments) != 2 || s.Segments[1].Start != 2.001 || s.Segments[1].End != 5.977 {
		t.Fatalf("word clock rounded to video frame instead of sample EDL: %+v %v", s, err)
	}
}

func TestSourceCaptionProtectsNamedContextAgainstHomophone(t *testing.T) {
	tokens := []videoingest.CutToken{{Index: 0, Text: "芯", Score: .4}, {Index: 1, Text: "科技", Score: .91}, {Index: 2, Text: "公司", Score: .92}}
	d := sourceCaptionDecision{Edits: []sourceCaptionEdit{{ID: 0, Before: "芯", After: "心", Reason: "same pronunciation"}}, Uncertain: []int{}}
	if _, err := sourceCaptionEdits(tokens, 0, 3, d); err == nil {
		t.Fatal("wrong company name was accepted")
	}
}

func TestOriginalCaptionReceiptReplaysAndRejectsSwappedEvidence(t *testing.T) {
	ctx := context.Background()
	store, err := artifact.NewFilesystem(filepath.Join(t.TempDir(), "cas"), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	save := func(x any) artifact.Ref {
		t.Helper()
		r, err := saveJSON(ctx, store, x)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	plan, orig, target, approval := sourceProjectionFixture(t)
	plan.Source.SHA256 = strings.Repeat("a", 64)
	orig.SourceSHA256 = plan.Source.SHA256
	target.SHA256 = strings.Repeat("b", 64)
	plan.Transcript = save(orig)
	planRef := save(plan)
	approval.Plan = planRef
	approvalRef := save(approval)
	export := save(roughCutExport{Plan: planRef, Approval: approvalRef, Receipt: videoingest.RoughCutReceipt{VideoSHA256: target.SHA256}})
	media := save(compositionMedia{Export: export, VideoSHA256: target.SHA256})
	raw, err := projectedOriginalSpeech(ctx, store, plan, approval, target, nil)
	if err != nil {
		t.Fatal(err)
	}
	p, err := videoingest.BuildEditingPlan(target, raw, 570, "Caption", "full")
	if err != nil {
		t.Fatal(err)
	}
	base := hfPlanRecord{SchemaVersion: "agentfactory.hyperframes-plan/v1", Plan: p, Transcript: save(raw), Media: &media}
	e := sourceCaptionEvidence{Schema: sourceCaptionSchema, Source: plan.Source, Original: plan.Transcript, Decision: sourceCaptionDecision{
		Edits: []sourceCaptionEdit{{ID: 2, Before: "然后说，", After: "然后说。"}}, Uncertain: []int{},
	}}
	b := sourceCaptionBinding{Plan: planRef, Approval: approvalRef, Media: media, SourceEvidence: save(e)}
	result, err := buildSourceCaptionDecision(ctx, store, base, b)
	if err != nil || len(result.Plan.Captions) != 2 || result.Plan.Captions[1].Text != "然后说。最后。" {
		t.Fatalf("did not apply exact source edit: %v %+v", err, result.Plan.Captions)
	}
	planner, err := captionSpeechForPlanning(ctx, store, result)
	if err != nil || planner.Segments[1].Words[0].Text != "然后说。" || planner.Segments[1].Words[0].Start != 4 {
		t.Fatalf("storyboard reverted to uncorrected ASR or shifted time: %v %+v", err, planner.Segments)
	}
	replayed, err := replayCaptionDecision(ctx, store, base, *result.CaptionEvidence)
	if err != nil || !sameRecipeJSON(replayed, result) {
		t.Fatalf("did not replay deterministically: %v", err)
	}
	wrong := e
	wrong.Original = approvalRef
	b.SourceEvidence = save(wrong)
	if _, err := buildSourceCaptionDecision(ctx, store, base, b); err == nil {
		t.Fatal("accepted substituted original ASR ref")
	}
	b.SourceEvidence = save(e)
	b.Approval = planRef
	if _, err := buildSourceCaptionDecision(ctx, store, base, b); err == nil {
		t.Fatal("accepted substituted actual cut approval")
	}
}
