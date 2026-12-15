// Package dagwait reduces completion latency for one in-memory StepHarbor DAG per app.
package dagwait

import (
	"context"
	"errors"
	"time"

	"github.com/liangyt123/stepharbor"
	"github.com/liangyt123/stepharbor/plugins/workflow"
	"github.com/liangyt123/stepharbor/src/dag"
	"github.com/liangyt123/stepharbor/src/worker"
)

type Completion struct{ changed <-chan struct{} }

// Open preserves caller worker policies and coalesces hints without blocking workers.
func Open(ctx context.Context, cfg stepharbor.Config) (*stepharbor.App, Completion, error) {
	changed := make(chan struct{}, 1)
	configure := cfg.ConfigureWorker
	cfg.ConfigureWorker = func(info stepharbor.WorkerInfo, w *worker.Config) error {
		if configure != nil {
			if err := configure(info, w); err != nil {
				return err
			}
		}
		previous := w.ObservePersistence
		w.ObservePersistence = func(batch worker.PersistenceBatch) {
			if previous != nil {
				previous(batch)
			}
			select {
			case changed <- struct{}{}:
			default:
			}
		}
		return nil
	}
	app, err := stepharbor.Open(ctx, cfg)
	return app, Completion{changed}, err
}

// Run uses hints only to recheck the sealed graph. Await loads the committed results.
func (c Completion) Run(ctx context.Context, h *stepharbor.GraphHandle[workflow.Invocation, workflow.Result], id string, nodes []dag.Node[workflow.Invocation]) (dag.Result[workflow.Result], error) {
	if err := h.Submit(ctx, id, nodes); err != nil {
		if !errors.Is(err, dag.ErrGraphExists) {
			return dag.Result[workflow.Result]{}, err
		}
		// A durable graph already owns this logical run ID. Reconcile its
		// topology before observing it; never resubmit nodes or overwrite state.
		snapshot, snapshotErr := h.Snapshot(ctx, id)
		if snapshotErr != nil {
			return dag.Result[workflow.Result]{}, snapshotErr
		}
		if !sameGraphNodes(snapshot.Nodes, nodes) {
			return dag.Result[workflow.Result]{}, errors.New("existing durable graph does not match submitted topology")
		}
		return h.Await(ctx, id)
	}
	err := awaitSnapshot(ctx, c.changed, func() (bool, error) {
		snapshot, err := h.Snapshot(ctx, id)
		return snapshot.Done(), err
	})
	if err != nil {
		return dag.Result[workflow.Result]{}, err
	}
	return h.Await(ctx, id)
}

func sameGraphNodes[Q any](existing []dag.GraphNode, submitted []dag.Node[Q]) bool {
	if len(existing) != len(submitted) {
		return false
	}
	byID := make(map[string]dag.Node[Q], len(submitted))
	for _, node := range submitted {
		if _, ok := byID[node.ID]; ok {
			return false
		}
		byID[node.ID] = node
	}
	for _, node := range existing {
		_, ok := byID[node.ID]
		if !ok {
			return false
		}
	}
	return true
}

// Some paths (including failed attempts) have no persistence observation.
// Keep the pinned GraphHandle.Await polling cadence as a fallback.
func awaitSnapshot(ctx context.Context, changed <-chan struct{}, done func() (bool, error)) error {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-changed:
		case <-ticker.C:
		}
		terminal, err := done()
		if err != nil || terminal {
			return err
		}
	}
}
