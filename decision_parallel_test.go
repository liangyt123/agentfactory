package main

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestParallelDecisionsOrderedAndBounded(t *testing.T) {
	t.Setenv("AF_DECISION_WORKERS", "2")
	p, err := newDecisionProvider("external", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	var active, peak atomic.Int32
	ready := make(chan struct{}, 2)
	out, err := parallelDecisions(context.Background(), p, 4, func(ctx context.Context, i int) (int, error) {
		n := active.Add(1)
		defer active.Add(-1)
		for old := peak.Load(); n > old && !peak.CompareAndSwap(old, n); old = peak.Load() {
		}
		if i < 2 {
			ready <- struct{}{}
			deadline := time.NewTimer(time.Second)
			defer deadline.Stop()
			for peak.Load() < 2 {
				select {
				case <-deadline.C:
					return 0, errors.New("workers did not overlap")
				case <-ctx.Done():
					return 0, ctx.Err()
				case <-time.After(time.Millisecond):
				}
			}
		}
		time.Sleep(time.Duration(4-i) * 5 * time.Millisecond)
		return i, nil
	})
	if err != nil || len(out) != 4 || peak.Load() != 2 {
		t.Fatal(out, peak.Load(), err)
	}
	for i, v := range out {
		if i != v {
			t.Fatal(out)
		}
	}
}

func TestParallelDecisionsNoPartialApproval(t *testing.T) {
	t.Setenv("AF_DECISION_WORKERS", "2")
	p, err := newDecisionProvider("external", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	out, err := parallelDecisions(context.Background(), p, 4, func(ctx context.Context, i int) (int, error) {
		if i == 0 {
			return 0, errors.New("invalid host response")
		}
		return i, nil
	})
	if err == nil || out != nil {
		t.Fatal(out, err)
	}
}
