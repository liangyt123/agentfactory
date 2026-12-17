package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestHFRenderResponseBinding(t *testing.T) {
	req := []byte("bound request")
	no := false
	yes := true
	h := evolutionDigest([]byte("artifact"))
	good := hfRenderResponse{"director-hf-render-response/v1", evolutionDigest(req), "0.10.30", h, h, h, &no}
	if e := hfCheckRenderResponse(req, good); e != nil {
		t.Fatal(e)
	}
	for _, bad := range []hfRenderResponse{
		{good.Schema, h, good.Version, h, h, h, &no},
		{good.Schema, good.RequestSHA, "wrong", h, h, h, &no},
		{good.Schema, good.RequestSHA, good.Version, "", h, h, &no},
		{good.Schema, good.RequestSHA, good.Version, h, h, h, &yes},
		{good.Schema, good.RequestSHA, good.Version, h, h, h, nil},
	} {
		if hfCheckRenderResponse(req, bad) == nil {
			t.Fatal("invalid response accepted")
		}
	}
}

// Replays actual public CI output, not an attested new worker run. The
// fixture is supplied explicitly; no private input is needed for this test.
func TestHFPublicCIRenderReplay(t *testing.T) {
	fixture := os.Getenv("AF_HF_REPLAY_FIXTURE")
	if fixture == "" {
		t.Skip("requires previous public CI fixture")
	}
	root := t.TempDir()
	c := hfCandidate(exampleHFProgram())
	dir := filepath.Join(root, c.ID)
	if e := os.MkdirAll(filepath.Join(dir, "project"), 0700); e != nil {
		t.Fatal(e)
	}
	mustWrite := func(p string, b []byte) {
		t.Helper()
		if e := os.WriteFile(p, b, 0600); e != nil {
			t.Fatal(e)
		}
	}
	mustRead := func(p string) []byte {
		t.Helper()
		b, e := os.ReadFile(p)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	// This is an import-contract replay with a synthetic project binding. The
	// actual video and both upstream checks are the previously generated CI files.
	content := []byte("public CI import replay, not worker provenance")
	mustWrite(filepath.Join(dir, "project", "index.html"), content)
	source := filepath.Join(fixture, "smoke.mp4")
	srcSHA, e := jointFileHash(source)
	if e != nil {
		t.Fatal(e)
	}
	s := routeProbeSpec{Source: source, SourceSHA: srcSHA, Start: 0, End: 144, Reference: source}
	req := evolutionJSON(hfRenderRequest{"director-hf-render-request/v1", c.ID, "0.10.30", 144, srcSHA, 0, evolutionDigest(evolutionJSON(c.HFProgram)), map[string]string{"index.html": evolutionDigest(content)}})
	mustWrite(filepath.Join(dir, "render-request.json"), req)
	video := mustRead(filepath.Join(fixture, "visual.mp4"))
	lint := mustRead(filepath.Join(fixture, "lint.json"))
	check := mustRead(filepath.Join(fixture, "check.json"))
	mustWrite(filepath.Join(dir, "external-visual.mp4"), video)
	mustWrite(filepath.Join(dir, "external-lint.json"), lint)
	mustWrite(filepath.Join(dir, "external-check.json"), check)
	no := false
	response := hfRenderResponse{"director-hf-render-response/v1", evolutionDigest(req), "0.10.30", evolutionDigest(video), evolutionDigest(lint), evolutionDigest(check), &no}
	mustWrite(filepath.Join(dir, "render-response.json"), evolutionJSON(response))
	ctx := context.Background()
	prov, e := filepath.Abs("tools/video")
	if e != nil {
		t.Fatal(e)
	}
	py, e := exec.LookPath("python3")
	if e != nil {
		t.Fatal(e)
	}
	rows, e := routeRenderGraph(ctx, s, []routeCandidate{c}, root, prov, py, 1, true)
	if e != nil {
		t.Fatal(e)
	}
	if len(rows) != 1 || rows[0].Decode.Frames != 144 || rows[0].Render.PromotionAllowed == nil || *rows[0].Render.PromotionAllowed {
		t.Fatal("bad imported candidate")
	}
	t.Logf("public CI visual replay: 144 frames, candidate=%s, pcm=%s", rows[0].Render.VideoSHA, rows[0].Decode.Audio)
	again, e := routeRenderGraph(ctx, s, []routeCandidate{c}, root, prov, py, 1, true)
	if e != nil || !bytes.Equal(evolutionJSON(rows), evolutionJSON(again)) {
		t.Fatalf("replay differed: %v", e)
	}
	review, e := routeReviewGraph(ctx, routeEvolutionSpec{Probe: s}, rows, root, 1, 0)
	if e != nil || review != nil {
		t.Fatalf("expected review pending, got %v %v", review, e)
	}
	t.Log("actual StepHarbor review request generated; no artistic approval")
	mustWrite(filepath.Join(dir, "external-visual.mp4"), append(video, 0))
	if _, e = hfValidateExternalRender(s, c, dir); e == nil {
		t.Fatal("modified media accepted")
	}
	mustWrite(filepath.Join(dir, "external-visual.mp4"), video)
	skipped := []byte(`{"ok":true,"browserSkipped":true}`)
	mustWrite(filepath.Join(dir, "external-check.json"), skipped)
	response.CheckSHA = evolutionDigest(skipped)
	mustWrite(filepath.Join(dir, "render-response.json"), evolutionJSON(response))
	if _, e = hfValidateExternalRender(s, c, dir); e == nil {
		t.Fatal("skipped browser accepted")
	}
	mustWrite(filepath.Join(dir, "external-check.json"), check)
	response.CheckSHA = evolutionDigest(check)
	mustWrite(filepath.Join(dir, "render-response.json"), evolutionJSON(response))
	mustWrite(filepath.Join(dir, "project", "extra.html"), []byte("extra"))
	if _, e = hfValidateExternalRender(s, c, dir); e == nil {
		t.Fatal("extra project file accepted")
	}
}
