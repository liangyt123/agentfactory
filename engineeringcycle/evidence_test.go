package engineeringcycle

import (
	"reflect"
	"testing"
)

const (
	baseCommit      = "1111111111111111111111111111111111111111"
	candidateCommit = "2222222222222222222222222222222222222222"
)

func testDigest(ch byte) string {
	out := make([]byte, 64)
	for i := range out {
		out[i] = ch
	}
	return string(out)
}

func testSpec() Spec {
	return Spec{
		Schema: SpecSchema,
		Revision: Revision{
			Repository:          "liangyt123/agentfactory",
			BaseCommit:          baseCommit,
			CandidateCommit:     candidateCommit,
			MergeBase:           baseCommit,
			BaseTreeSHA256:      testDigest('a'),
			CandidateTreeSHA256: testDigest('b'),
			PatchSHA256:         testDigest('c'),
			ChangedFilesSHA256:  testDigest('d'),
		},
		Environment: Environment{
			OS:                 "ubuntu-24.04",
			Architecture:       "amd64",
			ToolchainSHA256:    testDigest('e'),
			DependenciesSHA256: testDigest('f'),
			WorkflowSHA256:     testDigest('1'),
		},
		Checks: []CheckSpec{
			{ID: "unit", CommandSHA256: testDigest('2'), Required: true},
			{ID: "race", CommandSHA256: testDigest('3'), Required: true},
			{ID: "format", CommandSHA256: testDigest('4'), Required: false},
		},
		Metrics: []MetricSpec{
			{
				ID: "ns_per_op", WorkloadSHA256: testDigest('5'),
				Direction: LowerIsBetter, MinSamples: 3,
				MinImprovementBPS: 500, MaxRegressionBPS: 500,
			},
			{
				ID: "throughput", WorkloadSHA256: testDigest('6'),
				Direction: HigherIsBetter, MinSamples: 3,
				MaxRegressionBPS: 500,
			},
		},
		PrimaryMetric: "ns_per_op",
	}
}

func testReceipts(spec Spec) []CheckReceipt {
	envSHA, _ := spec.Environment.Digest()
	out := make([]CheckReceipt, 0, len(spec.Checks)*2)
	for _, revision := range []string{spec.Revision.BaseCommit, spec.Revision.CandidateCommit} {
		for i, check := range spec.Checks {
			conclusion := "success"
			if !check.Required && check.ID == "format" {
				conclusion = "skipped"
			}
			out = append(out, CheckReceipt{
				RevisionSHA256: revision, CheckID: check.ID,
				CommandSHA256:     check.CommandSHA256,
				WorkflowSHA256:    spec.Environment.WorkflowSHA256,
				EnvironmentSHA256: envSHA,
				WorkflowRunID:     revision[:8] + "-" + check.ID,
				Attempt:           1, Conclusion: conclusion,
				ArtifactSHA256: testDigest(byte('7' + i)),
			})
		}
	}
	return out
}

func testSamples(spec Spec) []MetricSample {
	envSHA, _ := spec.Environment.Digest()
	var out []MetricSample
	for _, metric := range spec.Metrics {
		for seed, values := range map[uint64][2]float64{
			11: {100, 90},
			12: {100, 95},
			13: {100, 94},
		} {
			out = append(out,
				MetricSample{MetricID: metric.ID, RevisionSHA256: spec.Revision.BaseCommit, WorkloadSHA256: metric.WorkloadSHA256, EnvironmentSHA256: envSHA, Seed: seed, Value: values[0]},
				MetricSample{MetricID: metric.ID, RevisionSHA256: spec.Revision.CandidateCommit, WorkloadSHA256: metric.WorkloadSHA256, EnvironmentSHA256: envSHA, Seed: seed, Value: values[1]},
			)
		}
	}
	// Throughput is higher-is-better; replace its samples with a 6% gain.
	for i := range out {
		if out[i].MetricID == "throughput" {
			if out[i].RevisionSHA256 == spec.Revision.BaseCommit {
				out[i].Value = 100
			} else {
				out[i].Value = 106
			}
		}
	}
	return out
}

func TestEvaluateAcceptsMatchedEngineeringImprovement(t *testing.T) {
	spec := testSpec()
	decision, err := Evaluate(spec, testReceipts(spec), testSamples(spec))
	if err != nil {
		t.Fatal(err)
	}
	if decision.Status != "accepted" || decision.MergeAuthorized {
		t.Fatalf("unexpected decision: %+v", decision)
	}
	if len(decision.Metrics) != 2 || decision.Metrics[0].Samples != 3 {
		t.Fatalf("missing metric results: %+v", decision.Metrics)
	}
	if decision.Metrics[0].MedianImprovementBPS < 500 {
		t.Fatalf("primary improvement below threshold: %+v", decision.Metrics[0])
	}
	if decision.RunSHA256 == "" || decision.EvidenceSHA256 == "" {
		t.Fatal("decision is not bound to immutable evidence")
	}
}

func TestEvaluateRejectsRequiredCandidateCheckFailure(t *testing.T) {
	spec := testSpec()
	receipts := testReceipts(spec)
	for i := range receipts {
		if receipts[i].RevisionSHA256 == candidateCommit && receipts[i].CheckID == "race" {
			receipts[i].Conclusion = "failure"
		}
	}
	decision, err := Evaluate(spec, receipts, testSamples(spec))
	if err != nil {
		t.Fatal(err)
	}
	if decision.Status != "rejected" || decision.MergeAuthorized {
		t.Fatalf("candidate CI failure was not rejected: %+v", decision)
	}
}

func TestEvaluateTreatsFailedBaselineAsIncomplete(t *testing.T) {
	spec := testSpec()
	receipts := testReceipts(spec)
	for i := range receipts {
		if receipts[i].RevisionSHA256 == baseCommit && receipts[i].CheckID == "unit" {
			receipts[i].Conclusion = "failure"
		}
	}
	decision, err := Evaluate(spec, receipts, testSamples(spec))
	if err != nil {
		t.Fatal(err)
	}
	if decision.Status != "incomplete" {
		t.Fatalf("invalid baseline should not be compared: %+v", decision)
	}
}

func TestEvaluateRejectsInsufficientPrimaryImprovement(t *testing.T) {
	spec := testSpec()
	samples := testSamples(spec)
	for i := range samples {
		if samples[i].MetricID == "ns_per_op" && samples[i].RevisionSHA256 == candidateCommit {
			samples[i].Value = 99
		}
	}
	decision, err := Evaluate(spec, testReceipts(spec), samples)
	if err != nil {
		t.Fatal(err)
	}
	if decision.Status != "rejected" {
		t.Fatalf("weak primary improvement accepted: %+v", decision)
	}
}

func TestEvaluateRejectsSecondaryMetricRegression(t *testing.T) {
	spec := testSpec()
	samples := testSamples(spec)
	for i := range samples {
		if samples[i].MetricID == "throughput" && samples[i].RevisionSHA256 == candidateCommit {
			samples[i].Value = 90
		}
	}
	decision, err := Evaluate(spec, testReceipts(spec), samples)
	if err != nil {
		t.Fatal(err)
	}
	if decision.Status != "rejected" {
		t.Fatalf("secondary regression accepted: %+v", decision)
	}
}

func TestEvaluateRejectsUnmatchedBenchmarkSeeds(t *testing.T) {
	spec := testSpec()
	samples := testSamples(spec)
	for i := range samples {
		if samples[i].MetricID == "ns_per_op" && samples[i].RevisionSHA256 == candidateCommit && samples[i].Seed == 13 {
			samples[i].Seed = 99
		}
	}
	decision, err := Evaluate(spec, testReceipts(spec), samples)
	if err != nil {
		t.Fatal(err)
	}
	if decision.Status != "incomplete" {
		t.Fatalf("unmatched seeds were accepted: %+v", decision)
	}
}

func TestEvaluateRejectsDuplicateReceiptsAndSamples(t *testing.T) {
	spec := testSpec()
	receipts := testReceipts(spec)
	receipts = append(receipts, receipts[0])
	decision, err := Evaluate(spec, receipts, testSamples(spec))
	if err != nil {
		t.Fatal(err)
	}
	if decision.Status != "incomplete" {
		t.Fatalf("duplicate receipt was accepted: %+v", decision)
	}

	samples := testSamples(spec)
	samples = append(samples, samples[0])
	decision, err = Evaluate(spec, testReceipts(spec), samples)
	if err != nil {
		t.Fatal(err)
	}
	if decision.Status != "incomplete" {
		t.Fatalf("duplicate sample was accepted: %+v", decision)
	}
}

func TestEvaluateBindsAllEvidenceToFrozenRun(t *testing.T) {
	spec := testSpec()
	receipts := testReceipts(spec)
	receipts[0].WorkflowSHA256 = testDigest('9')
	decision, err := Evaluate(spec, receipts, testSamples(spec))
	if err != nil {
		t.Fatal(err)
	}
	if decision.Status != "incomplete" {
		t.Fatalf("mismatched workflow receipt accepted: %+v", decision)
	}

	samples := testSamples(spec)
	samples[0].WorkloadSHA256 = testDigest('8')
	decision, err = Evaluate(spec, testReceipts(spec), samples)
	if err != nil {
		t.Fatal(err)
	}
	if decision.Status != "incomplete" {
		t.Fatalf("mismatched workload sample accepted: %+v", decision)
	}
}

func TestSpecRejectsUnrelatedCandidateAndUnchangedTree(t *testing.T) {
	spec := testSpec()
	spec.Revision.MergeBase = testDigest('a')[:40]
	if err := spec.Validate(); err == nil {
		t.Fatal("candidate with unrelated merge base accepted")
	}
	spec = testSpec()
	spec.Revision.CandidateTreeSHA256 = spec.Revision.BaseTreeSHA256
	if err := spec.Validate(); err == nil {
		t.Fatal("unchanged tree accepted as an engineering improvement")
	}
}

func TestEvidenceDigestIsOrderIndependent(t *testing.T) {
	spec := testSpec()
	checks := testReceipts(spec)
	samples := testSamples(spec)
	first, err := evidenceDigest(checks, samples)
	if err != nil {
		t.Fatal(err)
	}
	for i, j := 0, len(checks)-1; i < j; i, j = i+1, j-1 {
		checks[i], checks[j] = checks[j], checks[i]
	}
	for i, j := 0, len(samples)-1; i < j; i, j = i+1, j-1 {
		samples[i], samples[j] = samples[j], samples[i]
	}
	second, err := evidenceDigest(checks, samples)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("evidence digest depends on row order: %s != %s", first, second)
	}
}

func TestEnvironmentDigestRejectsMissingIdentity(t *testing.T) {
	if _, err := (Environment{}).Digest(); err == nil {
		t.Fatal("empty environment accepted")
	}
}
