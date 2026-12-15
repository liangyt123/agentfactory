package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/evidence"
	"github.com/liangyt123/agentfactory/finevisual"
	"github.com/liangyt123/agentfactory/knowledge"
	"github.com/liangyt123/agentfactory/unknown"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestRegisterTemplateEvidenceBindsMeasurementsToSource(t *testing.T) {
	ctx := context.Background()
	store, err := artifact.NewFilesystem(t.TempDir(), 2<<20)
	if err != nil {
		t.Fatal(err)
	}
	sourceSHA := strings.Repeat("a", 64)
	profile := templateReference{Rhythm: finevisual.Rhythm{SourceSHA: sourceSHA, Samples: 4},
		Cuts: videoingest.HyperFramesMeasurement{SourceSHA256: sourceSHA, Observation: json.RawMessage(`{"ok":true,"shots":[{"seconds":2}]}`)}}
	refs, err := registerTemplateEvidence(ctx, store, profile)
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 2 {
		t.Fatalf("evidence refs=%d, want measurements for rhythm and cuts", len(refs))
	}
	for _, ref := range refs {
		record, err := evidence.Load(ctx, store, ref)
		if err != nil {
			t.Fatal(err)
		}
		if record.Source.SHA256 != sourceSHA || record.Source.URI != templateSourceURI(sourceSHA) || record.Kind != evidence.KindDerivation {
			t.Fatalf("measurement provenance mismatch: %+v", record)
		}
	}
}

func TestMotionFindingsPersistEveryReviewedModality(t *testing.T) {
	ctx := context.Background()
	store, err := artifact.NewFilesystem(t.TempDir(), 8<<20)
	if err != nil {
		t.Fatal(err)
	}
	sha := strings.Repeat("e", 64)
	profile := templateReference{Rhythm: finevisual.Rhythm{SourceSHA: sha, Samples: 4},
		Cuts: videoingest.HyperFramesMeasurement{SourceSHA256: sha, Observation: json.RawMessage(`{"ok":true}`)}}
	profile.Motion = &templateMotionStudy{SourceSHA: sha, AudioStatus: "reviewed", ReviewProtocol: "template-finding-review/v1"}
	for i := 0; i < 6; i++ {
		frameRef, err := store.Put(ctx, strings.NewReader("frame sheet"), "image/jpeg")
		if err != nil {
			t.Fatal(err)
		}
		audioRef, err := store.Put(ctx, strings.NewReader("wav bytes"), "audio/wav")
		if err != nil {
			t.Fatal(err)
		}
		videoRef, err := store.Put(ctx, strings.NewReader("mp4 bytes"), "video/mp4")
		if err != nil {
			t.Fatal(err)
		}
		start := int64(i * 120)
		frames := make([]int64, 16)
		for j := range frames {
			frames[j] = start + 120*int64(j)/16
		}
		profile.Motion.Clips = append(profile.Motion.Clips, motionClip{StartFrame: start, EndFrame: start + 120,
			SampleFrames: frames, FrameSheet: frameRef, Audio: audioRef, Media: &videoRef})
		profile.Motion.Findings = append(profile.Motion.Findings, motionFinding{Sample: i,
			Motion: "The presenter remains visible while the chart changes.", Sound: "Speech continues under the chart.", Status: "reviewed"})
		profile.Motion.ReviewHistory = append(profile.Motion.ReviewHistory, templateFindingReview{Round: 1, Finding: i, Status: "reviewed",
			DecisionID: "000007-template-review", RequestSHA256: strings.Repeat("1", 64), ResponseSHA256: strings.Repeat("2", 64), Reviewer: "test-host",
			ConclusionVerdict: "adequate", UncertaintyVerdict: "not_applicable", Reason: "The conclusion is bounded and the audio statement is directly supported."})
	}
	refs, err := registerTemplateEvidence(ctx, store, profile)
	if err != nil {
		t.Fatal(err)
	}
	bySubject := map[string]evidence.Record{}
	for _, ref := range refs {
		record, err := evidence.Load(ctx, store, ref)
		if err != nil {
			t.Fatal(err)
		}
		bySubject[record.Subject] = record
	}
	video := bySubject["template-motion-video-0"]
	audio := bySubject["template-motion-audio-0"]
	finding := bySubject["template-motion-finding-0"]
	review := bySubject["template-motion-review-round-1-finding-0"]
	if video.ID == "" || video.RawArtifact == nil || video.RawArtifact.SHA256 != profile.Motion.Clips[0].Media.SHA256 {
		t.Fatalf("continuous clip was not preserved as source Evidence: %+v", video)
	}
	if audio.ID == "" || audio.RawArtifact == nil || audio.RawArtifact.SHA256 != profile.Motion.Clips[0].Audio.SHA256 {
		t.Fatalf("synchronized audio was not preserved as source Evidence: %+v", audio)
	}
	hasVideo, hasAudio := false, false
	for _, parent := range finding.ParentEvidenceIDs {
		hasVideo = hasVideo || parent == video.ID
		hasAudio = hasAudio || parent == audio.ID
	}
	if finding.ID == "" || !hasVideo || !hasAudio || len(finding.ParentEvidenceIDs) != 2 {
		t.Fatalf("motion inference is not bound to the modality actually reviewed: %+v", finding)
	}
	if review.ID == "" || review.RawArtifact == nil || !strings.Contains(review.Claim, "The conclusion is bounded") {
		t.Fatalf("review response receipt was not durably recorded: %+v", review)
	}
}

func TestRegisterTemplateKnowledgeFactsKeepsModelTransferCandidateOnly(t *testing.T) {
	ctx := context.Background()
	store, err := artifact.NewFilesystem(t.TempDir(), 2<<20)
	if err != nil {
		t.Fatal(err)
	}
	imageRef, err := store.Put(ctx, strings.NewReader("sample frame bytes"), "image/jpeg")
	if err != nil {
		t.Fatal(err)
	}
	sha := strings.Repeat("c", 64)
	profile := templateReference{Rhythm: finevisual.Rhythm{SourceSHA: sha, Samples: 4},
		Cuts: videoingest.HyperFramesMeasurement{SourceSHA256: sha, Observation: json.RawMessage(`{"ok":true,"shots":[{"seconds":2}]}`)},
		Visual: &templateVisualStudy{SourceSHA: sha, Stills: []templateStill{{Frame: 30, Image: imageRef}},
			Findings: []visualFinding{{Samples: []int{0}, Observation: "Text remains above the lower subtitle area", Transfer: "Keep key graphics above captions",
				Applicability: []string{"presenter-led"}, Predictions: []string{"graphics do not overlap captions"}, Falsifiers: []string{"a graphic overlaps a visible caption"}}}}}
	refs, err := registerTemplateEvidence(ctx, store, profile)
	if err != nil {
		t.Fatal(err)
	}
	profile.Evidence = refs
	facts, err := registerTemplateKnowledgeFacts(ctx, store, profile, nil)
	if err != nil || len(facts) != 1 {
		t.Fatalf("candidate facts=%d err=%v", len(facts), err)
	}
	fact, err := knowledge.Load(ctx, store, facts[0])
	if err != nil {
		t.Fatal(err)
	}
	if fact.Status != knowledge.StatusCandidateOnly || fact.Law == nil || fact.Law.SourceSHA256 != sha || fact.Verification != nil {
		t.Fatalf("model transfer was not kept candidate-only: %+v", fact)
	}
	replayed, err := registerTemplateKnowledgeFacts(ctx, store, profile, facts)
	if err != nil || len(replayed) != 1 || replayed[0] != facts[0] {
		t.Fatalf("candidate fact was not stable on replay: refs=%+v err=%v", replayed, err)
	}
}

func TestTemplateResearchPersistsOpenUnknownsForValidation(t *testing.T) {
	ctx := context.Background()
	store, err := artifact.NewFilesystem(t.TempDir(), 8<<20)
	if err != nil {
		t.Fatal(err)
	}
	sha := strings.Repeat("d", 64)
	imageRef, err := store.Put(ctx, strings.NewReader("frame"), "image/jpeg")
	if err != nil {
		t.Fatal(err)
	}
	profile := templateReference{
		Rhythm: finevisual.Rhythm{SourceSHA: sha, Samples: 4},
		Cuts:   videoingest.HyperFramesMeasurement{SourceSHA256: sha, Observation: json.RawMessage(`{"ok":true,"shots":[{"seconds":2}]}`)},
		Visual: &templateVisualStudy{SourceSHA: sha, Stills: []templateStill{{Frame: 30, Image: imageRef}, {Frame: 60, Image: imageRef}}, Findings: []visualFinding{
			{Samples: []int{0}, Observation: "Caption region looks stable.", Transfer: "Keep critical graphics above the lower caption band"},
			{Samples: []int{1}, Observation: "The chart remains centered.", Transfer: "Keep the chart centered", Applicability: []string{"full-screen-graphic"}, Predictions: []string{"the chart remains dominant"}, Falsifiers: []string{"another element dominates"}},
		}},
		Motion: &templateMotionStudy{SourceSHA: sha, AudioStatus: "unavailable", Clips: []motionClip{}, Findings: []motionFinding{}},
	}
	for i := 0; i < 6; i++ {
		start := int64(i * 120)
		frames := make([]int64, 16)
		for j := range frames {
			frames[j] = start + 120*int64(j)/16
		}
		profile.Motion.Clips = append(profile.Motion.Clips, motionClip{StartFrame: start, EndFrame: start + 120, SampleFrames: frames, FrameSheet: imageRef})
		profile.Motion.Findings = append(profile.Motion.Findings, motionFinding{Sample: i, Motion: "Caption placement changes between the sampled frames.", Status: "reviewed"})
	}
	profile.Evidence, err = registerTemplateEvidence(ctx, store, profile)
	if err != nil {
		t.Fatal(err)
	}
	profile.KnowledgeFacts, err = registerTemplateKnowledgeFacts(ctx, store, profile, nil)
	if err != nil || len(profile.KnowledgeFacts) != 1 {
		t.Fatalf("candidate facts=%d err=%v", len(profile.KnowledgeFacts), err)
	}
	refs, err := registerTemplateUnknowns(ctx, store, profile, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 14 { // 2 visual-validation gaps + 6 motion-continuity gaps + 6 audio gaps.
		t.Fatalf("unknown refs=%d, want 14", len(refs))
	}
	if err := validateTemplateUnknownRefs(ctx, store, sha, profile.Evidence, profile.KnowledgeFacts, refs); err != nil {
		t.Fatal(err)
	}
	open, linkedCandidate := 0, false
	for _, ref := range refs {
		gap, err := unknown.Load(ctx, store, ref)
		if err != nil {
			t.Fatal(err)
		}
		if gap.Status == unknown.StatusOpen {
			open++
		}
		if gap.Kind == "template_visual_holdout" && len(gap.FactIDs) == 1 {
			linkedCandidate = true
		}
	}
	if open != len(refs) || !linkedCandidate {
		t.Fatalf("unknown lifecycle lost gaps or candidate link: open=%d candidate_link=%v", open, linkedCandidate)
	}
	replayed, err := registerTemplateUnknowns(ctx, store, profile, refs)
	if err != nil || len(replayed) != len(refs) {
		t.Fatalf("unknown replay changed lifecycle refs: %d, %v", len(replayed), err)
	}
}

func TestTemplatePlannerReceivesOpenResearchQuestions(t *testing.T) {
	ctx := context.Background()
	store, err := artifact.NewFilesystem(t.TempDir(), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	sha := strings.Repeat("e", 64)
	gap, err := unknown.NewGap(unknown.Gap{ScopeID: sha, Kind: "template_visual_holdout", Question: "Does this candidate hold on a held-out scene?"})
	if err != nil {
		t.Fatal(err)
	}
	ref, err := unknown.Save(ctx, store, gap)
	if err != nil {
		t.Fatal(err)
	}
	profile := templateReference{Rhythm: finevisual.Rhythm{SourceSHA: sha}, Unknowns: []artifact.Ref{ref}}
	view, err := templateScenePlanningContext(ctx, store, profile, profile.Rhythm, []sceneSlot{{StartFrame: 0, EndFrame: 30, Class: "presenter-led"}})
	if err != nil {
		t.Fatal(err)
	}
	rows, ok := view["unresolved_template_unknowns"].([]map[string]any)
	if !ok || len(rows) != 1 || rows[0]["question"] != gap.Question || rows[0]["status"] != unknown.StatusOpen {
		t.Fatalf("planner did not receive the source-bound open question: %#v", view["unresolved_template_unknowns"])
	}
}
