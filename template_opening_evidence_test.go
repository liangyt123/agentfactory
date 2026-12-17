package main

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/finevisual"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestOpeningEvidenceCandidateBoundaries(t *testing.T) {
	d := make([]openingDelta, 750)
	found := openingCandidates(d)
	if len(found) != 2 || found[0].at != 0 || found[1].at != 749 {
		t.Fatal(found)
	}
	d[47] = openingDelta{2200, 1500}
	d[52] = openingDelta{1800, 1500}
	d[211] = openingDelta{1500, 1200}
	for i := 115; i < 130; i++ {
		d[i] = openingDelta{720, 200}
	}
	got := openingCandidates(d)
	cuts, motion := 0, 0
	for _, p := range got {
		if p.kind == "cut_candidate" {
			cuts++
			if p.at != 47 && p.at != 211 {
				t.Fatalf("candidate cluster emitted redundant peaks: %v", got)
			}
		}
		if p.kind == "motion_candidate" && p.at >= 115 && p.at <= 130 {
			motion++
		}
	}
	if cuts != 2 || motion != 1 || len(got) > 11 {
		t.Fatal(got)
	}
}
func TestOpeningEvidenceBoundReview(t *testing.T) {
	ctx := context.Background()
	store, e := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if e != nil {
		t.Fatal(e)
	}
	put := func(c color.Color) artifact.Ref {
		t.Helper()
		m := image.NewRGBA(image.Rect(0, 0, finevisual.Width, finevisual.Height))
		draw.Draw(m, m.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
		var b bytes.Buffer
		if e = jpeg.Encode(&b, m, nil); e != nil {
			t.Fatal(e)
		}
		ref, err := store.Put(ctx, &b, "image/jpeg")
		if err != nil {
			t.Fatal(err)
		}
		return ref
	}
	blue, red := put(color.RGBA{80, 110, 180, 255}), put(color.RGBA{180, 90, 80, 255})
	base := openingRequest{Schema: openingEvidenceSchema, SourceSHA: strings.Repeat("a", 64), Frames: 90, Candidates: []openingCandidate{
		{"o01", "anchor", []openingSample{{0, blue}}},
		{"o02", "cut_candidate", []openingSample{{28, blue}, {39, blue}, {40, red}, {52, red}}},
		{"o03", "anchor", []openingSample{{89, red}}},
	}}
	base.RequestSHA, e = openingRequestDigest(base)
	if e != nil {
		t.Fatal(e)
	}
	receipt := openingReceipt{Schema: openingEvidenceSchema, RequestSHA: base.RequestSHA}
	receipt.Result.Observations = []openingObservation{
		{"o01", "unknown", "presenter_full", "presenter_full", "unknown"},
		{"o02", "cut", "presenter_full", "subject_full", "unknown"},
		{"o03", "unknown", "subject_full", "subject_full", "unknown"},
	}
	if e = verifyOpening(ctx, store, base, receipt); e != nil {
		t.Fatal(e)
	}
	for name, mutate := range map[string]func(*openingReceipt){
		"reordered":                  func(r *openingReceipt) { r.Result.Observations[1].ID = "o03" },
		"imagined anchor transition": func(r *openingReceipt) { r.Result.Observations[0].Transition = "cut" },
		"narrative claim":            func(r *openingReceipt) { r.Result.Observations[1].Before = "claim" },
		"unknown subject under positive continuity": func(r *openingReceipt) {
			r.Result.Observations[1].Before = "unknown"
			r.Result.Observations[1].SubjectContinuity = "same_visible_subject"
		},
		"different reference request": func(r *openingReceipt) { r.RequestSHA = strings.Repeat("b", 64) },
	} {
		t.Run(name, func(t *testing.T) {
			r := receipt
			r.Result.Observations = append([]openingObservation(nil), receipt.Result.Observations...)
			mutate(&r)
			if verifyOpening(ctx, store, base, r) == nil {
				t.Fatal("accepted unsupported receipt")
			}
		})
	}
	rec := receipt
	rec.Result.Observations = append([]openingObservation(nil), receipt.Result.Observations...)
	rec.Result.Observations[1].Transition = "unknown"
	if e = verifyOpening(ctx, store, base, rec); e != nil {
		t.Fatal("unknown must be preserved", e)
	}
}
func TestOpeningEvidenceSilentStaticAndMeasuredCut(t *testing.T) {
	if _, e := exec.LookPath("ffmpeg"); e != nil {
		t.Skip("requires local decoder")
	}
	dir := t.TempDir()
	video := filepath.Join(dir, "silent-test.mp4")
	// Generated test card only: bottom stripe change is not a new scene,
	// while the later whole-frame replacement is candidate evidence.
	cmd := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=c=black:s=96x160:r=30:d=3", "-vf", "drawbox=x=0:y=144:w=96:h=16:color=white:t=fill:enable='between(n,15,20)',drawbox=x=0:y=0:w=96:h=160:color=white:t=fill:enable='gte(n,45)'", "-an", "-c:v", "libx264", "-threads", "1", "-y", video)
	if out, e := cmd.CombinedOutput(); e != nil {
		t.Fatalf("%v %s", e, out)
	}
	store, e := artifact.NewFilesystem(filepath.Join(dir, "cas"), maxArtifact)
	if e != nil {
		t.Fatal(e)
	}
	r, e := requestOpening(context.Background(), store, video)
	if e != nil {
		t.Fatal(e)
	}
	if r.Frames != 90 || len(r.Candidates) < 3 {
		t.Fatal(r)
	}
	gotCut := false
	for _, c := range r.Candidates {
		if c.Kind == "anchor" {
			continue
		}
		n := c.Samples[2].Frame
		if n >= 12 && n <= 24 {
			t.Fatal("subtitle-only stripe became candidate", c)
		}
		if c.Kind == "cut_candidate" && n == 45 {
			gotCut = true
		}
	}
	if !gotCut {
		t.Fatal("normalized adjacent cut was not retained", r.Candidates)
	}
}
