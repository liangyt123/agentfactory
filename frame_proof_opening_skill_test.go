package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liangyt123/agentfactory/internal/frameproof"
	"github.com/liangyt123/agentfactory/internal/strictyaml"
)

type openingProofCheck struct {
	ID        string `json:"id"`
	Check     string `json:"check"`
	Start     int    `json:"start"`
	End       int    `json:"end"`
	ROI       [4]int `json:"roi"`
	Witness   string `json:"witness"`
	MinFrames int    `json:"min_frames"`
}

type openingProofFixtures struct {
	Schema    string `json:"schema"`
	Scope     string `json:"scope"`
	Synthetic bool   `json:"examples_are_synthetic"`
	FPS       int    `json:"fps"`
	Frames    int    `json:"frames"`
	Authoring struct {
		Positive []string `json:"positive"`
		Negative []string `json:"negative"`
		Witness  []string `json:"required_witnesses"`
		Preserve []string `json:"preserve"`
		Limits   []string `json:"limits"`
	} `json:"authoring"`
	Checks      []openingProofCheck `json:"checks"`
	Regressions []struct {
		ID         string   `json:"id"`
		ExpectFail []string `json:"expect_failed"`
	} `json:"regressions"`
}

func openingFixtureDigest(b []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func paintOpeningProofFixture(kind string, n int, fill func(image.Rectangle, color.Color)) {
	fill(image.Rect(0, 0, 180, 320), color.RGBA{18, 27, 36, 255})
	fill(image.Rect(10, 143, 171, 201), color.RGBA{64, 69, 58, 255})
	switch {
	case kind == "floating_top_insert":
		fill(image.Rect(68, 24, 112, 44), color.RGBA{42, 149, 202, 255})
	case kind == "disconnected_first_table" && n >= 7:
		// Replaces the set while keeping the lead and numerical clock intact.
		fill(image.Rect(12, 35, 109, 201), color.RGBA{33, 49, 67, 255})
	default:
		fill(image.Rect(37, 108, 98, 139), color.RGBA{71, 93, 67, 255})
		fill(image.Rect(37, 132, 97, 146), color.RGBA{164, 117, 70, 255})
	}
	fill(image.Rect(107, 69, 150, 129), color.RGBA{189, 132, 94, 255})
	if kind == "face_ghost" && n >= 7 && n < 14 {
		fill(image.Rect(65, 72, 98, 119), color.RGBA{203, 156, 119, 255})
	}
	mouthFrame := n
	if kind == "wrong_mouth_frame" {
		mouthFrame += 9 // Wrong presenter clock, not a shifted container PTS.
	}
	m := color.RGBA{227, 123, 113, 255}
	if mouthFrame >= 12 && mouthFrame < 21 {
		m = color.RGBA{91, 32, 41, 255}
	}
	fill(image.Rect(117, 103, 140, 116), m)
	if n >= 7 && n < 30 {
		fill(image.Rect(23, 206, 158, 250), color.RGBA{16, 30, 40, 255})
		fill(image.Rect(29, 217, 66, 229), color.RGBA{134, 212, 193, 255})
	}
	if (n >= 14 && n < 30) || (kind == "premature_fact" && n >= 8 && n < 14) || (kind == "stale_fact" && n >= 30) {
		fill(image.Rect(116, 228, 151, 245), color.RGBA{243, 245, 216, 255})
	}
}

func TestStoryboardOpeningSkillThroughDecodedDelivery(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	data, err := os.ReadFile(".agents/skills/agentfactory-video-storyboard/references/opening-motif-first-ledger.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var fixtures openingProofFixtures
	if err := strictyaml.Decode(data, 32<<10, &fixtures); err != nil {
		t.Fatal(err)
	}
	if fixtures.Schema != "agentfactory.storyboard-opening-motif-fixtures/v1" || fixtures.Scope != "required_physical_opening_to_first_native_table" ||
		!fixtures.Synthetic || fixtures.FPS != 30 || fixtures.Frames != 36 || len(fixtures.Checks) != 9 ||
		!slices.Equal(fixtures.Authoring.Preserve, []string{"facts", "fact_onset_and_reading_time", "source_video_clock", "original_audio", "captions", "other_windows"}) ||
		len(fixtures.Authoring.Positive) != 4 || len(fixtures.Authoring.Negative) != 4 || len(fixtures.Authoring.Witness) != 4 || len(fixtures.Authoring.Limits) != 3 {
		t.Fatalf("unexpected opening Skill contract: %+v", fixtures)
	}

	// Authoritative hand-written specimen swatches. They are independent of the
	// rendered test MP4 and not reckoned from timelines or checker results.
	witnesses := map[string]color.RGBA{
		"motif_contact": {164, 117, 70, 255},
		"detached_top":  {42, 149, 202, 255},
		"extra_face":    {203, 156, 119, 255},
		"mouth_closed":  {227, 123, 113, 255},
		"mouth_open":    {91, 32, 41, 255},
		"table_lead":    {134, 212, 193, 255},
		"table_value":   {243, 245, 216, 255},
	}
	dir := t.TempDir()
	for i := range fixtures.Checks {
		c := &fixtures.Checks[i]
		want, exists := witnesses[c.Witness]
		if !exists || c.ROI[2] < 1 || c.ROI[3] < 1 || c.ROI[2] > frameproof.Width || c.ROI[3] > frameproof.Height {
			t.Fatalf("invalid declared witness: %+v", c)
		}
		im := image.NewRGBA(image.Rect(0, 0, c.ROI[2], c.ROI[3]))
		draw.Draw(im, im.Bounds(), image.NewUniform(want), image.Point{}, draw.Src)
		var b bytes.Buffer
		if err := png.Encode(&b, im); err != nil {
			t.Fatal(err)
		}
		c.Witness = openingFixtureDigest(b.Bytes())
		if err := os.WriteFile(filepath.Join(dir, c.Witness+".png"), b.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
	source, rule := strings.Repeat("1", 64), strings.Repeat("a", 64)
	b, err := json.Marshal(map[string]any{
		"schema": "agentfactory.frame-contract/v1", "source_sha256": source, "rule_sha256": rule,
		"fps": fixtures.FPS, "frames": fixtures.Frames, "cases": fixtures.Checks,
	})
	if err != nil {
		t.Fatal(err)
	}
	spec, pin := filepath.Join(dir, "contract.yaml"), openingFixtureDigest(b)
	if err := os.WriteFile(spec, b, 0600); err != nil {
		t.Fatal(err)
	}
	gate, err := frameproof.Lock(spec, pin, source, rule)
	if err != nil {
		t.Fatal(err)
	}
	// This hard-coded inventory prevents a change to YAML from silently dropping a regression.
	ids := []string{"coherent_grounded_opening", "floating_top_insert", "disconnected_first_table", "face_ghost", "wrong_mouth_frame", "premature_fact", "stale_fact"}
	if len(fixtures.Regressions) != len(ids) {
		t.Fatal("opening regression cases missing")
	}
	for i, c := range fixtures.Regressions {
		if c.ID != ids[i] || (i == 0) != (len(c.ExpectFail) == 0) {
			t.Fatalf("missing or reclassified regression %q", ids[i])
		}
		t.Run(c.ID, func(t *testing.T) {
			path := renderDecodedFrameSpecimen(t, ctx, c.ID, fixtures.Frames, func(n int, fill func(image.Rectangle, color.Color)) {
				paintOpeningProofFixture(c.ID, n, fill)
			})
			file, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			actualSHA := openingFixtureDigest(file)
			r, err := proveDelivery(ctx, gate, path, actualSHA)
			expectPass := len(c.ExpectFail) == 0
			if (err == nil) != expectPass || r.Passed != expectPass || r.Video != actualSHA || r.Contract != pin || r.Source != source ||
				r.Rule != rule || r.Frames != fixtures.Frames || len(r.Cases) != len(fixtures.Checks) {
				t.Fatalf("unexpected existing production gate result: %+v, %v", r, err)
			}
			var failed []string
			for _, item := range r.Cases {
				if !item.Passed {
					failed = append(failed, item.ID)
				}
			}
			if !slices.Equal(failed, c.ExpectFail) {
				t.Fatalf("failed witnesses: got %v, want %v", failed, c.ExpectFail)
			}
			var cli bytes.Buffer
			err = runFrameProof([]string{"-spec", spec, "-spec-sha256", pin, "-source-sha256", source, "-rule-sha256", rule, "-video", path}, &cli)
			var decoded frameproof.Report
			if (err == nil) != expectPass || strictyaml.Decode(cli.Bytes(), 32<<10, &decoded) != nil ||
				decoded.Passed != expectPass || decoded.Video != r.Video || !slices.Equal(r.Cases, decoded.Cases) {
				t.Fatalf("production CLI differs from delivery gate: %v, %s", err, cli.Bytes())
			}
		})
	}
}
