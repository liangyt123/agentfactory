package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/liangyt123/agentfactory/evidence"
	"github.com/liangyt123/agentfactory/knowledge"
	"github.com/liangyt123/agentfactory/unknown"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func templateSourceURI(sha string) string { return "agentfactory://private-template/" + sha }

func saveTemplateEvidence(ctx context.Context, store artifact.Store, record evidence.Record) (artifact.Ref, error) {
	created, err := evidence.NewRecord(record)
	if err != nil {
		return artifact.Ref{}, err
	}
	return evidence.Save(ctx, store, created)
}

func hashHex(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// registerTemplateEvidence translates the existing profile into immutable,
// source-bound Evidence records. It does not promote findings to Knowledge.
func registerTemplateEvidence(ctx context.Context, store artifact.Store, profile templateReference) ([]artifact.Ref, error) {
	sha := profile.Rhythm.SourceSHA
	if len(sha) != 64 || profile.Cuts.SourceSHA256 != sha || profile.Rhythm.Samples < 4 ||
		!json.Valid(profile.Cuts.Observation) || store == nil {
		return nil, errors.New("template evidence requires a matching source-bound profile")
	}
	if profile.Visual != nil && (profile.Visual.SourceSHA != sha || !validTemplateVisualStudy(profile.Visual)) {
		return nil, errors.New("template visual evidence is invalid or source-mismatched")
	}
	if profile.Motion != nil && (profile.Motion.SourceSHA != sha || !validMotionStudy(profile.Motion)) {
		return nil, errors.New("template motion evidence is invalid or source-mismatched")
	}
	refs := []artifact.Ref{}
	add := func(record evidence.Record) (evidence.Record, error) {
		ref, err := saveTemplateEvidence(ctx, store, record)
		if err != nil {
			return evidence.Record{}, err
		}
		created, err := evidence.NewRecord(record)
		if err != nil {
			return evidence.Record{}, err
		}
		refs = append(refs, ref)
		return created, nil
	}

	for _, row := range []struct {
		subject, claim string
		raw            []byte
	}{
		{"template-rhythm", "Measured source rhythm and shot cadence", mustJSON(profile.Rhythm)},
		{"template-cuts", "Measured source cuts and non-cut events", profile.Cuts.Observation},
	} {
		blob, err := store.Put(ctx, bytes.NewReader(row.raw), "application/json")
		if err != nil {
			return nil, err
		}
		_, err = add(evidence.Record{Kind: evidence.KindDerivation, Subject: row.subject, Claim: row.claim,
			Source:      evidence.Source{Kind: evidence.SourceVideo, URI: templateSourceURI(sha), SHA256: sha},
			RawArtifact: &blob, Coverage: []string{"measurement output bound to complete template source"},
			Limitations: []string{"measurement is not an interpretation of editing intent or artistic quality"}})
		if err != nil {
			return nil, err
		}
	}

	if profile.Visual != nil {
		frameIDs := make([]string, len(profile.Visual.Stills))
		findingIDs := make([]string, len(profile.Visual.Findings))
		for i, still := range profile.Visual.Stills {
			ms := still.Frame * 1000 / 30
			rec, err := add(evidence.Record{Kind: evidence.KindObservation, Subject: fmt.Sprintf("template-frame-%d", still.Frame),
				Claim: "Decoded visual sample at the recorded source frame", Source: evidence.Source{Kind: evidence.SourceVideo,
					URI: templateSourceURI(sha), SHA256: sha, Location: evidence.Location{StartMS: ms, EndMS: ms + 34}},
				RawArtifact: &still.Image, Coverage: []string{fmt.Sprintf("single decoded frame %d at requested 30fps index", still.Frame)},
				Limitations: []string{"a still frame does not establish motion between samples"}})
			if err != nil {
				return nil, err
			}
			frameIDs[i] = rec.ID
		}
		for i, finding := range profile.Visual.Findings {
			parents := []string{}
			seenParents := map[string]bool{}
			for _, sample := range finding.Samples {
				if sample < 0 || sample >= len(frameIDs) {
					return nil, errors.New("visual finding references an unknown sampled frame")
				}
				if !seenParents[frameIDs[sample]] {
					parents = append(parents, frameIDs[sample])
					seenParents[frameIDs[sample]] = true
				}
			}
			raw := mustJSON(finding)
			blob, err := store.Put(ctx, bytes.NewReader(raw), "application/json")
			if err != nil {
				return nil, err
			}
			created, err := add(evidence.Record{Kind: evidence.KindInference, Subject: fmt.Sprintf("template-visual-finding-%d", i),
				Claim:       finding.Observation + " Transfer hypothesis: " + finding.Transfer,
				Source:      evidence.Source{Kind: evidence.SourceModel, URI: "agentfactory://external-review/" + hashHex(raw), SHA256: hashHex(raw)},
				RawArtifact: &blob, ParentEvidenceIDs: parents, Coverage: []string{"model interpretation bound to cited sampled frames"},
				Limitations: []string{"candidate interpretation; not independently verified and not a continuous-motion observation"}})
			if err != nil {
				return nil, err
			}
			findingIDs[i] = created.ID
		}
		for _, review := range profile.Visual.UncertaintyReviews {
			if review.Finding < 0 || review.Finding >= len(findingIDs) || findingIDs[review.Finding] == "" {
				return nil, errors.New("visual uncertainty review has no matching inference")
			}
			raw := mustJSON(review)
			blob, err := store.Put(ctx, bytes.NewReader(raw), "application/json")
			if err != nil {
				return nil, err
			}
			_, err = add(evidence.Record{Kind: evidence.KindInference, Subject: fmt.Sprintf("template-visual-uncertainty-review-%d", review.Finding),
				Claim:       "LLM judged this scoped uncertainty reasonable: " + review.Reason,
				Source:      evidence.Source{Kind: evidence.SourceModel, URI: "agentfactory://uncertainty-review/" + hashHex(raw), SHA256: hashHex(raw)},
				RawArtifact: &blob, ParentEvidenceIDs: []string{findingIDs[review.Finding]},
				Coverage: []string{"meta-review of uncertainty reason only"}, Limitations: []string{"does not independently verify the candidate conclusion"}})
			if err != nil {
				return nil, err
			}
		}
		for _, review := range profile.Visual.ReviewHistory {
			if review.Finding < 0 || review.Finding >= len(findingIDs) || findingIDs[review.Finding] == "" {
				return nil, errors.New("visual review history has no matching inference")
			}
			raw := mustJSON(review)
			blob, err := store.Put(ctx, bytes.NewReader(raw), "application/json")
			if err != nil {
				return nil, err
			}
			_, err = add(evidence.Record{Kind: evidence.KindInference, Subject: fmt.Sprintf("template-visual-review-round-%d-finding-%d", review.Round, review.Finding),
				Claim:       "LLM review round " + fmt.Sprint(review.Round) + ": " + review.Reason,
				Source:      evidence.Source{Kind: evidence.SourceModel, URI: "agentfactory://template-review/" + hashHex(raw), SHA256: hashHex(raw)},
				RawArtifact: &blob, ParentEvidenceIDs: []string{findingIDs[review.Finding]}, Coverage: []string{"semantic critique of candidate conclusion and evidence scope"},
				Limitations: []string{"LLM review is not independent verification of the candidate law"}})
			if err != nil {
				return nil, err
			}
		}
	}

	if profile.Motion != nil {
		frameIDs := make([]string, len(profile.Motion.Clips))
		audioIDs := make([]string, len(profile.Motion.Clips))
		videoIDs := make([]string, len(profile.Motion.Clips))
		findingIDs := make([]string, len(profile.Motion.Findings))
		for i, clip := range profile.Motion.Clips {
			rec, err := add(evidence.Record{Kind: evidence.KindObservation, Subject: fmt.Sprintf("template-motion-sample-%d", i),
				Claim: "Bounded motion-review sample with ordered frame and audio coverage metadata",
				Source: evidence.Source{Kind: evidence.SourceVideo, URI: templateSourceURI(sha), SHA256: sha,
					Location: evidence.Location{StartMS: clip.StartFrame * 1000 / 30, EndMS: clip.EndFrame * 1000 / 30}},
				RawArtifact: &clip.FrameSheet, Coverage: []string{"ordered bounded contact sheet", fmt.Sprintf("audio review status: %s", profile.Motion.AudioStatus)},
				Limitations: []string{"contact sheet does not establish all motion between sampled frames"}})
			if err != nil {
				return nil, err
			}
			frameIDs[i] = rec.ID
			if profile.Motion.AudioStatus == "reviewed" {
				audioCoverage := []string{"synchronized audio extracted from the source interval"}
				if clip.Media == nil {
					audioCoverage = append(audioCoverage, "WAV was attached to the external review")
				} else {
					audioCoverage = append(audioCoverage, "continuous audiovisual clip was attached; this WAV is a synchronized source derivative")
				}
				audioRec, err := add(evidence.Record{Kind: evidence.KindObservation, Subject: fmt.Sprintf("template-motion-audio-%d", i),
					Claim: "Synchronized audio derivative for the bounded source interval", Source: evidence.Source{Kind: evidence.SourceVideo,
						URI: templateSourceURI(sha), SHA256: sha, Location: evidence.Location{StartMS: clip.StartFrame * 1000 / 30, EndMS: clip.EndFrame * 1000 / 30}},
					RawArtifact: &clip.Audio, Coverage: audioCoverage,
					Limitations: []string{"audio artifact alone does not establish visual or editorial causality"}})
				if err != nil {
					return nil, err
				}
				audioIDs[i] = audioRec.ID
			}
			if clip.Media != nil {
				videoRec, err := add(evidence.Record{Kind: evidence.KindObservation, Subject: fmt.Sprintf("template-motion-video-%d", i),
					Claim: "Continuous audiovisual clip supplied for template review", Source: evidence.Source{Kind: evidence.SourceVideo,
						URI: templateSourceURI(sha), SHA256: sha, Location: evidence.Location{StartMS: clip.StartFrame * 1000 / 30, EndMS: clip.EndFrame * 1000 / 30}},
					RawArtifact: clip.Media, Coverage: []string{"continuous video and embedded audio clip supplied to reviewer"},
					Limitations: []string{"bounded clip does not establish behavior outside its source interval"}})
				if err != nil {
					return nil, err
				}
				videoIDs[i] = videoRec.ID
			}
		}
		for i, finding := range profile.Motion.Findings {
			if i >= len(frameIDs) {
				return nil, errors.New("motion finding has no source sample")
			}
			raw := mustJSON(finding)
			blob, err := store.Put(ctx, bytes.NewReader(raw), "application/json")
			if err != nil {
				return nil, err
			}
			parents := []string{frameIDs[i]}
			if videoIDs[i] != "" {
				parents = []string{videoIDs[i]}
			}
			if audioIDs[i] != "" {
				parents = append(parents, audioIDs[i])
			}
			claim := finding.Motion
			if finding.Sound != "" {
				claim += " Sound: " + finding.Sound
			}
			created, err := add(evidence.Record{Kind: evidence.KindInference, Subject: fmt.Sprintf("template-motion-finding-%d", i),
				Claim: claim, Source: evidence.Source{Kind: evidence.SourceModel, URI: "agentfactory://external-review/" + hashHex(raw), SHA256: hashHex(raw)},
				RawArtifact: &blob, ParentEvidenceIDs: parents, Coverage: []string{"reviewer interpretation bound to exact supplied visual/audio evidence"},
				Limitations: []string{"candidate interpretation; not an independent motion measurement"}})
			if err != nil {
				return nil, err
			}
			findingIDs[i] = created.ID
		}
		for _, review := range profile.Motion.ReviewHistory {
			if review.Finding < 0 || review.Finding >= len(findingIDs) || findingIDs[review.Finding] == "" {
				return nil, errors.New("motion review history has no matching inference")
			}
			raw := mustJSON(review)
			blob, err := store.Put(ctx, bytes.NewReader(raw), "application/json")
			if err != nil {
				return nil, err
			}
			_, err = add(evidence.Record{Kind: evidence.KindInference, Subject: fmt.Sprintf("template-motion-review-round-%d-finding-%d", review.Round, review.Finding),
				Claim:       "LLM review round " + fmt.Sprint(review.Round) + ": " + review.Reason,
				Source:      evidence.Source{Kind: evidence.SourceModel, URI: "agentfactory://template-review/" + hashHex(raw), SHA256: hashHex(raw)},
				RawArtifact: &blob, ParentEvidenceIDs: []string{findingIDs[review.Finding]}, Coverage: []string{"semantic critique of candidate conclusion and evidence scope"},
				Limitations: []string{"LLM review is not independent verification of the candidate law"}})
			if err != nil {
				return nil, err
			}
		}
		for _, review := range profile.Motion.UncertaintyReviews {
			if review.Finding < 0 || review.Finding >= len(findingIDs) || findingIDs[review.Finding] == "" {
				return nil, errors.New("motion uncertainty review has no matching inference")
			}
			raw := mustJSON(review)
			blob, err := store.Put(ctx, bytes.NewReader(raw), "application/json")
			if err != nil {
				return nil, err
			}
			_, err = add(evidence.Record{Kind: evidence.KindInference, Subject: fmt.Sprintf("template-motion-uncertainty-review-%d", review.Finding),
				Claim:       "LLM judged this scoped uncertainty reasonable: " + review.Reason,
				Source:      evidence.Source{Kind: evidence.SourceModel, URI: "agentfactory://uncertainty-review/" + hashHex(raw), SHA256: hashHex(raw)},
				RawArtifact: &blob, ParentEvidenceIDs: []string{findingIDs[review.Finding]}, Coverage: []string{"meta-review of uncertainty reason only"},
				Limitations: []string{"does not independently verify the candidate conclusion"}})
			if err != nil {
				return nil, err
			}
		}
	}
	return refs, nil
}

func validateTemplateEvidenceRefs(ctx context.Context, store artifact.Store, sourceSHA string, refs []artifact.Ref) error {
	if store == nil || len(sourceSHA) != 64 || len(refs) == 0 || len(refs) > 512 {
		return errors.New("template evidence references are missing or invalid")
	}
	records := make([]evidence.Record, 0, len(refs))
	ids := map[string]bool{}
	for _, ref := range refs {
		record, err := evidence.Load(ctx, store, ref)
		if err != nil || ids[record.ID] {
			return errors.New("template evidence record is missing, invalid, or duplicated")
		}
		ids[record.ID] = true
		records = append(records, record)
	}
	for _, record := range records {
		if record.Kind == evidence.KindInference {
			if len(record.ParentEvidenceIDs) == 0 {
				return errors.New("template inference has no source evidence")
			}
			for _, parent := range record.ParentEvidenceIDs {
				if !ids[parent] {
					return errors.New("template inference references missing source evidence")
				}
			}
			continue
		}
		if record.Source.SHA256 != sourceSHA || record.Source.URI != templateSourceURI(sourceSHA) {
			return errors.New("template evidence is bound to a different source")
		}
	}
	return nil
}

// registerTemplateKnowledgeFacts stores only structured, falsifiable visual
// transfers as candidate facts. Legacy findings remain hypotheses.
func registerTemplateKnowledgeFacts(ctx context.Context, store artifact.Store, profile templateReference, existing []artifact.Ref) ([]artifact.Ref, error) {
	if profile.Visual == nil {
		return nil, nil
	}
	if profile.Visual.SourceSHA != profile.Rhythm.SourceSHA {
		return nil, errors.New("visual study source mismatch")
	}
	evidenceBySubject := map[string]evidence.Record{}
	for _, ref := range profile.Evidence {
		record, err := evidence.Load(ctx, store, ref)
		if err != nil {
			return nil, err
		}
		if strings.HasPrefix(record.Subject, "template-visual-finding-") {
			evidenceBySubject[record.Subject] = record
		}
	}
	existingByID := map[string]artifact.Ref{}
	for _, ref := range existing {
		fact, err := knowledge.Load(ctx, store, ref)
		if err != nil {
			return nil, err
		}
		existingByID[fact.ID] = ref
	}
	out := []artifact.Ref{}
	for i, finding := range profile.Visual.Findings {
		// Old checkpoints do not contain falsifiers or applicability metadata.
		if strings.TrimSpace(finding.Transfer) == "" || len(finding.Applicability) == 0 || len(finding.Predictions) == 0 || len(finding.Falsifiers) == 0 {
			continue
		}
		record, ok := evidenceBySubject[fmt.Sprintf("template-visual-finding-%d", i)]
		if !ok {
			return nil, errors.New("structured visual law has no registered inference evidence")
		}
		quote := record.Claim
		id := record.ID
		fact, err := knowledge.NewFact(knowledge.Fact{Statement: finding.Transfer, Origin: knowledge.OriginInferredCandidate,
			Citations:   []knowledge.Citation{{EvidenceID: id, Quote: quote, Role: "supports"}},
			Limitations: []string{"candidate derived from sampled visual review; not independently verified"},
			Law: &knowledge.LawMetadata{Schema: "agentfactory.knowledge-law/v1", Domain: "video_editing",
				SourceSHA256: profile.Rhythm.SourceSHA, Applicability: finding.Applicability,
				Predictions: finding.Predictions, Falsifiers: finding.Falsifiers, SupportingEvidenceIDs: []string{id}}})
		if err != nil {
			return nil, fmt.Errorf("create candidate law from visual finding %d: %w", i, err)
		}
		if ref, ok := existingByID[fact.ID]; ok {
			out = append(out, ref)
			continue
		}
		ref, err := knowledge.Save(ctx, store, fact)
		if err != nil {
			return nil, err
		}
		out = append(out, ref)
	}
	return out, nil
}

func mergeKnowledgeRefs(ctx context.Context, store artifact.Store, groups ...[]artifact.Ref) ([]artifact.Ref, error) {
	type row struct {
		ref  artifact.Ref
		fact knowledge.Fact
	}
	rows := []row{}
	seen := map[string]bool{}
	for _, group := range groups {
		for _, ref := range group {
			fact, err := knowledge.Load(ctx, store, ref)
			if err != nil {
				return nil, err
			}
			if seen[fact.ID] {
				continue
			}
			seen[fact.ID] = true
			rows = append(rows, row{ref: ref, fact: fact})
		}
	}
	parents := map[string]bool{}
	for _, row := range rows {
		if row.fact.ParentFactID != "" {
			parents[row.fact.ParentFactID] = true
		}
	}
	out := []artifact.Ref{}
	for _, row := range rows {
		if !parents[row.fact.ID] {
			out = append(out, row.ref)
		}
	}
	return out, nil
}

func validateTemplateKnowledgeRefs(ctx context.Context, store artifact.Store, sourceSHA string, refs []artifact.Ref) error {
	if len(refs) > 128 {
		return errors.New("too many template knowledge facts")
	}
	seen := map[string]bool{}
	for _, ref := range refs {
		fact, err := knowledge.Load(ctx, store, ref)
		if err != nil || seen[fact.ID] || fact.Law == nil || fact.Law.Domain != "video_editing" || fact.Law.SourceSHA256 != sourceSHA {
			return errors.New("invalid, duplicate, or source-mismatched template knowledge fact")
		}
		seen[fact.ID] = true
	}
	return nil
}

// registerTemplateUnknowns records unsupported or unverified research claims
// as open gaps. Model review never resolves these gaps by itself.
func registerTemplateUnknowns(ctx context.Context, store artifact.Store, profile templateReference, existing []artifact.Ref) ([]artifact.Ref, error) {
	sha := profile.Rhythm.SourceSHA
	if store == nil || len(sha) != 64 {
		return nil, errors.New("template unknowns require a source-bound artifact store")
	}
	records := map[string]evidence.Record{}
	for _, ref := range profile.Evidence {
		record, err := evidence.Load(ctx, store, ref)
		if err != nil || records[record.Subject].ID != "" {
			return nil, errors.New("template unknown evidence is missing or duplicated")
		}
		records[record.Subject] = record
	}
	factsByStatement := map[string][]string{}
	for _, ref := range profile.KnowledgeFacts {
		fact, err := knowledge.Load(ctx, store, ref)
		if err != nil {
			return nil, err
		}
		if fact.Law != nil && fact.Law.SourceSHA256 == sha && fact.Status == knowledge.StatusCandidateOnly {
			factsByStatement[fact.Statement] = append(factsByStatement[fact.Statement], fact.ID)
		}
	}
	byID := map[string]artifact.Ref{}
	for _, ref := range existing {
		gap, err := unknown.Load(ctx, store, ref)
		if err != nil || gap.ScopeID != sha {
			return nil, errors.New("invalid or source-mismatched template unknown reference")
		}
		byID[gap.ID] = ref
	}
	add := func(kind, question string, evidenceIDs, factIDs []string) error {
		gap, err := unknown.NewGap(unknown.Gap{ScopeID: sha, Kind: kind, Question: question,
			EvidenceIDs: uniqueSortedStrings(evidenceIDs), FactIDs: uniqueSortedStrings(factIDs)})
		if err != nil {
			return err
		}
		if _, ok := byID[gap.ID]; ok {
			return nil
		}
		ref, err := unknown.Save(ctx, store, gap)
		if err != nil {
			return err
		}
		byID[gap.ID] = ref
		return nil
	}
	frameEvidence := func(samples []int) []string {
		ids := []string{}
		if profile.Visual == nil {
			return ids
		}
		for _, sample := range samples {
			if sample >= 0 && sample < len(profile.Visual.Stills) {
				if record, ok := records[fmt.Sprintf("template-frame-%d", profile.Visual.Stills[sample].Frame)]; ok {
					ids = append(ids, record.ID)
				}
			}
		}
		return ids
	}
	if profile.Visual != nil {
		for i, finding := range profile.Visual.Findings {
			inference, ok := records[fmt.Sprintf("template-visual-finding-%d", i)]
			if !ok {
				return nil, errors.New("visual research unknown has no registered inference evidence")
			}
			ids := append(frameEvidence(finding.Samples), inference.ID)
			if finding.Status == "uncertain" {
				review, ok := records[fmt.Sprintf("template-visual-uncertainty-review-%d", i)]
				if !ok {
					return nil, errors.New("visual uncertainty has no LLM reasonableness review evidence")
				}
				ids = append(ids, review.ID)
				if profile.Visual.ReviewProtocol == "template-finding-review/v1" {
					history, ok := latestTemplateFindingReview(profile.Visual.ReviewHistory, i)
					receipt, exists := records[fmt.Sprintf("template-visual-review-round-%d-finding-%d", history.Round, i)]
					if !ok || !exists {
						return nil, errors.New("visual uncertainty lacks its final bound reviewer receipt")
					}
					ids = append(ids, receipt.ID)
				}
				if err := add("template_visual_uncertainty", fmt.Sprintf("What evidence would resolve the stated visual uncertainty for candidate %q? Reason recorded by reviewer: %s", finding.Transfer, finding.UncertaintyReason), ids, factsByStatement[finding.Transfer]); err != nil {
					return nil, err
				}
			}
			facts := factsByStatement[finding.Transfer]
			switch {
			case strings.TrimSpace(finding.Transfer) == "":
				if err := add("template_visual_transfer", fmt.Sprintf("What additional source evidence is needed to identify a transferable visual mechanism for sample group %d?", i), ids, nil); err != nil {
					return nil, err
				}
			case len(finding.Applicability) == 0 || len(finding.Predictions) == 0 || len(finding.Falsifiers) == 0:
				if err := add("template_visual_transfer_scope", fmt.Sprintf("What applicability, prediction, falsifier, and held-out evidence are needed to validate this legacy transfer candidate: %s", finding.Transfer), ids, facts); err != nil {
					return nil, err
				}
			default:
				if err := add("template_visual_holdout", fmt.Sprintf("Does this source-derived candidate hold on an independent held-out scene within its stated scope: %s", finding.Transfer), ids, facts); err != nil {
					return nil, err
				}
			}
		}
	}
	if profile.Motion != nil {
		for i, clip := range profile.Motion.Clips {
			sample, ok := records[fmt.Sprintf("template-motion-sample-%d", i)]
			if !ok {
				return nil, errors.New("motion research unknown has no registered sample evidence")
			}
			findingIDs := []string{sample.ID}
			if audio, exists := records[fmt.Sprintf("template-motion-audio-%d", i)]; exists {
				findingIDs = append(findingIDs, audio.ID)
			}
			if video, exists := records[fmt.Sprintf("template-motion-video-%d", i)]; exists {
				findingIDs = append(findingIDs, video.ID)
			}
			if i < len(profile.Motion.Findings) {
				if finding, ok := records[fmt.Sprintf("template-motion-finding-%d", i)]; ok {
					findingIDs = append(findingIDs, finding.ID)
					if profile.Motion.Findings[i].Status == "uncertain" {
						review, exists := records[fmt.Sprintf("template-motion-uncertainty-review-%d", i)]
						if !exists {
							return nil, errors.New("motion uncertainty has no LLM reasonableness review evidence")
						}
						findingIDs = append(findingIDs, review.ID)
						if profile.Motion.ReviewProtocol == "template-finding-review/v1" {
							history, ok := latestTemplateFindingReview(profile.Motion.ReviewHistory, i)
							receipt, exists := records[fmt.Sprintf("template-motion-review-round-%d-finding-%d", history.Round, i)]
							if !ok || !exists {
								return nil, errors.New("motion uncertainty lacks its final bound reviewer receipt")
							}
							findingIDs = append(findingIDs, receipt.ID)
						}
						if err := add("template_motion_observation", fmt.Sprintf("What additional evidence would resolve the stated motion uncertainty for sampled interval %d? Reason recorded by reviewer: %s", i, profile.Motion.Findings[i].UncertaintyReason), findingIDs, nil); err != nil {
							return nil, err
						}
					}
				}
			}
			if clip.Media == nil {
				if err := add("template_motion_continuity", fmt.Sprintf("What continuous motion and transition timing occur in frames %d..%d beyond the sampled contact sheet?", clip.StartFrame, clip.EndFrame), findingIDs, nil); err != nil {
					return nil, err
				}
			}
			if profile.Motion.AudioStatus == "unavailable" {
				if err := add("template_audio_observation", fmt.Sprintf("What audio or music pattern is present in frames %d..%d? No synchronized audio was reviewed.", clip.StartFrame, clip.EndFrame), []string{sample.ID}, nil); err != nil {
					return nil, err
				}
			}
		}
	}
	out := make([]artifact.Ref, 0, len(byID))
	for _, ref := range byID {
		out = append(out, ref)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SHA256 < out[j].SHA256 })
	return out, nil
}

func latestTemplateFindingReview(history []templateFindingReview, finding int) (templateFindingReview, bool) {
	var latest templateFindingReview
	found := false
	for _, review := range history {
		if review.Finding == finding && (!found || review.Round > latest.Round) {
			latest, found = review, true
		}
	}
	return latest, found
}

func uniqueSortedStrings(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value != "" && !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	sort.Strings(out)
	return out
}

func validateTemplateUnknownRefs(ctx context.Context, store artifact.Store, sourceSHA string, evidenceRefs, knowledgeRefs, unknownRefs []artifact.Ref) error {
	if len(unknownRefs) > 512 {
		return errors.New("too many template research unknowns")
	}
	evidenceIDs := map[string]bool{}
	for _, ref := range evidenceRefs {
		record, err := evidence.Load(ctx, store, ref)
		if err != nil {
			return errors.New("invalid evidence linked from template unknown")
		}
		evidenceIDs[record.ID] = true
	}
	factIDs := map[string]bool{}
	for _, ref := range knowledgeRefs {
		fact, err := knowledge.Load(ctx, store, ref)
		if err != nil {
			return errors.New("invalid knowledge linked from template unknown")
		}
		factIDs[fact.ID] = true
	}
	seen := map[string]bool{}
	for _, ref := range unknownRefs {
		gap, err := unknown.Load(ctx, store, ref)
		if err != nil || gap.ScopeID != sourceSHA || seen[gap.ID] {
			return errors.New("invalid, duplicate, or source-mismatched template unknown")
		}
		seen[gap.ID] = true
		for _, id := range gap.EvidenceIDs {
			if !evidenceIDs[id] {
				return errors.New("template unknown references missing evidence")
			}
		}
		for _, id := range gap.FactIDs {
			if !factIDs[id] {
				return errors.New("template unknown references missing Knowledge fact")
			}
		}
	}
	return nil
}

func loadTemplateKnowledgeRefs(path string) ([]artifact.Ref, error) {
	if path == "" {
		return nil, nil
	}
	if !filepath.IsAbs(path) {
		return nil, errors.New("template knowledge reference file must be absolute")
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > 64<<10 {
		return nil, errors.New("template knowledge reference file is missing, unsafe, or oversized")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	raw, readErr := io.ReadAll(io.LimitReader(f, (64<<10)+1))
	closeErr := f.Close()
	if readErr != nil || closeErr != nil || len(raw) > 64<<10 {
		return nil, errors.New("cannot read template knowledge references")
	}
	var refs []artifact.Ref
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&refs) != nil || len(refs) == 0 || len(refs) > 128 {
		return nil, errors.New("invalid template knowledge reference list")
	}
	if d.Decode(new(any)) != io.EOF {
		return nil, errors.New("trailing template knowledge reference data")
	}
	for _, ref := range refs {
		if ref.Validate() != nil {
			return nil, errors.New("invalid template knowledge artifact reference")
		}
	}
	return refs, nil
}

func mustJSON(value any) []byte {
	raw, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return raw
}
