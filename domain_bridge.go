package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/liangyt123/stepharbor/plugins/artifact"

	evidencepkg "github.com/liangyt123/agentfactory/evidence"
	knowledgepkg "github.com/liangyt123/agentfactory/knowledge"
	unknownpkg "github.com/liangyt123/agentfactory/unknown"
	"github.com/liangyt123/agentfactory/videoingest"
)

const domainSnapshotSchema = "agentfactory.domain-snapshot/v1"

type domainSnapshot struct {
	SchemaVersion string         `json:"schema_version"`
	Inventory     artifact.Ref   `json:"inventory"`
	Evidence      []artifact.Ref `json:"evidence_records"`
	VideoReports  []artifact.Ref `json:"video_reports,omitempty"`
	Knowledge     []artifact.Ref `json:"knowledge_facts"`
	Unknowns      []artifact.Ref `json:"unknown_gaps"`
	CreatedAt     time.Time      `json:"created_at"`
}

func (s domainSnapshot) Validate() error {
	if s.SchemaVersion != domainSnapshotSchema || s.Inventory.Validate() != nil || s.CreatedAt.IsZero() {
		return errors.New("invalid domain snapshot header")
	}
	for _, refs := range [][]artifact.Ref{s.Evidence, s.VideoReports, s.Knowledge, s.Unknowns} {
		seen := map[string]bool{}
		for _, ref := range refs {
			if ref.Validate() != nil || seen[ref.SHA256] {
				return errors.New("invalid or duplicate domain snapshot artifact")
			}
			seen[ref.SHA256] = true
		}
	}
	return nil
}

func loadDomainSnapshot(ctx context.Context, store artifact.Store, ref artifact.Ref) (domainSnapshot, error) {
	snapshot, err := artifact.ReadJSON[domainSnapshot](ctx, store, ref, maxArtifact)
	if err != nil {
		return snapshot, err
	}
	if err := snapshot.Validate(); err != nil {
		return domainSnapshot{}, err
	}
	return snapshot, nil
}

func persistLearningDomain(ctx context.Context, store artifact.Store, inv Inventory, inventoryRef artifact.Ref, roots []artifact.Ref, modelName string, videoReports ...artifact.Ref) (artifact.Ref, error) {
	if ctx == nil || store == nil || inventoryRef.Validate() != nil || len(inv.Objects) == 0 || len(roots) == 0 {
		return artifact.Ref{}, errors.New("domain snapshot requires an inventory, receipts and artifact store")
	}
	evidenceRefs := make([]artifact.Ref, 0, len(inv.Objects))
	evidenceIDs := make(map[string]string, len(inv.Objects))
	sourceObjects := make(map[string]Object, len(inv.Objects))
	for _, object := range inv.Objects {
		if err := ctx.Err(); err != nil {
			return artifact.Ref{}, err
		}
		if object.ID == "" || evidenceIDs[object.ID] != "" {
			return artifact.Ref{}, errors.New("domain snapshot contains invalid or duplicate source object IDs")
		}
		sourceKey := strings.SplitN(object.Locator, ":", 2)[0]
		sourceHash := inv.Sources[sourceKey]
		if sourceHash == "" {
			return artifact.Ref{}, fmt.Errorf("source object %s has no immutable source hash", object.ID)
		}
		sourceKind := evidencepkg.SourceOther
		switch sourceKey {
		case "srt":
			sourceKind = evidencepkg.SourceSubtitle
		case "json":
			sourceKind = evidencepkg.SourceTranscript
		case "document":
			sourceKind = evidencepkg.SourceDocument
		case "video":
			sourceKind = evidencepkg.SourceVideo
		case "runtime":
			sourceKind = evidencepkg.SourceRuntime
		}
		location := evidencepkg.Location{Locator: object.Locator}
		if sourceKey == "srt" {
			if at := strings.LastIndex(object.Locator, "@"); at >= 0 {
				parts := strings.SplitN(object.Locator[at+1:], "-", 2)
				if len(parts) == 2 {
					start, e1 := strconv.ParseFloat(parts[0], 64)
					end, e2 := strconv.ParseFloat(parts[1], 64)
					if e1 == nil && e2 == nil && start >= 0 && end > start {
						location.StartMS = int64(math.Round(start * 1000))
						location.EndMS = int64(math.Round(end * 1000))
					}
				}
			}
		}
		if sourceKey == "document" {
			parts := strings.SplitN(strings.TrimPrefix(object.Locator, "document:"), ":", 2)
			if len(parts) > 0 {
				if line, err := strconv.Atoi(parts[0]); err == nil && line > 0 {
					location.LineStart, location.LineEnd = line, line
				}
			}
		}
		objectBytes, err := json.Marshal(object)
		if err != nil {
			return artifact.Ref{}, err
		}
		normalizedRef, err := store.Put(ctx, strings.NewReader(string(objectBytes)), "application/json")
		if err != nil {
			return artifact.Ref{}, err
		}
		record, err := evidencepkg.NewRecord(evidencepkg.Record{
			Kind: evidencepkg.KindSourceExcerpt, Subject: object.Kind, Claim: object.Text,
			Source:             evidencepkg.Source{Kind: sourceKind, URI: "source://" + sourceKey, SHA256: sourceHash, Location: location},
			NormalizedArtifact: &normalizedRef,
			Coverage:           []string{"immutable source inventory object " + object.ID},
		})
		if err != nil {
			return artifact.Ref{}, fmt.Errorf("create evidence for source object %s: %w", object.ID, err)
		}
		ref, err := evidencepkg.Save(ctx, store, record)
		if err != nil {
			return artifact.Ref{}, err
		}
		evidenceRefs = append(evidenceRefs, ref)
		evidenceIDs[object.ID] = record.ID
		sourceObjects[object.ID] = object
	}

	knowledgeRefs := []artifact.Ref{}
	knowledgeSeen := map[string]bool{}
	unknownByID := map[string]unknownpkg.Gap{}
	visited := map[artifact.Ref]bool{}
	addUnknown := func(kind, question string, objectIDs, factIDs []string, receipt artifact.Ref, reason string) error {
		if strings.TrimSpace(question) == "" {
			return nil
		}
		linkedEvidence := []string{}
		for _, objectID := range objectIDs {
			if id := evidenceIDs[objectID]; id != "" && !contains(linkedEvidence, id) {
				linkedEvidence = append(linkedEvidence, id)
			}
		}
		var receipts []artifact.Ref
		if receipt.Validate() == nil {
			receipts = []artifact.Ref{receipt}
		}
		gap, err := unknownpkg.NewGap(unknownpkg.Gap{
			ScopeID: inventoryRef.SHA256,
			Kind:    kind, Question: strings.TrimSpace(question),
			SourceObjectIDs: uniqueStringsCopy(objectIDs), EvidenceIDs: linkedEvidence,
			FactIDs: uniqueStringsCopy(factIDs), Receipts: receipts, Reason: reason,
		})
		if err != nil {
			return err
		}
		if current, ok := unknownByID[gap.ID]; ok {
			gap = current
			gap.SourceObjectIDs = mergeStrings(gap.SourceObjectIDs, objectIDs)
			gap.EvidenceIDs = mergeStrings(gap.EvidenceIDs, linkedEvidence)
			gap.FactIDs = mergeStrings(gap.FactIDs, factIDs)
			if receipt.Validate() == nil && !containsArtifact(gap.Receipts, receipt) {
				gap.Receipts = append(gap.Receipts, receipt)
			}
			if gap.Reason == "" {
				gap.Reason = reason
			}
			gap, err = unknownpkg.NewGap(gap)
			if err != nil {
				return err
			}
		}
		unknownByID[gap.ID] = gap
		return nil
	}

	videoReportRefs := make([]artifact.Ref, 0, len(videoReports))
	seenVideoReports := map[string]bool{}
	seenVideoSources := map[string]bool{}
	for _, reportRef := range videoReports {
		if reportRef.Validate() != nil || seenVideoReports[reportRef.SHA256] {
			return artifact.Ref{}, errors.New("domain snapshot contains an invalid or duplicate video report")
		}
		seenVideoReports[reportRef.SHA256] = true
		videoReport, err := artifact.ReadJSON[videoingest.Report](ctx, store, reportRef, maxArtifact)
		if err != nil {
			return artifact.Ref{}, err
		}
		if err := videoReport.Validate(); err != nil {
			return artifact.Ref{}, fmt.Errorf("invalid video ingestion report: %w", err)
		}
		if seenVideoSources[videoReport.Source.SHA256] {
			return artifact.Ref{}, errors.New("domain snapshot contains multiple reports for the same video source")
		}
		seenVideoSources[videoReport.Source.SHA256] = true

		metadata, err := evidencepkg.Load(ctx, store, videoReport.MetadataEvidence)
		if err != nil {
			return artifact.Ref{}, err
		}
		if metadata.Kind != evidencepkg.KindDerivation || metadata.Subject != "video_metadata" ||
			metadata.Source.Kind != evidencepkg.SourceVideo || metadata.Source.URI != videoReport.Source.URI ||
			metadata.Source.SHA256 != videoReport.Source.SHA256 || metadata.NormalizedArtifact == nil ||
			*metadata.NormalizedArtifact != videoReport.MetadataArtifact {
			return artifact.Ref{}, errors.New("video report metadata Evidence does not match its source identity")
		}
		if err := verifyDomainArtifact(ctx, store, videoReport.MetadataArtifact, maxArtifact); err != nil {
			return artifact.Ref{}, err
		}
		if !containsArtifact(evidenceRefs, videoReport.MetadataEvidence) {
			evidenceRefs = append(evidenceRefs, videoReport.MetadataEvidence)
		}
		for _, frame := range videoReport.Frames {
			frameRecord, err := evidencepkg.Load(ctx, store, frame.Evidence)
			if err != nil {
				return artifact.Ref{}, err
			}
			if frameRecord.Kind != evidencepkg.KindObservation || frameRecord.Subject != "video_frame" ||
				frameRecord.Source.Kind != evidencepkg.SourceVideoFrame || frameRecord.Source.URI != videoReport.Source.URI ||
				frameRecord.Source.SHA256 != videoReport.Source.SHA256 ||
				frameRecord.Source.Location.StartMS != frame.TimestampMS ||
				frameRecord.Source.Location.EndMS != frame.TimestampMS+1 ||
				frameRecord.Source.Location.Locator != fmt.Sprintf("%dms", frame.TimestampMS) ||
				frameRecord.NormalizedArtifact == nil || *frameRecord.NormalizedArtifact != frame.Artifact {
				return artifact.Ref{}, errors.New("video frame Evidence does not match its source timecode or artifact")
			}
			if err := verifyDomainArtifact(ctx, store, frame.Artifact, 4<<20); err != nil {
				return artifact.Ref{}, err
			}
			if !containsArtifact(evidenceRefs, frame.Evidence) {
				evidenceRefs = append(evidenceRefs, frame.Evidence)
			}
		}
		if videoReport.Analysis != nil {
			refs, err := videoingest.AnalysisEvidence(ctx, store, videoReport)
			if err != nil {
				return artifact.Ref{}, err
			}
			for _, ref := range refs {
				if !containsArtifact(evidenceRefs, ref) {
					evidenceRefs = append(evidenceRefs, ref)
				}
			}
		}
		for _, gapRef := range videoReport.PendingUnknowns {
			gap, err := unknownpkg.Load(ctx, store, gapRef)
			if err != nil {
				return artifact.Ref{}, err
			}
			if gap.ScopeID != videoReport.Source.SHA256 || !contains(gap.EvidenceIDs, metadata.ID) ||
				len(gap.SourceObjectIDs) != 0 {
				return artifact.Ref{}, errors.New("video Unknown is detached from its source metadata Evidence")
			}
			gap, err = reconcileVideoTranscriptGap(gap, inv, evidenceIDs)
			if err != nil {
				return artifact.Ref{}, err
			}
			if _, exists := unknownByID[gap.ID]; exists {
				return artifact.Ref{}, errors.New("duplicate Unknown identity while attaching video report")
			}
			unknownByID[gap.ID] = gap
		}
		videoReportRefs = append(videoReportRefs, reportRef)
	}

	var visit func(artifact.Ref, int) error
	visit = func(ref artifact.Ref, depth int) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if visited[ref] {
			return nil
		}
		if depth > 16 || len(visited) >= maxResearchReceipts {
			return errors.New("domain snapshot receipt traversal limit exceeded")
		}
		visited[ref] = true
		receipt, err := artifact.ReadJSON[reconciliationReceipt](ctx, store, ref, maxArtifact)
		if err != nil {
			return err
		}
		factIDsForReceipt := []string{}
		if receipt.Output != nil {
			for _, claim := range receipt.Output.Candidate.Claims {
				citations := []knowledgepkg.Citation{}
				for _, item := range claim.Evidence {
					evidenceID := evidenceIDs[item.ObjectID]
					sourceObject, exists := sourceObjects[item.ObjectID]
					if evidenceID == "" || !exists || strings.TrimSpace(item.Quote) == "" || !strings.Contains(sourceObject.Text, item.Quote) {
						return errors.New("knowledge claim references invalid source evidence or a non-literal quote")
					}
					citations = appendCitation(citations, knowledgepkg.Citation{
						EvidenceID: evidenceID, ObjectID: item.ObjectID, Quote: item.Quote, Role: "supports",
					})
				}
				details := []knowledgepkg.Detail{}
				for _, detail := range claim.PreservedDetails {
					detailCitations := []knowledgepkg.Citation{}
					for _, item := range detail.Evidence {
						evidenceID := evidenceIDs[item.ObjectID]
						sourceObject, exists := sourceObjects[item.ObjectID]
						if evidenceID == "" || !exists || strings.TrimSpace(item.Quote) == "" ||
							!strings.Contains(sourceObject.Text, item.Quote) || !strings.Contains(item.Quote, detail.Text) {
							return errors.New("preserved detail references invalid or non-literal source evidence")
						}
						citation := knowledgepkg.Citation{EvidenceID: evidenceID, ObjectID: item.ObjectID, Quote: item.Quote, Role: "context"}
						detailCitations = appendCitation(detailCitations, citation)
						citations = appendCitation(citations, citation)
					}
					details = append(details, knowledgepkg.Detail{Kind: detail.Kind, Text: detail.Text, Citations: detailCitations})
				}
				if len(citations) == 0 {
					if err := addUnknown("missing_evidence", "Add source evidence for claim "+claim.ID+".", nil, nil, ref, "Claim was not linked to an immutable source object."); err != nil {
						return err
					}
					continue
				}
				if claim.Origin == "inferred" {
					parents := []string{}
					for _, citation := range citations {
						if !contains(parents, citation.EvidenceID) {
							parents = append(parents, citation.EvidenceID)
						}
					}
					inference, err := evidencepkg.NewRecord(evidencepkg.Record{
						Kind: evidencepkg.KindInference, Subject: "candidate_claim", Claim: claim.Statement,
						Source: evidencepkg.Source{
							Kind: evidencepkg.SourceModel, URI: "agentfactory://learning-reconciliation",
							SHA256: ref.SHA256, Version: modelName,
							Location: evidencepkg.Location{Locator: ref.SHA256},
						},
						ParentEvidenceIDs: parents,
						Coverage:          []string{"model proposed this claim from the linked source evidence"},
						Limitations:       []string{"not independently verified; remains a candidate inference"},
					})
					if err != nil {
						return err
					}
					inferenceRef, err := evidencepkg.Save(ctx, store, inference)
					if err != nil {
						return err
					}
					evidenceRefs = append(evidenceRefs, inferenceRef)
					citations = appendCitation(citations, knowledgepkg.Citation{
						EvidenceID: inference.ID, Quote: claim.Statement, Role: "context",
					})
				}
				origin := knowledgepkg.OriginUnknown
				switch claim.Origin {
				case "source":
					origin = knowledgepkg.OriginSourceCandidate
				case "inferred":
					origin = knowledgepkg.OriginInferredCandidate
				}
				status := knowledgepkg.StatusCandidateOnly
				if receipt.Status != "candidate_only" || claim.Origin == "unknown" {
					status = knowledgepkg.StatusUnresolved
				}
				fact, err := knowledgepkg.NewFact(knowledgepkg.Fact{
					Statement: claim.Statement, Origin: origin, Status: status,
					Citations: citations, Details: details, Receipts: []artifact.Ref{ref},
				})
				if err != nil {
					return fmt.Errorf("create knowledge fact %s: %w", claim.ID, err)
				}
				if !knowledgeSeen[fact.ID] {
					factRef, err := knowledgepkg.Save(ctx, store, fact)
					if err != nil {
						return err
					}
					knowledgeRefs = append(knowledgeRefs, factRef)
					knowledgeSeen[fact.ID] = true
				}
				factIDsForReceipt = append(factIDsForReceipt, fact.ID)
			}
			for _, gap := range receipt.Output.Gaps {
				if err := addUnknown(gap.Kind, gap.Question, gap.Objects, factIDsForReceipt, ref, "Reconciliation identified a knowledge gap; it is not a fact."); err != nil {
					return err
				}
			}
			for _, coverage := range receipt.Output.Candidate.Coverage {
				if coverage.Status == "unknown" || coverage.Status == "conflict" {
					kind := "coverage_unknown"
					if coverage.Status == "conflict" {
						kind = "conflict"
					}
					if err := addUnknown(kind, "Resolve "+coverage.Status+" source coverage for object "+coverage.ObjectID+".", []string{coverage.ObjectID}, factIDsForReceipt, ref, coverage.Reason); err != nil {
						return err
					}
				}
			}
		}
		if receipt.Status == "unresolved" {
			question := "Review unresolved reconciliation receipt."
			if receipt.Reason != "" {
				question += " " + receipt.Reason
			}
			if err := addUnknown("review_required", question, nil, factIDsForReceipt, ref, receipt.Reason); err != nil {
				return err
			}
		}
		for _, child := range receipt.Children {
			if err := visit(child, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	for _, root := range roots {
		if err := visit(root, 0); err != nil {
			return artifact.Ref{}, err
		}
	}

	unknownRefs := make([]artifact.Ref, 0, len(unknownByID))
	unknownIDs := make([]string, 0, len(unknownByID))
	for id := range unknownByID {
		unknownIDs = append(unknownIDs, id)
	}
	sort.Strings(unknownIDs)
	for _, id := range unknownIDs {
		ref, err := unknownpkg.Save(ctx, store, unknownByID[id])
		if err != nil {
			return artifact.Ref{}, err
		}
		unknownRefs = append(unknownRefs, ref)
	}
	snapshot := domainSnapshot{
		SchemaVersion: domainSnapshotSchema, Inventory: inventoryRef,
		Evidence: evidenceRefs, VideoReports: videoReportRefs, Knowledge: knowledgeRefs, Unknowns: unknownRefs,
		CreatedAt: time.Now().UTC(),
	}
	if err := snapshot.Validate(); err != nil {
		return artifact.Ref{}, err
	}
	return saveJSON(ctx, store, snapshot)
}

func reconcileVideoTranscriptGap(gap unknownpkg.Gap, inv Inventory, evidenceIDs map[string]string) (unknownpkg.Gap, error) {
	if gap.Kind != "audio_transcription" || inv.Sources["srt"] == "" || gap.Status != unknownpkg.StatusOpen {
		return gap, nil
	}
	objectIDs := make([]string, 0, 255)
	linkedEvidence := make([]string, 0, 255)
	for _, object := range inv.Objects {
		if object.Kind != "cue" {
			continue
		}
		evidenceID := evidenceIDs[object.ID]
		if evidenceID == "" {
			return unknownpkg.Gap{}, errors.New("subtitle cue is missing its source Evidence record")
		}
		if len(objectIDs) == 255 {
			break
		}
		objectIDs = append(objectIDs, object.ID)
		linkedEvidence = append(linkedEvidence, evidenceID)
	}
	if len(linkedEvidence) == 0 {
		return gap, nil
	}
	allEvidence := mergeStrings(gap.EvidenceIDs, linkedEvidence)
	question := "Verify the supplied timestamped subtitle transcript against the original audio for completeness and time alignment."
	reason := "A timestamped subtitle and word-level transcript were supplied, but no audio-to-transcript alignment verifier was run."
	if len(objectIDs) < countKind(inv.Objects, "cue") {
		reason += fmt.Sprintf(" The Unknown links the first %d of %d subtitle cues; the complete cue inventory remains in the domain snapshot.", len(objectIDs), countKind(inv.Objects, "cue"))
	}
	updated, err := unknownpkg.NewGap(unknownpkg.Gap{
		ScopeID: gap.ScopeID, Kind: gap.Kind, Question: question,
		SourceObjectIDs: objectIDs, EvidenceIDs: allEvidence,
		FactIDs: gap.FactIDs, Receipts: gap.Receipts,
		Reason: reason, CreatedAt: gap.CreatedAt, UpdatedAt: gap.CreatedAt,
	})
	if err != nil {
		return unknownpkg.Gap{}, err
	}
	return unknownpkg.Apply(updated, unknownpkg.Event{
		To:          unknownpkg.StatusPartiallyResolved,
		Reason:      "A transcript source is present; independent audio comparison and timing verification remain outstanding.",
		EvidenceIDs: linkedEvidence,
		At:          time.Now().UTC(),
	})
}

func countKind(objects []Object, kind string) int {
	count := 0
	for _, object := range objects {
		if object.Kind == kind {
			count++
		}
	}
	return count
}

func verifyDomainArtifact(ctx context.Context, store artifact.Store, ref artifact.Ref, limit int64) error {
	if ref.Validate() != nil || ref.Size <= 0 || ref.Size > limit {
		return errors.New("domain snapshot references an invalid or oversized video artifact")
	}
	reader, err := store.Open(ctx, ref)
	if err != nil {
		return err
	}
	defer reader.Close()
	n, err := io.Copy(io.Discard, io.LimitReader(reader, limit+1))
	if err != nil || n != ref.Size {
		return errors.New("domain snapshot video artifact failed integrity verification")
	}
	return nil
}

func appendCitation(citations []knowledgepkg.Citation, citation knowledgepkg.Citation) []knowledgepkg.Citation {
	for _, current := range citations {
		if current.EvidenceID == citation.EvidenceID && current.Role == citation.Role && current.Quote == citation.Quote {
			return citations
		}
	}
	return append(citations, citation)
}

func uniqueStringsCopy(values []string) []string {
	out := []string{}
	for _, value := range values {
		if strings.TrimSpace(value) != "" && !contains(out, value) {
			out = append(out, value)
		}
	}
	return out
}

func mergeStrings(left, right []string) []string {
	return uniqueStringsCopy(append(append([]string(nil), left...), right...))
}

func containsArtifact(values []artifact.Ref, value artifact.Ref) bool {
	for _, current := range values {
		if current.SHA256 == value.SHA256 {
			return true
		}
	}
	return false
}

func collectDomainRecipeKnowledge(ctx context.Context, store artifact.Store, snapshotRef artifact.Ref) ([]recipeFact, []recipeGap, []artifact.Ref, error) {
	facts := []recipeFact{}
	gaps := []recipeGap{}
	receipts := []artifact.Ref{}
	snapshot, err := loadDomainSnapshot(ctx, store, snapshotRef)
	if err != nil {
		return nil, nil, nil, err
	}
	for _, ref := range snapshot.Knowledge {
		fact, err := knowledgepkg.Load(ctx, store, ref)
		if err != nil {
			return nil, nil, nil, err
		}
		for _, receipt := range fact.Receipts {
			if !containsArtifact(receipts, receipt) {
				receipts = append(receipts, receipt)
			}
		}
		if fact.Status != knowledgepkg.StatusCandidateOnly ||
			(fact.Origin != knowledgepkg.OriginSourceCandidate && fact.Origin != knowledgepkg.OriginInferredCandidate) ||
			len(fact.Receipts) == 0 {
			gapID := "gap-" + digest([]byte(fact.ID))[:16]
			appendRecipeGap(&gaps, recipeGap{
				ID: gapID, Kind: "claim_review", Question: "Review non-candidate or unproven fact " + fact.ID + ".",
				Status: "unresolved", Receipts: append([]artifact.Ref(nil), fact.Receipts...),
			})
			continue
		}
		converted := recipeFact{
			ID: fact.ID, Origin: string(fact.Origin), Status: "candidate_only",
			Text: fact.Statement, Receipt: fact.Receipts[0],
		}
		for _, citation := range fact.Citations {
			if citation.Role == "contradicts" {
				appendRecipeGap(&gaps, recipeGap{
					ID:   "gap-" + digest([]byte(fact.ID + "\x00contradiction"))[:16],
					Kind: "conflict", Question: "Resolve contradictory evidence for fact: " + fact.Statement,
					Status: "conflict", Receipts: append([]artifact.Ref(nil), fact.Receipts...),
				})
				continue
			}
			if citation.ObjectID != "" {
				converted.Evidence = append(converted.Evidence, recipeCitation{
					Kind: "tutorial", ObjectID: citation.ObjectID, Quote: citation.Quote,
				})
			}
		}
		for _, detail := range fact.Details {
			preserved := PreservedDetail{Kind: detail.Kind, Text: detail.Text}
			for _, citation := range detail.Citations {
				if citation.ObjectID != "" {
					preserved.Evidence = append(preserved.Evidence, Evidence{
						ObjectID: citation.ObjectID, Quote: citation.Quote,
					})
				}
			}
			converted.PreservedDetails = append(converted.PreservedDetails, preserved)
		}
		if len(converted.Evidence) == 0 {
			appendRecipeGap(&gaps, recipeGap{
				ID:   "gap-" + digest([]byte(fact.ID + "\x00no-tutorial-citation"))[:16],
				Kind: "missing_evidence", Question: "Attach source-level tutorial citations to fact " + fact.ID + ".",
				Status: "unresolved", Receipts: append([]artifact.Ref(nil), fact.Receipts...),
			})
			continue
		}
		facts = append(facts, converted)
	}
	for _, ref := range snapshot.Unknowns {
		gap, err := unknownpkg.Load(ctx, store, ref)
		if err != nil {
			return nil, nil, nil, err
		}
		status := "unresolved"
		switch gap.Status {
		case unknownpkg.StatusOpen:
			status = "not_researched"
		case unknownpkg.StatusResearching:
			status = "research_pending"
		case unknownpkg.StatusPartiallyResolved:
			status = "unresolved"
		case unknownpkg.StatusBlocked:
			status = "unresolved"
		case unknownpkg.StatusResolved:
			status = "candidate_only"
		}
		recipeGapID := gap.ID
		appendRecipeGap(&gaps, recipeGap{
			ID: recipeGapID, Kind: gap.Kind, Question: gap.Question, Status: status,
			Objects:  append([]string(nil), gap.SourceObjectIDs...),
			Receipts: append([]artifact.Ref(nil), gap.Receipts...), Reason: gap.Reason,
		})
		for _, receipt := range gap.Receipts {
			if !containsArtifact(receipts, receipt) {
				receipts = append(receipts, receipt)
			}
		}
	}
	sort.Slice(facts, func(i, j int) bool { return facts[i].ID < facts[j].ID })
	sort.Slice(gaps, func(i, j int) bool { return gaps[i].ID < gaps[j].ID })
	return facts, gaps, receipts, nil
}
