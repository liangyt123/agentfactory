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
	"strconv"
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
	Generation          int             `json:"generation"`
	Protocol            json.RawMessage `json:"protocol"`
	ProtocolSHA256      string          `json:"protocol_sha256"`
	HistorySHA256       string          `json:"history_sha256"`
	SourceEvidence      json.RawMessage `json:"source_evidence"`
	SourceSummary       json.RawMessage `json:"source_summary"`
	PriorSourceReports  json.RawMessage `json:"prior_source_reports"`
	AllowedMethodSchema json.RawMessage `json:"allowed_method_schema"`
	Instruction         string          `json:"instruction"`
}

type rsiMetaGenerationRecord struct {
	Generation         int           `json:"generation"`
	Method             rsiMetaMethod `json:"method"`
	Hypothesis         string        `json:"hypothesis"`
	RequestSHA256      string        `json:"request_sha256"`
	ProposalSHA256     string        `json:"proposal_sha256"`
	HistorySHA256      string        `json:"history_sha256"`
	SourceReportSHA256 string        `json:"source_report_sha256"`
	ProviderIdentity   string        `json:"provider_identity"`
	Reviewer           string        `json:"reviewer"`
	DecisionScope      string        `json:"decision_scope"`
	DecisionReceiptSHA string        `json:"decision_receipt_sha256,omitempty"`
	EndpointSHA256     string        `json:"endpoint_sha256,omitempty"`
	SourceDelta        float64       `json:"source_delta"`
	SourceCI95         []float64     `json:"source_ci95"`
	SourcePerSeed      []float64     `json:"source_per_seed"`
	SourcePositive     int           `json:"source_positive"`
	SourceNegative     int           `json:"source_negative"`
	SourceTies         int           `json:"source_ties"`
}

type rsiMetaRunState struct {
	Output            string                    `json:"output"`
	Python            string                    `json:"python"`
	Script            string                    `json:"script"`
	ScriptSHA256      string                    `json:"script_sha256"`
	SolverSHA256      string                    `json:"solver_sha256"`
	DecisionMode      string                    `json:"decision_mode"`
	DecisionWaitNanos int64                     `json:"decision_wait_ns"`
	Generations       int                       `json:"generations"`
	History           []rsiMetaGenerationRecord `json:"history"`
	Current           *rsiMetaGenerationRecord  `json:"current,omitempty"`
	CurrentRequestSHA string                    `json:"current_request_sha256,omitempty"`
	CurrentHistorySHA string                    `json:"current_history_sha256,omitempty"`
	EvaluationSHA256  string                    `json:"evaluation_sha256,omitempty"`
}

const rsiMetaSeedsPerGeneration = 8

func sameRSIMetaMethod(a, b rsiMetaMethod) bool {
	if a.Selection != b.Selection || a.Radius != b.Radius ||
		a.BeamWidth != b.BeamWidth || a.FailureWeight != b.FailureWeight ||
		len(a.Operators) != len(b.Operators) {
		return false
	}
	for i := range a.Operators {
		if a.Operators[i] != b.Operators[i] {
			return false
		}
	}
	return true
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

func parseRSIMetaStage(stage string) (string, int, error) {
	if stage == "rsi-meta-final-evaluate" {
		return "final-evaluate", 0, nil
	}
	for _, kind := range []string{"prepare", "decide", "source-evaluate"} {
		prefix := "rsi-meta-" + kind + "-"
		if strings.HasPrefix(stage, prefix) {
			generation, err := strconv.Atoi(strings.TrimPrefix(stage, prefix))
			if err != nil || generation < 1 || generation > 5 {
				return "", 0, errors.New("invalid RSI generation stage")
			}
			return kind, generation, nil
		}
	}
	return "", 0, fmt.Errorf("unknown RSI campaign stage %q", stage)
}

func runRSIMetaStage(ctx context.Context, stage string, raw json.RawMessage, provider *decisionProvider) (json.RawMessage, error) {
	var state rsiMetaRunState
	if err := decodeDecision(raw, &state); err != nil {
		return nil, err
	}
	if state.Output == "" || !filepath.IsAbs(state.Output) || state.Script == "" || !filepath.IsAbs(state.Script) ||
		!directorMonitorHash.MatchString(state.ScriptSHA256) || !directorMonitorHash.MatchString(state.SolverSHA256) ||
		state.DecisionWaitNanos <= 0 || state.Generations < 1 || state.Generations > 5 ||
		len(state.History) > state.Generations {
		return nil, errors.New("invalid RSI campaign state")
	}
	outputInfo, err := os.Lstat(state.Output)
	if err != nil || !outputInfo.IsDir() || outputInfo.Mode().Perm()&0077 != 0 {
		return nil, errors.New("RSI campaign output must remain a private, non-symlink directory")
	}
	scriptBytes, err := os.ReadFile(state.Script)
	if err != nil || digest(scriptBytes) != state.ScriptSHA256 {
		return nil, errors.New("RSI experiment script changed during campaign")
	}
	solverBytes, err := os.ReadFile(filepath.Join(filepath.Dir(state.Script), "rsi_meta_experiment.py"))
	if err != nil || digest(solverBytes) != state.SolverSHA256 {
		return nil, errors.New("RSI solver or oracle changed during campaign")
	}
	runPython := func(phase string, extra ...string) ([]byte, error) {
		args := []string{"-I", state.Script, phase, "--out", state.Output}
		args = append(args, extra...)
		cmd := exec.CommandContext(ctx, state.Python, args...)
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
	kind, generation, err := parseRSIMetaStage(stage)
	if err != nil {
		return nil, err
	}
	if kind != "final-evaluate" && generation > state.Generations {
		return nil, errors.New("RSI stage exceeds configured generation count")
	}
	historyPath := func(g int) string {
		return filepath.Join(state.Output, fmt.Sprintf("history-%03d.json", g))
	}
	requestPath := func(g int) string {
		return filepath.Join(state.Output, fmt.Sprintf("request-%03d.json", g))
	}
	proposalPath := func(g int) string {
		return filepath.Join(state.Output, fmt.Sprintf("proposal-%03d.json", g))
	}
	switch kind {
	case "prepare":
		if generation != len(state.History)+1 || state.Current != nil ||
			state.CurrentRequestSHA != "" || state.EvaluationSHA256 != "" {
			return nil, errors.New("RSI generation preparation is out of sequence")
		}
		history := state.History
		if history == nil {
			history = []rsiMetaGenerationRecord{}
		}
		if err := writeDecision(historyPath(generation), history); err != nil {
			return nil, err
		}
		historyRaw, err := readDecision(historyPath(generation))
		if err != nil {
			return nil, err
		}
		historySHA := digest(historyRaw)
		if _, err := runPython("prepare", "--generation", strconv.Itoa(generation), "--history", historyPath(generation)); err != nil {
			return nil, fmt.Errorf("prepare RSI generation %d: %w", generation, err)
		}
		requestRaw, err := readDecision(requestPath(generation))
		if err != nil {
			return nil, err
		}
		var request rsiMetaRequest
		if err := decodeDecision(requestRaw, &request); err != nil {
			return nil, err
		}
		var protocol any
		if err := json.Unmarshal(request.Protocol, &protocol); err != nil {
			return nil, err
		}
		canonicalProtocol, err := json.Marshal(protocol)
		if err != nil || digest(canonicalProtocol) != request.ProtocolSHA256 {
			return nil, errors.New("RSI request protocol digest mismatch")
		}
		var prior []rsiMetaGenerationRecord
		if err := json.Unmarshal(request.PriorSourceReports, &prior); err != nil {
			return nil, err
		}
		expectedHistory, err := json.Marshal(history)
		if err != nil {
			return nil, err
		}
		actualHistory, err := json.Marshal(prior)
		if err != nil || string(actualHistory) != string(expectedHistory) {
			return nil, errors.New("RSI request prior source history does not match frozen history")
		}
		if request.Schema != "agentfactory.rsi-meta-agent-request/v2" || request.Generation != generation ||
			!directorMonitorHash.MatchString(request.ProtocolSHA256) || request.HistorySHA256 != historySHA ||
			len(request.SourceEvidence) == 0 || len(request.SourceEvidence) > 768<<10 ||
			len(request.SourceSummary) == 0 || len(request.PriorSourceReports) == 0 ||
			len(request.AllowedMethodSchema) == 0 {
			return nil, errors.New("invalid or incomplete source-only RSI generation request")
		}
		state.CurrentRequestSHA = digest(requestRaw)
		state.CurrentHistorySHA = historySHA

	case "decide":
		if generation != len(state.History)+1 || state.Current != nil ||
			!directorMonitorHash.MatchString(state.CurrentRequestSHA) || provider == nil {
			return nil, errors.New("RSI generation decision is out of sequence")
		}
		requestRaw, err := readDecision(requestPath(generation))
		if err != nil || digest(requestRaw) != state.CurrentRequestSHA {
			return nil, errors.New("source evidence changed before generation decision")
		}
		prompt := "You are the meta-researcher in generation " + strconv.Itoa(generation) +
			" of a bounded recursive research-method refinement process. Improve the research method using only the current calibration evidence and prior generation source-only reports. Inspect per-seed deltas, confidence intervals, wins, losses and ties; prefer robust patterns over one-seed gains. " +
			"Do not request, infer, or mention final transfer tasks, seeds, scores, or results. The final independent evaluation occurs only after every generation proposal is frozen.\n\n" +
			"Return exactly this JSON object:\n" +
			"{\"schema\":\"agentfactory.rsi-meta-agent-proposal/v1\",\"request_sha256\":\"<exact request SHA256>\",\"method\":{\"operators\":[\"local_mutation\"],\"selection\":\"greedy\",\"radius\":1,\"beam_width\":1,\"failure_weight\":0},\"hypothesis\":\"A falsifiable reason this method should improve source research efficiency or transfer.\"}\n\n" +
			"Allowed operators: local_mutation, frontier_expansion, adaptive_radius, coordinate_crossover. Compose 1..4 distinct operators. Selection is greedy or beam. Radius is 1..8. Beam width is 1..4 (must be 1 for greedy). Failure weight is 0..50. Each candidate uses the same fixed 15-probe budget. A no-op is valid. Do not write code, shell commands, paths, or executable payloads. The evaluator, task split, seeds, budgets, and promotion gate are immutable.\n\n" +
			"Current generation request and prior source-only history:\n" + string(requestRaw) +
			"\nExact request SHA256: " + state.CurrentRequestSHA
		proposal, err := decideJSON[rsiMetaProposal](ctx, provider, "rsi_meta_evolution", prompt,
			func(p rsiMetaProposal) error { return validateRSIMetaProposal(state.CurrentRequestSHA, p) })
		if err != nil {
			return nil, err
		}
		if err := validateRSIMetaProposal(state.CurrentRequestSHA, proposal); err != nil {
			return nil, err
		}
		proposalRaw, err := json.MarshalIndent(proposal, "", "  ")
		if err != nil {
			return nil, err
		}
		if err := writeDecision(proposalPath(generation), proposal); err != nil {
			return nil, err
		}
		record := rsiMetaGenerationRecord{
			Generation: generation, Method: proposal.Method, Hypothesis: proposal.Hypothesis,
			RequestSHA256: state.CurrentRequestSHA, ProposalSHA256: digest(proposalRaw),
			HistorySHA256: state.CurrentHistorySHA, ProviderIdentity: provider.identity(),
		}
		if provider.local != nil {
			record.EndpointSHA256 = digest([]byte(provider.local.Endpoint))
			record.Reviewer = provider.identity()
			record.DecisionScope = "local provider configuration; model identity is not independently attested"
		} else {
			decisionDir := filepath.Join(state.Output, "decisions", fmt.Sprintf("%06d-rsi_meta_evolution", generation))
			acceptedRaw, err := readDecision(filepath.Join(decisionDir, "accepted.json"))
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
				accepted.RequestSHA256 != digest(decisionRequestRaw) ||
				accepted.ResponseSHA256 != digest(decisionResponseRaw) ||
				strings.TrimSpace(accepted.Reviewer) == "" || accepted.Scope == "" {
				return nil, errors.New("invalid external decision acceptance receipt")
			}
			record.Reviewer, record.DecisionScope = accepted.Reviewer, accepted.Scope
			record.DecisionReceiptSHA = digest(acceptedRaw)
		}
		state.Current = &record

	case "source-evaluate":
		if generation != len(state.History)+1 || state.Current == nil ||
			state.Current.Generation != generation || state.Current.RequestSHA256 != state.CurrentRequestSHA ||
			state.Current.HistorySHA256 != state.CurrentHistorySHA {
			return nil, errors.New("RSI source evaluation is out of sequence")
		}
		requestRaw, err := readDecision(requestPath(generation))
		if err != nil || digest(requestRaw) != state.Current.RequestSHA256 {
			return nil, errors.New("generation request changed before source evaluation")
		}
		proposalRaw, err := readDecision(proposalPath(generation))
		if err != nil || digest(proposalRaw) != state.Current.ProposalSHA256 {
			return nil, errors.New("generation proposal changed before source evaluation")
		}
		if _, err := runPython("source-evaluate", "--generation", strconv.Itoa(generation), "--history", historyPath(generation)); err != nil {
			return nil, fmt.Errorf("evaluate RSI generation %d on source tasks: %w", generation, err)
		}
		reportRaw, err := readDecision(filepath.Join(state.Output, fmt.Sprintf("source-report-%03d.json", generation)))
		if err != nil {
			return nil, err
		}
		var report struct {
			Schema         string        `json:"schema"`
			Generation     int           `json:"generation"`
			RequestSHA256  string        `json:"request_sha256"`
			ProposalSHA256 string        `json:"proposal_sha256"`
			HistorySHA256  string        `json:"history_sha256"`
			Method         rsiMetaMethod `json:"method"`
			Hypothesis     string        `json:"hypothesis"`
			Paired         struct {
				Mean     float64   `json:"mean"`
				CI95     []float64 `json:"ci95"`
				PerSeed  []float64 `json:"per_seed"`
				Positive int       `json:"positive"`
				Negative int       `json:"negative"`
				Ties     int       `json:"ties"`
			} `json:"paired"`
			PromotionAllowed bool `json:"promotion_allowed"`
		}
		if err := json.Unmarshal(reportRaw, &report); err != nil ||
			report.Schema != "agentfactory.rsi-meta-source-generation/v1" ||
			report.Generation != generation || report.RequestSHA256 != state.Current.RequestSHA256 ||
			report.ProposalSHA256 != state.Current.ProposalSHA256 || report.HistorySHA256 != state.Current.HistorySHA256 ||
			!sameRSIMetaMethod(report.Method, state.Current.Method) || report.Hypothesis != state.Current.Hypothesis ||
			report.PromotionAllowed || len(report.Paired.CI95) != 2 || len(report.Paired.PerSeed) != rsiMetaSeedsPerGeneration ||
			report.Paired.Mean < -1.000001 || report.Paired.Mean > 1.000001 ||
			report.Paired.CI95[0] < -1.000001 || report.Paired.CI95[0] > 1.000001 ||
			report.Paired.CI95[1] < -1.000001 || report.Paired.CI95[1] > 1.000001 ||
			report.Paired.CI95[0] > report.Paired.CI95[1] {
			return nil, errors.New("invalid or unmatched source-only generation report")
		}
		var sum float64
		var positive, negative, ties int
		for _, delta := range report.Paired.PerSeed {
			if delta < -1.000001 || delta > 1.000001 {
				return nil, errors.New("source generation delta outside score range")
			}
			sum += delta
			switch {
			case delta > 1e-12:
				positive++
			case delta < -1e-12:
				negative++
			default:
				ties++
			}
		}
		if positive != report.Paired.Positive || negative != report.Paired.Negative ||
			ties != report.Paired.Ties || positive+negative+ties != rsiMetaSeedsPerGeneration ||
			sum/float64(rsiMetaSeedsPerGeneration)-report.Paired.Mean > 1e-9 ||
			report.Paired.Mean-sum/float64(rsiMetaSeedsPerGeneration) > 1e-9 {
			return nil, errors.New("source generation aggregate does not match paired seed deltas")
		}
		state.Current.SourceReportSHA256 = digest(reportRaw)
		state.Current.SourceDelta = report.Paired.Mean
		state.Current.SourceCI95 = append([]float64(nil), report.Paired.CI95...)
		state.Current.SourcePerSeed = append([]float64(nil), report.Paired.PerSeed...)
		state.Current.SourcePositive = report.Paired.Positive
		state.Current.SourceNegative = report.Paired.Negative
		state.Current.SourceTies = report.Paired.Ties
		state.History = append(state.History, *state.Current)
		state.Current = nil
		state.CurrentRequestSHA = ""
		state.CurrentHistorySHA = ""

	case "final-evaluate":
		if len(state.History) != state.Generations || state.Current != nil ||
			state.CurrentRequestSHA != "" || state.CurrentHistorySHA != "" || state.EvaluationSHA256 != "" {
			return nil, errors.New("final RSI evaluation requires all frozen generation proposals")
		}
		historyPath := filepath.Join(state.Output, "history-final.json")
		if err := writeDecision(historyPath, state.History); err != nil {
			return nil, err
		}
		historyRaw, err := readDecision(historyPath)
		if err != nil {
			return nil, err
		}
		historySHA := digest(historyRaw)
		if _, err := runPython("final-evaluate", "--history", historyPath); err != nil {
			return nil, fmt.Errorf("evaluate all frozen RSI generations on independent transfer tasks: %w", err)
		}
		evaluationRaw, err := readDecision(filepath.Join(state.Output, "evaluation.json"))
		if err != nil {
			return nil, err
		}
		var evaluation struct {
			Schema                      string `json:"schema"`
			HistorySHA256               string `json:"history_sha256"`
			GenerationCount             int    `json:"generation_count"`
			PromotionAllowed            bool   `json:"promotion_allowed"`
			FinalTransferVisibleToModel bool   `json:"final_transfer_visible_to_model"`
		}
		if err := json.Unmarshal(evaluationRaw, &evaluation); err != nil ||
			evaluation.Schema != "agentfactory.rsi-meta-multi-generation-evaluation/v1" ||
			evaluation.HistorySHA256 != historySHA || evaluation.GenerationCount != state.Generations ||
			evaluation.PromotionAllowed || evaluation.FinalTransferVisibleToModel {
			return nil, errors.New("invalid final multi-generation evaluation or promotion gate")
		}
		receipt := map[string]any{
			"schema":                          "agentfactory.rsi-meta-multi-generation-receipt/v1",
			"generation_count":                state.Generations,
			"generations":                     state.History,
			"history_sha256":                  historySHA,
			"script_sha256":                   state.ScriptSHA256,
			"solver_sha256":                   state.SolverSHA256,
			"evaluation_sha256":               digest(evaluationRaw),
			"promotion_allowed":               false,
			"final_transfer_visible_to_model": false,
		}
		if err := writeDecision(filepath.Join(state.Output, "receipt.json"), receipt); err != nil {
			return nil, err
		}
		state.EvaluationSHA256 = digest(evaluationRaw)
	}
	return json.Marshal(state)
}

func runRSIMetaEvolution(args []string) error {
	fs := flag.NewFlagSet("rsi-meta-evolve", flag.ContinueOnError)
	output := fs.String("output", "", "new private multi-generation experiment directory")
	python := fs.String("python", "python3", "Python 3 executable")
	script := fs.String("script", "tools/research/rsi_meta_agent.py", "trusted RSI meta experiment script")
	decisionMode := fs.String("decision-provider", "local", "local or external")
	decisionWait := fs.Duration("decision-wait", 5*time.Minute, "maximum wait for each generation proposal")
	generations := fs.Int("generations", 3, "number of recursive source-only generations (1..5)")
	minutes := fs.Int("minutes", 45, "total experiment deadline in minutes (1..90)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *output == "" || *decisionWait <= 0 || *decisionWait > 15*time.Minute ||
		*generations < 1 || *generations > 5 || *minutes < 1 || *minutes > 90 ||
		(*decisionMode != "local" && *decisionMode != "external") {
		return errors.New("invalid RSI multi-generation options")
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
	if err := os.Mkdir(out, 0700); err != nil {
		return err
	}
	state := rsiMetaRunState{
		Output: out, Python: py, Script: scriptPath,
		ScriptSHA256: digest(scriptBytes), SolverSHA256: digest(solverBytes),
		DecisionMode: *decisionMode, DecisionWaitNanos: int64(*decisionWait),
		Generations: *generations, History: []rsiMetaGenerationRecord{},
	}
	initial, err := json.Marshal(state)
	if err != nil {
		return err
	}
	provider, err := newDecisionProvider(*decisionMode, *decisionWait)
	if err != nil {
		return err
	}
	if err := provider.bind(out); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(*minutes)*time.Minute)
	defer cancel()
	stages := make([]string, 0, *generations*3+1)
	for generation := 1; generation <= *generations; generation++ {
		suffix := fmt.Sprintf("%03d", generation)
		stages = append(stages,
			"rsi-meta-prepare-"+suffix,
			"rsi-meta-decide-"+suffix,
			"rsi-meta-source-evaluate-"+suffix,
		)
	}
	stages = append(stages, "rsi-meta-final-evaluate")
	proposal, handlers := directorCycleGraph(stages, func(ctx context.Context, stage string, raw json.RawMessage) (json.RawMessage, error) {
		return runRSIMetaStage(ctx, stage, raw, provider)
	})
	results, _, err := executeBoundProductionParallel(ctx, proposal, "director",
		productionValues{"state": initial}, handlers, time.Duration(*minutes)*time.Minute, 1)
	if err != nil {
		return err
	}
	finalRaw, ok := results["rsi-meta-final-evaluate"]["state"]
	if !ok {
		return errors.New("StepHarbor omitted the final RSI generation evaluation stage")
	}
	var final rsiMetaRunState
	if err := decodeDecision(finalRaw, &final); err != nil ||
		len(final.History) != *generations || !directorMonitorHash.MatchString(final.EvaluationSHA256) {
		return errors.New("invalid StepHarbor RSI multi-generation terminal state")
	}
	evaluationRaw, err := readDecision(filepath.Join(out, "evaluation.json"))
	if err != nil || digest(evaluationRaw) != final.EvaluationSHA256 {
		return errors.New("StepHarbor terminal multi-generation evaluation receipt mismatch")
	}
	_, err = os.Stdout.Write(evaluationRaw)
	if err == nil {
		_, err = os.Stdout.Write([]byte("\n"))
	}
	return err
}
