// Package engineeringcycle validates evidence for repository-level engineering
// improvements. It does not generate patches, execute commands or authorize
// merges; trusted CI and benchmark adapters supply the receipts.
package engineeringcycle

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
)

const (
	SpecSchema     = "agentfactory.engineering-rsi-spec/v1"
	DecisionSchema = "agentfactory.engineering-rsi-decision/v1"
)

var (
	gitCommitPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)
	digestPattern    = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

type Direction string

const (
	LowerIsBetter  Direction = "lower"
	HigherIsBetter Direction = "higher"
)

type Revision struct {
	Repository          string `json:"repository"`
	BaseCommit          string `json:"base_commit"`
	CandidateCommit     string `json:"candidate_commit"`
	MergeBase           string `json:"merge_base"`
	BaseTreeSHA256      string `json:"base_tree_sha256"`
	CandidateTreeSHA256 string `json:"candidate_tree_sha256"`
	PatchSHA256         string `json:"patch_sha256"`
	ChangedFilesSHA256  string `json:"changed_files_sha256"`
}

type Environment struct {
	OS                 string `json:"os"`
	Architecture       string `json:"architecture"`
	ToolchainSHA256    string `json:"toolchain_sha256"`
	DependenciesSHA256 string `json:"dependencies_sha256"`
	WorkflowSHA256     string `json:"workflow_sha256"`
}

func (e Environment) Digest() (string, error) {
	if strings.TrimSpace(e.OS) == "" || strings.TrimSpace(e.Architecture) == "" ||
		!validDigest(e.ToolchainSHA256) || !validDigest(e.DependenciesSHA256) ||
		!validDigest(e.WorkflowSHA256) {
		return "", errors.New("invalid engineering environment")
	}
	return hashJSON(e)
}

type CheckSpec struct {
	ID            string `json:"id"`
	CommandSHA256 string `json:"command_sha256"`
	Required      bool   `json:"required"`
}

type MetricSpec struct {
	ID                string    `json:"id"`
	WorkloadSHA256    string    `json:"workload_sha256"`
	Direction         Direction `json:"direction"`
	MinSamples        int       `json:"min_samples"`
	MinImprovementBPS int64     `json:"min_improvement_bps"`
	MaxRegressionBPS  int64     `json:"max_regression_bps"`
}

type Spec struct {
	Schema        string             `json:"schema"`
	Revision      Revision         `json:"revision"`
	Environment   Environment   `json:"environment"`
	Checks        []CheckSpec   `json:"checks"`
	Metrics       []MetricSpec `json:"metrics"`
	PrimaryMetric string       `json:"primary_metric"`
}

type CheckReceipt struct {
	RevisionSHA256    string `json:"revision_sha256"`
	CheckID           string `json:"check_id"`
	CommandSHA256     string `json:"command_sha256"`
	WorkflowSHA256    string `json:"workflow_sha256"`
	EnvironmentSHA256 string `json:"environment_sha256"`
	WorkflowRunID     string `json:"workflow_run_id"`
	Attempt           int    `json:"attempt"`
	Conclusion        string `json:"conclusion"`
	ArtifactSHA256    string `json:"artifact_sha256"`
}

type MetricSample struct {
	MetricID          string  `json:"metric_id"`
	RevisionSHA256    string  `json:"revision_sha256"`
	WorkloadSHA256    string  `json:"workload_sha256"`
	EnvironmentSHA256 string  `json:"environment_sha256"`
	Seed              uint64  `json:"seed"`
	Value             float64 `json:"value"`
}

type MetricResult struct {
	ID                   string    `json:"id"`
	Direction            Direction `json:"direction"`
	Samples              int       `json:"samples"`
	BaselineMedian       float64   `json:"baseline_median"`
	CandidateMedian      float64   `json:"candidate_median"`
	MedianImprovementBPS int64     `json:"median_improvement_bps"`
	MinImprovementBPS    int64     `json:"min_improvement_bps"`
	MaxRegressionBPS     int64     `json:"max_regression_bps"`
}

type Decision struct {
	Schema          string         `json:"schema"`
	RunSHA256       string         `json:"run_sha256"`
	EvidenceSHA256  string         `json:"evidence_sha256"`
	Status          string         `json:"status"`
	Reasons         []string       `json:"reasons"`
	Metrics         []MetricResult `json:"metrics"`
	MergeAuthorized bool           `json:"merge_authorized"`
}

func validDigest(s string) bool { return digestPattern.MatchString(s) }

func hashJSON(value any) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func (s Spec) Validate() error {
	if s.Schema != SpecSchema {
		return errors.New("unsupported engineering RSI spec schema")
	}
	r := s.Revision
	repositoryParts := strings.Split(r.Repository, "/")
	if len(repositoryParts) != 2 || repositoryParts[0] == "" || repositoryParts[1] == "" ||
		strings.Contains(r.Repository, " ") || strings.ContainsRune(r.Repository, 9) ||
		strings.ContainsRune(r.Repository, 10) || strings.ContainsRune(r.Repository, 13) ||
		!gitCommitPattern.MatchString(r.BaseCommit) ||
		!gitCommitPattern.MatchString(r.CandidateCommit) ||
		r.BaseCommit == r.CandidateCommit || r.MergeBase != r.BaseCommit || r.BaseTreeSHA256 == r.CandidateTreeSHA256 ||
		!validDigest(r.BaseTreeSHA256) || !validDigest(r.CandidateTreeSHA256) ||
		!validDigest(r.PatchSHA256) || !validDigest(r.ChangedFilesSHA256) {
		return errors.New("invalid or non-descendant engineering revision")
	}
	if _, err := s.Environment.Digest(); err != nil {
		return err
	}
	if len(s.Checks) == 0 || len(s.Checks) > 32 || len(s.Metrics) == 0 || len(s.Metrics) > 16 {
		return errors.New("engineering spec requires bounded checks and metrics")
	}
	checks := make(map[string]bool, len(s.Checks))
	for _, check := range s.Checks {
		if check.ID == "" || len(check.ID) > 96 || checks[check.ID] || !validDigest(check.CommandSHA256) {
			return errors.New("invalid or duplicate engineering check")
		}
		checks[check.ID] = true
	}
	metrics := make(map[string]bool, len(s.Metrics))
	primaryFound := false
	for _, metric := range s.Metrics {
		if metric.ID == "" || len(metric.ID) > 96 || metrics[metric.ID] ||
			!validDigest(metric.WorkloadSHA256) ||
			(metric.Direction != LowerIsBetter && metric.Direction != HigherIsBetter) ||
			metric.MinSamples < 3 || metric.MinSamples > 64 ||
			metric.MinImprovementBPS < 0 || metric.MinImprovementBPS > 10000 ||
			metric.MaxRegressionBPS < 0 || metric.MaxRegressionBPS > 10000 {
			return errors.New("invalid or duplicate engineering metric")
		}
		metrics[metric.ID] = true
		if metric.ID == s.PrimaryMetric {
			primaryFound = true
			if metric.MinImprovementBPS == 0 {
				return errors.New("primary metric requires a positive improvement threshold")
			}
		}
	}
	if !primaryFound {
		return errors.New("primary metric is not registered")
	}
	return nil
}

func (s Spec) Digest() (string, error) {
	if err := s.Validate(); err != nil {
		return "", err
	}
	return hashJSON(s)
}

func evidenceDigest(checks []CheckReceipt, samples []MetricSample) (string, error) {
	checkCopy := append([]CheckReceipt(nil), checks...)
	sampleCopy := append([]MetricSample(nil), samples...)
	sort.Slice(checkCopy, func(i, j int) bool {
		if checkCopy[i].RevisionSHA256 != checkCopy[j].RevisionSHA256 {
			return checkCopy[i].RevisionSHA256 < checkCopy[j].RevisionSHA256
		}
		return checkCopy[i].CheckID < checkCopy[j].CheckID
	})
	sort.Slice(sampleCopy, func(i, j int) bool {
		if sampleCopy[i].MetricID != sampleCopy[j].MetricID {
			return sampleCopy[i].MetricID < sampleCopy[j].MetricID
		}
		if sampleCopy[i].RevisionSHA256 != sampleCopy[j].RevisionSHA256 {
			return sampleCopy[i].RevisionSHA256 < sampleCopy[j].RevisionSHA256
		}
		return sampleCopy[i].Seed < sampleCopy[j].Seed
	})
	return hashJSON(struct {
		Checks  []CheckReceipt `json:"checks"`
		Samples []MetricSample `json:"samples"`
	}{checkCopy, sampleCopy})
}

func median(values []float64) float64 {
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	mid := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return sorted[mid]
	}
	return sorted[mid-1]/2 + sorted[mid]/2
}

func improvementBPS(direction Direction, baseline, candidate float64) int64 {
	var fraction float64
	if direction == LowerIsBetter {
		fraction = (baseline - candidate) / baseline
	} else {
		fraction = (candidate - baseline) / baseline
	}
	bps := fraction * 10000
	if bps > 1e9 {
		bps = 1e9
	} else if bps < -1e9 {
		bps = -1e9
	}
	return int64(math.Round(bps))
}

// Evaluate validates matched repository CI and benchmark evidence. It is a
// pure acceptance check: adapters must authenticate GitHub receipts and run
// commands in isolated environments before passing evidence here.
func Evaluate(spec Spec, checks []CheckReceipt, samples []MetricSample) (Decision, error) {
	decision := Decision{Schema: DecisionSchema, Status: "incomplete", Reasons: []string{}, Metrics: []MetricResult{}, MergeAuthorized: false}
	if len(checks) > 64 || len(samples) > 2048 {
		return decision, errors.New("engineering evidence exceeds fixed bounds")
	}
	runSHA, err := spec.Digest()
	if err != nil {
		return decision, err
	}
	decision.RunSHA256 = runSHA
	evidenceSHA, err := evidenceDigest(checks, samples)
	if err != nil {
		return decision, err
	}
	decision.EvidenceSHA256 = evidenceSHA

	incomplete := func(reason string) (Decision, error) {
		decision.Status = "incomplete"
		decision.Reasons = append(decision.Reasons, reason)
		return decision, nil
	}
	rejected := func(reason string) (Decision, error) {
		decision.Status = "rejected"
		decision.Reasons = append(decision.Reasons, reason)
		return decision, nil
	}

	envSHA, _ := spec.Environment.Digest()
	expected := make(map[string]CheckSpec, len(spec.Checks))
	for _, check := range spec.Checks {
		expected[check.ID] = check
	}
	seenChecks := map[string]bool{}
	requiredFailure := ""
	baselineFailure := ""
	for _, receipt := range checks {
		check, ok := expected[receipt.CheckID]
		if !ok || (receipt.RevisionSHA256 != spec.Revision.BaseCommit && receipt.RevisionSHA256 != spec.Revision.CandidateCommit) ||
			receipt.CommandSHA256 != check.CommandSHA256 || receipt.WorkflowSHA256 != spec.Environment.WorkflowSHA256 ||
			receipt.EnvironmentSHA256 != envSHA || strings.TrimSpace(receipt.WorkflowRunID) == "" ||
			receipt.Attempt < 1 || len(receipt.WorkflowRunID) > 128 || !validDigest(receipt.ArtifactSHA256) ||
			(receipt.Conclusion != "success" && receipt.Conclusion != "failure" && receipt.Conclusion != "cancelled" && receipt.Conclusion != "timed_out" && receipt.Conclusion != "skipped") {
			return incomplete("CI receipt is missing required identity or does not match the frozen revision, command, workflow and environment")
		}
		key := receipt.RevisionSHA256 + "/" + receipt.CheckID
		if seenChecks[key] {
			return incomplete("duplicate CI receipt for a revision and check")
		}
		seenChecks[key] = true
		if check.Required && receipt.Conclusion != "success" {
			if receipt.RevisionSHA256 == spec.Revision.BaseCommit {
				baselineFailure = receipt.CheckID
			} else {
				requiredFailure = receipt.CheckID
			}
		}
	}
	if len(seenChecks) != len(spec.Checks)*2 {
		return incomplete("CI evidence does not contain exactly one receipt for every check on both revisions")
	}
	if baselineFailure != "" {
		return incomplete("baseline required check did not pass: " + baselineFailure)
	}
	if requiredFailure != "" {
		return rejected("candidate required check failed: " + requiredFailure)
	}

	metricSpecs := make(map[string]MetricSpec, len(spec.Metrics))
	for _, metric := range spec.Metrics {
		metricSpecs[metric.ID] = metric
	}
	type sampleKey struct {
		metric string
		rev    string
		seed   uint64
	}
	byKey := make(map[sampleKey]float64, len(samples))
	for _, sample := range samples {
		metric, ok := metricSpecs[sample.MetricID]
		if !ok || (sample.RevisionSHA256 != spec.Revision.BaseCommit && sample.RevisionSHA256 != spec.Revision.CandidateCommit) ||
			sample.WorkloadSHA256 != metric.WorkloadSHA256 || sample.EnvironmentSHA256 != envSHA ||
			math.IsNaN(sample.Value) || math.IsInf(sample.Value, 0) || sample.Value <= 0 || sample.Value > 1e18 {
			return incomplete("benchmark sample is invalid or does not match the frozen metric, revision and environment")
		}
		key := sampleKey{sample.MetricID, sample.RevisionSHA256, sample.Seed}
		if _, exists := byKey[key]; exists {
			return incomplete("duplicate benchmark sample for a metric, revision and seed")
		}
		byKey[key] = sample.Value
	}

	decision.Status = "accepted"
	for _, metric := range spec.Metrics {
		base := make(map[uint64]float64)
		candidate := make(map[uint64]float64)
		for key, value := range byKey {
			if key.metric != metric.ID {
				continue
			}
			if key.rev == spec.Revision.BaseCommit {
				base[key.seed] = value
			} else {
				candidate[key.seed] = value
			}
		}
		if len(base) < metric.MinSamples || len(candidate) < metric.MinSamples || len(base) > 64 || len(candidate) > 64 || len(base) != len(candidate) {
			return incomplete("benchmark samples are missing or unmatched for metric: " + metric.ID)
		}
		seeds := make([]uint64, 0, len(base))
		for seed := range base {
			if _, ok := candidate[seed]; !ok {
				return incomplete("baseline and candidate benchmark seeds differ for metric: " + metric.ID)
			}
			seeds = append(seeds, seed)
		}
		sort.Slice(seeds, func(i, j int) bool { return seeds[i] < seeds[j] })
		baseValues := make([]float64, 0, len(seeds))
		candidateValues := make([]float64, 0, len(seeds))
		improvements := make([]float64, 0, len(seeds))
		for _, seed := range seeds {
			b, c := base[seed], candidate[seed]
			baseValues = append(baseValues, b)
			candidateValues = append(candidateValues, c)
			improvements = append(improvements, float64(improvementBPS(metric.Direction, b, c)))
		}
		improvement := int64(math.Round(median(improvements)))
		result := MetricResult{
			ID: metric.ID, Direction: metric.Direction, Samples: len(seeds),
			BaselineMedian: median(baseValues), CandidateMedian: median(candidateValues),
			MedianImprovementBPS: improvement,
			MinImprovementBPS:    metric.MinImprovementBPS, MaxRegressionBPS: metric.MaxRegressionBPS,
		}
		decision.Metrics = append(decision.Metrics, result)
		if metric.ID == spec.PrimaryMetric && improvement < metric.MinImprovementBPS {
			decision.Status = "rejected"
			decision.Reasons = append(decision.Reasons, fmt.Sprintf("primary metric %s improved by %d bps; at least %d bps required", metric.ID, improvement, metric.MinImprovementBPS))
		} else if improvement < -metric.MaxRegressionBPS {
			decision.Status = "rejected"
			decision.Reasons = append(decision.Reasons, fmt.Sprintf("metric %s regressed by %d bps; maximum allowed regression is %d bps", metric.ID, -improvement, metric.MaxRegressionBPS))
		}
	}
	if decision.Status == "accepted" {
		decision.Reasons = append(decision.Reasons, "all required CI checks passed and matched benchmark thresholds were met")
	}
	return decision, nil
}
