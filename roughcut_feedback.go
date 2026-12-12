package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"sort"
	"time"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

type cutHumanDecision struct {
	ID       string `json:"id"`
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
}

type cutHumanFeedback struct {
	Plan      artifact.Ref       `json:"plan"`
	Decisions []cutHumanDecision `json:"decisions"`
}

type cutFeedbackRecord struct {
	SchemaVersion string                  `json:"schema_version"`
	Feedback      cutHumanFeedback        `json:"feedback"`
	SourceSHA256  string                  `json:"source_sha256"`
	EDL           videoingest.RoughCutEDL `json:"edl"`
}

type cutPreferenceScore struct {
	FalsePositive int `json:"false_positive"`
	FalseNegative int `json:"false_negative"`
	TruePositive  int `json:"true_positive"`
	TrueNegative  int `json:"true_negative"`
}

type cutPreferenceEvaluation struct {
	SchemaVersion string             `json:"schema_version"`
	Status        string             `json:"status"`
	Training      []artifact.Ref     `json:"training"`
	Holdout       []artifact.Ref     `json:"holdout"`
	SuggestKinds  []string           `json:"suggest_kinds"`
	Baseline      cutPreferenceScore `json:"baseline"`
	Candidate     cutPreferenceScore `json:"candidate"`
	Scope         string             `json:"scope"`
}

func validateCutFeedback(plan videoingest.RoughCutPlan, feedback cutHumanFeedback) (cutFeedbackRecord, error) {
	out := cutFeedbackRecord{SchemaVersion: "agentfactory.roughcut-feedback/v1", Feedback: feedback, SourceSHA256: plan.Source.SHA256}
	if feedback.Plan.Validate() != nil || feedback.Decisions == nil || len(feedback.Decisions) != len(plan.Candidates) ||
		len(plan.Candidates) > 512 {
		return out, errors.New("explicit complete candidate feedback required")
	}
	var approved []string
	for i, row := range feedback.Decisions {
		if row.ID != plan.Candidates[i].ID || (row.Decision != "keep" && row.Decision != "delete") || len(row.Reason) > 2048 {
			return out, errors.New("feedback IDs must match candidate order and specify keep or delete")
		}
		if row.Decision == "delete" {
			approved = append(approved, row.ID)
		}
	}
	edl, err := videoingest.BuildRoughCutEDL(plan, approved)
	if err != nil {
		return out, err
	}
	out.EDL = edl
	return out, nil
}

type cutPreferenceSample struct {
	source string
	labels map[string][]bool
}

func loadCutPreferenceSample(ctx context.Context, store artifact.Store, ref artifact.Ref) (cutPreferenceSample, error) {
	var out cutPreferenceSample
	record, err := artifact.ReadJSON[cutFeedbackRecord](ctx, store, ref, maxArtifact)
	if err != nil {
		return out, err
	}
	plan, err := artifact.ReadJSON[videoingest.RoughCutPlan](ctx, store, record.Feedback.Plan, maxArtifact)
	if err != nil {
		return out, err
	}
	recomputed, err := validateCutFeedback(plan, record.Feedback)
	if err != nil || !sameRecipeJSON(recomputed, record) || len(plan.Source.SHA256) != 64 {
		return out, errors.New("feedback record differs from its plan")
	}
	out = cutPreferenceSample{source: plan.Source.SHA256, labels: map[string][]bool{}}
	for i, row := range record.Feedback.Decisions {
		kind := plan.Candidates[i].Kind
		out.labels[kind] = append(out.labels[kind], row.Decision == "delete")
	}
	return out, nil
}

// Fit a narrow recommendation policy from human decisions, not a deletion
// policy. Held-out labels are never used to fit thresholds or kind choices.
func evaluateCutPreferences(training, holdout []cutPreferenceSample) (cutPreferenceEvaluation, error) {
	out := cutPreferenceEvaluation{SchemaVersion: "agentfactory.roughcut-preferences/v1", Status: "retain_baseline",
		SuggestKinds: []string{}, Scope: "candidate_recommendation_agreement_only"}
	if len(training) < 2 || len(training) > 32 || len(holdout) < 2 || len(holdout) > 32 {
		return out, errors.New("require 2..32 distinct training and held-out sources each")
	}
	seen := map[string]bool{}
	for _, group := range [][]cutPreferenceSample{training, holdout} {
		for _, s := range group {
			if s.source == "" || seen[s.source] {
				return out, errors.New("training/holdout source overlap or duplicate")
			}
			seen[s.source] = true
		}
	}
	positives, negatives, sources := map[string]int{}, map[string]int{}, map[string]int{}
	for _, s := range training {
		for kind, labels := range s.labels {
			if len(labels) == 0 {
				continue
			}
			sources[kind]++
			for _, label := range labels {
				if label {
					positives[kind]++
				} else {
					negatives[kind]++
				}
			}
		}
	}
	recommend := map[string]bool{}
	for _, kind := range []string{"pause", "retake", "filler", "fragment"} {
		if positives[kind] >= 5 && negatives[kind] == 0 && sources[kind] >= 2 {
			recommend[kind] = true
			out.SuggestKinds = append(out.SuggestKinds, kind)
		}
	}
	sort.Strings(out.SuggestKinds)
	coverage := map[string]int{}
	for _, s := range holdout {
		for kind, labels := range s.labels {
			if len(labels) > 0 {
				coverage[kind]++
			}
			for _, label := range labels {
				if label {
					out.Baseline.FalseNegative++
					if recommend[kind] {
						out.Candidate.TruePositive++
					} else {
						out.Candidate.FalseNegative++
					}
				} else {
					out.Baseline.TrueNegative++
					if recommend[kind] {
						out.Candidate.FalsePositive++
					} else {
						out.Candidate.TrueNegative++
					}
				}
			}
		}
	}
	for _, kind := range out.SuggestKinds {
		if coverage[kind] < 2 {
			out.Status = "insufficient_holdout_coverage"
			return out, nil
		}
	}
	if out.Candidate.FalsePositive == 0 && out.Candidate.FalseNegative < out.Baseline.FalseNegative {
		out.Status = "candidate_preferred_for_advisory_review"
	}
	return out, nil
}

func decodeCutFile(path string, out any) error {
	raw, err := readSource(path)
	if err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(out); err != nil {
		return err
	}
	if decoder.Decode(new(any)) != io.EOF {
		return errors.New("trailing feedback data")
	}
	return nil
}

func runRoughCutFeedback(command string, args []string) error {
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	input := fs.String("feedback", "", "complete human feedback JSON")
	training := fs.String("training", "", "training feedback reference array")
	holdout := fs.String("holdout", "", "held-out feedback reference array")
	dir := fs.String("artifacts", "data/artifacts", "private artifact store")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("unexpected feedback arguments")
	}
	store, err := artifact.NewFilesystem(*dir, maxArtifact)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	var result any
	if command == "roughcut-feedback" {
		if *input == "" || *training != "" || *holdout != "" {
			return errors.New("roughcut-feedback requires -feedback")
		}
		var feedback cutHumanFeedback
		if err := decodeCutFile(*input, &feedback); err != nil {
			return err
		}
		plan, err := artifact.ReadJSON[videoingest.RoughCutPlan](ctx, store, feedback.Plan, maxArtifact)
		if err != nil {
			return err
		}
		record, err := validateCutFeedback(plan, feedback)
		if err != nil {
			return err
		}
		result = record
	} else {
		if *input != "" || *training == "" || *holdout == "" {
			return errors.New("preference evaluation requires -training and -holdout")
		}
		var groups [2][]artifact.Ref
		var samples [2][]cutPreferenceSample
		for i, path := range []string{*training, *holdout} {
			if err := decodeCutFile(path, &groups[i]); err != nil {
				return err
			}
			if len(groups[i]) < 2 || len(groups[i]) > 32 {
				return errors.New("require 2..32 feedback records per split")
			}
			for _, ref := range groups[i] {
				sample, err := loadCutPreferenceSample(ctx, store, ref)
				if err != nil {
					return err
				}
				samples[i] = append(samples[i], sample)
			}
		}
		evaluation, err := evaluateCutPreferences(samples[0], samples[1])
		if err != nil {
			return err
		}
		evaluation.Training, evaluation.Holdout = groups[0], groups[1]
		result = evaluation
	}
	ref, err := saveJSON(ctx, store, result)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(ref)
}

func loadEvaluatedCutPreferences(ctx context.Context, store artifact.Store, ref artifact.Ref, currentSource string) ([]string, error) {
	report, err := artifact.ReadJSON[cutPreferenceEvaluation](ctx, store, ref, maxArtifact)
	if err != nil {
		return nil, err
	}
	var groups [2][]cutPreferenceSample
	for i, refs := range [][]artifact.Ref{report.Training, report.Holdout} {
		if len(refs) < 2 || len(refs) > 32 {
			return nil, errors.New("invalid preference evidence bounds")
		}
		for _, item := range refs {
			sample, err := loadCutPreferenceSample(ctx, store, item)
			if err != nil {
				return nil, err
			}
			if sample.source == currentSource {
				return nil, errors.New("preference evaluation contains the current source")
			}
			groups[i] = append(groups[i], sample)
		}
	}
	recomputed, err := evaluateCutPreferences(groups[0], groups[1])
	if err != nil {
		return nil, err
	}
	recomputed.Training, recomputed.Holdout = report.Training, report.Holdout
	if !sameRecipeJSON(report, recomputed) || recomputed.Status != "candidate_preferred_for_advisory_review" {
		return nil, errors.New("preference policy lacks verified advisory improvement")
	}
	return recomputed.SuggestKinds, nil
}
