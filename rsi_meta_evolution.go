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
	Operators     []string `json:"operators"`
	Selection     string   `json:"selection"`
	Radius        int      `json:"radius"`
	BeamWidth     int      `json:"beam_width"`
	FailureWeight int      `json:"failure_weight"`
}

type rsiMetaProposal struct {
	Schema        string        `json:"schema"`
	RequestSHA256 string        `json:"request_sha256"`
	Method        rsiMetaMethod `json:"method"`
	Hypothesis    string        `json:"hypothesis"`
}

type rsiMetaRequest struct {
	Schema              string          `json:"schema"`
	Protocol            json.RawMessage `json:"protocol"`
	ProtocolSHA256      string          `json:"protocol_sha256"`
	SourceEvidence      json.RawMessage `json:"source_evidence"`
	SourceSummary       json.RawMessage `json:"source_summary"`
	AllowedMethodSchema json.RawMessage `json:"allowed_method_schema"`
	Instruction         string          `json:"instruction"`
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

type rsiMetaRunState struct {
	Output             string `json:"output"`
	Python             string `json:"python"`
	Script             string `json:"script"`
	ScriptSHA          string `json:"script_sha256"`
	SolverSHA          string `json:"solver_sha256"`
	DecisionMode       string `json:"decision_mode"`
	DecisionWaitNanos  int64  `json:"decision_wait_ns"`
	RequestSHA         string `json:"request_sha256,omitempty"`
	ProviderIdentity   string `json:"provider_identity,omitempty"`
	Reviewer           string `json:"reviewer,omitempty"`
	DecisionScope      string `json:"decision_scope,omitempty"`
	DecisionReceiptSHA string `json:"decision_receipt_sha256,omitempty"`
	EndpointSHA        string `json:"endpoint_sha256,omitempty"`
	EvaluationSHA      string `json:"evaluation_sha256,omitempty"`
}

func runRSIMetaStage(ctx context.Context, stage string, raw json.RawMessage) (json.RawMessage, error) {
	var state rsiMetaRunState
	if err := decodeDecision(raw, &state); err != nil {
		return nil, err
	}
	if state.Output == "" || !filepath.IsAbs(state.Output) || state.Script == "" || !filepath.IsAbs(state.Script) ||
		!directorMonitorHash.MatchString(state.ScriptSHA) || !directorMonitorHash.MatchString(state.SolverSHA) || state.DecisionWaitNanos <= 0 {
		return nil, errors.New("invalid RSI campaign state")
	}
	scriptBytes, err := os.ReadFile(state.Script)
	if err != nil || digest(scriptBytes) != state.ScriptSHA {
		return nil, errors.New("RSI experiment script changed during campaign")
	}
	solverBytes, err := os.ReadFile(filepath.Join(filepath.Dir(state.Script), "rsi_meta_experiment.py"))
	if err != nil || digest(solverBytes) != state.SolverSHA {
		return nil, errors.New("RSI solver or oracle changed during campaign")
	}
	runPython := func(phase string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, state.Python, "-I", state.Script, phase, "--out", state.Output)
		cmd.Stderr = os.Stderr
		out, err := cmd.Output()
		if err != nil {
			return nil, err
		}
		if len(out) == 0 || len(out) > decisionLimit || !json.Valid(out) {
			return nil, errors.New("invalid RSI experiment phase output")
		}
		return out, nil
	}
	switch stage {
	case "rsi-meta-prepare":
		if state.RequestSHA != "" || state.EvaluationSHA != "" {
			return nil, errors.New("RSI source phase already completed")
		}
		if _, err := runPython("prepare"); err != nil {
			return nil, fmt.Errorf("prepare source-only meta evidence: %w", err)
		}
		requestRaw, err := readDecision(filepath.Join(state.Output, "request.json"))
		if err != nil {
			return nil, err
		}
		var request rsiMetaRequest
		if err := decodeDecision(requestRaw, &request); err != nil {
			return nil, err
		}
		if request.Schema != "agentfactory.rsi-meta-agent-request/v1" ||
			!directorMonitorHash.MatchString(request.ProtocolSHA256) ||
			len(request.SourceEvidence) == 0 || len(request.SourceEvidence) > 768<<10 ||
			len(request.SourceSummary) == 0 || len(request.AllowedMethodSchema) == 0 {
			return nil, errors.New("invalid or incomplete source-only meta evidence")
		}
		state.RequestSHA = digest(requestRaw)
	case "rsi-meta-decide":
		if !directorMonitorHash.MatchString(state.RequestSHA) || state.ProviderIdentity != "" {
			return nil, errors.New("invalid RSI decision phase state")
		}
		requestRaw, err := readDecision(filepath.Join(state.Output, "request.json"))
		if err != nil || digest(requestRaw) != state.RequestSHA {
			return nil, errors.New("source evidence changed before method decision")
		}
		prompt := `You are the meta-researcher for AgentFactory. Propose an improvement to the RESEARCH METHOD, not to the task solver, evaluator, task data, budgets, or acceptance rules. You receive calibration/source evidence only. Final transfer tasks and scores are hidden and must not be inferred or requested.

Return exactly this JSON object:
{"schema":"agentfactory.rsi-meta-agent-proposal/v1","request_sha256":"<exact request SHA256>","method":{"operators":["local_mutation"],"selection":"greedy","radius":1,"beam_width":1,"failure_weight":0},"hypothesis":"A falsifiable reason this method should improve research efficiency or transfer."}

Allowed operators: local_mutation, frontier_expansion, adaptive_radius, coordinate_crossover. Compose 1..4 distinct operators. Selection is greedy or beam. Radius is 1..8. Beam width is 1..4 (must be 1 for greedy). Failure weight is 0..50. All candidate arms use the same frozen 15-probe budget; you cannot increase it. A no-op proposal is valid and must not be disguised as an improvement. Do not write code, shell commands, paths, or executable payloads. The evaluator, oracle, source/transfer split, budgets, and promotion gate are immutable.

Source evidence packet:
` + string(requestRaw) + `
Exact request SHA256: ` + state.RequestSHA
		provider, err := newDecisionProvider(state.DecisionMode, time.Duration(state.DecisionWaitNanos))
		if err != nil {
			return nil, err
		}
		if err := provider.bind(state.Output); err != nil {
			return nil, err
		}
		proposal, err := decideJSON[rsiMetaProposal](ctx, provider, "rsi_meta_evolution", prompt,
			func(p rsiMetaProposal) error { return validateRSIMetaProposal(state.RequestSHA, p) })
		if err != nil {
			return nil, err
		}
		if err := validateRSIMetaProposal(state.RequestSHA, proposal); err != nil {
			return nil, err
		}
		if err := writeDecision(filepath.Join(state.Output, "proposal.json"), proposal); err != nil {
			return nil, err
		}
		state.ProviderIdentity = provider.identity()
		if provider.local != nil {
			state.EndpointSHA = digest([]byte(provider.local.Endpoint))
			state.Reviewer = provider.identity()
			state.DecisionScope = "local provider configuration; model identity is not independently attested"
		} else {
			decisionDir := filepath.Join(state.Output, "decisions", "000001-rsi_meta_evolution")
			acceptedPath := filepath.Join(decisionDir, "accepted.json")
			acceptedRaw, err := readDecision(acceptedPath)
			if err != nil {
				return nil, err
			}
			decisionRequestRaw, err := readDecision(filepath.Join(decisionDir, "request.json"))
			if err != nil {
				return nil, err
			}
			decisionResponseRaw, err := readDecision(filepath.Join(decisionDir, "response.json"))
			if err != nil {
				return nil, err
			}
			var accepted struct {
				RequestSHA256  string `json:"request_sha256"`
				ResponseSHA256 string `json:"response_sha256"`
				Reviewer       string `json:"reviewer"`
				Scope          string `json:"scope"`
			}
			if err := decodeDecision(acceptedRaw, &accepted); err != nil ||
				!directorMonitorHash.MatchString(accepted.RequestSHA256) ||
				!directorMonitorHash.MatchString(accepted.ResponseSHA256) ||
				accepted.RequestSHA256 != digest(decisionRequestRaw) || accepted.ResponseSHA256 != digest(decisionResponseRaw) ||
				strings.TrimSpace(accepted.Reviewer) == "" || accepted.Scope == "" {
				return nil, errors.New("invalid external decision acceptance receipt")
			}
			state.Reviewer, state.DecisionScope = accepted.Reviewer, accepted.Scope
			state.DecisionReceiptSHA = digest(acceptedRaw)
		}
	case "rsi-meta-evaluate":
		if !directorMonitorHash.MatchString(state.RequestSHA) || state.ProviderIdentity == "" {
			return nil, errors.New("invalid RSI evaluation phase state")
		}
		requestRaw, err := readDecision(filepath.Join(state.Output, "request.json"))
		if err != nil || digest(requestRaw) != state.RequestSHA {
			return nil, errors.New("source evidence changed before evaluation")
		}
		proposalRaw, err := readDecision(filepath.Join(state.Output, "proposal.json"))
		if err != nil {
			return nil, err
		}
		var proposal rsiMetaProposal
		if err := decodeDecision(proposalRaw, &proposal); err != nil {
			return nil, err
		}
		if err := validateRSIMetaProposal(state.RequestSHA, proposal); err != nil {
			return nil, err
		}
		if _, err := runPython("evaluate"); err != nil {
			return nil, fmt.Errorf("evaluate frozen meta-research proposal: %w", err)
		}
		evaluationRaw, err := readDecision(filepath.Join(state.Output, "evaluation.json"))
		if err != nil {
			return nil, err
		}
		var evaluation map[string]json.RawMessage
		if err := json.Unmarshal(evaluationRaw, &evaluation); err != nil {
			return nil, err
		}
		var schema, gotRequest, gotProposal string
		if json.Unmarshal(evaluation["schema"], &schema) != nil ||
			json.Unmarshal(evaluation["request_sha256"], &gotRequest) != nil ||
			json.Unmarshal(evaluation["proposal_sha256"], &gotProposal) != nil ||
			string(evaluation["promotion_allowed"]) != "false" ||
			schema != "agentfactory.rsi-meta-agent-evaluation/v1" ||
			gotRequest != state.RequestSHA || gotProposal != digest(proposalRaw) {
			return nil, errors.New("meta evaluation does not match frozen request/proposal or attempted promotion")
		}
		receipt := map[string]any{
			"schema":                  "agentfactory.rsi-meta-agent-receipt/v1",
			"provider":                state.ProviderIdentity,
			"reviewer":                state.Reviewer,
			"decision_scope":          state.DecisionScope,
			"decision_receipt_sha256": state.DecisionReceiptSHA,
			"request_sha256":          state.RequestSHA,
			"proposal_sha256":         gotProposal,
			"script_sha256":           state.ScriptSHA,
			"evaluation_sha256":       digest(evaluationRaw),
			"promotion_allowed":       false,
		}
		if state.EndpointSHA != "" {
			receipt["endpoint_sha256"] = state.EndpointSHA
		}
		if err := writeDecision(filepath.Join(state.Output, "receipt.json"), receipt); err != nil {
			return nil, err
		}
		state.EvaluationSHA = digest(evaluationRaw)
	default:
		return nil, fmt.Errorf("unknown RSI campaign stage %q", stage)
	}
	return json.Marshal(state)
}

func runRSIMetaEvolution(args []string) error {
	fs := flag.NewFlagSet("rsi-meta-evolve", flag.ContinueOnError)
	output := fs.String("output", "", "new private meta-evolution experiment directory")
	python := fs.String("python", "python3", "Python 3 executable")
	script := fs.String("script", "tools/research/rsi_meta_agent.py", "trusted RSI meta experiment script")
	decisionMode := fs.String("decision-provider", "local", "local or external")
	decisionWait := fs.Duration("decision-wait", 5*time.Minute, "maximum wait for the research-method proposal")
	minutes := fs.Int("minutes", 30, "total experiment deadline in minutes (1..45)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *output == "" || *decisionWait <= 0 || *decisionWait > 15*time.Minute ||
		*minutes < 1 || *minutes > 45 || (*decisionMode != "local" && *decisionMode != "external") {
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
	solverBytes, err := os.ReadFile(filepath.Join(filepath.Dir(scriptPath), "rsi_meta_experiment.py"))
	if err != nil {
		return fmt.Errorf("RSI solver and oracle source: %w", err)
	}
	out, err := filepath.Abs(*output)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(out), 0700); err != nil {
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
	state := rsiMetaRunState{
		Output: out, Python: py, Script: scriptPath, ScriptSHA: digest(scriptBytes), SolverSHA: digest(solverBytes),
		DecisionMode: *decisionMode, DecisionWaitNanos: int64(*decisionWait),
	}
	initial, err := json.Marshal(state)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(*minutes)*time.Minute)
	defer cancel()
	stages := []string{"rsi-meta-prepare", "rsi-meta-decide", "rsi-meta-evaluate"}
	proposal, handlers := directorCycleGraph(stages, runRSIMetaStage)
	results, _, err := executeBoundProductionParallel(ctx, proposal, "director",
		productionValues{"state": initial}, handlers, time.Duration(*minutes)*time.Minute, 1)
	if err != nil {
		return err
	}
	finalRaw, ok := results["rsi-meta-evaluate"]["state"]
	if !ok {
		return errors.New("StepHarbor omitted the RSI evaluation stage")
	}
	var final rsiMetaRunState
	if err := decodeDecision(finalRaw, &final); err != nil || !directorMonitorHash.MatchString(final.EvaluationSHA) {
		return errors.New("invalid StepHarbor RSI terminal state")
	}
	evaluationRaw, err := readDecision(filepath.Join(out, "evaluation.json"))
	if err != nil || digest(evaluationRaw) != final.EvaluationSHA {
		return errors.New("StepHarbor terminal evaluation receipt mismatch")
	}
	_, err = os.Stdout.Write(evaluationRaw)
	if err == nil {
		_, err = os.Stdout.Write([]byte("\n"))
	}
	return err
}
