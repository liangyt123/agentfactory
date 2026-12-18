package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/agentfactory/internal/strictyaml"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func filmCoverageFixture(t *testing.T) (artifact.Store, string, hfPlanRecord, paragraphVisualPlan, filmCoverageInventory) {
	t.Helper()
	dir := t.TempDir()
	store, err := artifact.NewFilesystem(dir, maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := saveJSON(context.Background(), store, map[string]bool{"test_only_caption_identity": true})
	if err != nil {
		t.Fatal(err)
	}
	plan := videoingest.EditingPlan{Frames: 195, SourceSHA256: strings.Repeat("a", 64), Captions: []videoingest.EditingCaption{
		{StartFrame: 0, EndFrame: 60, Text: "今天看看同一张季报"},
		{StartFrame: 60, EndFrame: 130, Text: "两季度以同一单位比较"},
		{StartFrame: 130, EndFrame: 195, Text: "只表明投入不是订单"},
	}}
	clock, _ := captionClockSHA(plan.Captions)
	inv := filmCoverageInventory{Schema: filmCoverageSchema, SourceSHA: plan.SourceSHA256, CaptionSHA: clock, Caption: ref, Speech: ref, Items: []filmCoverageItem{
		{0, "同一张季报", "caption", "说明比较来自同一张季报"},
		{1, "同一单位", "evidence", "实际来源显示比较采用同一单位"},
		{2, "不是订单", "caption", "保留资本投入不等于订单的限定"},
	}}
	locked, _, err := testFilmCoverageYAML(context.Background(), store, inv)
	if err != nil {
		t.Fatal(err)
	}
	ready, until := int64(72), int64(127)
	p := paragraphVisualPlan{CoverageInventory: &locked, Beats: []paragraphVisualBeat{
		{FirstCue: 0, LastCue: 0, Audience: &paragraphAudience{Moments: []audienceMoment{{Cue: 0, Anchor: "同一张季报", Treatment: "presenter", CoverageIDs: []string{"cover-001"}}}}},
		{FirstCue: 1, LastCue: 1, Audience: &paragraphAudience{Moments: []audienceMoment{{Cue: 1, Anchor: "同一单位", Treatment: "evidence", CoverageIDs: []string{"cover-002"}, ProjectProof: &projectMomentProof{Window: &projectReadingWindow{Ready: &ready, Until: &until}}}}}},
		{FirstCue: 2, LastCue: 2, Audience: &paragraphAudience{Moments: []audienceMoment{{Cue: 2, Anchor: "不是订单", Treatment: "presenter", CoverageIDs: []string{"cover-003"}}}}},
	}}
	return store, dir, hfPlanRecord{CaptionEvidence: &ref, Transcript: ref, Plan: plan, CoverageInventory: &locked}, p, inv
}

func TestWholeFilmCoverageRejectsRemovedBeatAndSubstitutedInventory(t *testing.T) {
	store, dir, r, p, inv := filmCoverageFixture(t)
	ctx := context.Background()
	if _, _, err := verifyParagraphCoverage(ctx, store, r, p); err != nil {
		t.Fatal(err)
	}
	missing := p
	missing.Beats = append(append([]paragraphVisualBeat{}, p.Beats[:1]...), p.Beats[2:]...)
	missing.Beats[0].LastCue = 1 // The time spans still cover all three captions.
	if _, _, err := verifyParagraphCoverage(ctx, store, r, missing); err == nil || !strings.Contains(err.Error(), "cover-002 at cue 1") {
		t.Fatal("deleting a whole beat without losing timeline coverage was not detected:", err)
	}
	inv.Items = append(inv.Items[:1:1], inv.Items[2:]...) // A valid but easier upstream list is a different pin.
	replacement, _, err := testFilmCoverageYAML(ctx, store, inv)
	if err != nil {
		t.Fatal(err)
	}
	missing.CoverageInventory = &replacement
	if _, _, err := verifyParagraphCoverage(ctx, store, r, missing); err == nil || !strings.Contains(err.Error(), "cannot replace") {
		t.Fatal("director replaced its independent assignment:", err)
	}
	path := filepath.Join(dir, r.CoverageInventory.SHA256)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	i := strings.Index(string(b), "evidence")
	if i < 0 {
		t.Fatal("fixture evidence key missing")
	}
	copy(b[i:], "captionX") // same byte length, different content at the old key
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := verifyParagraphCoverage(ctx, store, r, p); err == nil || !strings.Contains(err.Error(), "immutable pin") {
		t.Fatal("modified bytes under the original CAS key were accepted:", err)
	}
}

func TestWholeFilmCoverageRejectsStoryboardThatKeepsTimeButDropsPicture(t *testing.T) {
	store, _, r, p, _ := filmCoverageFixture(t)
	ctx := context.Background()
	inv, moments, err := verifyParagraphCoverage(ctx, store, r, p)
	if err != nil {
		t.Fatal(err)
	}
	r.Plan.Assets = []fineassets.Placement{{SHA: strings.Repeat("c", 64)}}
	r.Plan.PrivateImageRanges = []videoingest.PrivateImageRange{{Asset: 1, Start: 60, End: 130, EvidenceScene: &videoingest.SourceEvidenceScene{}}}
	scene := videoingest.SceneProgram{Scenes: []videoingest.Scene{
		{StartFrame: 0, EndFrame: 60},
		{StartFrame: 60, EndFrame: 130, Layers: []videoingest.SceneLayer{{Kind: "image", Asset: 1, Box: videoingest.SceneBox{W: 10, H: 10}}}},
		{StartFrame: 130, EndFrame: 195},
	}}
	got, err := bindFilmCoverageScenes(inv, moments, r.Plan, scene)
	if err != nil || len(got) != 3 || got[1].AssetSHA != r.Plan.Assets[0].SHA || got[1].FirstScene != 1 {
		t.Fatal("valid full realization was not bound", got, err)
	}
	scene.Scenes[1].Layers = nil
	if _, err := bindFilmCoverageScenes(inv, moments, r.Plan, scene); err == nil || !strings.Contains(err.Error(), "cover-002 at cue 1") {
		t.Fatal("a visually empty middle still passed:", err)
	}
}

func TestWholeFilmCoverageRejectsEmptyHallucinatedOrRepeatedAnchors(t *testing.T) {
	_, _, r, _, inv := filmCoverageFixture(t)
	for _, items := range [][]filmCoverageItem{
		nil,
		{{1, "编造的数据", "evidence", "虚构的结论"}},
		{inv.Items[0], inv.Items[0]},
		{inv.Items[2], inv.Items[1]},
	} {
		if err := validateFilmCoverageItems(items, r.Plan.Captions); err == nil {
			t.Fatal("invalid independent list passed:", items)
		}
	}
}

func testFilmCoverageYAML(ctx context.Context, store artifact.Store, inv filmCoverageInventory) (artifact.Ref, []byte, error) {
	raw, err := strictyaml.Encode(inv)
	if err != nil {
		return artifact.Ref{}, nil, err
	}
	ref, err := store.Put(ctx, bytes.NewReader(raw), filmCoverageMedia)
	return ref, raw, err
}

func TestWholeFilmCoverageYAMLRejectsWrongFormatAndInvalidFields(t *testing.T) {
	store, _, record, _, inv := filmCoverageFixture(t)
	ctx := t.Context()
	_, valid, err := testFilmCoverageYAML(ctx, store, inv)
	if err != nil {
		t.Fatal(err)
	}
	legacy, err := json.Marshal(inv)
	if err != nil {
		t.Fatal(err)
	}
	header, err := filmCoverageHeader(record)
	if err != nil {
		t.Fatal(err)
	}
	scaffold, err := strictyaml.Encode(header)
	if err != nil {
		t.Fatal(err)
	}
	yaml := string(scaffold) + "must_cover:\n  - cue: 0\n    spoken_anchor: 同一张季报\n    channel: caption\n    need: 说明比较来自同一张季报\n"
	for _, test := range []struct{ name, raw, want string }{
		{"json", string(legacy), "authored as YAML, not JSON"},
		{"duplicate", strings.Replace(yaml, "cue: 0", "cue: 0\n    cue: 0", 1), "duplicate key cue"},
		{"unknown", strings.Replace(yaml, "cue: 0", "cue: 0\n    invented: wrong", 1), "unknown field"},
		{"missing-cue-zero", strings.Replace(yaml, "cue: 0", "cue: null", 1), "use strings"},
		{"missing-index", strings.Replace(yaml, "- cue: 0\n    ", "- ", 1), "explicit cue"},
		{"malformed", "must_cover: [", "inventory YAML"},
		{"multiple-documents", yaml + "\n---\nignored: value\n", "exactly one"},
		{"oversized", strings.Repeat("#big\n", filmCoverageLimit), "oversized"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := decodeFilmCoverageYAML([]byte(test.raw)); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("wanted %q, got %v", test.want, err)
			}
		})
	}
	wrongMedia, err := store.Put(ctx, bytes.NewReader(legacy), "application/json")
	if err != nil {
		t.Fatal(err)
	}
	record.CoverageInventory = &wrongMedia
	if _, err := readFilmCoverage(ctx, store, record); err == nil || !strings.Contains(err.Error(), "legacy JSON") {
		t.Fatal("legacy JSON MIME unexpectedly accepted", err)
	}
	wrongMedia.MediaType = filmCoverageMedia
	record.CoverageInventory = &wrongMedia
	if _, err := readFilmCoverage(ctx, store, record); err == nil || !strings.Contains(err.Error(), "authored as YAML") {
		t.Fatal("changing the MIME did not reject a JSON body", err)
	}
	header.SourceSHA = strings.Repeat("f", 64)
	if _, err := validateFilmCoverageYAML(valid, header, record.Plan.Captions); err == nil || !strings.Contains(err.Error(), "differs from") {
		t.Fatal("accepted inventory for another source", err)
	}
}

func TestWholeFilmCoverageYAMLUsesExactLiveResponseBytes(t *testing.T) {
	store, dir, record, _, inv := filmCoverageFixture(t)
	_, body, err := testFilmCoverageYAML(t.Context(), store, inv)
	if err != nil {
		t.Fatal(err)
	}
	body = append([]byte("# retain the author's formatting and comment\n"), body...)
	provider, err := newDecisionProvider("external", 8*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	provider.agentPull = true
	if err := provider.bind(dir); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	type outcome struct {
		ref artifact.Ref
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		ref, err := planFilmCoverage(ctx, store, record, provider, dir)
		done <- outcome{ref, err}
	}()
	var next nextDecision
	deadline := time.Now().Add(4 * time.Second)
	for next.Request == nil && time.Now().Before(deadline) {
		var out bytes.Buffer
		if err := runDecisionNext([]string{"-run", dir}, &out); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(out.Bytes(), &next); err != nil {
			t.Fatal(err)
		}
		if next.Request == nil {
			select {
			case res := <-done:
				t.Fatalf("planner exited before dispatch: %v", res.err)
			default:
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	if next.Request == nil || next.Request.Purpose != "film-coverage-planning" ||
		!strings.Contains(next.Request.Prompt, "exact_yaml_header") || !strings.Contains(next.Request.Prompt, "inventory_yaml") ||
		len(next.Request.Attachments) != 0 {
		t.Fatalf("unexpected planning handoff: %+v", next)
	}
	args := []string{"-request", next.Path, "-request-sha256", next.RequestSHA, "-reviewer", "synthetic-test-fixture"}
	if err := runDecisionSubmit(args, strings.NewReader(`{"must_cover":[]}`)); err == nil {
		t.Fatal("legacy response shape accepted at transport")
	}
	payload, err := json.Marshal(filmCoverageAnswer{YAML: string(body)})
	if err != nil {
		t.Fatal(err)
	}
	if err := runDecisionSubmit(args, bytes.NewReader(payload)); err != nil {
		t.Fatal(err)
	}
	result := <-done
	if result.err != nil || result.ref.SHA256 != digest(body) || result.ref.MediaType != filmCoverageMedia || result.ref.Size != int64(len(body)) {
		t.Fatalf("did not lock original YAML identity: %+v", result)
	}
	got, err := readProductionBlob(ctx, store, result.ref, filmCoverageLimit)
	if err != nil || !bytes.Equal(got, body) {
		t.Fatal("CAS did not retain original bytes", err)
	}
	got, err = os.ReadFile(filepath.Join(dir, "film-coverage-inventory.yaml"))
	if err != nil || !bytes.Equal(got, body) {
		t.Fatal("on-disk inventory altered the authored body", err)
	}
	record.CoverageInventory = &result.ref
	if inv, err := readFilmCoverage(ctx, store, record); err != nil || len(inv.Items) != 3 {
		t.Fatal("locked response cannot be read by director", err)
	}
}
