package frameproof

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/liangyt123/agentfactory/internal/strictyaml"
	"math"
	"path/filepath"
	"strings"
)

type filmContract struct {
	Scope     string     `json:"scope"`
	Reference string     `json:"reference_sha256"`
	StartPTS  *int64     `json:"start_pts"`
	TimeBase  string     `json:"time_base"`
	Beats     []filmBeat `json:"beats"`
}
type filmBeat struct {
	ID         string       `json:"id"`
	Chapter    string       `json:"chapter"`
	Role       string       `json:"role"`
	Purpose    string       `json:"purpose"`
	Family     string       `json:"shared_family"`
	Start      int          `json:"enter_frame"`
	End        int          `json:"release_frame"`
	Evidence   filmEvidence `json:"reference_witness"`
	Obligation string       `json:"visual_obligation,omitempty"`
	Presenter  string       `json:"presenter_only_reason,omitempty"`
	Checks     []filmCheck  `json:"checks,omitempty"`
}

// The first enter frame must be explicit, not an omitted value defaulting to zero.
func (b *filmBeat) UnmarshalJSON(raw []byte) error {
	type alias filmBeat
	item := struct {
		*alias
		Enter *int `json:"enter_frame"`
	}{alias: (*alias)(b)}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if e := d.Decode(&item); e != nil {
		return e
	}
	if item.Enter == nil {
		return errors.New("film beat requires explicit enter_frame")
	}
	b.Start = *item.Enter
	return nil
}

type filmEvidence struct {
	Start int    `json:"start_frame"`
	End   int    `json:"end_exclusive"`
	SHA   string `json:"evidence_sha256"`
}
type observedFilmBasis struct {
	Schema string `json:"schema"`
	Source string `json:"reference_sha256"`
	Role   string `json:"role"`
	Family string `json:"shared_family"`
	Start  int    `json:"start_frame"`
	End    int    `json:"end_exclusive"`
	Method string `json:"evidence_kind"`
	Note   string `json:"observation"`
}
type filmCheck struct {
	Kind string `json:"kind"`
	Case string `json:"case"`
}
type filmDefect struct {
	Rule    string `json:"rule"`
	Case    string `json:"case"`
	Beat    string `json:"beat"`
	Start   int    `json:"start_frame"`
	End     int    `json:"end_exclusive"`
	StartMS int64  `json:"start_ms_floor"`
	EndMS   int64  `json:"end_ms_ceil"`
}
type filmBeatResult struct {
	ID         string `json:"id"`
	Chapter    string `json:"chapter"`
	Role       string `json:"role"`
	Family     string `json:"shared_family"`
	Start      int    `json:"enter_frame"`
	End        int    `json:"release_frame"`
	CheckCount int    `json:"technical_checks"`
	Passed     bool   `json:"technical_checks_passed"`
}
type filmReport struct {
	Scope      string           `json:"scope"`
	Reference  string           `json:"reference_sha256"`
	PTS        int64            `json:"start_pts"`
	TimeBase   string           `json:"time_base"`
	Comparison string           `json:"comparison"`
	Beats      []filmBeatResult `json:"beats"`
	Dirty      []filmDefect     `json:"dirty_intervals"`
	Publish    bool             `json:"publish"`
}

func (f *filmContract) bind(s suite, dir string) error {
	if f.Scope != "whole_film" && f.Scope != "case_replay" || !valid(f.Reference) || f.StartPTS == nil || *f.StartPTS < 0 || *f.StartPTS > 1<<50 || len(f.TimeBase) > 24 || !strings.Contains(f.TimeBase, "/") || len(f.Beats) < 1 || len(f.Beats) > 256 {
		return errors.New("invalid film style contract")
	}
	full := f.Scope == "whole_film"
	chapters := map[string]int{"early": 0, "middle": 1, "late": 2}
	beatIDs := map[string]bool{}
	roles := map[string]string{}
	conditions := map[string]condition{}
	assigned := map[string]bool{}
	checkedEvidence := map[string]observedFilmBasis{}
	for _, c := range s.Cases {
		conditions[c.ID] = c
	}
	last, chapter := 0, -1
	for _, b := range f.Beats {
		fail := func(rule string) error { return fmt.Errorf("%s: beat %q [%d,%d) at 30fps", rule, b.ID, b.Start, b.End) }
		if b.ID == "" || len(b.ID) > 96 || beatIDs[b.ID] || b.Start < last || b.End <= b.Start || b.End > s.Frames || full && b.Start != last {
			return fail("film_coverage_gap_overlap_or_duplicate")
		}
		beatIDs[b.ID] = true
		j, ok := chapters[b.Chapter]
		if !ok || j < chapter || full && j > chapter+1 {
			return fail("film_chapter_order")
		}
		last, chapter = b.End, j
		if strings.TrimSpace(b.Purpose) == "" || len(b.Purpose) > 1024 || strings.TrimSpace(b.Family) == "" || len(b.Family) > 96 {
			return fail("film_missing_sentence_purpose_or_family")
		}
		switch b.Role {
		case "setup", "claim", "parallel", "causal", "exclusion_reveal", "evidence", "question", "pivot", "presenter_return", "viewer_stakes", "release":
		default:
			return fail("film_unknown_sentence_role")
		}
		if b.Evidence.Start < 0 || b.Evidence.End <= b.Evidence.Start || b.Evidence.End > 1<<30 || !valid(b.Evidence.SHA) {
			return fail("film_reference_witness_missing")
		}
		v, ok := checkedEvidence[b.Evidence.SHA]
		if !ok {
			raw, e := read(filepath.Join(dir, b.Evidence.SHA+".yaml"), 16<<10)
			if e != nil || digest(raw) != b.Evidence.SHA || strictyaml.Decode(raw, 16<<10, &v) != nil {
				return fail("film_reference_witness_changed")
			}
			checkedEvidence[b.Evidence.SHA] = v
		}
		kind := "paired_regression"
		if full {
			kind = "original_template_observation"
		}
		if v.Schema != "agentfactory.film-witness/v1" || v.Source != f.Reference || v.Role != b.Role || v.Family != b.Family || v.Start != b.Evidence.Start || v.End != b.Evidence.End || v.Method != kind || strings.TrimSpace(v.Note) == "" {
			return fail("film_reference_witness_unbound")
		}
		isVisual := strings.TrimSpace(b.Obligation) != ""
		isPresenter := strings.TrimSpace(b.Presenter) != ""
		if isVisual == isPresenter || len(b.Obligation) > 1024 || len(b.Presenter) > 1024 {
			return fail("film_requires_visual_obligation_or_presenter_reason")
		}
		signature := fmt.Sprintf("%s:%t", b.Family, isVisual)
		if prior, ok := roles[b.Role]; ok && prior != signature {
			return fail("film_same_role_style_drift")
		}
		roles[b.Role] = signature
		counts := map[string]int{}
		priorReveal := b.Start
		for _, z := range b.Checks {
			c, ok := conditions[z.Case]
			if !ok || assigned[z.Case] || c.Start < b.Start || c.End > b.End {
				return fail("film_invalid_or_reused_frame_check")
			}
			assigned[z.Case] = true
			counts[z.Kind]++
			switch z.Kind {
			case "reveal":
				if !isVisual || c.Check != "visible" || c.Start < priorReveal {
					return fail("film_invalid_reveal_order")
				}
				priorReveal = c.End
			case "shared_scene":
				if !isVisual || c.Check != "visible" || c.Start != b.Start || c.End != b.End || c.MinFrames != c.End-c.Start {
					return fail("film_shared_scene_must_cover_beat")
				}
			case "crown_visible", "crown_clear", "gesture_absent":
				if b.Role != "presenter_return" || c.Start != b.Start || c.End != b.End {
					return fail("film_return_guard_must_cover_return")
				}
				if (z.Kind == "crown_visible" && (c.Check != "visible" || c.MinFrames != c.End-c.Start)) || (z.Kind != "crown_visible" && c.Check != "absent") {
					return fail("film_invalid_presenter_return_guard")
				}
			default:
				return fail("film_unknown_frame_check")
			}
		}
		if isVisual && counts["reveal"] == 0 {
			return fail("film_visual_obligation_unchecked")
		}
		if (b.Role == "parallel" || b.Role == "causal" || b.Role == "exclusion_reveal") && (!isVisual || counts["reveal"] < 2 || counts["shared_scene"] != 1) {
			return fail("film_relationship_requires_ordered_evidence_in_shared_scene")
		}
		if b.Role == "presenter_return" && (!isPresenter || counts["crown_visible"] != 1 || counts["crown_clear"] != 1 || counts["gesture_absent"] != 1) {
			return fail("film_presenter_return_requires_crown_and_gesture_guards")
		}
	}
	if full && (last != s.Frames || chapter != 2) {
		return fmt.Errorf("film_coverage_incomplete [%d,%d): early, middle and late are required", last, s.Frames)
	}
	if len(assigned) != len(s.Cases) {
		return errors.New("film frame checks must each belong to one beat")
	}
	return nil
}

func (f *filmContract) summarize(r Report, pts, scaleNum, scaleDen int64, failedWindows map[string][]frameRange) *filmReport {
	report := &filmReport{Scope: f.Scope, Reference: f.Reference, PTS: pts, TimeBase: f.TimeBase, Comparison: "technical evidence only; no semantic inference, aesthetic approval or publication", Dirty: []filmDefect{}}
	lookup := map[string]Observation{}
	for _, c := range r.Cases {
		lookup[c.ID] = c
	}
	// Round display timestamps outward; the decoded frame ranges are exact.
	originMS := float64(pts) * float64(scaleNum) * 1000 / float64(scaleDen)
	for _, b := range f.Beats {
		row := filmBeatResult{b.ID, b.Chapter, b.Role, b.Family, b.Start, b.End, len(b.Checks), true}
		for _, z := range b.Checks {
			c := lookup[z.Case]
			if c.Passed {
				continue
			}
			row.Passed = false
			windows := failedWindows[c.ID]
			if len(windows) == 0 {
				windows = []frameRange{{c.Start, c.End}}
			}
			for _, w := range windows {
				a, d := originMS+float64(w.Start)*1000/30, originMS+float64(w.End)*1000/30
				report.Dirty = append(report.Dirty, filmDefect{Rule: "film_" + z.Kind, Case: z.Case, Beat: b.ID, Start: w.Start, End: w.End, StartMS: int64(math.Floor(a)), EndMS: int64(math.Ceil(d))})
			}
		}
		report.Beats = append(report.Beats, row)
	}
	return report
}

func cloneFilmReport(f *filmReport) *filmReport {
	if f == nil {
		return nil
	}
	c := *f
	c.Beats = append([]filmBeatResult(nil), f.Beats...)
	c.Dirty = append([]filmDefect{}, f.Dirty...)
	return &c
}
