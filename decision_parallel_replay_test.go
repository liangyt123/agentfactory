package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

// Optional private-media integration test: replay only exact matching prompts
// and their original accepted responses. Never use these fixtures to evaluate
// new model reasoning or claim a new production output.
func TestParallelSourceReviewRecordedEvidence(t *testing.T) {
	prior := os.Getenv("AF_PERF_REPLAY_ROOT")
	source := os.Getenv("AF_PERF_REPLAY_SOURCE")
	artifacts := os.Getenv("AF_PERF_REPLAY_ARTIFACTS")
	if prior == "" || source == "" || artifacts == "" {
		t.Skip("private source-bound evidence not supplied")
	}
	store, err := artifact.NewFilesystem(artifacts, maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	baseRef, err := parseRecipeArtifactRef(filepath.Join(prior, "base-plan-ref.json"))
	if err != nil || baseRef == nil {
		t.Fatal(err)
	}
	base, err := artifact.ReadJSON[videoingest.RoughCutPlan](context.Background(), store, *baseRef, maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	wantRef, err := parseRecipeArtifactRef(filepath.Join(prior, "plan-ref.json"))
	if err != nil || wantRef == nil {
		t.Fatal(err)
	}
	want, err := artifact.ReadJSON[videoingest.RoughCutPlan](context.Background(), store, *wantRef, maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	var approval videoingest.CutApproval
	if err := decodeCutFile(filepath.Join(prior, "approval.json"), &approval); err != nil {
		t.Fatal(err)
	}
	wantEDL, err := videoingest.BuildRoughCutEDL(want, approval.IDs)
	if err != nil {
		t.Fatal(err)
	}
	packets := map[string]json.RawMessage{}
	dirs, err := filepath.Glob(filepath.Join(prior, "decisions", "*-source-retake-review"))
	if err != nil || len(dirs) == 0 {
		t.Fatal("missing recorded requests", err)
	}
	for _, dir := range dirs {
		raw, err := readDecision(filepath.Join(dir, "request.json"))
		if err != nil {
			t.Fatal(err)
		}
		var req decisionRequest
		if err := decodeDecision(raw, &req); err != nil {
			t.Fatal(err)
		}
		resRaw, err := readDecision(filepath.Join(dir, "response.json"))
		if err != nil {
			t.Fatal(err)
		}
		var res decisionResponse
		if err := decodeDecision(resRaw, &res); err != nil || res.RequestSHA256 != digest(raw) {
			t.Fatal("recorded response mismatch", err)
		}
		if _, err := os.Stat(filepath.Join(dir, "accepted.json")); err != nil {
			t.Fatal(err)
		}
		packets[digest([]byte(req.Prompt))] = res.Result
	}
	for _, workers := range []string{"1", "4"} {
		t.Run(workers, func(t *testing.T) {
			t.Setenv("AF_DECISION_WORKERS", workers)
			p, err := newDecisionProvider("external", 10*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			if err := p.bind(t.TempDir()); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			hostDone := make(chan error, 1)
			go func() {
				seen := map[string]bool{}
				ticker := time.NewTicker(10 * time.Millisecond)
				defer ticker.Stop()
				for len(seen) < len(packets) {
					select {
					case <-ctx.Done():
						hostDone <- ctx.Err()
						return
					case <-ticker.C:
					}
					requests, err := filepath.Glob(filepath.Join(p.root, "*", "request.json"))
					if err != nil {
						hostDone <- err
						return
					}
					for _, path := range requests {
						if seen[path] {
							continue
						}
						raw, err := readDecision(path)
						if err != nil {
							hostDone <- err
							return
						}
						var r decisionRequest
						if err := decodeDecision(raw, &r); err != nil {
							hostDone <- err
							return
						}
						result, ok := packets[digest([]byte(r.Prompt))]
						if !ok {
							hostDone <- errors.New("new prompt differs from recorded request")
							return
						}
						resp := decisionResponse{Schema: "agentfactory.external-decision-response/v1", RequestSHA256: digest(raw), Reviewer: "recorded-response-replay", Result: result}
						if err := writeDecision(filepath.Join(filepath.Dir(path), "response.json"), resp); err != nil {
							hostDone <- err
							return
						}
						seen[path] = true
					}
				}
				hostDone <- nil
			}()
			start := time.Now()
			got, ref, err := reviewOriginalSpeech(ctx, store, p, source, videoingest.FFmpegToolchain{}, base, *baseRef)
			if err != nil {
				cancel()
				<-hostDone
				t.Fatal(err)
			}
			if err := <-hostDone; err != nil {
				t.Fatal(err)
			}
			elapsed := time.Since(start)
			if ref != *wantRef || !sameRecipeJSON(got, want) {
				t.Fatal("replayed source plan differs")
			}
			e, err := artifact.ReadJSON[sourceReviewEvidence](ctx, store, *got.SourceReview, maxArtifact)
			if err != nil {
				t.Fatal(err)
			}
			a, blocked, err := initialSourceApproval(got, ref, len(e.Proposals))
			if err != nil || len(blocked) != 0 {
				t.Fatal(blocked, err)
			}
			actual, err := videoingest.BuildRoughCutEDL(got, a.IDs)
			if err != nil || !sameRecipeJSON(actual, wantEDL) {
				t.Fatal("replayed EDL differs", err)
			}
			if p.pending.Load() != 0 {
				t.Fatal("unresolved decision")
			}
			t.Logf("workers=%s replay planning=%s proposals=%d retained frames=%d (not live model inference)", workers, elapsed, len(e.Proposals), actual.OutputFrames)
		})
	}
}
