package main

import (
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"
	"time"
)

const agentPullMarker = "agent-pull.json"

type agentPullMode struct {
	Schema string `json:"schema"`
}

type nextDecision struct {
	Status     string           `json:"status"`
	Request    *decisionRequest `json:"request,omitempty"`
	Path       string           `json:"request_path,omitempty"`
	RequestSHA string           `json:"request_sha256,omitempty"`
	Stage      string           `json:"stage,omitempty"`
	RunStatus  string           `json:"run_status,omitempty"`
}

func checkAgentPullRun(root string) error {
	raw, err := readDecision(filepath.Join(root, agentPullMarker))
	var m agentPullMode
	if err != nil || decodeDecision(raw, &m) != nil || m.Schema != "agentfactory.agent-pull/v1" {
		return errors.New("run was not started with -agent-pull")
	}
	return nil
}

func agentPullEnded(root string) (nextDecision, error) {
	raw, err := readDecision(filepath.Join(root, "run.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nextDecision{}, nil
	}
	if err != nil {
		return nextDecision{}, err
	}
	var report struct {
		Status string `json:"status"`
		Stage  string `json:"stage"`
	}
	if err := json.Unmarshal(raw, &report); err != nil {
		return nextDecision{}, err
	}
	return nextDecision{Status: "ended", Stage: report.Stage, RunStatus: report.Status}, nil
}

func runDecisionNext(args []string, output io.Writer) error {
	fs := flag.NewFlagSet("decision-next", flag.ContinueOnError)
	dir := fs.String("run", "", "private output directory of an active -agent-pull run")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *dir == "" {
		return errors.New("decision-next requires -run")
	}
	root, err := filepath.Abs(*dir)
	if err != nil {
		return err
	}
	next, err := nextAgentPullDecision(root, time.Now())
	if err != nil {
		return err
	}
	return json.NewEncoder(output).Encode(next)
}

func nextAgentPullDecision(root string, now time.Time) (nextDecision, error) {
	if err := checkAgentPullRun(root); err != nil {
		return nextDecision{}, err
	}
	ended, err := agentPullEnded(root)
	if err != nil {
		return nextDecision{}, err
	}
	dir := filepath.Join(root, "decisions")
	info, err := os.Lstat(dir)
	if err != nil {
		return nextDecision{}, err
	}
	if !info.IsDir() {
		return nextDecision{}, errors.New("invalid decisions directory")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nextDecision{}, err
	}
	if len(entries) > 4096 {
		return nextDecision{}, errors.New("decision scan exceeds run budget")
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if (entry.Name() == localSkillTriageID) != (ended.Status == "ended") {
			continue
		}
		base := filepath.Join(dir, entry.Name())
		if _, err := os.Lstat(filepath.Join(base, "response.json")); err == nil {
			continue // Submitted is not the same as accepted.
		} else if !errors.Is(err, os.ErrNotExist) {
			return nextDecision{}, err
		}
		path := filepath.Join(base, "request.json")
		raw, err := readDecision(path)
		if errors.Is(err, os.ErrNotExist) {
			continue // The producer has not published this request yet.
		}
		if err != nil {
			return nextDecision{}, err
		}
		var req decisionRequest
		if decodeDecision(raw, &req) != nil || req.Schema != "agentfactory.external-decision-request/v1" ||
			req.ID != entry.Name() || !recipeIdentifier.MatchString(req.Purpose) || req.PullDeadline == nil {
			return nextDecision{}, errors.New("invalid local agent decision request")
		}
		if now.Before(*req.PullDeadline) {
			return nextDecision{Status: "ready", Request: &req, RequestSHA: digest(raw), Path: path}, nil
		}
	}
	if ended.Status != "" {
		return ended, nil
	}
	return nextDecision{Status: "waiting"}, nil
}
