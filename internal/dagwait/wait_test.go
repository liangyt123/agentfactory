package dagwait

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestSnapshotHints(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	hints := make(chan struct{}, 1)
	hints <- struct{}{}
	checks := 0
	err := awaitSnapshot(ctx, hints, func() (bool, error) {
		checks++
		// No second notification. The fallback must observe the terminal state.
		return checks == 2, nil
	})
	if err != nil || checks != 2 {
		t.Fatal(checks, err)
	}
	hints <- struct{}{}
	sentinel := errors.New("snapshot unavailable")
	if err := awaitSnapshot(ctx, hints, func() (bool, error) { return false, sentinel }); !errors.Is(err, sentinel) {
		t.Fatal(err)
	}
	cancel()
	if err := awaitSnapshot(ctx, nil, func() (bool, error) { return false, nil }); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
