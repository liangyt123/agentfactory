package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// A structural failure is not a request to tune the rejected implementation.
// Diagnostics may prioritize experiments, never approve artistic quality.
type mechanismRoute struct {
	ID           string `json:"id"`
	Hypothesis   string `json:"hypothesis"`
	Falsifier    string `json:"falsifier"`
	Test         string `json:"smallest_test"`
	Dependencies string `json:"dependencies"`
	Status       string `json:"status"`
	Cost         string `json:"cost"`
}

func mechanismFirstRoutes(tasks []artisticResearchTask) []mechanismRoute {
	for _, t := range tasks {
		if t.Mechanism != "integrated_causal_scene" || t.Action != "research_new_mechanism" {
			continue
		}
		return []mechanismRoute{
			{"layered_scene_composite", "A coherent high-detail scene plate with separately animated causal elements can explain the source utterance", "Independent review finds disconnected objects, incoherent depth or missing causal relationship", "Render a 3–5 second scene with a connected foreground/background, two separately moving elements and source-aligned presenter inset", "Authorized coherent scene plate and separable layers; existing compositing adapter", "requires_authorized_scene_assets", "low-to-medium"},
			{"integrated_3d_scene", "A complete modeled scene with connected geometry, materials and illumination can express the same causal relationship", "Representative render remains a collection of isolated diagram icons or exceeds the budget", "Render the same 3–5 second semantic beat using connected modeled geometry and independent object motion", "Scene model, materials and reviewed rendering capability; native or external", "requires_integrated_scene_capability", "medium-to-high"},
			{"generated_video_composite", "A coherent generated motion plate combined with controlled overlays can meet the visual target", "Temporal inconsistencies, inaccurate mechanism or unreadable overlays survive independent review", "Generate the same 3–5 second scene and compare against the source-bound reference with identical overlay constraints", "Optional approved video generation provider and source-bound prompts", "requires_configured_provider", "high"},
		}
	}
	return nil
}

type mechanismProgress struct{ Stalled int }

func (p *mechanismProgress) Observe(before, after int) bool {
	// 5% diagnostic gain is a screening threshold, not an artistic gain.
	if before > 0 && after < before && (before-after)*100 >= before*5 {
		p.Stalled = 0
	} else {
		p.Stalled++
	}
	return p.Stalled >= 2
}

type motionMechanismReceipt struct {
	Schema              string `json:"schema"`
	SHA                 string `json:"video_sha256"`
	Samples             int    `json:"samples"`
	Pairs               int    `json:"valid_pairs"`
	IndependentPairs    int    `json:"non_global_pairs"`
	MedianResidualMilli int    `json:"median_residual_milli"`
	Inference           string `json:"inference"`
	PromotionAllowed    *bool  `json:"promotion_allowed"`
}

// This discriminator compares local tracked motion against a single global
// affine warp. A mismatch does not identify a specific authoring tool.
func mechanismFirstStudy(ctx context.Context, art map[string]any, dir, prov, py string, parallel int, root string) (map[string]any, error) {
	gaps, ok := art["research_gaps"]
	if !ok {
		return map[string]any{"status": "waiting_for_artistic_evidence", "promotion_allowed": false}, nil
	}
	var rows []map[string]any
	if json.Unmarshal(evolutionJSON(gaps), &rows) != nil {
		return nil, errors.New("invalid research gaps")
	}
	tasks := artisticResearchStrategy(rows)
	routes := mechanismFirstRoutes(tasks)
	if len(routes) == 0 {
		return map[string]any{"status": "no_structural_scene_gap", "promotion_allowed": false}, nil
	}
	// artisticReviewGraph has independently revalidated the source, attachments
	// and response. Rebind the request and clip bytes at the point of use.
	raw, e := readDecision(filepath.Join(dir, "request.json"))
	if e != nil {
		return nil, e
	}
	if art["request_sha256"] != evolutionDigest(raw) {
		return nil, errors.New("mechanism request mismatch")
	}
	var req decisionRequest
	if e = decodeDecision(raw, &req); e != nil || len(req.Attachments) != 12 {
		return nil, errors.New("invalid mechanism evidence request")
	}
	if e = checkDecisionMedia(dir, req.Attachments); e != nil {
		return nil, e
	}
	pd, e := directorProviderDigest(prov)
	if e != nil {
		return nil, e
	}
	labels := []string{"reference-a", "candidate-a", "reference-b", "candidate-b"}
	indices := []int{2, 5, 8, 11}
	p, h := evolutionGraph(labels, func(ctx context.Context, i int) (json.RawMessage, error) {
		a := req.Attachments[indices[i]]
		if a.Type != "video/mp4" || a.Name != fmt.Sprintf("evidence-%02d.mp4", indices[i]+1) {
			return nil, errors.New("invalid mechanism clip")
		}
		if e := checkDecisionMedia(dir, []decisionAttachment{a}); e != nil {
			return nil, e
		}
		d, e := directorProviderDigest(prov)
		if e != nil || d != pd {
			return nil, errors.New("mechanism provider changed")
		}
		cmd := exec.CommandContext(ctx, py, "-I", filepath.Join(prov, "director_mechanism_first.py"))
		cmd.Stdin = bytes.NewReader(evolutionJSON(map[string]string{"path": filepath.Join(dir, a.Name), "sha256": a.SHA256}))
		cmd.Stderr = os.Stderr
		b, e := cmd.Output()
		if e != nil {
			return nil, e
		}
		var v motionMechanismReceipt
		if len(b) > directorStateLimit || json.Unmarshal(b, &v) != nil || v.Schema != "director-mechanism-motion/v1" || v.SHA != a.SHA256 || v.PromotionAllowed == nil || *v.PromotionAllowed || v.Samples < 2 || v.Samples > 120 || v.Pairs < 0 || v.Pairs >= v.Samples || v.IndependentPairs < 0 || v.IndependentPairs > v.Pairs || v.MedianResidualMilli < 0 {
			return nil, errors.New("invalid mechanism receipt")
		}
		d, e = directorProviderDigest(prov)
		if e != nil || d != pd {
			return nil, errors.New("mechanism provider changed during study")
		}
		if e = checkDecisionMedia(dir, []decisionAttachment{a}); e != nil {
			return nil, e
		}
		return b, nil
	})
	res, _, e := executeBoundProductionParallel(ctx, p, "director", productionValues{}, h, 3*time.Minute, parallel)
	if e != nil {
		return nil, e
	}
	var join struct {
		Rows []motionMechanismReceipt `json:"rows"`
	}
	if json.Unmarshal(res["evolution-join"]["report"], &join) != nil || len(join.Rows) != 4 {
		return nil, errors.New("incomplete mechanism study")
	}
	result := map[string]any{"schema": "director-mechanism-first/v1", "status": "blocked_on_new_mechanism_prototypes", "stop_reason": "structural_quality_mismatch", "rejected_route": "isolated_low_detail_world_icons", "parameter_tuning_allowed": false, "request_sha256": evolutionDigest(raw), "feedback_sha256": evolutionDigest(evolutionJSON(art)), "provider_sha256": pd, "labels": labels, "observations": join.Rows, "routes": routes, "promotion_allowed": false, "production_approved": false, "limitations": []string{"Local motion diagnostics do not identify the original authoring tool or certify artistic quality.", "Routes are competing hypotheses; no new mechanism prototype has been rendered.", "Only two same-topic scenes were reviewed."}}
	if e = experimentWriteOrMatch(filepath.Join(dir, "mechanism-first.json"), evolutionJSON(result)); e != nil {
		return nil, e
	}
	if e = recordMechanismBlock(root, dir); e != nil {
		return nil, e
	}
	return result, nil
}

func runDirectorMechanismStudy(args []string) error {
	fs := flag.NewFlagSet("director-mechanism-study", flag.ContinueOnError)
	specPath := fs.String("spec", "", "source-bound spec")
	state := fs.String("state", "", "completed candidate state")
	out := fs.String("output", "", "existing artistic evidence directory")
	provider := fs.String("provider", "", "trusted Python provider directory")
	python := fs.String("python", "", "trusted Python executable")
	parallel := fs.Int("parallel", 2, "concurrent studies 1..2")
	if e := fs.Parse(args); e != nil {
		return e
	}
	if fs.NArg() != 0 || *specPath == "" || *state == "" || *out == "" || !filepath.IsAbs(*provider) || !filepath.IsAbs(*python) || *parallel < 1 || *parallel > 2 {
		return errors.New("invalid mechanism study options")
	}
	spec, e := readDirectorState(*specPath)
	if e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	art, e := artisticReviewGraph(ctx, spec, *state, *out, 0)
	if e != nil {
		return e
	}
	r, e := mechanismFirstStudy(ctx, art, *out, *provider, *python, *parallel, directorString(spec, "workspace"))
	if e != nil {
		return e
	}
	return json.NewEncoder(os.Stdout).Encode(r)
}

// Keep a candidate-bound rejection outside the per-experiment output directory.
// Revalidation of the original evidence is mandatory; a missing/corrupt ledger
// target is not treated as permission to resume parameter search.
type mechanismBlock struct {
	VideoSHA    string `json:"video_sha256"`
	StateSHA    string `json:"state_sha256"`
	EvidenceDir string `json:"evidence_dir"`
}

func mechanismLedger(root, hash string, create bool) (string, error) {
	if !directorMonitorHash.MatchString(hash) {
		return "", errors.New("invalid mechanism ledger key")
	}
	root, e := filepath.EvalSymlinks(root)
	if e != nil || !filepath.IsAbs(root) {
		return "", errors.New("invalid mechanism ledger root")
	}
	dir := filepath.Join(root, ".agentfactory-mechanism-ledger")
	if create {
		if e = os.Mkdir(dir, 0700); e != nil && !os.IsExist(e) {
			return "", e
		}
	}
	info, e := os.Lstat(dir)
	if e != nil {
		return "", e
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("invalid mechanism ledger directory")
	}
	return filepath.Join(dir, hash+".json"), nil
}
func recordMechanismBlock(root, dir string) error {
	root, e := filepath.EvalSymlinks(root)
	if e != nil {
		return e
	}
	dir, e = filepath.EvalSymlinks(dir)
	if e != nil || !directorContained(root, dir) {
		return errors.New("mechanism evidence outside workspace")
	}
	raw, e := readDecision(filepath.Join(dir, "binding.json"))
	if e != nil {
		return e
	}
	var b artisticBinding
	if decodeDecision(raw, &b) != nil || !directorMonitorHash.MatchString(b.StateSHA) {
		return errors.New("invalid structural block binding")
	}
	path, e := mechanismLedger(root, b.VideoSHA, true)
	if e != nil {
		return e
	}
	return experimentWriteOrMatch(path, evolutionJSON(mechanismBlock{b.VideoSHA, b.StateSHA, dir}))
}
func priorMechanismBlock(ctx context.Context, spec map[string]json.RawMessage, root, state string) (map[string]any, error) {
	s, e := readDirectorState(state)
	if e != nil {
		return nil, e
	}
	video := directorString(s, "video_sha256")
	path, e := mechanismLedger(root, video, false)
	if os.IsNotExist(e) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	raw, e := readDecision(path)
	if os.IsNotExist(e) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	var b mechanismBlock
	if decodeDecision(raw, &b) != nil || b.VideoSHA != video || !directorContained(root, b.EvidenceDir) {
		return nil, errors.New("invalid structural rejection ledger")
	}
	sb, e := os.ReadFile(state)
	if e != nil || evolutionDigest(sb) != b.StateSHA {
		return nil, errors.New("candidate has unresolved structural rejection; state binding changed")
	}
	art, e := artisticReviewGraph(ctx, spec, state, b.EvidenceDir, 0)
	if e != nil {
		return nil, e
	}
	var gaps []map[string]any
	if json.Unmarshal(evolutionJSON(art["research_gaps"]), &gaps) != nil || len(mechanismFirstRoutes(artisticResearchStrategy(gaps))) == 0 {
		return nil, errors.New("structural rejection evidence missing or changed")
	}
	return map[string]any{"schema": "director-mechanism-first-block/v1", "status": "blocked_on_new_mechanism_prototypes", "stop_reason": "prior_structural_quality_mismatch", "video_sha256": video, "evidence_dir": b.EvidenceDir, "parameter_tuning_allowed": false, "promotion_allowed": false, "production_approved": false}, nil
}
