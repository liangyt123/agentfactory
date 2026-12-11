package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type journeyEvidence struct {
	File   string `json:"file"`
	SHA256 string `json:"sha256"`
}
type journeyStage struct {
	ID       string            `json:"id"`
	Goal     string            `json:"goal"`
	Status   string            `json:"status"`
	Evidence []journeyEvidence `json:"evidence"`
	Missing  []string          `json:"missing,omitempty"`
}
type journeyReport struct {
	Schema string         `json:"schema"`
	Scope  string         `json:"scope"`
	Stages []journeyStage `json:"stages"`
}
type journeyAssessment struct {
	ReviewedBy     string            `json:"reviewed_by,omitempty"`
	ID             string            `json:"id"`
	Verdict        string            `json:"verdict"`
	Observation    string            `json:"observation"`
	PlayerImpact   string            `json:"player_impact"`
	Recommendation string            `json:"recommendation"`
	Evidence       []journeyEvidence `json:"evidence"`
}
type journeyReview struct {
	Reviewer      string              `json:"reviewer"`
	JourneySHA256 string              `json:"journey_sha256"`
	Stages        []journeyAssessment `json:"stages"`
}

// These are the main-flow acceptance obligations, not claims that they were played.
var journeyRequirements = []struct {
	id, goal string
	files    []string
	check    string
}{
	{"onboarding", "Enter the game and understand the first objective", []string{"desktop-title.png", "desktop-hud.png"}, "interface"},
	{"quest", "Accept the first quest and understand what to do", []string{"combat.log", "journey-main-quest.png"}, "combat"},
	{"exploration", "Explore distinct terrain and use an entrance to another area", []string{"experience.json", "journey-map-transition.png", "journey-map-transition.json"}, "experience"},
	{"combat", "Observe positioning, attacks, feedback and real-time responses", []string{"experience.json", "experience-battle-before.png", "experience-battle-after.png"}, "experience"},
	{"reward", "Complete the objective and receive understandable feedback and reward", []string{"journey-reward.png", "journey-reward.json"}, "combat"},
	{"continuation", "Continue exploring or resume after the completed objective", []string{"journey-continuation.png", "journey-continuation.json"}, "combat"},
}

func journeyFile(dir, name string) (journeyEvidence, error) {
	if name == "" || filepath.Base(name) != name || strings.Contains(name, "\\") {
		return journeyEvidence{}, errors.New("invalid evidence name")
	}
	f, err := os.Open(filepath.Join(dir, name))
	if err != nil {
		return journeyEvidence{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > 8<<20 {
		return journeyEvidence{}, errors.New("invalid evidence file")
	}
	b, err := io.ReadAll(io.LimitReader(f, (8<<20)+1))
	if err != nil {
		return journeyEvidence{}, err
	}
	if len(b) > 8<<20 {
		return journeyEvidence{}, errors.New("evidence file too large")
	}
	h := sha256.Sum256(b)
	return journeyEvidence{File: name, SHA256: hex.EncodeToString(h[:])}, nil
}
func journeyArtifact(dir string, checks map[string]string) (journeyReport, error) {
	out := journeyReport{Schema: "shanhai-journey/v1", Scope: "shanhai-main-flow-v1"}
	var exp struct {
		Schema   string `json:"schema"`
		Findings []struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"findings"`
	}
	raw, err := os.ReadFile(filepath.Join(dir, "experience.json"))
	if err == nil && len(raw) <= 1<<20 {
		_ = json.Unmarshal(raw, &exp)
	}
	for _, req := range journeyRequirements {
		stage := journeyStage{ID: req.id, Goal: req.goal, Status: "needs_review", Evidence: []journeyEvidence{}}
		for _, name := range req.files {
			ev, e := journeyFile(dir, name)
			if e != nil {
				stage.Missing = append(stage.Missing, name)
			} else {
				stage.Evidence = append(stage.Evidence, ev)
			}
		}
		if len(stage.Missing) > 0 || (req.check != "experience" && checks[req.check] != "passed") || (req.check == "experience" && exp.Schema != "shanhai-main-flow-experience/v1") {
			stage.Status = "incomplete"
		}
		if req.id == "exploration" || req.id == "combat" {
			if exp.Schema == "shanhai-main-flow-experience/v1" {
				for _, f := range exp.Findings {
					if (req.id == "exploration" && f.ID == "map-connectivity" || req.id == "combat" && f.ID == "combat-spatial-feedback") && f.Status == "failed" {
						stage.Status = "failed"
					}
				}
			}
		}
		out.Stages = append(out.Stages, stage)
	}
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return out, err
	}
	return out, os.WriteFile(filepath.Join(dir, "journey.json"), append(b, '\n'), 0644)
}
func loadJourney(dir string) (journeyReport, string, error) {
	var out journeyReport
	b, err := os.ReadFile(filepath.Join(dir, "journey.json"))
	if err != nil {
		return out, "", err
	}
	if len(b) > 1<<20 {
		return out, "", errors.New("journey too large")
	}
	if err = json.Unmarshal(b, &out); err != nil {
		return out, "", err
	}
	if out.Schema != "shanhai-journey/v1" || out.Scope != "shanhai-main-flow-v1" || len(out.Stages) != len(journeyRequirements) {
		return out, "", errors.New("invalid journey")
	}
	h := sha256.Sum256(b)
	return out, hex.EncodeToString(h[:]), nil
}
func assessJourney(dir string, r journeyReview) (string, error) {
	journey, hash, err := loadJourney(dir)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(r.Reviewer) == "" || r.JourneySHA256 != hash {
		return "", errors.New("reviewer and matching journey hash required")
	}
	if len(r.Stages) != len(journeyRequirements) {
		return "", errors.New("every journey stage requires a verdict")
	}
	entries := map[string]journeyAssessment{}
	for _, v := range r.Stages {
		if _, ok := entries[v.ID]; ok {
			return "", errors.New("duplicate stage")
		}
		if v.Verdict != "pass" && v.Verdict != "fail" && v.Verdict != "uncertain" {
			return "", errors.New("invalid verdict")
		}
		if strings.TrimSpace(v.Observation) == "" || strings.TrimSpace(v.PlayerImpact) == "" || strings.TrimSpace(v.Recommendation) == "" {
			return "", errors.New("stage requires observation, player impact and recommendation")
		}
		entries[v.ID] = v
	}
	failed, incomplete := false, false
	for i, stage := range journey.Stages {
		req := journeyRequirements[i]
		if stage.ID != req.id {
			return "", errors.New("journey stages do not match policy")
		}
		v, ok := entries[stage.ID]
		if !ok {
			return "", fmt.Errorf("missing stage %s", stage.ID)
		}
		// Evidence is from a fixed per-stage allowlist and is checked again now.
		allowed := map[string]string{}
		for _, ev := range stage.Evidence {
			valid := false
			for _, n := range req.files {
				if ev.File == n {
					valid = true
				}
			}
			if !valid {
				return "", errors.New("unexpected stage evidence")
			}
			current, e := journeyFile(dir, ev.File)
			if e != nil || current.SHA256 != ev.SHA256 {
				return "", errors.New("journey evidence changed")
			}
			allowed[ev.File] = ev.SHA256
		}
		seen := map[string]bool{}
		for _, ev := range v.Evidence {
			if seen[ev.File] || allowed[ev.File] == "" || allowed[ev.File] != ev.SHA256 {
				return "", errors.New("invalid review evidence")
			}
			seen[ev.File] = true
		}
		if v.Verdict == "pass" && (stage.Status != "needs_review" || len(seen) != len(req.files) || len(stage.Missing) != 0) {
			return "", fmt.Errorf("stage %s lacks passing evidence", stage.ID)
		}
		if v.Verdict == "fail" && len(seen) == 0 {
			return "", errors.New("failed verdict requires evidence")
		}
		failed = failed || stage.Status == "failed" || v.Verdict == "fail"
		incomplete = incomplete || stage.Status == "incomplete" || v.Verdict == "uncertain"
	}
	if failed {
		return "failed", nil
	}
	if incomplete {
		return "incomplete", nil
	}
	return "passed", nil
}
func submitJourneyReview(dir string, review journeyReview, previous ...string) (string, error) {
	if strings.TrimSpace(review.Reviewer) == "" {
		return "", errors.New("reviewer required")
	}
	journey, hash, err := loadJourney(dir)
	if err != nil {
		return "", err
	}
	if review.JourneySHA256 != hash {
		return "", errors.New("journey hash mismatch")
	}
	// Same-run accepted stages may be reused only with the identical journey.
	// Failed and uncertain stages always need an explicit new assessment.
	entries := map[string]journeyAssessment{}
	if len(previous) > 0 && previous[0] != "" {
		raw, e := os.ReadFile(previous[0])
		var old journeyReview
		if e == nil && len(raw) <= 1<<20 && json.Unmarshal(raw, &old) == nil && old.JourneySHA256 == hash {
			if _, e = assessJourney(dir, old); e == nil {
				for _, v := range old.Stages {
					if v.Verdict == "pass" {
						entries[v.ID] = v
					}
				}
			}
		}
	}
	rawPrior, e := os.ReadFile(filepath.Join(dir, "journey-review.json"))
	var prior journeyReview
	if e == nil && len(rawPrior) <= 1<<20 && json.Unmarshal(rawPrior, &prior) == nil && prior.JourneySHA256 == hash {
		for _, v := range prior.Stages {
			if v.Verdict == "pass" {
				entries[v.ID] = v
			}
		}
	}
	submitted := map[string]bool{}
	for _, v := range review.Stages {
		if submitted[v.ID] {
			return "", errors.New("duplicate submitted stage")
		}
		submitted[v.ID] = true
		v.ReviewedBy = review.Reviewer
		entries[v.ID] = v
	}
	ordered := make([]journeyAssessment, 0, len(journey.Stages))
	for _, stage := range journey.Stages {
		v, ok := entries[stage.ID]
		if !ok {
			v = journeyAssessment{ID: stage.ID, Verdict: "uncertain", Observation: "Not yet reviewed", PlayerImpact: "Unknown", Recommendation: "Review when evidence is available"}
		}
		ordered = append(ordered, v)
		delete(entries, stage.ID)
	}
	if len(entries) > 0 {
		return "", errors.New("unknown journey stage")
	}
	review.Stages = ordered
	status, err := assessJourney(dir, review)
	if err != nil {
		return "", err
	}
	raw, err := os.ReadFile(filepath.Join(dir, "report.json"))
	if err != nil {
		return "", err
	}
	var report runReport
	if err = json.Unmarshal(raw, &report); err != nil {
		return "", err
	}
	found := false
	for i := range report.Checks {
		if report.Checks[i].Name == "journey" {
			found = true
			report.Checks[i].Status = "incomplete"
		}
		if report.Checks[i].Name == "experience" && report.Checks[i].Status == "passed" {
			report.Checks[i].Status = "incomplete"
		}
	}
	if !found {
		return "", errors.New("run has no journey node")
	}
	report.Overall = overallStatus(report, true)
	if err = writeRunReport(dir, report); err != nil {
		return "", err
	}
	data, err := json.MarshalIndent(review, "", "  ")
	if err != nil {
		return "", err
	}
	if err = os.WriteFile(filepath.Join(dir, "journey-review.json"), append(data, '\n'), 0644); err != nil {
		return "", err
	}
	for i := range report.Checks {
		if report.Checks[i].Name == "journey" {
			report.Checks[i].Status = status
		}
		// Only an incomplete scripted assessment can be resolved by complete,
		// evidence-bound journey review; confirmed failures cannot be overridden.
		if report.Checks[i].Name == "experience" && report.Checks[i].Status == "incomplete" && status == "passed" {
			report.Checks[i].Status = "passed"
		}
	}
	meta, _, err := loadCodeContext(dir)
	if err != nil {
		return "", err
	}
	if report.VisualReview == "reviewed" {
		report.VisualReview = validatedVisualStatus(dir)
	}
	report.Overall = overallStatus(report, meta.DirtyTracked || meta.UntrackedSources)
	if err = writeRunReport(dir, report); err != nil {
		return "", err
	}
	return report.Overall, nil
}

func readExperience(dir string) result {
	r := result{Name: "experience", Status: "incomplete", Log: filepath.Join(dir, "experience.json")}
	raw, err := os.ReadFile(r.Log)
	if err != nil || len(raw) > 1<<20 {
		return r
	}
	var evidence struct {
		Schema   string `json:"schema"`
		Findings []struct {
			Status string `json:"status"`
		} `json:"findings"`
	}
	if json.Unmarshal(raw, &evidence) == nil && evidence.Schema == "shanhai-main-flow-experience/v1" && len(evidence.Findings) > 0 {
		for _, f := range evidence.Findings {
			if f.Status == "failed" {
				r.Status = "failed"
				break
			}
		}
	}
	return r
}

func revalidateJourney(dir string, report *runReport) {
	for i := range report.Checks {
		if report.Checks[i].Name != "journey" || report.Checks[i].Status != "passed" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, "journey-review.json"))
		var review journeyReview
		if err != nil || len(raw) > 1<<20 || json.Unmarshal(raw, &review) != nil {
			report.Checks[i].Status = "incomplete"
		} else if status, err := assessJourney(dir, review); err != nil || status != "passed" {
			report.Checks[i].Status = "incomplete"
		}
		if report.Checks[i].Status != "passed" {
			for j := range report.Checks {
				if report.Checks[j].Name == "experience" && report.Checks[j].Status == "passed" {
					report.Checks[j].Status = "incomplete"
				}
			}
		}
	}
}
