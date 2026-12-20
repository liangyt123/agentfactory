package main

import (
	"bytes"
	"github.com/liangyt123/agentfactory/internal/videoproduction"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestVideoPublicationHoldsUnverifiedASR(t *testing.T) {
	for _, tc := range []struct {
		status  string
		blocked bool
		want    string
	}{
		{"unverified_candidate_only", true, "candidate_source_asr_unverified"},
		{"not_run_candidate_only_all_source_content_retained", true, "candidate_source_asr_unverified"},
		{"legacy_asr_provenance_unverified", true, "candidate_source_asr_unverified"},
		{"reviewed", false, ""},
		{"", false, ""},
	} {
		report := localVideoRun{ASRReviewStatus: tc.status}
		if got := applyVideoPublicationHold(&report, videoproduction.Begin(&report.State, nil, nil).Enter); got != tc.blocked || report.Status != tc.want || report.Final != "" {
			t.Errorf("ASR status %q: got %t, %+v", tc.status, got, report)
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
			hold := applyVideoPublicationHold(&report, videoproduction.Begin(&report.State, nil, nil).Enter)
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
	if err := restoreVideoASRPublication(&legacy, t.TempDir(), source, attempt); err != nil || !applyVideoPublicationHold(&legacy, videoproduction.Begin(&legacy.State, nil, nil).Enter) {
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

func TestVideoPublicationVerifiedAndNoClobber(t *testing.T) {
	d := t.TempDir()
	src, dst := filepath.Join(d, "source.mp4"), filepath.Join(d, "final.mp4")
	content := []byte("synthetic complete video contents")
	if err := os.WriteFile(src, content, 0600); err != nil {
		t.Fatal(err)
	}
	if err := copyAcceptedVideoVerified(src, dst, strings.Repeat("f", 64)); err == nil {
		t.Fatal("wrong digest published")
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Fatal("partial result left visible", err)
	}
	verify := func() bool { return copyAcceptedVideoVerified(src, dst, digest(content)) == nil }
	ch := make(chan bool, 2)
	for range 2 {
		go func() { ch <- verify() }()
	}
	if a, b := <-ch, <-ch; a == b {
		t.Fatal("expected exactly one publisher to own final name")
	}
	got, err := os.ReadFile(dst)
	if err != nil || !bytes.Equal(got, content) {
		t.Fatal("partial or different publication", err)
	}
	if err := copyAcceptedVideo(src, dst); err == nil {
		t.Fatal("existing final overwritten")
	}
	paths, _ := filepath.Glob(filepath.Join(d, ".af-publication-*"))
	if len(paths) > 0 {
		t.Fatal("temp files leaked")
	}
}

func TestUnregisteredReferenceStudyNeverBecomesConsumerDelivery(t *testing.T) {
	for _, tc := range []struct{ template, fixed, held bool }{{true, false, true}, {true, true, false}, {false, false, false}} {
		r := localVideoRun{ASRReviewStatus: "reviewed", State: videoproduction.State{Candidate: "private-render"}}
		if holdTemplateStudy(&r, tc.template, tc.fixed, videoproduction.Begin(&r.State, nil, nil).Enter) != tc.held || r.Final != "" || r.Candidate != "private-render" || tc.held && r.Status != "internal_template_study_not_deliverable" {
			t.Fatalf("unexpected result for %+v: %+v", tc, r)
		}
	}
}
