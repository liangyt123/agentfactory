package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type rsiMetaMethod struct {
	Operators      []string `json:"operators"`
	Selection      string   `json:"selection"`
	Radius         int      `json:"radius"`
	BeamWidth      int      `json:"beam_width"`
	FailureWeight  int      `json:"failure_weight"`
}

type rsiMetaProposal struct {
	Schema       string        `json:"schema"`
	RequestSHA256 string       `json:"request_sha256"`
	Method       rsiMetaMethod `json:"method"`
	Hypothesis   string        `json:"hypothesis"`
}

type rsiMetaRequest struct {
	Schema            string          `json:"schema"`
	Protocol           json.RawMessage `json:"protocol"`
	ProtocolSHA256    string          `json:"protocol_sha256"`
	SourceEvidence    json.RawMessage `json:"source_evidence"`
	SourceSummary     json.RawMessage `json:"source_summary"`
	AllowedMethodSchema json.RawMessage `json:"allowed_method_schema"`
	Instruction       string          `json:"instruction"`
}

func validateRSIMetaProposal(requestSHA string, p rsiMetaProposal) error {
	if p.Schema != "agentfactory.rsi-meta-agent-proposal/v1" || p.RequestSHA256 != requestSHA || !directorMonitorHash.MatchString(requestSHA) {
		return errors.New("meta proposal does not bind the source evidence")
	}
	if strings.TrimSpace(p.Hypothesis) == "" || len(p.Hypothesis) > 1200 {
		return errors.New("meta proposal requires a bounded falsifiable hypothesis")
	}
	m := p.Method
	if len(m.Operators) == 0 || len(m.Operators) > 4 || m.Radius < 1 || m.Radius > 8 ||
		m.BeamWidth < 1 || m.BeamWidth > 4 || m.FailureWeight < 0 || m.FailureWeight > 50 {
		return errors.New("meta method is outside frozen bounds")
	}
	allowed := map[string]bool{
		"local_mutation": true, "frontier_expansion": true,
		"adaptive_radius": true, "coordinate_crossover": true,
	}
	seen := map[string]bool{}
	for _, op := range m.Operators {
		if !allowed[op] || seen[op] {
			return errors.New("unknown or duplicate meta operator")
		}
		seen[op] = true
	}
	if m.Selection != "greedy" && m.Selection != "beam" {
		return errors.New("unknown meta selection policy")
	}
	if m.Selection == "greedy" && m.BeamWidth != 1 {
		return errors.New("greedy selection requires beam width one")
	}
	return nil
}

func runRSIMetaEvolution(args []string) error {
	fs := flag.NewFlagSet("rsi-meta-evolve", flag.ContinueOnError)
	output := fs.String("output", "", "new private meta-evolution experiment directory")
	python := fs.String("python", "python3", "Python 3 executable")
	script := fs.String("script", "tools/research/rsi_meta_agent.py", "trusted RSI meta experiment script")
	decisionMode := fs.String("decision-provider", "local", "local or external")
	decisionWait := fs.Duration("decision-wait", 5*time.Minute, "maximum wait for the research-method proposal")
	minutes := fs.Int("minutes", 45, "total experiment deadline in minutes (1..90)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *output == "" || *decisionWait <= 0 || *decisionWait > 15*time.Minute ||
		*minutes < 1 || *minutes > 90 || (*decisionMode != "local" && *decisionMode != "external") {
		return errors.New("invalid RSI meta-evolution options")
	}
	py, err := exec.LookPath(*python)
	if err != nil {
		return fmt.Errorf("Python executable: %w", err)
	}
	py, err = filepath.EvalSymlinks(py)
	if err != nil {
		return err
	}
	pyInfo, err := os.Stat(py)
	if err != nil || !pyInfo.Mode().IsRegular() {
		return errors.New("Python executable must resolve to a regular file")
	}
	scriptPath, err := filepath.Abs(*script)
	if err != nil {
		return err
	}
	scriptPath, err = filepath.EvalSymlinks(scriptPath)
	if err != nil {
		return fmt.Errorf("RSI meta script: %w", err)
	}
	scriptInfo, err := os.Stat(scriptPath)
	if err != nil || !scriptInfo.Mode().IsRegular() {
		return errors.New("RSI meta script must be a regular file")
	}
	scriptBytes, err := os.ReadFile(scriptPath)
	if err != nil {
		return err
	}
	scriptSHA := digest(scriptBytes)
	out, err := filepath.Abs(*output)
	if err != nil {
		return err
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(out))
	if err != nil {
		return err
	}
	out = filepath.Join(parent, filepath.Base(out))
	if _, err := os.Lstat(out); !errors.Is(err, os.ErrNotExist) {
		return errors.New("RSI output path must be new and must not be a symlink")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(*minutes)*time.Minute)
	defer cancel()
	runPython := func(phase string) error {
		cmd := exec.CommandContext(ctx, py, "-I", scriptPath, phase, "--out", out)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		return cmd.Run()
	}
	if err := runPython("prepare"); err != nil {
		return fmt.Errorf("prepare source-only meta evidence: %w", err)
	}
	requestPath := filepath.Join(out, "request.json")
	requestRaw, err := readDecision(requestPath)
	if err != nil {
		return err
	}
	var request rsiMetaRequest
	if err := decodeDecision(requestRaw, &request); err != nil {
		return err
	}
	requestSHA := digest(requestRaw)
	if request.Schema != "agentfactory.rsi-meta-agent-request/v1" || !directorMonitorHash.MatchString(request.ProtocolSHA256) ||
		len(request.SourceEvidence) == 0 || len(request.SourceEvidence) > 768<<10 ||
		len(request.SourceSummary) == 0 || len(request.AllowedMethodSchema) == 0 {
		return errors.New("invalid or incomplete source-only meta evidence")
	}
	prompt := `You are the meta-researcher for AgentFactory. Propose an improvement to the RESEARCH METHOD, not to the task solver, evaluator, task data, budgets, or acceptance rules. You receive calibration/source evidence only. Final transfer tasks and scores are hidden and must not be inferred or requested.

Return exactly this JSON object:
{"schema":"agentfactory.rsi-meta-agent-proposal/v1","request_sha256":"<exact request SHA256>","method":{"operators":["local_mutation"],"selection":"greedy","radius":1,"beam_width":1,"failure_weight":0},"hypothesis":"A falsifiable reason this method should improve research efficiency or transfer."}

Allowed operators: local_mutation, frontier_expansion, adaptive_radius, coordinate_crossover. Compose 1..4 distinct operators. Selection is greedy or beam. Radius is 1..8. Beam width is 1..4 (must be 1 for greedy). Failure weight is 0..50. All candidate arms use the same frozen 15-probe budget; you cannot increase it. A no-op proposal is valid and must not be disguised as an improvement. Do not write code, shell commands, paths, or executable payloads. The evaluator, oracle, source/transfer split, budgets, and promotion gate are immutable.

Source evidence packet:
` + string(requestRaw) + `
Exact request SHA256: ` + requestSHA
	provider, err := newDecisionProvider(*decisionMode, *decisionWait)
	if err != nil {
		return err
	}
	if err := provider.bind(out); err != nil {
		return err
	}
	proposal, err := decideJSON[rsiMetaProposal](ctx, provider, "rsi_meta_evolution", prompt,
		func(p rsiMetaProposal) error { return validateRSIMetaProposal(requestSHA, p) })
	if err != nil {
		return err
	}
	if err := validateRSIMetaProposal(requestSHA, proposal); err != nil {
		return err
	}
	if err := writeDecision(filepath.Join(out, "proposal.json"), proposal); err != nil {
		return err
	}
	if err := runPython("evaluate"); err != nil {
		return fmt.Errorf("evaluate frozen meta-research proposal: %w", err)
	}
	evaluationRaw, err := readDecision(filepath.Join(out, "evaluation.json"))
	if err != nil {
		return err
	}
	var evaluation map[string]json.RawMessage
	if err := json.Unmarshal(evaluationRaw, &evaluation); err != nil {
		return err
	}
	var schema, gotRequest, gotProposal string
	if json.Unmarshal(evaluation["schema"], &schema) != nil ||
		json.Unmarshal(evaluation["request_sha256"], &gotRequest) != nil ||
		json.Unmarshal(evaluation["proposal_sha256"], &gotProposal) != nil ||
		string(evaluation["promotion_allowed"]) != "false" ||
		schema != "agentfactory.rsi-meta-agent-evaluation/v1" ||
		gotRequest != requestSHA || gotProposal != digest(mustDecisionBytes(proposal)) {
		return errors.New("meta evaluation does not match frozen request/proposal or attempted promotion")
	}
	receipt := map[string]any{
		"schema": "agentfactory.rsi-meta-agent-receipt/v1",
		"provider": provider.identity(),
		"reviewer": "local-or-external-decision-provider",
		"request_sha256": requestSHA,
		"proposal_sha256": gotProposal,
		"script_sha256": scriptSHA,
		"evaluation_sha256": digest(evaluationRaw),
		"promotion_allowed": false,
	}
	if provider.local != nil {
		receipt["endpoint_sha256"] = digest([]byte(provider.local.Endpoint))
	}
	if err := writeDecision(filepath.Join(out, "receipt.json"), receipt); err != nil {
		return err
	}
	_, err = os.Stdout.Write(evaluationRaw)
	if err == nil {
		_, err = os.Stdout.Write([]byte("\n"))
	}
	return err
}

func mustDecisionBytes(v any) []byte {
	raw, _ := json.MarshalIndent(v, "", "  ")
	return raw
}
