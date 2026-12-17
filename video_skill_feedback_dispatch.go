package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const videoSkillBaselineFile = "skillopt-baseline.md"

func saveVideoSkillBaseline(root, baseline string) error {
	path := filepath.Join(root, videoSkillBaselineFile)
	if existing, err := readDecision(path); err == nil {
		if string(existing) != baseline {
			return errors.New("stored Skill baseline differs from exact prompt")
		}
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(baseline)
	return errors.Join(err, f.Sync(), f.Close())
}

// Use only the trusted installation configured by the operator. Neither a
// template nor an agent response can pick code or media for this step.
type videoSkillWorkerResult struct {
	Status     string `json:"status"`
	RequestSHA string `json:"request_sha256"`
}

func dispatchVideoSkillFeedback(root, python, entry string, bridge *decisionBridge) (string, error) {
	if entry == "" {
		return "awaiting_provider", nil
	}
	if !filepath.IsAbs(entry) {
		return "awaiting_provider", errors.New("AF_SKILLOPT_ENTRY must point to the trusted absolute SkillOpt entry")
	}
	if info, err := os.Stat(entry); err != nil || !info.Mode().IsRegular() {
		return "awaiting_provider", errors.New("configured SkillOpt entry is unavailable")
	}
	request := filepath.Join(root, videoSkillFailureFile)
	raw, err := readDecision(request)
	if err != nil {
		return "optimization_evidence_blocked", err
	}
	hash := digest(raw)
	output := filepath.Join(root, "skillopt-recovery")
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	run := func() (videoSkillWorkerResult, error) {
		cmd := exec.CommandContext(ctx, python, "-B", entry, "recover-production",
			"--required", request, "--required-sha256", hash,
			"--skill", filepath.Join(root, videoSkillBaselineFile),
			"--private-output", output, "--provider", "external")
		out := boundedRuntimeBuffer{limit: 16 << 10}
		cmd.Stdout = &out
		processErr := cmd.Run()
		if ctx.Err() != nil {
			return videoSkillWorkerResult{Status: "awaiting_provider"}, ctx.Err()
		}
		return decodeVideoSkillWorkerResult(out.Bytes(), processErr)
	}
	result, err := run()
	if err != nil || result.Status != "waiting_for_host" || bridge == nil {
		return result.Status, err
	}
	// The worker may nominate only its deterministic private text request;
	// never allow a result to redirect the configured Agent bridge.
	path := filepath.Join(output, hash, "reflection", "request.json")
	raw, err = readDecision(path)
	var packet decisionRequest
	if err != nil || digest(raw) != result.RequestSHA || decodeDecision(raw, &packet) != nil ||
		packet.Schema != "agentfactory.external-decision-request/v1" ||
		packet.ID != "reflection" || packet.Purpose != "skillopt-editorial-reflection" || len(packet.Attachments) != 0 {
		return "feedback_blocked", errors.New("SkillOpt host request is not bound to the failure task")
	}
	if err := bridge.dispatch(ctx, path, result.RequestSHA, nil); err != nil {
		// The exact request remains pending for the existing host protocol.
		return "waiting_for_host", err
	}
	result, err = run()
	return result.Status, err
}

func decodeVideoSkillWorkerResult(raw []byte, processErr error) (videoSkillWorkerResult, error) {
	var response videoSkillWorkerResult
	if json.Unmarshal(raw, &response) != nil {
		return videoSkillWorkerResult{Status: "awaiting_provider"}, errors.New("SkillOpt did not emit a bounded result")
	}
	switch response.Status {
	case "awaiting_provider", "waiting_for_host", "awaiting_independent_media", "awaiting_failed_case_recheck":
		var exit *exec.ExitError
		if errors.As(processErr, &exit) && exit.ExitCode() == 75 {
			return response, nil
		}
	case "candidate_regression_rejected", "candidate_rejected", "feedback_blocked", "blocked_no_candidate",
		"blocked_needs_responsible_stage_evidence", "blocked_missing_fresh_media_receipt":
		var exit *exec.ExitError
		if errors.As(processErr, &exit) && exit.ExitCode() == 1 {
			return response, nil
		}
	}
	return videoSkillWorkerResult{Status: "feedback_blocked"}, fmt.Errorf("unexpected SkillOpt outcome %q; not a promotion", strings.TrimSpace(response.Status))
}
