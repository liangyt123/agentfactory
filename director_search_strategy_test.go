package main

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestQualityScreenNecessaryConditions(t *testing.T) {
	b := qualityProbe{Passed: true, Errors: qualityDistance{Tone: 63, Edge: 109}, Motion: 19}
	p := b
	p.Motion = 43
	if got := qualityScreen(p, b, 325); got != "regression_gate" {
		t.Fatal(got)
	}
	p = b
	p.Passed = false
	if got := qualityScreen(p, b, 325); got != "hard_gate" {
		t.Fatal(got)
	}
	p = b
	p.Errors = qualityDistance{Tone: 50, Edge: 100}
	p.Motion = 33
	if got := qualityScreen(p, b, 150); got != "cannot_beat_incumbent" {
		t.Fatal(got)
	}
	if got := qualityScreen(p, b, 151); got != "" {
		t.Fatal(got)
	}
}
func TestArtisticResearchStrategy(t *testing.T) {
	var gaps []map[string]any
	for _, shot := range []string{"shot-b", "shot-a"} {
		for _, cat := range []string{"spatial_composition", "semantic_visual_metaphor", "material_lighting_style", "audio_design", "continuous_motion", "editing_continuity"} {
			v := "repair"
			if cat == "audio_design" || cat == "continuous_motion" || cat == "editing_continuity" {
				v = "uncertain"
			}
			gaps = append(gaps, map[string]any{"shot": shot, "category": cat, "verdict": v})
		}
	}
	tasks := artisticResearchStrategy(gaps)
	if len(tasks) != 4 || tasks[0].Mechanism != "integrated_causal_scene" || tasks[0].GapCount != 6 || !reflect.DeepEqual(tasks[0].Shots, []string{"shot-a", "shot-b"}) {
		t.Fatalf("wrong tasks %+v", tasks)
	}
	for _, task := range tasks[1:] {
		if task.Action != "collect_missing_evidence" || task.GapCount != 2 {
			t.Fatal(task)
		}
	}
	for i, j := 0, len(gaps)-1; i < j; i, j = i+1, j-1 {
		gaps[i], gaps[j] = gaps[j], gaps[i]
	}
	if !reflect.DeepEqual(tasks, artisticResearchStrategy(gaps)) {
		t.Fatal("non-deterministic plan")
	}
}
func TestSearchStrategyEvidenceReplay(t *testing.T) {
	dir := os.Getenv("AF_STRATEGY_EVIDENCE")
	if dir == "" {
		t.Skip("optional previous receipts")
	}
	read := func(name string, v any) {
		t.Helper()
		b, e := os.ReadFile(dir + "/" + name)
		if e != nil {
			t.Fatal(e)
		}
		if e = json.Unmarshal(b, v); e != nil {
			t.Fatal(e)
		}
	}
	var report struct {
		Baseline   qualityPair   `json:"baseline"`
		Candidates []qualityPair `json:"candidates"`
		Best       qualityPair   `json:"best"`
	}
	read("quality-final.json", &report)
	best := report.Baseline
	skipped := 0
	for _, name := range []string{"quality-round-01.json", "quality-round-02.json"} {
		var round struct {
			Candidates []qualityPair `json:"candidates"`
		}
		read(name, &round)
		before := qualityScore(best)
		for _, p := range round.Candidates {
			if qualityScreen(p.Regression, report.Baseline.Regression, before) != "" {
				skipped++
				continue
			}
			if qualitySafe(p, report.Baseline) && qualityScore(p) < qualityScore(best) {
				best = p
			}
		}
	}
	if best.Value != report.Best.Value || skipped != 1 {
		t.Fatalf("replay differs: best=%d skip=%d", best.Value, skipped)
	}
	var feedback struct {
		Gaps []map[string]any `json:"research_gaps"`
	}
	read("feedback.json", &feedback)
	tasks := artisticResearchStrategy(feedback.Gaps)
	if len(tasks) != 4 || tasks[0].GapCount != 6 {
		t.Fatalf("bad real feedback %+v", tasks)
	}
	t.Logf("previous probes=%d, screened probes=%d, omitted=%d, same best=%d score=%d; %d gaps -> %d tasks", 2+2*len(report.Candidates), 2+2*len(report.Candidates)-skipped, skipped, best.Value, qualityScore(best), len(feedback.Gaps), len(tasks))
	if p := os.Getenv("AF_STRATEGY_REPORT"); p != "" {
		b, _ := json.MarshalIndent(map[string]any{"tasks": tasks, "previous_probes": 2 + 2*len(report.Candidates), "replayed_probes": 2 + 2*len(report.Candidates) - skipped, "skipped": skipped, "winner": best.Value, "score": qualityScore(best), "mode": "historical receipt replay, not actual rerender", "promotion_allowed": false}, "", "  ")
		if e := os.WriteFile(p, b, 0600); e != nil {
			t.Fatal(e)
		}
	}
}
