package main

import (
	"context"
	"encoding/json"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestExecuteResearchKeepsLocalUnknownsWithoutExternalMCP(t *testing.T) {
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	localRef := artifact.Ref{SHA256: digest([]byte("local-video-gap")), Size: 1, MediaType: "application/json"}
	plan := researchPlan{
		Items:         []researchItem{},
		LocalReview:   []artifact.Ref{localRef},
		LocalUnknowns: []artifact.Ref{localRef},
	}
	report, err := executeResearch(context.Background(), store, plan, "", "", "", 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != "local_review_required" || report.Pending != 0 || len(report.Results) != 0 || report.Plan.Validate() != nil {
		t.Fatalf("local-only research should complete without opening an MCP session: %+v", report)
	}
	storedPlan, err := artifact.ReadJSON[researchPlan](context.Background(), store, report.Plan, maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	if len(storedPlan.LocalUnknowns) != 1 || storedPlan.LocalUnknowns[0] != localRef {
		t.Fatalf("local Unknown references were lost from the saved plan: %+v", storedPlan)
	}
}

func TestExecuteResearchUsesBoundedStepHarborDAG(t *testing.T) {
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	plan := researchPlan{Items: make([]researchItem, 4)}
	for i := range plan.Items {
		plan.Items[i] = researchItem{
			ID:  fmt.Sprintf("item-%d", i),
			Gap: knowledgeGap{Kind: "verification", Question: fmt.Sprintf("question %d", i)},
		}
	}
	var active, maximum atomic.Int64
	query := func(ctx context.Context, question string) (json.RawMessage, error) {
		current := active.Add(1)
		for {
			previous := maximum.Load()
			if current <= previous || maximum.CompareAndSwap(previous, current) {
				break
			}
		}
		defer active.Add(-1)
		select {
		case <-time.After(100 * time.Millisecond):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		raw, err := json.Marshal(map[string]string{"answer": question})
		return raw, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	report, err := executeResearch(ctx, store, plan, "http://127.0.0.1:8790/mcp", "lookup", "query", 4, query)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Results) != 4 || report.Pending != 0 || report.Status != "external_unverified" {
		t.Fatalf("unexpected research report: %+v", report)
	}
	if maximum.Load() < 2 || maximum.Load() > 4 {
		t.Fatalf("expected bounded parallel DAG execution, maximum concurrency=%d", maximum.Load())
	}
	for _, result := range report.Results {
		if result.Status != "external_unverified" || result.Response == nil {
			t.Fatalf("missing external result artifact: %+v", result)
		}
	}
}
