package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"
)

// Count decision attempts separately from accepted scenes. An accepted repair
// must not be described as a freshly accepted first answer.
type directorObserverKey struct{}
type directorRunObservation struct {
	kind                                                                                                                                     string
	start                                                                                                                                    time.Time
	slots, host, acceptedBatches, firstAccepted, failedBatches, rejected, splitRetries, compactRetries, replayed, cleanPresenter, retryUntil int
}

func observeDirectorRejection(ctx context.Context) {
	if o, ok := ctx.Value(directorObserverKey{}).(*directorRunObservation); ok {
		o.rejected++
	}
}
func observeDirectorReplay(ctx context.Context) {
	if o, ok := ctx.Value(directorObserverKey{}).(*directorRunObservation); ok {
		o.replayed++
	}
}
func (o *directorRunObservation) report() {
	b, _ := json.Marshal(map[string]any{"phase": o.kind, "scene_slots": o.slots, "deterministic_slots": o.host, "accepted_batches": o.acceptedBatches, "first_pass_accepted_batches": o.firstAccepted, "failed_batch_calls": o.failedBatches, "rejected_answers_seen": o.rejected, "replayed_answers": o.replayed, "split_retries": o.splitRetries, "compact_retries": o.compactRetries, "clean_presenter_model_scenes": o.cleanPresenter, "elapsed_ms": time.Since(o.start).Milliseconds()})
	fmt.Fprintln(os.Stderr, "Director observation:", string(b))
}
