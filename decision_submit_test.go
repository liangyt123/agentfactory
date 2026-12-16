package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/llm"
)

func TestSceneDecisionSubmitRejectsShapeBeforePublishingAndBindsTiming(t *testing.T) {
	provider, err := newDecisionProvider("external", 4*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := provider.bind(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	request := filepath.Join(provider.root, "000001-scene-planning", "request.json")
	response := filepath.Join(filepath.Dir(request), "response.json")
	slots := []sceneSlot{{StartFrame: 20, EndFrame: 85}}
	host := make(chan error, 1)
	go func() {
		raw, err := waitDecisionSubmitRequest(request)
		if err != nil {
			host <- err
			return
		}
		submit := func(hash, body string) error {
			return runDecisionSubmit([]string{"-request", request, "-request-sha256", hash, "-reviewer", "test-host"}, strings.NewReader(body))
		}
		for _, tc := range []struct{ hash, body string }{
			{digest(raw), `{"shots":[]}`},
			{digest(raw), `[{"slot_id":1,"start_frame":20}]`},
			{strings.Repeat("0", 64), scenePlannerNoLayerExample},
		} {
			if err := submit(tc.hash, tc.body); err == nil {
				host <- fmt.Errorf("invalid reply published: %s", tc.body)
				return
			}
			if _, err := os.Stat(response); !errors.Is(err, os.ErrNotExist) {
				host <- errors.New("invalid reply touched response.json")
				return
			}
		}
		if err := submit(digest(raw), scenePlannerNoLayerExample); err != nil {
			host <- err
			return
		}
		if err := submit(digest(raw), scenePlannerNoLayerExample); err == nil {
			host <- errors.New("existing response overwritten")
			return
		}
		host <- nil
	}()
	_, err = decideJSON(context.Background(), provider, "scene-planning", scenePlannerVisualInstruction, func(out []sceneSlotDesign) error {
		bound, err := assembleSceneSlots(slots, out)
		if err != nil {
			return err
		}
		s := bound.Scenes[0]
		if s.StartFrame != 20 || s.EndFrame != 85 || s.Presenter.W != 720 {
			return errors.New("invalid host-assembled scene")
		}
		return nil
	})
	if hostErr := <-host; hostErr != nil {
		t.Fatal(hostErr)
	}
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(request), "accepted.json")); err != nil {
		t.Fatal(err)
	}
}

func waitDecisionSubmitRequest(path string) ([]byte, error) {
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		raw, err := readDecision(path)
		if !errors.Is(err, os.ErrNotExist) {
			return raw, err
		}
		time.Sleep(10 * time.Millisecond)
	}
	return nil, errors.New("request not issued")
}

func TestBindDecisionsKeepsAuthoritativeEvidence(t *testing.T) {
	zero, one, two, three := 0, 1, 2, 3
	plan := []sceneSlot{{StartFrame: 12, EndFrame: 42}, {StartFrame: 42, EndFrame: 70}}
	scenes, err := assembleSceneSlots(plan, []sceneSlotDesign{{SlotID: 2, Background: "second"}, {SlotID: 1, Background: "first"}})
	if err != nil || scenes.Scenes[0].Background != "first" || scenes.Scenes[1].EndFrame != 70 {
		t.Fatal(scenes, err)
	}
	for _, malformed := range [][]sceneSlotDesign{{{SlotID: 1}}, {{SlotID: 2}, {SlotID: 2}}, {{SlotID: 1}, {SlotID: 0}}, {{SlotID: 1}, {SlotID: 3}}} {
		if _, err := assembleSceneSlots(plan, malformed); err == nil {
			t.Fatal("invalid slot coverage accepted", malformed)
		}
	}
	captions := []videoingest.EditingCaption{{Text: "原文"}, {Text: "后文"}}
	caption, err := bindCaptionChoices(captions, []int{0}, []captionChoice{{Cue: &zero, After: "新字"}})
	if err != nil || caption[0].Before != "原文" || caption[0].After != "新字" {
		t.Fatal(caption, err)
	}
	if _, err := bindCaptionChoices(captions, []int{0}, []captionChoice{{Cue: &one}}); err == nil {
		t.Fatal("wrong cue accepted")
	}
	if _, err := bindCaptionChoices(captions, []int{0}, []captionChoice{{}}); err == nil {
		t.Fatal("missing zero cue accepted")
	}
	base := videoingest.RoughCutPlan{Tokens: []videoingest.CutToken{
		{Text: "早 ", StartMS: 0, EndMS: 500}, {Text: "段。", StartMS: 500, EndMS: 800},
		{Text: "晚 ", StartMS: 1200, EndMS: 1700}, {Text: "段。", StartMS: 1700, EndMS: 2000},
	}}
	cuts, err := bindSourceRetakeChoices(base, 0, 2, 4, []sourceRetakeChoice{
		{First: &zero, Last: &one, CompareFirst: &two, CompareLast: &three, Reason: "A later complete take repeats the same statement."},
	})
	if err != nil || cuts[0].Earlier != "早 段。" || cuts[0].Later != "晚 段。" {
		t.Fatal(cuts, err)
	}
	if _, err := bindSourceRetakeChoices(base, 0, 2, 3, []sourceRetakeChoice{{First: &zero, Last: &one, CompareFirst: &two, CompareLast: &three}}); err == nil {
		t.Fatal("choice outside received evidence accepted")
	}
	visual := sceneVisualChoice{Scene: &zero, Composition: "pass", Relevance: "pass", Legibility: "pass", Style: "pass", Motion: "pass", Sound: "uncertain", Continuity: "pass", Reason: "Audio not verified."}
	frames, err := bindSceneVisualChoices([]sceneVisualChoice{visual}, map[int][]string{0: {"actual-attachment-digest"}})
	if err != nil || frames[0].Samples[0] != "actual-attachment-digest" || frames[0].passed() {
		t.Fatal(frames, err)
	}
	visual.Scene = nil
	if _, err := bindSceneVisualChoices([]sceneVisualChoice{visual}, map[int][]string{0: {"digest"}}); err == nil {
		t.Fatal("omitted scene accepted")
	}
}

func TestDecisionSubmissionPreflightsObjectAndArrayTypes(t *testing.T) {
	type item struct {
		Cue int `json:"cue"`
	}
	type payload struct {
		Choices []item `json:"choices"`
	}
	for _, raw := range []string{`{"items":[]}`, `{"choices":[{"cue":"0"}]}`, `null`, `{"choices":[]} {}`} {
		if err := validateDecisionSubmission(outputSpecification[payload](), json.RawMessage(raw)); err == nil {
			t.Errorf("malformed object admitted: %s", raw)
		}
	}
	if err := validateDecisionSubmission(outputSpecification[payload](), json.RawMessage(`{"choices":[{"cue":0}]}`)); err != nil {
		t.Fatal(err)
	}
	if err := validateDecisionSubmission(outputSpecification[[]item](), json.RawMessage(`[{"cue":0}]`)); err != nil {
		t.Fatal(err)
	}
}

func TestLocalArrayDecisionUsesJSONModeEnvelope(t *testing.T) {
	t.Setenv("HTTP_PROXY", "")
	t.Setenv("NO_PROXY", "127.0.0.1")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			ResponseFormat map[string]string   `json:"response_format"`
			Messages       []map[string]string `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil || input.ResponseFormat["type"] != "json_object" ||
			len(input.Messages) != 1 || !strings.Contains(input.Messages[0]["content"], "under its only field, result") {
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{
			{"message": map[string]string{"content": `{"result":[{"cue":0,"status":"retain","reason":"unchanged"}]}`}, "finish_reason": "stop"},
		}})
	}))
	defer srv.Close()
	config := llm.ChatConfig{
		Endpoint: srv.URL, Model: "fixture", MaxResponseBytes: 32 << 10,
		OutputConfig: llm.OutputConfig{Timeout: time.Second, Structured: true},
	}
	out, err := localDecisionJSON[[]captionChoice](context.Background(), config, "Return the answer.")
	if err != nil || len(out) != 1 || out[0].Cue == nil || *out[0].Cue != 0 {
		t.Fatal(out, err)
	}
	bound, err := bindCaptionChoices([]videoingest.EditingCaption{{Text: "原字幕"}}, []int{0}, out)
	if err != nil || bound[0].After != "原字幕" {
		t.Fatal(bound, err)
	}
}
