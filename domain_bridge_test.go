package main

import (
	"bytes"
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/liangyt123/stepharbor/plugins/artifact"

	evidencepkg "github.com/liangyt123/agentfactory/evidence"
	knowledgepkg "github.com/liangyt123/agentfactory/knowledge"
	unknownpkg "github.com/liangyt123/agentfactory/unknown"
	"github.com/liangyt123/agentfactory/videoingest"
)

func TestLearningDomainAttachesVideoEvidenceAndKeepsModalityGapsLocal(t *testing.T) {
	ctx := context.Background()
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	srt := []byte("1\n00:00:00,000 --> 00:00:01,000\nPlayer moves.\n")
	transcript := []byte("{\"segments\":[{\"start\":0,\"end\":1,\"text\":\"Player moves.\",\"words\":[{\"start\":0,\"end\":0.5,\"text\":\"Player\"},{\"start\":0.5,\"end\":1,\"text\":\"moves.\"}]}]}")
	inv, err := inventory(srt, transcript, []byte("# Movement\nPlayer movement uses eight directions.\n"))
	if err != nil {
		t.Fatal(err)
	}
	inventoryRef, err := saveJSON(ctx, store, inv)
	if err != nil {
		t.Fatal(err)
	}
	videoReportRef := makeVideoReportFixture(t, ctx, store)
	object := inv.Objects[0]
	receiptRef, err := saveJSON(ctx, store, reconciliationReceipt{
		Status: "candidate_only",
		Output: &reconciliationOutput{Candidate: Candidate{Claims: []Claim{{
			ID: "movement-fact", Statement: object.Text, Origin: "source",
			Evidence: []Evidence{{ObjectID: object.ID, Quote: object.Text}},
		}}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	domainRef, err := persistLearningDomain(ctx, store, inv, inventoryRef, []artifact.Ref{receiptRef}, "fixture-model", videoReportRef)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := loadDomainSnapshot(ctx, store, domainRef)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.VideoReports) != 1 || snapshot.VideoReports[0] != videoReportRef ||
		len(snapshot.Evidence) != len(inv.Objects)+3 || len(snapshot.Knowledge) != 1 || len(snapshot.Unknowns) != 1 {
		t.Fatalf("video evidence was not attached to the domain snapshot: %+v", snapshot)
	}
	bundle, err := evidencepkg.ExportBundle(ctx, store, snapshot.Evidence)
	if err != nil {
		t.Fatal(err)
	}
	if len(bundle.Records) != len(snapshot.Evidence) || len(bundle.Blobs) != len(snapshot.Evidence) {
		t.Fatalf("video Evidence Bundle lost a frame or metadata artifact: records=%d blobs=%d", len(bundle.Records), len(bundle.Blobs))
	}

	facts, gaps, _, err := collectDomainRecipeKnowledge(ctx, store, domainRef)
	if err != nil {
		t.Fatal(err)
	}
	if len(facts) != 1 || len(gaps) != 1 || gaps[0].Kind != "audio_transcription" {
		t.Fatalf("video ingestion incorrectly created visual Knowledge or lost its audio Unknown: facts=%+v gaps=%+v", facts, gaps)
	}
	learning := learningReport{
		Status: "candidate_only", Inventory: inventoryRef,
		Reconciliations: []artifact.Ref{receiptRef}, Domain: &domainRef,
	}
	learningRef, err := saveJSON(ctx, store, learning)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := collectResearchPlan(ctx, store, learningRef)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Items) != 0 || len(plan.LocalUnknowns) != 1 || len(plan.LocalReview) != 0 {
		t.Fatalf("audio transcription Unknown must remain local, not be sent as an external MCP query: %+v", plan)
	}
	gap, err := unknownpkg.Load(ctx, store, plan.LocalUnknowns[0])
	if err != nil || gap.Kind != "audio_transcription" || gap.Status != unknownpkg.StatusPartiallyResolved ||
		len(gap.SourceObjectIDs) != 1 || len(gap.EvidenceIDs) != 2 || len(gap.History) != 1 {
		t.Fatalf("supplied transcript must partially resolve, but not close, the audio gap: %+v %v", gap, err)
	}
}

func makeVideoReportFixture(t *testing.T, ctx context.Context, store artifact.Store) artifact.Ref {
	t.Helper()
	sourceHash := digest([]byte("video-fixture-source"))
	sourceURI := "source://video/" + sourceHash
	created := time.Now().UTC()
	metadataRef, err := store.Put(ctx, bytes.NewReader([]byte("{\"fixture\":true}")), "application/json")
	if err != nil {
		t.Fatal(err)
	}
	metadataRecord, err := evidencepkg.NewRecord(evidencepkg.Record{
		Kind: evidencepkg.KindDerivation, Subject: "video_metadata",
		Claim:              "Fixture video metadata was extracted.",
		Source:             evidencepkg.Source{Kind: evidencepkg.SourceVideo, URI: sourceURI, SHA256: sourceHash},
		NormalizedArtifact: &metadataRef, CreatedAt: created,
	})
	if err != nil {
		t.Fatal(err)
	}
	metadataEvidenceRef, err := evidencepkg.Save(ctx, store, metadataRecord)
	if err != nil {
		t.Fatal(err)
	}
	frames := make([]videoingest.Frame, 0, 2)
	for index := 0; index < 2; index++ {
		timestampMS := int64(index) * 2500
		frameBytes := []byte(fmt.Sprintf("fixture-frame-%d", index))
		frameArtifact, err := store.Put(ctx, bytes.NewReader(frameBytes), "image/jpeg")
		if err != nil {
			t.Fatal(err)
		}
		frameRecord, err := evidencepkg.NewRecord(evidencepkg.Record{
			Kind: evidencepkg.KindObservation, Subject: "video_frame",
			Claim: fmt.Sprintf("A fixture frame was decoded at %d milliseconds.", timestampMS),
			Source: evidencepkg.Source{
				Kind: evidencepkg.SourceVideoFrame, URI: sourceURI, SHA256: sourceHash,
				Location: evidencepkg.Location{Locator: fmt.Sprintf("%dms", timestampMS), StartMS: timestampMS, EndMS: timestampMS + 1},
			},
			NormalizedArtifact: &frameArtifact, CreatedAt: created,
		})
		if err != nil {
			t.Fatal(err)
		}
		frameEvidenceRef, err := evidencepkg.Save(ctx, store, frameRecord)
		if err != nil {
			t.Fatal(err)
		}
		frames = append(frames, videoingest.Frame{
			TimestampMS: timestampMS, SHA256: frameArtifact.SHA256,
			Artifact: frameArtifact, Evidence: frameEvidenceRef,
		})
	}
	gap, err := unknownpkg.NewGap(unknownpkg.Gap{
		ScopeID: sourceHash, Kind: "audio_transcription",
		Question: "Produce a timestamped transcript for the fixture video's audio.",
		Status:   unknownpkg.StatusOpen, EvidenceIDs: []string{metadataRecord.ID},
		Reason: "Fixture audio has not been transcribed.", CreatedAt: created, UpdatedAt: created,
	})
	if err != nil {
		t.Fatal(err)
	}
	gapRef, err := unknownpkg.Save(ctx, store, gap)
	if err != nil {
		t.Fatal(err)
	}
	report := videoingest.Report{
		SchemaVersion: videoingest.SchemaVersion,
		Source: videoingest.Source{
			URI: sourceURI, SHA256: sourceHash, SizeBytes: 1234, DurationMS: 5000,
			Width: 640, Height: 360, FrameRate: 30, RateText: "30/1", Format: "mp4", HasAudio: true,
		},
		IntervalMS: 2500, MaxFrames: 2,
		ToolVersions:     videoingest.ToolVersions{FFmpeg: "ffmpeg fixture", FFprobe: "ffprobe fixture"},
		MetadataArtifact: metadataRef, MetadataEvidence: metadataEvidenceRef,
		Frames: frames, PendingUnknowns: []artifact.Ref{gapRef},
		Limitations: []string{"periodic samples only"}, CreatedAt: created,
	}
	if err := report.Validate(); err != nil {
		t.Fatal(err)
	}
	ref, err := saveJSON(ctx, store, report)
	if err != nil {
		t.Fatal(err)
	}
	return ref
}

func TestLearningDomainSnapshotLinksEvidenceKnowledgeAndUnknowns(t *testing.T) {
	ctx := context.Background()
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	inv, err := inventory(nil, nil, []byte("# Movement\nPlayer collision radius is 16.\n"))
	if err != nil {
		t.Fatal(err)
	}
	inventoryRef, err := saveJSON(ctx, store, inv)
	if err != nil {
		t.Fatal(err)
	}
	object := inv.Objects[1]
	receipt := reconciliationReceipt{
		Status: "candidate_only",
		Output: &reconciliationOutput{
			Candidate: Candidate{
				Claims: []Claim{{
					ID: "claim-movement", Statement: "The player collision radius is 16.",
					Origin: "source", Evidence: []Evidence{{ObjectID: object.ID, Quote: object.Text}},
				}, {
					ID: "claim-inferred", Statement: "The movement system likely uses a fixed collision radius.",
					Origin: "inferred", Evidence: []Evidence{{ObjectID: object.ID, Quote: object.Text}},
				}},
			},
			Gaps: []knowledgeGap{{
				Kind: "verification", Question: "Does the runtime collision radius match the tutorial?",
				Objects: []string{object.ID},
			}},
		},
	}
	receiptRef, err := saveJSON(ctx, store, receipt)
	if err != nil {
		t.Fatal(err)
	}
	domainRef, err := persistLearningDomain(ctx, store, inv, inventoryRef, []artifact.Ref{receiptRef}, "fixture-model")
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := loadDomainSnapshot(ctx, store, domainRef)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Evidence) != len(inv.Objects)+1 || len(snapshot.Knowledge) != 2 || len(snapshot.Unknowns) != 1 {
		t.Fatalf("unexpected domain snapshot counts: evidence=%d knowledge=%d unknown=%d", len(snapshot.Evidence), len(snapshot.Knowledge), len(snapshot.Unknowns))
	}

	evidenceByID := map[string]bool{}
	sourceEvidenceID := ""
	inferenceEvidenceID := ""
	for _, ref := range snapshot.Evidence {
		record, err := evidencepkg.Load(ctx, store, ref)
		if err != nil {
			t.Fatal(err)
		}
		evidenceByID[record.ID] = true
		if record.Kind == evidencepkg.KindSourceExcerpt && record.Source.Location.Locator == object.Locator {
			sourceEvidenceID = record.ID
		}
		if record.Kind == evidencepkg.KindInference {
			inferenceEvidenceID = record.ID
			if len(record.ParentEvidenceIDs) != 1 || record.ParentEvidenceIDs[0] != sourceEvidenceID && sourceEvidenceID != "" {
				t.Fatalf("inference evidence has invalid parents: %+v", record)
			}
		}
	}
	var sourceFact, inferredFact knowledgepkg.Fact
	for _, ref := range snapshot.Knowledge {
		fact, err := knowledgepkg.Load(ctx, store, ref)
		if err != nil {
			t.Fatal(err)
		}
		switch fact.Origin {
		case knowledgepkg.OriginSourceCandidate:
			sourceFact = fact
		case knowledgepkg.OriginInferredCandidate:
			inferredFact = fact
		}
	}
	if sourceFact.Status != knowledgepkg.StatusCandidateOnly || len(sourceFact.Citations) != 1 ||
		sourceFact.Citations[0].EvidenceID != sourceEvidenceID || !evidenceByID[sourceFact.Citations[0].EvidenceID] {
		t.Fatalf("source knowledge fact is not linked to immutable source evidence: %+v", sourceFact)
	}
	if inferredFact.Status != knowledgepkg.StatusCandidateOnly || inferenceEvidenceID == "" {
		t.Fatalf("inferred knowledge fact is missing inference provenance: %+v", inferredFact)
	}
	inferenceLinked := false
	for _, citation := range inferredFact.Citations {
		if citation.EvidenceID == inferenceEvidenceID && citation.Role == "context" {
			inferenceLinked = true
		}
	}
	if !inferenceLinked {
		t.Fatalf("inference fact does not cite its inference evidence: %+v", inferredFact)
	}
	bundle, err := evidencepkg.ExportBundle(ctx, store, snapshot.Evidence)
	if err != nil {
		t.Fatal(err)
	}
	target, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	if imported, err := evidencepkg.ImportBundle(ctx, target, bundle); err != nil || len(imported) != len(snapshot.Evidence) {
		t.Fatalf("evidence bundle did not preserve the full lineage: %v", err)
	}
	recipeFacts, recipeGaps, recipeReceipts, err := collectDomainRecipeKnowledge(ctx, store, domainRef)
	if err != nil {
		t.Fatal(err)
	}
	if len(recipeFacts) != 2 || len(recipeGaps) != 1 || len(recipeReceipts) != 1 ||
		len(recipeFacts[0].Evidence) == 0 || len(recipeFacts[1].Evidence) == 0 {
		t.Fatalf("recipe compiler did not consume the domain knowledge: facts=%+v gaps=%+v receipts=%+v", recipeFacts, recipeGaps, recipeReceipts)
	}
	gap, err := unknownpkg.Load(ctx, store, snapshot.Unknowns[0])
	if err != nil {
		t.Fatal(err)
	}
	if gap.Status != unknownpkg.StatusOpen || len(gap.EvidenceIDs) != 1 ||
		len(gap.SourceObjectIDs) != 1 || gap.SourceObjectIDs[0] != object.ID {
		t.Fatalf("unknown gap lost source lineage: %+v", gap)
	}

	report := learningReport{
		Status: "candidate_only", Inventory: inventoryRef,
		Reconciliations: []artifact.Ref{receiptRef}, Domain: &domainRef,
	}
	reportRef, err := saveJSON(ctx, store, report)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := collectResearchPlan(ctx, store, reportRef)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Items) != 1 || plan.Items[0].ID != gap.ID ||
		plan.Items[0].Gap.Question != gap.Question || plan.Items[0].Gap.Objects[0] != object.ID {
		t.Fatalf("research planner did not consume the Unknown ledger: %+v", plan)
	}
}
