package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/liangyt123/stepharbor/src/queue"
)

func TestDecisionExecutionMiddlewareInjectsSafeMetadata(t *testing.T) {
	var serialized string
	handler := decisionExecutionMiddleware()(func(ctx context.Context, job queue.Job) (queue.Transition, error) {
		meta, ok := decisionExecutionFromContext(ctx)
		if !ok || meta.JobID != "job-1" || meta.Kind != "production.step" || meta.Version != "v3" || meta.Attempt != 2 || meta.ReplayCount != 1 || meta.Generation != 7 {
			t.Fatalf("unexpected execution metadata: %+v, %v", meta, ok)
		}
		request := withOutputSpecification[struct {
			OK bool `json:"ok"`
		}](decisionRequest{
			Schema: "agentfactory.external-decision-request/v1", ID: "decision-1", Purpose: "test-review", Prompt: "review supplied evidence",
		})
		request, err := enrichDecisionRequest(ctx, request)
		if err != nil {
			return queue.Transition{}, err
		}
		raw, err := json.Marshal(request)
		if err != nil {
			return queue.Transition{}, err
		}
		serialized = string(raw)
		return queue.Transition{Complete: true}, nil
	})
	_, err := handler(context.Background(), queue.Job{
		ID: "job-1", Kind: "production.step", Version: "v3", Attempt: 2, ReplayCount: 1, Generation: 7,
		Payload: []byte("private-job-payload-must-not-leak"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(serialized, "private-job-payload-must-not-leak") {
		t.Fatal("opaque job payload leaked into decision context")
	}
	if !strings.Contains(serialized, `"job_id":"job-1"`) || !strings.Contains(serialized, decisionContextSchema) {
		t.Fatalf("missing injected context: %s", serialized)
	}
}

func TestDecisionContextCarriesOnlyExplicitDomainContract(t *testing.T) {
	request := withOutputSpecification[struct {
		Items []string `json:"items"`
	}](decisionRequest{
		Schema: "agentfactory.external-decision-request/v1", ID: "decision-2", Purpose: "scene-review", Prompt: "review scenes",
	})
	contract := decisionSpecification{
		Schema: "agentfactory.decision-spec/v1", OutputKind: "scene_verdicts",
		Constraints: map[string]any{"scene_ids": []int{0, 1}, "uncertain_blocks_release": true},
	}
	got, err := enrichDecisionRequest(context.Background(), request, contract)
	if err != nil {
		t.Fatal(err)
	}
	if got.Context == nil || got.Context.Purpose != request.Purpose || got.Context.DomainContract == nil || !sameDecisionSpecification(*got.Context.DomainContract, contract) {
		t.Fatalf("contract not injected: %+v", got.Context)
	}
	guidance, err := decisionGuidance(got)
	if err != nil || !strings.Contains(guidance, "scene_verdicts") || !strings.Contains(guidance, "uncertain_blocks_release") {
		t.Fatalf("guidance missing explicit contract: %s %v", guidance, err)
	}
	if _, err := enrichDecisionRequest(context.Background(), request, decisionSpecification{
		Schema: "agentfactory.decision-spec/v1", OutputKind: "scene_verdicts", Constraints: strings.Repeat("x", 25<<10),
	}); err == nil {
		t.Fatal("oversized domain contract accepted")
	}
}

func TestDecisionContextRejectsPurposeOrContractConflicts(t *testing.T) {
	request := withOutputSpecification[struct {
		OK bool `json:"ok"`
	}](decisionRequest{
		Schema: "agentfactory.external-decision-request/v1", ID: "decision-3", Purpose: "scene-review", Prompt: "review scenes",
	})
	request.Context.Purpose = "other-task"
	if _, err := enrichDecisionRequest(context.Background(), request); err == nil {
		t.Fatal("mismatched context purpose accepted")
	}
}
