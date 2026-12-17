package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// A research request is not a verified finding, an approved experiment suite,
// or permission to mutate the production catalog. All requests are scoped to
// one assessment and can be replayed without executing model-supplied code.
type directorGap struct {
	ID               string   `json:"id"`
	Kind             string   `json:"kind"`
	Sample           int      `json:"sample"`
	Frame            *int     `json:"frame,omitempty"`
	Hypotheses       []string `json:"hypotheses"`
	RequiredEvidence []string `json:"required_evidence"`
	Status           string   `json:"status"`
}
type directorGapAssessment struct {
	Schema   string `json:"schema"`
	VideoSHA string `json:"video_sha256"`
	PlanSHA  string `json:"plan_sha256"`
	Failures []struct {
		Kind  string `json:"kind"`
		ID    int    `json:"id"`
		Frame *int   `json:"frame"`
	} `json:"failures"`
	Unknowns         []string `json:"unknowns"`
	Shots            int      `json:"sampled_shots"`
	Captions         int      `json:"sampled_captions"`
	PromotionAllowed *bool    `json:"promotion_allowed"`
}

func directorGapHash(ctx context.Context, root, path, expected string) (string, error) {
	p, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	if !directorContained(root, p) || !directorMonitorHash.MatchString(expected) {
		return "", errors.New("invalid research evidence path or hash")
	}
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("non-regular evidence")
	}
	h := sha256.New()
	b := make([]byte, 128<<10)
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n, e := f.Read(b)
		if n > 0 {
			h.Write(b[:n])
		}
		if e == io.EOF {
			break
		}
		if e != nil {
			return "", e
		}
	}
	got := hex.EncodeToString(h.Sum(nil))
	if got != expected {
		return "", errors.New("research evidence hash mismatch")
	}
	return p, nil
}
func directorGapRequests(a directorGapAssessment, assessmentSHA string) ([]directorGap, error) {
	if a.Schema != "director-auto-assessment/v1" || a.PromotionAllowed == nil || *a.PromotionAllowed || a.Failures == nil || a.Unknowns == nil || a.Shots < 1 || a.Captions < 1 || len(a.Failures) > 8192 || len(a.Unknowns) > 16 {
		return nil, errors.New("invalid gap assessment")
	}
	gaps := []directorGap{}
	seen := map[string]bool{}
	add := func(kind string, id int, frame *int, h, e []string, status string) error {
		key := fmt.Sprintf("%s:%d", kind, id)
		if seen[key] {
			return errors.New("duplicate gap")
		}
		seen[key] = true
		sum := sha256.Sum256([]byte(assessmentSHA + ":" + key))
		gaps = append(gaps, directorGap{hex.EncodeToString(sum[:]), kind, id, frame, h, e, status})
		return nil
	}
	for _, f := range a.Failures {
		if f.Frame != nil && *f.Frame < 0 {
			return nil, errors.New("invalid frame")
		}
		var h, e []string
		status := "experiment_required"
		switch f.Kind {
		case "shots":
			if f.ID < 1 || f.ID > a.Shots || f.Frame == nil {
				return nil, errors.New("invalid shot sample")
			}
			h = []string{"insufficient_source_features", "crop_or_occlusion", "asset_mismatch"}
			e = []string{"source_and_decoded_frame_feature_counts", "controlled_compositor_ablation", "independent_visual_review"}
		case "captions":
			if f.ID < 1 || f.ID > a.Captions || f.Frame == nil {
				return nil, errors.New("invalid caption sample")
			}
			h = []string{"glyph_contrast", "font_or_layout_mismatch", "occlusion"}
			e = []string{"decoded_caption_region", "font_and_layout_ablation", "independent_transcript_review"}
		case "transition_caption":
			if f.ID < 1 || f.ID > a.Shots || f.Frame == nil {
				return nil, errors.New("invalid transition caption sample")
			}
			h = []string{"transition_layer_order", "glyph_contrast", "occlusion"}
			e = []string{"all_transition_frames", "caption_layer_order_ablation", "independent_transcript_review"}
		case "editorial_card":
			if f.ID < 1 || f.ID > a.Shots || f.Frame == nil {
				return nil, errors.New("invalid card timing sample")
			}
			h = []string{"premature_reveal", "insufficient_card_contrast", "render_timing_mismatch"}
			e = []string{"decoded_row_before_after", "source_cue_binding", "independent_transcript_review"}
		case "scene_program":
			if f.ID < 1 || f.ID > a.Shots {
				return nil, errors.New("invalid program sample")
			}
			h = []string{"object_trajectory", "object_identity_or_detector"}
			e = []string{"decoded_object_tracks", "negative_control", "independent_material"}
		case "spatial_layer":
			if f.ID != 0 {
				return nil, errors.New("invalid spatial sample")
			}
			h = []string{"layer_transform", "mask_or_occlusion", "detector_ambiguity"}
			e = []string{"decoded_layer_tracks", "occlusion_ablation", "independent_material"}
		default:
			return nil, errors.New("unregistered defect kind")
		}
		if err := add(f.Kind, f.ID, f.Frame, h, e, status); err != nil {
			return nil, err
		}
	}
	for _, u := range a.Unknowns {
		var kind string
		var h, e []string
		switch u {
		case "caption semantic approval":
			kind = "caption_semantics"
			h = []string{"asr_error", "semantic_correction_error"}
			e = []string{"source_bound_transcript_review"}
		case "full template re-decode":
			kind = "template_mechanism"
			h = []string{"independent_cut", "continuous_effect", "layered_transition"}
			e = []string{"original_reference_contiguous_frames", "mechanism_competition"}
		case "independent theme transfer":
			kind = "theme_transfer"
			h = []string{"generalizable_skill", "topic_specific_fit"}
			e = []string{"independent_real_theme_development_and_holdout"}
		case "editorial quality":
			kind = "editorial_quality"
			h = []string{"semantic_scene_selection", "rhythm_or_composition_mismatch"}
			e = []string{"independent_editorial_review", "reference_bound_comparison"}
		default:
			return nil, errors.New("unregistered quality unknown")
		}
		if err := add(kind, 0, nil, h, e, "awaiting_independent_evidence"); err != nil {
			return nil, err
		}
	}
	return gaps, nil
}

func directorResearchGapStage(ctx context.Context, stage string, raw json.RawMessage) (json.RawMessage, error) {
	var s map[string]json.RawMessage
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, err
	}
	var round, stageRound int
	if json.Unmarshal(s["round"], &round) != nil {
		return nil, errors.New("missing round")
	}
	if _, err := fmt.Sscanf(stage, "auto-gaps-%d", &stageRound); err != nil {
		return nil, err
	}
	if stageRound > round {
		if status := directorString(s, "status"); status != "auto_blocked" && status != "auto_candidate_review_pending" {
			return nil, errors.New("future research round before terminal state")
		}
		return raw, nil
	} // bounded terminal no-op
	if stageRound != round {
		return nil, errors.New("unexpected research round")
	}
	switch directorString(s, "status") {
	case "auto_repair_pending", "auto_blocked", "auto_candidate_review_pending":
	default:
		return nil, errors.New("research requires completed assessment")
	}
	root, err := filepath.EvalSymlinks(directorString(s, "workspace"))
	if err != nil {
		return nil, err
	}
	out, err := filepath.EvalSymlinks(directorString(s, "output"))
	if err != nil || !directorContained(root, out) {
		return nil, errors.New("invalid research output")
	}
	bindings := map[string]string{}
	var assessmentPath string
	var auditPath string
	for _, key := range []string{"assessment", "video", "plan", "audit", "technical", "reference_scan"} {
		expected := directorString(s, key+"_sha256")
		if key == "reference_scan" {
			var hashes map[string]string
			if json.Unmarshal(s["input_hashes"], &hashes) != nil {
				return nil, errors.New("missing input hashes")
			}
			expected = hashes[key]
		}
		p, e := directorGapHash(ctx, root, directorString(s, key), expected)
		if e != nil {
			return nil, fmt.Errorf("%s: %w", key, e)
		}
		bindings[key] = expected
		if key == "assessment" {
			assessmentPath = p
		}
		if key == "audit" {
			auditPath = p
		}
	}
	var a directorGapAssessment
	// Assessment is bounded separately from the DAG state; read then re-hash the exact bytes.
	f, err := os.Open(assessmentPath)
	if err != nil {
		return nil, err
	}
	buf, err := io.ReadAll(io.LimitReader(f, 1<<20+1))
	f.Close()
	if err != nil || len(buf) > 1<<20 {
		return nil, errors.New("invalid assessment size")
	}
	sum := sha256.Sum256(buf)
	if hex.EncodeToString(sum[:]) != bindings["assessment"] {
		return nil, errors.New("assessment changed")
	}
	if err = json.Unmarshal(buf, &a); err != nil {
		return nil, err
	}
	if a.VideoSHA != bindings["video"] || a.PlanSHA != bindings["plan"] {
		return nil, errors.New("assessment identity mismatch")
	}
	gaps, err := directorGapRequests(a, bindings["assessment"])
	if err != nil {
		return nil, err
	}
	observations, err := directorGapObservations(auditPath, bindings, a)
	if err != nil {
		return nil, err
	}
	report := map[string]any{"observations": observations, "schema": "director-rea-research-requests/v1", "round": round, "evidence": bindings, "requests": gaps, "production_approved": false, "promotion_allowed": false, "approved_suite_created": false, "limitations": []string{"Requests are competing hypotheses, not reconstructed mechanisms.", "Independent evidence is required before skill qualification; no synthetic fixtures are substituted for real-media holdout."}}
	p := filepath.Join(out, stage+"-requests.json")
	encoded, err := json.Marshal(report)
	if err != nil {
		return nil, err
	}
	// Immutable output with idempotent exact-content replay.
	if prior, err := os.ReadFile(p); err == nil {
		if string(prior) != string(encoded) {
			return nil, errors.New("research receipt conflicts with replay")
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	} else if err = directorGapWrite(p, encoded); err != nil {
		return nil, err
	}
	digest := sha256.Sum256(encoded)
	directorSet(s, "research_requests", p)
	directorSet(s, "research_requests_sha256", hex.EncodeToString(digest[:]))
	directorSet(s, "research_request_count", len(gaps))
	return json.Marshal(s)
}

// The observed technical failure is measured, not an inferred root cause.
func directorGapObservations(path string, bindings map[string]string, a directorGapAssessment) ([]map[string]any, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 4<<20+1))
	if err != nil || len(b) > 4<<20 {
		return nil, errors.New("invalid audit size")
	}
	h := sha256.Sum256(b)
	if hex.EncodeToString(h[:]) != bindings["audit"] {
		return nil, errors.New("audit changed")
	}
	var audit struct {
		Schema   string `json:"schema"`
		VideoSHA string `json:"video_sha256"`
		PlanSHA  string `json:"plan_sha256"`
		Shots    []struct {
			ID      int    `json:"shot"`
			Frame   int    `json:"frame"`
			Inliers int    `json:"inliers"`
			Matches int    `json:"matches"`
			Status  string `json:"status"`
		} `json:"shots"`
		Captions []struct {
			ID       int     `json:"cue"`
			Frame    int     `json:"frame"`
			Coverage float64 `json:"white_pixel_coverage"`
			Status   string  `json:"status"`
		} `json:"captions"`
		TransitionCaptions []struct {
			Shot    int `json:"shot"`
			Samples []struct {
				Frame    int     `json:"frame"`
				Cue      int     `json:"cue"`
				Coverage float64 `json:"white_pixel_coverage"`
			} `json:"samples"`
		} `json:"transition_captions"`
	}
	if err = json.Unmarshal(b, &audit); err != nil {
		return nil, err
	}
	if audit.Schema != "agentfactory.experimental.actual-frame-audit/v1" || audit.VideoSHA != a.VideoSHA || audit.PlanSHA != a.PlanSHA || len(audit.Shots) != a.Shots || len(audit.Captions) != a.Captions || audit.TransitionCaptions == nil {
		return nil, errors.New("audit scope mismatch")
	}
	out := []map[string]any{}
	seen := map[string]bool{}
	for _, r := range audit.Shots {
		key := fmt.Sprintf("shots:%d", r.ID)
		if seen[key] || r.ID < 1 || r.ID > a.Shots || r.Frame < 0 || r.Inliers < 0 || r.Matches < r.Inliers || (r.Inliers < 8) != (r.Status == "review_required") {
			return nil, errors.New("invalid shot observation")
		}
		seen[key] = true
		if r.Inliers < 8 {
			out = append(out, map[string]any{"kind": "shots", "id": r.ID, "frame": r.Frame, "inliers": r.Inliers, "matches": r.Matches, "minimum_inliers": 8})
		}
	}
	for _, r := range audit.Captions {
		key := fmt.Sprintf("captions:%d", r.ID)
		if seen[key] || r.ID < 1 || r.ID > a.Captions || r.Frame < 0 || r.Coverage < 0 || r.Coverage > 1 || (r.Coverage < .85) != (r.Status == "review_required") {
			return nil, errors.New("invalid caption observation")
		}
		seen[key] = true
		if r.Coverage < .85 {
			out = append(out, map[string]any{"kind": "captions", "id": r.ID, "frame": r.Frame, "coverage": r.Coverage, "minimum_coverage": .85})
		}
	}
	for _, r := range audit.TransitionCaptions {
		key := fmt.Sprintf("transition_caption:%d", r.Shot)
		if seen[key] || r.Shot < 1 || r.Shot > a.Shots || len(r.Samples) < 1 || len(r.Samples) > 9 {
			return nil, errors.New("invalid transition observation")
		}
		seen[key] = true
		worst, frame, cue, previous := 1.0, -1, 0, -1
		for _, v := range r.Samples {
			if v.Frame <= previous || v.Cue < 1 || v.Cue > a.Captions || v.Coverage < 0 || v.Coverage > 1 {
				return nil, errors.New("invalid transition frame observation")
			}
			previous = v.Frame
			if v.Coverage < worst {
				worst, frame, cue = v.Coverage, v.Frame, v.Cue
			}
		}
		if worst < .85 {
			out = append(out, map[string]any{"kind": "transition_caption", "id": r.Shot, "frame": frame, "cue": cue, "coverage": worst, "minimum_coverage": .85})
		}
	}

	want := map[string]int{}
	for _, r := range a.Failures {
		if r.Kind == "shots" || r.Kind == "captions" || r.Kind == "transition_caption" {
			want[fmt.Sprintf("%s:%d", r.Kind, r.ID)] = *r.Frame
		}
	}
	if len(want) != len(out) {
		return nil, errors.New("assessment disagrees with audit")
	}
	for _, r := range out {
		f, ok := want[fmt.Sprintf("%s:%d", r["kind"], r["id"])]
		if !ok || f != r["frame"].(int) {
			return nil, errors.New("failure frame mismatch")
		}
	}
	return out, nil
}

func directorGapWrite(path string, b []byte) error {
	if len(b) > 8<<20 {
		return errors.New("research receipt too large")
	}
	d := filepath.Dir(path)
	f, err := os.CreateTemp(d, ".research-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = os.Link(f.Name(), path); err != nil {
		return err
	}
	dir, err := os.Open(d)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
