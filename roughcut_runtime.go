package main

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

//go:embed tools/asr/faster_whisper_asr.py
var roughCutASRScript []byte

type cutRuntimeCase struct {
	Source   string       `json:"source"`
	Feedback artifact.Ref `json:"feedback"`
}

type cutRuntimeCaseResult struct {
	SourceSHA256 string                            `json:"source_sha256"`
	Feedback     artifact.Ref                      `json:"feedback"`
	Policy       artifact.Ref                      `json:"policy"`
	Approval     artifact.Ref                      `json:"approval"`
	Score        cutPreferenceScore                `json:"score"`
	Render       *videoingest.RoughCutReceipt      `json:"render,omitempty"`
	Transcript   *artifact.Ref                     `json:"transcript,omitempty"`
	Speech       *videoingest.RoughCutSpeechReview `json:"speech,omitempty"`
	Seams        []videoingest.SeamObservation     `json:"seams,omitempty"`
	Passed       bool                              `json:"passed"`
	Failure      string                            `json:"failure,omitempty"`
}

type cutRuntimeComparison struct {
	ASRScriptSHA256 string                 `json:"asr_script_sha256"`
	SchemaVersion   string                 `json:"schema_version"`
	Scope           string                 `json:"scope"`
	Baseline        artifact.Ref           `json:"baseline"`
	Candidate       artifact.Ref           `json:"candidate"`
	BaselineRuns    []cutRuntimeCaseResult `json:"baseline_runs"`
	CandidateRuns   []cutRuntimeCaseResult `json:"candidate_runs"`
	Decision        string                 `json:"decision"`
}

func scoreRuntimeCuts(rows []cutHumanDecision, ids []string) cutPreferenceScore {
	var out cutPreferenceScore
	selected := map[string]bool{}
	for _, id := range ids {
		selected[id] = true
	}
	for _, row := range rows {
		switch {
		case row.Decision == "delete" && selected[row.ID]:
			out.TruePositive++
		case row.Decision == "delete":
			out.FalseNegative++
		case selected[row.ID]:
			out.FalsePositive++
		default:
			out.TrueNegative++
		}
	}
	return out
}

// A complete paired evaluation is required. A failed quality gate is an
// observed regression; unavailable tools or missing evidence are incomplete.
func completeRuntimeCase(item cutRuntimeCaseResult) bool {
	if item.Failure == "edl_rejected" && !item.Passed {
		return true
	}
	return item.Render != nil && item.Speech != nil && item.Transcript != nil &&
		item.Seams != nil && (item.Passed || item.Failure == "speech_or_acoustic_gate_failed")
}

func decideRuntimeComparison(report cutRuntimeComparison, expected int, activeChild bool) string {
	if expected < 2 || len(report.BaselineRuns) != expected || len(report.CandidateRuns) != expected {
		return "incomplete"
	}
	baseSafe, childSafe, noRegression, improved, regression := true, true, true, false, false
	for i, b := range report.BaselineRuns {
		c := report.CandidateRuns[i]
		if b.SourceSHA256 == "" || b.SourceSHA256 != c.SourceSHA256 || b.Feedback != c.Feedback ||
			b.Policy != report.Baseline || c.Policy != report.Candidate || !completeRuntimeCase(b) || !completeRuntimeCase(c) {
			return "incomplete"
		}
		bOK := b.Passed && b.Score.FalsePositive == 0
		cOK := c.Passed && c.Score.FalsePositive == 0
		baseSafe = baseSafe && bOK
		childSafe = childSafe && cOK
		noRegression = noRegression && (!bOK || cOK) && c.Score.FalseNegative <= b.Score.FalseNegative
		improved = improved || (!bOK && cOK) || c.Score.FalseNegative < b.Score.FalseNegative
		regression = regression || (bOK && !cOK) || c.Score.FalseNegative > b.Score.FalseNegative
	}
	if activeChild {
		if baseSafe && regression {
			return "rollback"
		}
	} else if childSafe && noRegression && improved {
		return "promote"
	}
	return "retain_active"
}

type cutRuntimePrepared struct {
	spec cutRuntimeCase
	plan videoingest.RoughCutPlan
	rows []cutHumanDecision
	ref  artifact.Ref
}

func prepareRuntimeCases(ctx context.Context, store artifact.Store, tools videoingest.FFmpegToolchain, suite []cutRuntimeCase, forbidden map[string]bool) ([]cutRuntimePrepared, error) {
	if len(suite) < 2 || len(suite) > 8 {
		return nil, errors.New("runtime suite requires 2..8 distinct independently reviewed videos")
	}
	var out []cutRuntimePrepared
	for _, item := range suite {
		record, err := artifact.ReadJSON[cutFeedbackRecord](ctx, store, item.Feedback, maxArtifact)
		if err != nil {
			return nil, err
		}
		plan, err := artifact.ReadJSON[videoingest.RoughCutPlan](ctx, store, record.Feedback.Plan, maxArtifact)
		if err != nil {
			return nil, err
		}
		rebuilt, err := validateCutFeedback(plan, record.Feedback)
		if err != nil || !sameRecipeJSON(record, rebuilt) || len(plan.Candidates) == 0 {
			return nil, errors.New("invalid or empty independent feedback")
		}
		if forbidden[plan.Source.SHA256] {
			return nil, errors.New("runtime suite overlaps training, a previous evaluation or another case")
		}
		forbidden[plan.Source.SHA256] = true
		speech, err := artifact.ReadJSON[videoingest.Speech](ctx, store, plan.Transcript, maxArtifact)
		if err != nil {
			return nil, err
		}
		fresh, err := videoingest.PlanRoughCut(ctx, item.Source, tools, speech, plan.Transcript, plan.Policy)
		if err != nil || !sameRecipeJSON(fresh, plan) {
			return nil, errors.New("held-out plan does not match measured original source")
		}
		out = append(out, cutRuntimePrepared{spec: item, plan: plan, rows: record.Feedback.Decisions, ref: record.Feedback.Plan})
	}
	return out, nil
}

func runRuntimeCutCase(ctx context.Context, store artifact.Store, tools videoingest.FFmpegToolchain, item cutRuntimePrepared, policy cutRuntimePolicy, ref artifact.Ref, dir, python, script, model string) (cutRuntimeCaseResult, error) {
	out := cutRuntimeCaseResult{SourceSHA256: item.plan.Source.SHA256, Feedback: item.spec.Feedback, Policy: ref}
	ids := selectRuntimeCuts(item.plan, policy)
	out.Score = scoreRuntimeCuts(item.rows, ids)
	var err error
	out.Approval, err = saveJSON(ctx, store, videoingest.CutApproval{Plan: item.ref, IDs: ids})
	if err != nil {
		return out, err
	}
	if _, err := videoingest.BuildRoughCutEDL(item.plan, ids); err != nil {
		out.Failure = "edl_rejected"
		return out, nil
	}
	receipt, err := videoingest.RenderRoughCut(ctx, item.spec.Source, dir, tools, item.plan, ids)
	if err != nil {
		out.Failure = "render_incomplete"
		return out, err
	}
	out.Render = &receipt
	video, srt := filepath.Join(dir, "roughcut.mp4"), filepath.Join(dir, "roughcut.srt")
	asrDir := filepath.Join(dir, "reasr")
	original, err := artifact.ReadJSON[videoingest.Speech](ctx, store, item.plan.Transcript, maxArtifact)
	if err != nil {
		return out, err
	}
	cmd := exec.CommandContext(ctx, python, script, "--source", video, "--model-dir", model,
		"--language", original.Language, "--device", "cpu", "--compute-type", "int8", "--output", asrDir)
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	if err := cmd.Run(); err != nil {
		out.Failure = "output_asr_incomplete"
		return out, err
	}
	var speech videoingest.Speech
	if err := decodeCutFile(filepath.Join(asrDir, "transcript.json"), &speech); err != nil {
		return out, err
	}
	review, err := videoingest.ReviewRoughCutSpeech(ctx, video, srt, tools, item.plan, ids, receipt, speech)
	if err != nil {
		return out, err
	}
	asrRef, err := saveJSON(ctx, store, speech)
	if err != nil {
		return out, err
	}
	out.Transcript, out.Speech = &asrRef, &review
	out.Seams, err = videoingest.CheckRoughCutSeams(ctx, video, tools, receipt)
	if err != nil {
		return out, err
	}
	out.Passed = review.Status == "retained_text_agrees_with_output_asr"
	for _, seam := range out.Seams {
		out.Passed = out.Passed && seam.Passed
	}
	if !out.Passed {
		out.Failure = "speech_or_acoustic_gate_failed"
	}
	return out, nil
}

func runRoughCutRuntime(argsCommand string, args []string) error {
	fs := flag.NewFlagSet(argsCommand, flag.ContinueOnError)
	head := fs.String("catalog", "data/roughcut-runtime.json", "local runtime catalog head")
	dir := fs.String("artifacts", "data/artifacts", "private artifact store")
	training := fs.String("training", "", "training feedback reference array")
	candidate := fs.String("candidate", "", "candidate runtime policy reference")
	suitePath := fs.String("suite", "", "independently reviewed source/feedback array")
	output := fs.String("output", "", "new private evaluation directory")
	python := fs.String("python", "python3", "trusted local Python executable")
	model := fs.String("model-dir", "", "already installed local ASR model")
	from := fs.String("from", "", "immutable rough cut plan reference")
	reconcile := fs.Bool("reconcile", false, "authorize automatic runtime policy promotion or rollback")
	authorize := fs.Bool("authorize", false, "explicitly authorize selected active policy cuts")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("unexpected runtime arguments")
	}
	store, err := artifact.NewFilesystem(*dir, maxArtifact)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
	defer cancel()
	catalog, previous, err := loadCutRuntimeCatalog(ctx, store, *head)
	if err != nil {
		return err
	}
	emit := func(v any) error { return json.NewEncoder(os.Stdout).Encode(v) }
	if argsCommand == "roughcut-runtime-init" {
		if previous != nil {
			return errors.New("runtime catalog already initialized")
		}
		ref, err := saveJSON(ctx, store, cutRuntimePolicy{SchemaVersion: "agentfactory.roughcut-runtime-policy/v1", Version: 1, Kinds: []string{}})
		if err != nil {
			return err
		}
		catalog = cutRuntimeCatalog{SchemaVersion: "agentfactory.roughcut-runtime-catalog/v1", Active: ref,
			History: []artifact.Ref{ref}, UsedSources: []string{}, Action: "seed_keep_all"}
		result, err := publishCutRuntimeCatalog(ctx, store, *head, previous, catalog)
		if err != nil {
			return err
		}
		return emit(result)
	}
	if previous == nil {
		return errors.New("initialize the runtime catalog first")
	}
	active, err := loadCutRuntimePolicy(ctx, store, catalog.Active)
	if err != nil {
		return err
	}
	switch argsCommand {
	case "roughcut-runtime-fit":
		var refs []artifact.Ref
		if *training == "" {
			return errors.New("runtime fit requires -training")
		}
		if err := decodeCutFile(*training, &refs); err != nil {
			return err
		}
		samples, err := loadRuntimeTraining(ctx, store, refs)
		if err != nil {
			return err
		}
		kinds, err := fitRuntimeKinds(samples)
		if err != nil || sameRecipeJSON(kinds, active.Kinds) || active.Version >= 256 {
			return errors.New("no changed bounded runtime policy")
		}
		p := cutRuntimePolicy{SchemaVersion: active.SchemaVersion, Version: active.Version + 1, Parent: &catalog.Active, Training: refs, Kinds: kinds}
		ref, err := saveJSON(ctx, store, p)
		if err != nil {
			return err
		}
		return emit(ref)
	case "roughcut-runtime-status":
		return emit(catalog)
	case "roughcut-runtime-select":
		if !*authorize || *from == "" {
			return errors.New("runtime selection requires explicit -authorize and -from")
		}
		ref, err := parseRecipeArtifactRef(*from)
		if err != nil || ref == nil {
			return errors.New("invalid roughcut plan reference")
		}
		plan, err := artifact.ReadJSON[videoingest.RoughCutPlan](ctx, store, *ref, maxArtifact)
		if err != nil {
			return err
		}
		ids := selectRuntimeCuts(plan, active)
		if _, err := videoingest.BuildRoughCutEDL(plan, ids); err != nil {
			return err
		}
		return emit(videoingest.CutApproval{Plan: *ref, IDs: ids, RuntimePolicy: &catalog.Active, RuntimeCatalog: previous})
	case "roughcut-runtime-evaluate":
	default:
		return errors.New("unknown runtime command")
	}
	if *candidate == "" || *suitePath == "" || *model == "" || *output == "" {
		return errors.New("evaluation requires -candidate, -suite, -model-dir and new -output")
	}
	ref, err := parseRecipeArtifactRef(*candidate)
	if err != nil || ref == nil {
		return errors.New("invalid runtime candidate reference")
	}
	child, err := loadCutRuntimePolicy(ctx, store, *ref)
	if err != nil || child.Parent == nil {
		return errors.New("runtime evaluation requires a direct child")
	}
	activeChild := catalog.Active == *ref
	if !activeChild && *child.Parent != catalog.Active {
		return errors.New("candidate parent is not current active policy")
	}
	if !activeChild {
		for _, old := range catalog.History {
			if old == *ref {
				return errors.New("previously retired policy cannot be replayed")
			}
		}
	}
	parent, err := loadCutRuntimePolicy(ctx, store, *child.Parent)
	if err != nil {
		return err
	}
	var suite []cutRuntimeCase
	if err := decodeCutFile(*suitePath, &suite); err != nil {
		return err
	}
	forbidden := map[string]bool{}
	for _, hash := range catalog.UsedSources {
		forbidden[hash] = true
	}
	for _, p := range []cutRuntimePolicy{parent, child} {
		if p.Version == 1 {
			continue
		}
		samples, err := loadRuntimeTraining(ctx, store, p.Training)
		if err != nil {
			return err
		}
		for _, s := range samples {
			forbidden[s.source] = true
		}
	}
	tools := videoingest.FFmpegToolchain{}
	prepared, err := prepareRuntimeCases(ctx, store, tools, suite, forbidden)
	if err != nil {
		return err
	}
	// Every newly selected kind needs coverage on two independent sources.
	// Otherwise one well-tested kind could carry an untested policy change.
	for _, kind := range child.Kinds {
		coverage := 0
		for _, item := range prepared {
			for _, c := range item.plan.Candidates {
				if c.Kind == kind {
					coverage++
					break
				}
			}
		}
		if coverage < 2 {
			return errors.New("runtime suite lacks independent coverage for selected kind: " + kind)
		}
	}
	if err := os.MkdirAll(filepath.Dir(*output), 0700); err != nil {
		return err
	}
	if err := os.Mkdir(*output, 0700); err != nil {
		return err
	}
	script := filepath.Join(*output, "trusted_asr.py")
	if err := os.WriteFile(script, roughCutASRScript, 0600); err != nil {
		return err
	}
	report := cutRuntimeComparison{SchemaVersion: "agentfactory.roughcut-runtime-comparison/v1",
		Scope:    "held_out_candidate_labels_render_asr_and_acoustic_splice_checks",
		Baseline: *child.Parent, Candidate: *ref, ASRScriptSHA256: fmt.Sprintf("%x", sha256.Sum256(roughCutASRScript))}
	for i, item := range prepared {
		b, err := runRuntimeCutCase(ctx, store, tools, item, parent, *child.Parent, filepath.Join(*output, fmt.Sprintf("case-%02d-base", i)), *python, script, *model)
		report.BaselineRuns = append(report.BaselineRuns, b)
		if err != nil {
			break
		}
		c, err := runRuntimeCutCase(ctx, store, tools, item, child, *ref, filepath.Join(*output, fmt.Sprintf("case-%02d-candidate", i)), *python, script, *model)
		report.CandidateRuns = append(report.CandidateRuns, c)
		if err != nil {
			break
		}
	}
	report.Decision = decideRuntimeComparison(report, len(prepared), activeChild)
	// All actual ASR runs must use the same provider and model identity.
	// A configuration change mid-evaluation invalidates the comparison.
	var provider, modelID string
	for _, group := range [][]cutRuntimeCaseResult{report.BaselineRuns, report.CandidateRuns} {
		for _, item := range group {
			if item.Speech == nil {
				continue
			}
			if provider == "" {
				provider, modelID = item.Speech.ASRProvider, item.Speech.ASRModel
			}
			if provider == "" || modelID == "" || item.Speech.ASRProvider != provider || item.Speech.ASRModel != modelID {
				report.Decision = "incomplete"
			}
		}
	}
	result, err := saveJSON(ctx, store, report)
	if err != nil {
		return err
	}
	if *reconcile {
		// Consume evaluated sources even on an incomplete/tied comparison.
		// Never activate a version on incomplete execution evidence.
		if len(catalog.UsedSources)+len(prepared) > 4096 {
			return errors.New("runtime catalog evaluation history budget exhausted")
		}
		for _, item := range prepared {
			catalog.UsedSources = append(catalog.UsedSources, item.plan.Source.SHA256)
		}
		switch report.Decision {
		case "promote":
			if len(catalog.History) >= 256 {
				return errors.New("runtime policy history budget exhausted")
			}
			catalog.Active = *ref
			catalog.History = append(catalog.History, *ref)
		case "rollback":
			found := false
			for _, old := range catalog.History {
				found = found || old == *child.Parent
			}
			if !found {
				return errors.New("rollback parent was never approved")
			}
			catalog.Active = *child.Parent
		}
		catalog.Evaluation, catalog.Action = &result, report.Decision
		if _, err := publishCutRuntimeCatalog(ctx, store, *head, previous, catalog); err != nil {
			return err
		}
	}
	if err := emit(result); err != nil {
		return err
	}
	if report.Decision == "incomplete" {
		return errors.New("runtime comparison incomplete; no promotion or rollback")
	}
	return nil
}
