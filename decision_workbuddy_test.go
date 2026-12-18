package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/liangyt123/agentfactory/internal/workbuddy"
	"github.com/liangyt123/stepharbor/plugins/workflow"
	"github.com/liangyt123/stepharbor/src/dag"
)

func TestWorkBuddyTypedDecisionInStepHarborNode(t *testing.T) {
	type result struct {
		Title string `json:"title"`
	}
	for _, title := range []string{"实测标题", ""} {
		t.Run("title="+title, func(t *testing.T) {
			t.Setenv("AF_DECISION_REPLAY_ROOT", "")
			p, err := newDecisionProvider("external", time.Second)
			if err != nil {
				t.Fatal(err)
			}
			runCount := 0
			p.bridge = &decisionBridge{
				slots:     make(chan struct{}, 1),
				workBuddy: true,
				text: workBuddyDecisionCall(func(_ context.Context, prompt string) (workbuddy.Result, error) {
					runCount++
					_, packet, ok := strings.Cut(prompt, "\nTASK:\n")
					var req decisionRequest
					if !ok || json.Unmarshal([]byte(packet), &req) != nil ||
						req.Prompt != "Return the editorial title in the title field." {
						return workbuddy.Result{}, errors.New("unexpected decision prompt")
					}
					payload, err := json.Marshal(result{Title: title})
					if err != nil {
						return workbuddy.Result{}, err
					}
					response, err := json.Marshal(decisionResponse{
						Schema:        "agentfactory.external-decision-response/v1",
						RequestSHA256: digest([]byte(packet)),
						Reviewer:      "fixture",
						Result:        payload,
					})
					return workbuddy.Result{TaskID: "123", JSON: response}, err
				}),
			}
			p.singleAttempt = true
			if err := p.bind(t.TempDir()); err != nil {
				t.Fatal(err)
			}
			registry := workflow.NewRegistry()
			err = registry.Register(workflow.Capability{
				Name:        "video.title",
				Version:     "1",
				Description: "Produce an editorial title from a typed decision.",
				InputSchema: json.RawMessage(`{"type":"object"}`),
				Validate:    func(json.RawMessage) error { return nil },
				Execute: func(ctx context.Context, _ json.RawMessage, _ []dag.Parent[workflow.Result]) (json.RawMessage, error) {
					got, err := externalDecision(ctx, p, "video-title", "Return the editorial title in the title field.", func(r result) error {
						if strings.TrimSpace(r.Title) == "" {
							return errors.New("title is empty")
						}
						return nil
					})
					if err != nil {
						return nil, err
					}
					return json.Marshal(got)
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			compiled, err := workflow.Compile(workflow.Definition{
				ID: "workbuddy-fixture", Version: "1",
				Nodes: []workflow.Node{{ID: "title", Capability: "video.title", CapabilityVersion: "1", Input: json.RawMessage(`{}`)}},
			}, dag.Limits{MaxNodes: 1, MaxParallel: 1})
			if err != nil {
				t.Fatal(err)
			}
			got, err := registry.Execute(context.Background(), dag.Task[workflow.Invocation, workflow.Result]{
				ID: "title", GraphID: "workbuddy-fixture", Input: compiled.Nodes[0].Input,
			})
			if runCount != 1 {
				t.Fatalf("unexpected number of WorkBuddy submissions: %d", runCount)
			}
			receipt := filepath.Join(p.root, "000001-video-title", "accepted.json")
			if title == "" {
				if err == nil || !strings.Contains(err.Error(), "title is empty") {
					t.Fatalf("domain failure was not surfaced: %v", err)
				}
				if _, err := os.Stat(receipt); !os.IsNotExist(err) {
					t.Fatalf("domain-invalid result unexpectedly accepted: %v", err)
				}
			} else {
				if err != nil || string(got.Output) != `{"title":"实测标题"}` {
					t.Fatalf("unaccepted typed output: %+v, %v", got, err)
				}
				if _, err := os.Stat(receipt); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestWorkBuddyBridgeExplicitTextOnly(t *testing.T) {
	t.Setenv("AF_WORKBUDDY_ACCESS_TOKEN", "fixture-access")
	dir := t.TempDir()
	config := filepath.Join(dir, "config.json")
	if err := os.WriteFile(config, []byte(`{"Transport":"workbuddy-openapi","Parallel":1}`), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := newDecisionProvider("external", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	closeBridge, err := connectDecisionBridge(context.Background(), config, p)
	if err != nil {
		t.Fatal(err)
	}
	defer closeBridge()
	if p.bridge.routeName() != "workbuddy_openapi_text" || !p.singleAttempt {
		t.Fatal("WorkBuddy bridge is not explicitly single-attempt")
	}
	for _, mime := range []string{"audio/wav", "image/jpeg", "video/mp4"} {
		if p.bridge.supportsAttachment(mime) {
			t.Fatalf("claimed unsupported media modality %s", mime)
		}
	}
	err = p.bridge.dispatch(context.Background(), "", "", []decisionAttachment{{Type: "audio/wav"}})
	if err == nil || !strings.Contains(err.Error(), "text-only") {
		t.Fatal("dispatch did not reject media before accessing files or executing requests")
	}
}
