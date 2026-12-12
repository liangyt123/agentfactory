package main

import (
	"context"
	"errors"
	"os"
	"strconv"
	"sync"
)

// Independent decisions are issued concurrently but merged in source order.
// An invalid/missing response stops the whole batch; there is no partial approval.
func parallelDecisions[T any](ctx context.Context, p *decisionProvider, count int, decide func(context.Context, int) (T, error)) ([]T, error) {
	if p == nil || count < 0 || count > 256 || decide == nil {
		return nil, errors.New("invalid decision batch")
	}
	limit := 1
	if p.kind == "external" {
		limit = 4
	}
	if raw := os.Getenv("AF_DECISION_WORKERS"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 4 {
			return nil, errors.New("AF_DECISION_WORKERS must be 1..4")
		}
		limit = n
	}
	if p.kind != "external" {
		limit = 1
	} // local provider capacity is not assumed
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	out := make([]T, count)
	var wg sync.WaitGroup
	var once sync.Once
	var firstErr error
	jobs := make(chan int, count)
	for i := range count {
		jobs <- i
	}
	close(jobs)
	for range min(limit, count) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				if ctx.Err() != nil {
					return
				}
				v, err := decide(ctx, i)
				if err != nil {
					once.Do(func() { firstErr = err; cancel() })
					return
				}
				out[i] = v
			}
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
