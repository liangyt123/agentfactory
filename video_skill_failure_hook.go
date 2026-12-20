package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/liangyt123/agentfactory/finevisual"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const videoSkillFailureFile = "skillopt-required.json"

type videoSkillFailure struct {
	Schema string                  `json:"schema"`
	Source string                  `json:"source_sha256"`
	Rule   artifact.Ref            `json:"resolved_template_rule"`
	Skill  string                  `json:"baseline_skill_sha256"`
	Stage  string                  `json:"stage"`
	Cases  []videoSkillFailureCase `json:"cases"`
}

type videoSkillFailureCase struct {
	Phase       string `json:"phase"`
	Observation string `json:"observation"`
	EvidenceSHA string `json:"evidence_sha256"`
	InputSHA    string `json:"input_sha256"`
}

func videoSkillFailureHook(root string, run *localVideoRun, baseline string, failure error) error {
	if failure == nil || run.TemplateRule == nil {
		return nil
	}
	switch run.Stage {
	case "template_scene_planning", "template_finecut_cycle", "independent_verification", "template_quality_review":
	default:
		return nil
	}
	var route *boundNativeRouteFailure
	var cases []videoSkillFailureCase
	routeObservation := errors.As(failure, &route)
	if routeObservation {
		if run.Stage != "template_finecut_cycle" || route.rule != *run.TemplateRule || route.plan.Validate() != nil ||
			!route.evidence.IsVisualRejection() {
			return errors.New("native route rejection does not bind the current render and template")
		}
		raw, err := json.MarshalIndent(route.evidence, "", "  ")
		if err != nil {
			return err
		}
		cases = []videoSkillFailureCase{{Phase: "rendered-quality", Observation: route.evidence.Defect.Code, EvidenceSHA: digest(append(raw, '\n')), InputSHA: route.plan.SHA256}}
	} else {
		var err error
		cases, err = videoSkillFailureCases(root, run.Stage)
		if err != nil || len(cases) == 0 {
			return err
		}
	}
	record := videoSkillFailure{
		Schema: "agentfactory.video-skill-failure/v1", Source: run.SourceSHA256,
		Rule: *run.TemplateRule, Skill: digest([]byte(baseline)), Stage: run.Stage, Cases: cases,
	}
	path := filepath.Join(root, videoSkillFailureFile)
	if err := writeDecision(path, record); errors.Is(err, os.ErrExist) {
		var prior videoSkillFailure
		raw, readErr := readDecision(path)
		if readErr != nil || decodeDecision(raw, &prior) != nil || !sameVideoSkillFailure(prior, record) {
			return errors.New("existing Skill optimization request does not match this failure")
		}
	} else if err != nil {
		return err
	}
	if routeObservation {
		// Evidence for the existing SkillOpt reader, not a dispatch or
		// an invitation to replace a skill in this running order.
		run.SkillFeedbackStatus = "rendered_visual_observed"
	} else {
		run.SkillFeedbackStatus = "optimization_pending"
	}
	return nil
}

func sameVideoSkillFailure(a, b videoSkillFailure) bool {
	if a.Source != b.Source || a.Rule != b.Rule || a.Skill != b.Skill || a.Schema != b.Schema || a.Stage != b.Stage || len(a.Cases) != len(b.Cases) {
		return false
	}
	for i := range a.Cases {
		if a.Cases[i] != b.Cases[i] {
			return false
		}
	}
	return true
}

func videoSkillFailureCases(root, stage string) ([]videoSkillFailureCase, error) {
	if stage == "template_scene_planning" {
		dir := filepath.Join(root, "decisions")
		items, err := os.ReadDir(dir)
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if len(items) > 4096 {
			return nil, errors.New("Skill optimization scan exceeded decision budget")
		}
		var out []videoSkillFailureCase
		for _, item := range items {
			_, purpose, _ := strings.Cut(item.Name(), "-")
			if !item.IsDir() || !skillFailurePurpose(purpose) {
				continue
			}
			base := filepath.Join(dir, item.Name())
			receipt, err := readDecision(filepath.Join(base, "rejected.json"))
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, err
			}
			entry, err := bindVideoSkillRejection(base, purpose, receipt)
			if err != nil {
				return nil, err
			}
			out = append(out, entry)
		}
		return out, nil
	}
	items, err := filepath.Glob(filepath.Join(root, "candidate-*.json"))
	if err != nil || len(items) > 8 {
		return nil, errors.New("invalid Skill optimization candidate search")
	}
	var out []videoSkillFailureCase
	for _, file := range items {
		entry, err := objectiveVideoSkillFailure(file)
		if err != nil {
			return nil, err
		}
		if entry.Observation != "" {
			out = append(out, entry)
		}
		editorial, err := editorialVideoSkillFailures(file)
		if err != nil {
			return nil, err
		}
		out = append(out, editorial...)
	}
	return out, nil
}

func skillFailurePurpose(purpose string) bool {
	switch purpose {
	case "film-coverage-planning", "paragraph-visual-plan", "director-project-yaml", "editorial-diagram-author", "editorial-diagram-review", "scene-planning":
		return true
	}
	return false
}

func bindVideoSkillRejection(base, purpose string, receipt []byte) (videoSkillFailureCase, error) {
	var r struct {
		Request  string `json:"request_sha256"`
		Response string `json:"response_sha256"`
		Reviewer string `json:"reviewer"`
		Feedback string `json:"validation_feedback"`
	}
	if err := decodeDecision(receipt, &r); err != nil || r.Feedback == "" || !canonicalEditorialHash(r.Request) || !canonicalEditorialHash(r.Response) {
		return videoSkillFailureCase{}, errors.New("invalid rejected decision for Skill optimization")
	}
	request, rqErr := readDecision(filepath.Join(base, "request.json"))
	response, rsErr := readDecision(filepath.Join(base, "response.json"))
	if rqErr != nil || rsErr != nil || digest(request) != r.Request || digest(response) != r.Response {
		return videoSkillFailureCase{}, fmt.Errorf("unbound %s rejection; cannot optimize without its exact request and response", purpose)
	}
	var req decisionRequest
	var resp decisionResponse
	if decodeDecision(request, &req) != nil || decodeDecision(response, &resp) != nil ||
		req.Schema != "agentfactory.external-decision-request/v1" || req.ID != filepath.Base(base) || req.Purpose != purpose ||
		resp.Schema != "agentfactory.external-decision-response/v1" || resp.RequestSHA256 != r.Request ||
		resp.Reviewer == "" || resp.Reviewer != r.Reviewer {
		return videoSkillFailureCase{}, fmt.Errorf("invalid %s decision envelope for Skill feedback", purpose)
	}
	// Record only a trusted observation code and evidence identity, not raw
	// private prompt/transcript text or arbitrary validator output.
	return videoSkillFailureCase{Phase: purpose, Observation: skillFailureObservation(purpose, r.Feedback), EvidenceSHA: digest(receipt), InputSHA: r.Request}, nil
}

func skillFailureObservation(purpose, feedback string) string {
	if purpose == "editorial-diagram-author" {
		switch {
		case strings.Contains(feedback, "no unique verified audible span"),
			strings.Contains(feedback, "next verified reveal"):
			return "spoken_anchor_rejected"
		case strings.Contains(feedback, "diagram primitive"),
			strings.Contains(feedback, "diagram line too short"),
			strings.Contains(feedback, "unknown diagram primitive"):
			return "diagram_geometry_rejected"
		}
	}
	if purpose == "editorial-diagram-review" {
		return "independent_diagram_review_rejected"
	}
	return "decision_rejected"
}

type templateCandidateQualityCheckpoint struct {
	Schema   string                `json:"schema"`
	Plan     artifact.Ref          `json:"plan"`
	Render   artifact.Ref          `json:"render"`
	Video    string                `json:"video_sha256"`
	Rhythm   *bool                 `json:"rhythm_passed"`
	Evidence *finevisual.Rhythm    `json:"rhythm_diagnostics,omitempty"`
	Cadence  templateCadencePolicy `json:"cadence_policy,omitempty"`
	Visual   *bool                 `json:"visual_passed"`
	Status   string                `json:"status"`
}

func readTemplateCandidateQualityCheckpoint(file string) (templateCandidateQualityCheckpoint, []byte, error) {
	var c templateCandidateQualityCheckpoint
	raw, err := readDecision(file)
	if err != nil {
		return c, nil, err
	}
	if decodeDecision(raw, &c) != nil || c.Schema != "agentfactory.template-candidate-checkpoint/v1" ||
		!canonicalEditorialHash(c.Plan.SHA256) || !canonicalEditorialHash(c.Render.SHA256) || !canonicalEditorialHash(c.Video) ||
		c.Rhythm == nil || c.Visual == nil || c.Status != "candidate_not_editorially_verified" || filepath.Base(file) != "candidate-"+c.Render.SHA256+".json" ||
		(c.Cadence != "" && c.Cadence != cadenceGate && c.Cadence != cadenceDiagnostic) ||
		(c.Cadence == cadenceDiagnostic && (c.Evidence == nil || c.Evidence.SourceSHA != c.Video || c.Evidence.Samples < 4)) {
		return c, nil, errors.New("invalid candidate checkpoint for Skill optimization")
	}
	return c, raw, nil
}

func objectiveVideoSkillFailure(file string) (videoSkillFailureCase, error) {
	c, raw, err := readTemplateCandidateQualityCheckpoint(file)
	if err != nil {
		return videoSkillFailureCase{}, err
	}
	rhythmRejected := c.Cadence != cadenceDiagnostic && !*c.Rhythm
	observation := ""
	if rhythmRejected {
		observation = "rhythm_gate_rejected"
	}
	if !*c.Visual {
		observation = "visual_gate_rejected"
		if rhythmRejected {
			observation = "rhythm_and_visual_gates_rejected"
		}
	}
	return videoSkillFailureCase{Phase: "rendered-quality", Observation: observation, EvidenceSHA: digest(raw), InputSHA: c.Plan.SHA256}, nil
}

type templateEditorialRejection struct {
	Schema string       `json:"schema"`
	Stage  string       `json:"stage"`
	Plan   artifact.Ref `json:"plan"`
	Render artifact.Ref `json:"render"`
	Video  string       `json:"video_sha256"`
	Review artifact.Ref `json:"review_receipt"`
}

func adjudicatedEditorialRejection(items []sceneVisualVerdict) bool {
	for _, v := range items {
		if !v.hasBoundReviewSamples() {
			continue
		}
		for _, dim := range []string{v.Composition, v.Relevance, v.Legibility, v.Style, v.Motion, v.Sound, v.Continuity} {
			if dim == "repair" {
				return true
			}
		}
	}
	return false
}

func templateEditorialRejectionPath(dir, stage, renderSHA string) string {
	return filepath.Join(dir, "editorial-rejected-"+renderSHA+"-"+stage+".json")
}

func writeTemplateEditorialRejection(dir, stage string, plan, render artifact.Ref, video string, review artifact.Ref) error {
	row := templateEditorialRejection{"agentfactory.template-editorial-rejection/v1", stage, plan, render, video, review}
	path := templateEditorialRejectionPath(dir, stage, render.SHA256)
	if raw, err := readDecision(path); err == nil {
		var prior templateEditorialRejection
		if decodeDecision(raw, &prior) != nil || prior != row {
			return errors.New("existing editorial rejection differs from reviewed candidate")
		}
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return writeDecision(path, row)
}

func editorialVideoSkillFailures(file string) ([]videoSkillFailureCase, error) {
	c, _, err := readTemplateCandidateQualityCheckpoint(file)
	if err != nil || c.Cadence != cadenceDiagnostic {
		return nil, err
	}
	var cases []videoSkillFailureCase
	for _, stage := range []string{"development", "holdout"} {
		raw, err := readDecision(templateEditorialRejectionPath(filepath.Dir(file), stage, c.Render.SHA256))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		var r templateEditorialRejection
		if decodeDecision(raw, &r) != nil || r.Schema != "agentfactory.template-editorial-rejection/v1" || r.Stage != stage ||
			r.Plan != c.Plan || r.Render != c.Render || r.Video != c.Video || !*c.Visual || r.Review.Validate() != nil || r.Review.MediaType != "application/json" {
			return nil, errors.New("independent editorial rejection does not bind actual candidate evidence")
		}
		cases = append(cases, videoSkillFailureCase{Phase: "rendered-quality", Observation: "independent_editorial_rejected", EvidenceSHA: digest(raw), InputSHA: c.Plan.SHA256})
	}
	return cases, nil
}

// A rejected editorial run is not an interruption checkpoint. In particular,
// its prior fine plan must not be reused with the same editorial Skill. The
// separate candidate path already requires a new production and holdout run.
func blockVideoSkillRetry(root string) error {
	if _, err := os.Lstat(filepath.Join(root, videoSkillFailureFile)); !errors.Is(err, os.ErrNotExist) {
		return errors.New("production has an unresolved Skill optimization case; do not resume its rejected plan")
	}
	raw, err := readDecision(filepath.Join(root, "run.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("cannot establish prior Skill feedback status: %w", err)
	}
	var state struct {
		SkillFeedbackStatus string `json:"skill_feedback_status"`
	}
	if err := json.Unmarshal(raw, &state); err != nil {
		return fmt.Errorf("cannot establish prior Skill feedback status: %w", err)
	}
	if state.SkillFeedbackStatus != "" {
		return errors.New("prior production has unresolved Skill feedback; evaluate a fresh candidate instead of resuming")
	}
	return nil
}
