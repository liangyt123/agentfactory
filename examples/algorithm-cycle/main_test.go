package main

import (
	"context"
	"testing"
	"time"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestAlgorithmUsesSharedProductionLifecycle(t *testing.T) {
	store, err := artifact.NewFilesystem(t.TempDir(), 32<<20)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	report, err := runDemo(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != "holdout_passed" || report.RepairCalls != 1 || len(report.Attempts) != 2 ||
		report.Current == report.Initial || report.HoldoutResult == nil {
		t.Fatalf("unexpected report: %+v", report)
	}
	if report.Attempts[0].Cases[0].Passed || !report.Attempts[0].Cases[1].Passed {
		t.Fatal("initial algorithm must fail only the duplicate case")
	}
	for _, item := range report.HoldoutResult.Cases {
		if !item.Passed {
			t.Fatalf("held-out case failed: %+v", item)
		}
	}
	old, err := artifact.ReadJSON[candidate](ctx, store, report.Initial, 1<<20)
	if err != nil || !old.Strict {
		t.Fatal("original candidate lost", err)
	}
	repaired, err := artifact.ReadJSON[candidate](ctx, store, report.Current, 1<<20)
	if err != nil || repaired.Strict {
		t.Fatal("repair did not preserve correct algorithm revision", err)
	}
}
