package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestVideoPublicationHoldsUnverifiedASR(t *testing.T) {
	for _, tc := range []struct {
		status             string
		skipAudio, blocked bool
		want               string
	}{
		{"unverified_candidate_only", false, true, "candidate_source_asr_unverified"},
		{"not_run_candidate_only_all_source_content_retained", false, true, "candidate_source_asr_unverified"},
		{"legacy_asr_provenance_unverified", false, true, "candidate_source_asr_unverified"},
		{"reviewed", true, true, "candidate_caption_audio_review_skipped"},
		{"reviewed", false, false, ""},
		{"", false, false, ""},
	} {
		report := localVideoRun{ASRReviewStatus: tc.status, CaptionAudioReviewSkipped: tc.skipAudio}
		if got := applyVideoPublicationHold(&report); got != tc.blocked || report.Status != tc.want || report.Final != "" {
			t.Errorf("ASR status %q, skip %t: got %t, %+v", tc.status, tc.skipAudio, got, report)
		}
	}
}

func TestRoughcutASRPublicationSurvivesReuseWithoutExitReport(t *testing.T) {
	source := strings.Repeat("a", 64)
	attempt := artifact.Ref{SHA256: strings.Repeat("b", 64), Size: 1, MediaType: "application/json"}
	other := attempt
	other.SHA256 = strings.Repeat("c", 64)

	for _, original := range []string{"reviewed", "unverified_candidate_only"} {
		t.Run(original, func(t *testing.T) {
			prior, resumed := t.TempDir(), t.TempDir()
			if err := writeVideoASRPublication(prior, source, attempt, localVideoRun{ASRReviewStatus: original}); err != nil {
				t.Fatal(err)
			}
			report := localVideoRun{}
			if err := restoreVideoASRPublication(&report, prior, source, attempt); err != nil {
				t.Fatal(err)
			}
			if err := writeVideoASRPublication(resumed, source, attempt, report); err != nil {
				t.Fatal(err)
			}
			report = localVideoRun{}
			if err := restoreVideoASRPublication(&report, resumed, source, attempt); err != nil {
				t.Fatal(err)
			}
			hold := applyVideoPublicationHold(&report)
			if report.ASRReviewStatus != original || hold != (original != "reviewed") {
				t.Fatalf("wrong state after two restarts: %+v, hold=%v", report, hold)
			}
			if err := restoreVideoASRPublication(&localVideoRun{}, prior, source, other); err == nil {
				t.Fatal("accepted a checkpoint for a different roughcut")
			}
			if err := restoreVideoASRPublication(&localVideoRun{}, prior, other.SHA256, attempt); err == nil {
				t.Fatal("accepted a checkpoint for a different source")
			}
		})
	}

	legacy := localVideoRun{}
	if err := restoreVideoASRPublication(&legacy, t.TempDir(), source, attempt); err != nil || !applyVideoPublicationHold(&legacy) {
		t.Fatalf("legacy receipt without ASR provenance must stay a candidate: %+v %v", legacy, err)
	}
	bad := t.TempDir()
	if err := writeDecision(filepath.Join(bad, videoASRPublicationFile), videoASRPublication{}); err != nil {
		t.Fatal(err)
	}
	if err := restoreVideoASRPublication(&localVideoRun{}, bad, source, attempt); err == nil {
		t.Fatal("accepted invalid ASR publication checkpoint")
	}
}
