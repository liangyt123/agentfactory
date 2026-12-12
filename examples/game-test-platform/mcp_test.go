package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPVisualReview(t *testing.T) {
	dir := t.TempDir()
	png := []byte("\x89PNG\r\n\x1a\nexample")
	report := `{"checks":[{"name":"models","status":"passed"},{"name":"interface","status":"passed"}],"visual_review":"pending","overall":"incomplete"}`
	if err := os.WriteFile(filepath.Join(dir, "report.json"), []byte(report), 0600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(png)
	review := visualReview{Reviewer: "test"}
	for _, name := range screenNames() {
		if err := os.WriteFile(filepath.Join(dir, name), png, 0600); err != nil {
			t.Fatal(err)
		}
		review.Screens = append(review.Screens, visualScreen{Screenshot: name, SHA256: hex.EncodeToString(sum[:]), Verdict: "fail", Observation: "visible clipping"})
	}
	ctx := context.Background()
	ct, st := mcp.NewInMemoryTransports()
	ss, err := newReviewServer(dir).Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	list, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "list_screens", Arguments: map[string]any{}})
	if err != nil || list.IsError {
		t.Fatalf("list: %v %+v", err, list)
	}
	picture, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "get_screen", Arguments: map[string]any{"screenshot": "desktop-title.png"}})
	if err != nil || picture.IsError {
		t.Fatalf("image: %v %+v", err, picture)
	}
	if len(picture.Content) != 2 {
		t.Fatalf("content: %+v", picture.Content)
	}
	if image, ok := picture.Content[1].(*mcp.ImageContent); !ok || string(image.Data) != string(png) {
		t.Fatalf("image content: %+v", picture.Content)
	}
	raw, _ := json.Marshal(review)
	var args map[string]any
	if err = json.Unmarshal(raw, &args); err != nil {
		t.Fatal(err)
	}
	result, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "submit_review", Arguments: args})
	if err != nil || result.IsError {
		t.Fatalf("submit: %v %+v", err, result)
	}
	data, err := os.ReadFile(filepath.Join(dir, "report.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Overall string `json:"overall"`
	}
	if err = json.Unmarshal(data, &got); err != nil || got.Overall != "failed" {
		t.Fatalf("report: %s %v", data, err)
	}
}

func TestReusableScreensRequiresMatchingPolicyAndEvidence(t *testing.T) {
	dir := t.TempDir()
	data := []byte("\x89PNG\r\n\x1a\nexample")
	sum := sha256.Sum256(data)
	for _, name := range []string{"desktop-title.png", "desktop-hud.png", "mobile-title.png"} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	prior := visualReview{Reviewer: "reviewer", Policy: reviewPolicy, Screens: []visualScreen{
		{Screenshot: "desktop-title.png", SHA256: hex.EncodeToString(sum[:]), Verdict: "pass", Observation: "clear"},
		{Screenshot: "desktop-hud.png", SHA256: hex.EncodeToString(sum[:]), Verdict: "fail", Observation: "defect"},
		{Screenshot: "mobile-title.png", SHA256: "wrong", Verdict: "pass", Observation: "clear"},
	}}
	raw, err := json.Marshal(prior)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "prior.json")
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	got := reusableScreens(dir, path)
	if len(got) != 1 || got["desktop-title.png"].ReviewedBy != "reviewer" {
		t.Fatalf("unexpected reuse: %+v", got)
	}
	prior.Policy = "obsolete"
	raw, _ = json.Marshal(prior)
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if len(reusableScreens(dir, path)) != 0 {
		t.Fatal("reused old review policy")
	}
}

func TestMCPIncrementalReviewKeepsPassedUnchangedScreens(t *testing.T) {
	dir := t.TempDir()
	data := []byte("\x89PNG\r\n\x1a\nexample")
	sum := sha256.Sum256(data)
	report := `{"checks":[{"name":"models","status":"passed"},{"name":"interface","status":"passed"},{"name":"combat","status":"passed"}],"visual_review":"pending","overall":"incomplete"}`
	if err := os.WriteFile(filepath.Join(dir, "report.json"), []byte(report), 0600); err != nil {
		t.Fatal(err)
	}
	prior := visualReview{Reviewer: "old", Policy: reviewPolicy}
	for _, name := range screenNames() {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
		prior.Screens = append(prior.Screens, visualScreen{Screenshot: name, SHA256: hex.EncodeToString(sum[:]), Verdict: "pass", Observation: "clear"})
	}
	prior.Screens[0].Verdict = "fail"
	// Reviews made before mobile combat was added should still reuse matching
	// approved evidence, while newly required screens need fresh reviews.
	newScreens := append([]visualScreen(nil), prior.Screens[len(prior.Screens)-6:]...)
	prior.Screens = prior.Screens[:len(prior.Screens)-6]
	b, _ := json.Marshal(prior)
	path := filepath.Join(dir, "prior.json")
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	ct, st := mcp.NewInMemoryTransports()
	ss, err := newReviewServer(dir, path).Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	replacement := visualReview{Reviewer: "new", Screens: append([]visualScreen{{Screenshot: prior.Screens[0].Screenshot, SHA256: hex.EncodeToString(sum[:]), Verdict: "pass", Observation: "fixed"}}, newScreens...)}
	raw, _ := json.Marshal(replacement)
	var args map[string]any
	if err = json.Unmarshal(raw, &args); err != nil {
		t.Fatal(err)
	}
	result, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "submit_review", Arguments: args})
	if err != nil || result.IsError {
		t.Fatalf("incremental submit: %v %+v", err, result)
	}
	saved, err := os.ReadFile(filepath.Join(dir, "visual-review.json"))
	if err != nil {
		t.Fatal(err)
	}
	var review visualReview
	if err = json.Unmarshal(saved, &review); err != nil {
		t.Fatal(err)
	}
	if len(review.Screens) != len(screenNames()) {
		t.Fatalf("lost screens: %d", len(review.Screens))
	}
	for _, item := range review.Screens {
		if item.Screenshot != prior.Screens[0].Screenshot && item.Screenshot != "mobile-small-hud.png" && item.Screenshot != "mobile-portrait-hud.png" && item.Screenshot != "mobile-landscape-hud.png" && item.Screenshot != "mobile-stream-region.png" && item.Screenshot != "region-walk-1.png" && item.Screenshot != "region-walk-2.png" && item.ReviewedBy != "old" {
			t.Fatalf("lost prior reviewer: %+v", item)
		}
	}
}

func TestMCPJourneyExposesBoundEvidence(t *testing.T) {
	dir := t.TempDir()
	data := []byte("\x89PNG\r\n\x1a\nexample")
	if err := os.WriteFile(filepath.Join(dir, "desktop-title.png"), data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := journeyArtifact(dir, map[string]string{"interface": "passed"}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	ct, st := mcp.NewInMemoryTransports()
	ss, err := newReviewServer(dir).Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "journey-test", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	for _, p := range []mcp.CallToolParams{{Name: "get_journey", Arguments: map[string]any{}}, {Name: "get_journey_evidence", Arguments: map[string]any{"screenshot": "desktop-title.png"}}} {
		result, err := cs.CallTool(ctx, &p)
		if err != nil || result.IsError {
			t.Fatalf("%s: %v %+v", p.Name, err, result)
		}
	}
	if err = os.WriteFile(filepath.Join(dir, "desktop-title.png"), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	result, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "get_journey_evidence", Arguments: map[string]any{"screenshot": "desktop-title.png"}})
	if err != nil || !result.IsError {
		t.Fatalf("changed evidence accepted: %v %+v", err, result)
	}
}
