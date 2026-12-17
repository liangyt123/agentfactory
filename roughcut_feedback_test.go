package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestRoughCutEditorRangeAndReadOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "source.mp4")
	if err := os.WriteFile(path, []byte("0123456789"), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	handler := roughCutEditorHandler("127.0.0.1:1234", "/token/", []byte("{}"), f, info)
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:1234/token/video", nil)
	req.Header.Set("Range", "bytes=2-5")
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusPartialContent || res.Body.String() != "2345" {
		t.Fatalf("incorrect range response: %d %s", res.Code, res.Body.String())
	}
	req = httptest.NewRequest(http.MethodPost, "http://127.0.0.1:1234/token/plan.json", nil)
	res = httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusForbidden {
		t.Fatal("mutation was accepted")
	}
	req = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:1234/wrong/video", nil)
	res = httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusNotFound {
		t.Fatal("unrecognized token exposed media")
	}
}

func TestCutPreferenceDisjointAndNoFalseDeletes(t *testing.T) {
	training := []cutPreferenceSample{
		{source: "a", labels: map[string][]bool{"pause": {true, true, true}}},
		{source: "b", labels: map[string][]bool{"pause": {true, true}}},
	}
	held := []cutPreferenceSample{
		{source: "c", labels: map[string][]bool{"pause": {true}}},
		{source: "d", labels: map[string][]bool{"pause": {true}}},
	}
	out, err := evaluateCutPreferences(training, held)
	if err != nil || out.Status != "candidate_preferred_for_advisory_review" || out.Candidate.TruePositive != 2 {
		t.Fatal(out, err)
	}
	held[1].labels["pause"] = []bool{false}
	out, err = evaluateCutPreferences(training, held)
	if err != nil || out.Status != "retain_baseline" || out.Candidate.FalsePositive != 1 {
		t.Fatal(out, err)
	}
	held[0].source = "a"
	if _, err := evaluateCutPreferences(training, held); err == nil {
		t.Fatal("overlapping data accepted")
	}
}
