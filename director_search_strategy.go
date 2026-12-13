package main

import "sort"

// A candidate is screened only by conditions already necessary for final
// acceptance. No incomplete pair is ever eligible for selection.
type qualityScreenReceipt struct {
	Value      int          `json:"value"`
	Regression qualityProbe `json:"regression"`
	Reason     string       `json:"reason"`
}

func qualityScreen(p, baseline qualityProbe, incumbentScore int) string {
	if !p.Passed || !baseline.Passed {
		return "hard_gate"
	}
	if p.Errors.Tone > baseline.Errors.Tone || p.Errors.Edge > baseline.Errors.Edge || p.Motion > baseline.Motion+20 {
		return "regression_gate"
	}
	// All other errors are nonnegative, so even a perfect fit cannot win.
	if p.Errors.Tone+p.Errors.Edge >= incumbentScore {
		return "cannot_beat_incumbent"
	}
	return ""
}

type artisticResearchTask struct {
	Mechanism  string   `json:"mechanism"`
	Action     string   `json:"action"`
	Shots      []string `json:"shots"`
	Categories []string `json:"categories"`
	GapCount   int      `json:"gap_count"`
	Priority   int      `json:"priority"`
	Gate       string   `json:"gate"`
}

// Coalesce correlated symptoms; uncertainty triggers evidence collection, not
// speculative rendering. Tasks are recommendations, not executable recipes.
func artisticResearchStrategy(gaps []map[string]any) []artisticResearchTask {
	type bucket struct {
		task              artisticResearchTask
		shots, categories map[string]bool
	}
	groups := map[string]*bucket{}
	for _, gap := range gaps {
		cat, _ := gap["category"].(string)
		shot, _ := gap["shot"].(string)
		verdict, _ := gap["verdict"].(string)
		if cat == "" || shot == "" || (verdict != "repair" && verdict != "uncertain") {
			continue
		}
		mechanism, action, gate, priority := cat, "research_new_mechanism", "local_visual_comparison_and_existing_hard_gates", 3
		if verdict == "uncertain" {
			mechanism = "evidence:" + cat
			action = "collect_missing_evidence"
			gate = "independent_evidence_review"
			priority = 2
		} else {
			switch cat {
			case "spatial_composition", "semantic_visual_metaphor", "material_lighting_style":
				mechanism = "integrated_causal_scene"
				priority = 1
				gate = "compare_causal_readability_and_composition_before_full_render"
			case "typography_legibility":
				priority = 0
				gate = "encoded_subtitle_legibility"
			}
		}
		b := groups[mechanism]
		if b == nil {
			b = &bucket{task: artisticResearchTask{Mechanism: mechanism, Action: action, Priority: priority, Gate: gate}, shots: map[string]bool{}, categories: map[string]bool{}}
			groups[mechanism] = b
		}
		b.shots[shot] = true
		b.categories[cat] = true
		b.task.GapCount++
	}
	var tasks []artisticResearchTask
	for _, b := range groups {
		for shot := range b.shots {
			b.task.Shots = append(b.task.Shots, shot)
		}
		for cat := range b.categories {
			b.task.Categories = append(b.task.Categories, cat)
		}
		sort.Strings(b.task.Shots)
		sort.Strings(b.task.Categories)
		tasks = append(tasks, b.task)
	}
	sort.Slice(tasks, func(i, j int) bool {
		a, b := tasks[i], tasks[j]
		if a.Priority != b.Priority {
			return a.Priority < b.Priority
		}
		if a.GapCount != b.GapCount {
			return a.GapCount > b.GapCount
		}
		return a.Mechanism < b.Mechanism
	})
	return tasks
}
