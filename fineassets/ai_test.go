package fineassets

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestImagesAPIAndPrivacy(t *testing.T) {
	art, err := conceptImage("Rabbit animal")
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var v map[string]any
		if r.URL.Path != "/v1/images/generations" || r.Method != "POST" || json.NewDecoder(r.Body).Decode(&v) != nil || v["model"] != "mock" || v["n"] != float64(1) || strings.Contains(v["prompt"].(string), "私人电话") {
			t.Error("invalid or private request")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{map[string]any{"b64_json": art}}})
	}))
	defer s.Close()
	g, err := NewImageGenerator(ImageConfig{Provider: "images-api", Endpoint: s.URL, Model: "mock"})
	if err != nil {
		t.Fatal(err)
	}
	q := []Query{{0, 90, "私人电话与兔子"}, {180, 270, "不公开的话题"}}
	l, log, err := GenerateAI(context.Background(), g, q, Library{}, 2, false)
	if err != nil || len(l.Assets) != 1 || len(log) != 1 || calls != 1 || !l.Assets[0].Synthetic || log[0].Status != "generated_ai" {
		t.Fatal(len(l.Assets), log, calls, err)
	}
	if _, err := NewImageGenerator(ImageConfig{Provider: "images-api", Endpoint: "http://example.com", Model: "mock"}); err == nil {
		t.Fatal("insecure remote endpoint accepted")
	}
}

func TestComfyImageProtocol(t *testing.T) {
	art, _ := conceptImage("Rabbit animal")
	calls := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		switch r.URL.Path {
		case "/prompt":
			var v struct {
				Prompt map[string]struct {
					Class string `json:"class_type"`
				} `json:"prompt"`
			}
			if json.NewDecoder(r.Body).Decode(&v) != nil || len(v.Prompt) != 7 || v.Prompt["7"].Class != "SaveImage" {
				t.Error("wrong graph")
			}
			_, _ = w.Write([]byte(`{"prompt_id":"test-id"}`))
		case "/history/test-id":
			_, _ = w.Write([]byte(`{"test-id":{"status":{"status_str":"success","completed":true},"outputs":{"7":{"images":[{"filename":"agentfactory-illustration_00001_.png","subfolder":"","type":"output"}]}}}}`))
		case "/view":
			if r.URL.Query().Get("filename") != "agentfactory-illustration_00001_.png" {
				t.Error("wrong output")
			}
			_, _ = w.Write(art)
		default:
			t.Error("unexpected route")
			w.WriteHeader(404)
		}
	}))
	defer s.Close()
	g, err := NewImageGenerator(ImageConfig{Provider: "comfyui", Endpoint: s.URL, Model: "sd15.safetensors"})
	if err != nil {
		t.Fatal(err)
	}
	l, log, err := GenerateAI(context.Background(), g, []Query{{0, 90, "任意本地主题"}}, Library{}, 1, true)
	if err != nil || len(l.Assets) != 1 || len(log) != 1 || calls != 3 {
		t.Fatal(len(l.Assets), log, calls, err)
	}
}

type brokenGenerator struct{ calls int }

func (g *brokenGenerator) Generate(context.Context, string) ([]byte, error) {
	g.calls++
	return nil, errors.New("offline")
}
func (g *brokenGenerator) Identity() string { return "test" }
func TestImageFailureBudgetAndFallback(t *testing.T) {
	g := &brokenGenerator{}
	q := []Query{{0, 90, "兔子"}, {180, 270, "美联储"}}
	l, log, err := GenerateAI(context.Background(), g, q, Library{}, 1, false)
	if err != nil || len(l.Assets) != 0 || g.calls != 1 || len(log) != 1 {
		t.Fatal(l, log, err)
	}
	l, _, err = GenerateConcepts(context.Background(), q, l, log)
	if err != nil || len(l.Assets) != 2 {
		t.Fatal(len(l.Assets), err)
	}
	var b strings.Builder
	if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, Width, Height)), nil); err != nil {
		t.Fatal(err)
	}
	if ImageQuality([]byte(b.String())) {
		t.Fatal("blank image accepted")
	}
}
