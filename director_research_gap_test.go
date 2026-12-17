package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResearchGapRequests(t *testing.T) {
	var a directorGapAssessment
	if err := json.Unmarshal([]byte(`{"schema":"director-auto-assessment/v1","failures":[{"kind":"shots","id":1,"frame":15}],"unknowns":["independent theme transfer"],"sampled_shots":1,"sampled_captions":1,"promotion_allowed":false}`), &a); err != nil {
		t.Fatal(err)
	}
	got, err := directorGapRequests(a, "test")
	if err != nil || len(got) != 2 || got[0].Status != "experiment_required" || got[1].Status != "awaiting_independent_evidence" || len(got[0].Hypotheses) < 2 {
		t.Fatal(got, err)
	}
	again, _ := directorGapRequests(a, "test")
	if again[0].ID != got[0].ID {
		t.Fatal("unstable request")
	}
	a.Failures = append(a.Failures, a.Failures[0])
	if _, err := directorGapRequests(a, "test"); err == nil {
		t.Fatal("duplicate accepted")
	}
	a.Failures = a.Failures[:1]
	a.Failures[0].Kind = "unregistered"
	if _, err := directorGapRequests(a, "test"); err == nil {
		t.Fatal("unregistered defect accepted")
	}
}
func TestResearchGapBindingAndReplay(t *testing.T) {
	root := t.TempDir()
	out := filepath.Join(root, "run")
	os.Mkdir(out, 0700)
	s := map[string]json.RawMessage{}
	directorSet(s, "workspace", root)
	directorSet(s, "output", out)
	directorSet(s, "status", "auto_candidate_review_pending")
	directorSet(s, "round", 1)
	put := func(k, body string) string {
		p := filepath.Join(root, k)
		if err := os.WriteFile(p, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		h := sha256.Sum256([]byte(body))
		v := hex.EncodeToString(h[:])
		directorSet(s, k, p)
		directorSet(s, k+"_sha256", v)
		return v
	}
	v, p := put("video", "video"), put("plan", "plan")
	audit, _ := json.Marshal(map[string]any{"schema": "agentfactory.experimental.actual-frame-audit/v1", "video_sha256": v, "plan_sha256": p, "shots": []map[string]any{{"shot": 1, "frame": 15, "inliers": 8, "matches": 8, "status": "matched"}}, "transition_captions": []map[string]any{}, "captions": []map[string]any{{"cue": 1, "frame": 14, "white_pixel_coverage": 1.0, "status": "matched"}}})
	put("audit", string(audit))
	put("technical", "technical")
	ref := put("reference_scan", "reference")
	directorSet(s, "input_hashes", map[string]string{"reference_scan": ref})
	a, _ := json.Marshal(map[string]any{"schema": "director-auto-assessment/v1", "video_sha256": v, "plan_sha256": p, "failures": []any{}, "unknowns": []string{"editorial quality"}, "sampled_shots": 1, "sampled_captions": 1, "promotion_allowed": false})
	put("assessment", string(a))
	raw, _ := json.Marshal(s)
	first, err := directorResearchGapStage(context.Background(), "auto-gaps-1", raw)
	if err != nil {
		t.Fatal(err)
	}
	again, err := directorResearchGapStage(context.Background(), "auto-gaps-1", raw)
	if err != nil || string(first) != string(again) {
		t.Fatal("non-idempotent", err)
	}
	if err = os.WriteFile(filepath.Join(root, "video"), []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = directorResearchGapStage(context.Background(), "auto-gaps-1", raw); err == nil {
		t.Fatal("mutated evidence accepted")
	}
}

func TestTransitionCaptionGapBinding(t *testing.T) {
	v, p := strings.Repeat("a", 64), strings.Repeat("b", 64)
	var a directorGapAssessment
	raw := fmt.Sprintf(`{"schema":"director-auto-assessment/v1","video_sha256":"%s","plan_sha256":"%s","failures":[{"kind":"transition_caption","id":2,"frame":31}],"unknowns":[],"sampled_shots":2,"sampled_captions":1,"promotion_allowed":false}`, v, p)
	if e := json.Unmarshal([]byte(raw), &a); e != nil {
		t.Fatal(e)
	}
	g, e := directorGapRequests(a, "scope")
	if e != nil || len(g) != 1 || g[0].Hypotheses[0] != "transition_layer_order" {
		t.Fatal(g, e)
	}
	audit := fmt.Sprintf(`{"schema":"agentfactory.experimental.actual-frame-audit/v1","video_sha256":"%s","plan_sha256":"%s","shots":[{"shot":1,"frame":15,"inliers":8,"matches":8,"status":"matched"},{"shot":2,"frame":45,"inliers":8,"matches":8,"status":"matched"}],"captions":[{"cue":1,"frame":40,"white_pixel_coverage":1,"status":"matched"}],"transition_captions":[{"shot":2,"samples":[{"frame":30,"cue":1,"white_pixel_coverage":0.7},{"frame":31,"cue":1,"white_pixel_coverage":0.3}]}]}`, v, p)
	path := filepath.Join(t.TempDir(), "audit.json")
	if e = os.WriteFile(path, []byte(audit), 0600); e != nil {
		t.Fatal(e)
	}
	hash := sha256.Sum256([]byte(audit))
	bindings := map[string]string{"video": v, "plan": p, "audit": hex.EncodeToString(hash[:])}
	rows, e := directorGapObservations(path, bindings, a)
	if e != nil || len(rows) != 1 || rows[0]["frame"] != 31 {
		t.Fatal(rows, e)
	}
	*a.Failures[0].Frame = 30
	if _, e = directorGapObservations(path, bindings, a); e == nil {
		t.Fatal("wrong failure frame accepted")
	}
}
