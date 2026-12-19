package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const videoASRPublicationFile = "roughcut-asr-publication.json"
const videoASRPublicationSchema = "agentfactory.video-roughcut-asr-publication/v1"

type videoASRPublication struct {
	Schema    string        `json:"schema"`
	SourceSHA string        `json:"source_sha256"`
	Attempt   artifact.Ref  `json:"roughcut_attempt"`
	Status    string        `json:"asr_window_review_status"`
	Review    *artifact.Ref `json:"asr_window_review,omitempty"`
}

func (s videoASRPublication) valid(sourceSHA string, attempt artifact.Ref) bool {
	if s.Schema != videoASRPublicationSchema || len(sourceSHA) != 64 || s.SourceSHA != sourceSHA || s.Attempt != attempt || attempt.Validate() != nil {
		return false
	}
	switch s.Status {
	case "source_words_reviewed":
		return s.Review != nil && s.Review.Validate() == nil
	case "reviewed":
		// A successful ASR check with no suspicious windows has no review artifact.
		return s.Review == nil || s.Review.Validate() == nil
	case "unverified_candidate_only", "legacy_asr_provenance_unverified":
		return true
	default:
		return false
	}
}

func writeVideoASRPublication(root, sourceSHA string, attempt artifact.Ref, report localVideoRun) error {
	state := videoASRPublication{Schema: videoASRPublicationSchema, SourceSHA: sourceSHA, Attempt: attempt, Status: report.ASRReviewStatus, Review: report.ASRReview}
	if !state.valid(sourceSHA, attempt) {
		return errors.New("invalid roughcut ASR publication checkpoint")
	}
	return writeDecision(filepath.Join(root, videoASRPublicationFile), state)
}

func restoreVideoASRPublication(report *localVideoRun, prior, sourceSHA string, attempt artifact.Ref) error {
	raw, err := readVideoResumeFile(filepath.Join(prior, videoASRPublicationFile))
	if errors.Is(err, os.ErrNotExist) {
		// Older roughcut receipts do not distinguish reviewed ASR from
		// explicitly unverified fallback. Keep renders available as candidates.
		report.ASRReviewStatus = "legacy_asr_provenance_unverified"
		report.ASRReviewFailure = "prior roughcut has no source-bound ASR publication checkpoint"
		return nil
	}
	if err != nil {
		return err
	}
	var state videoASRPublication
	if err := json.Unmarshal(raw, &state); err != nil || !state.valid(sourceSHA, attempt) {
		return errors.New("roughcut ASR publication checkpoint does not match source and attempt")
	}
	report.ASRReviewStatus, report.ASRReview = state.Status, state.Review
	return nil
}

// Called immediately after recording the render as a candidate, before any
// path can publish final.mp4. Later checks cannot upgrade a candidate-only ASR
// run, even when they pass on the rendered audio.
func applyVideoPublicationHold(report *localVideoRun) bool {
	if report.ASRReviewStatus != "" && report.ASRReviewStatus != "reviewed" && report.ASRReviewStatus != "source_words_reviewed" {
		report.Status = "candidate_source_asr_unverified"
		setLocalVideoStage(report, "source_asr_review_pending")
		return true
	}
	return false
}

// A study of an unregistered reference or a replica experiment can render
// internal diagnostics but is never a verified release of a selected template.
func holdTemplateStudy(report *localVideoRun, hasTemplate, fixedDirector bool) bool {
	if !hasTemplate || fixedDirector {
		return false
	}
	report.Status = "internal_template_study_not_deliverable"
	setLocalVideoStage(report, "template_study_complete")
	return true
}
