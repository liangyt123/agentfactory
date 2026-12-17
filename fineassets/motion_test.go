package fineassets

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestMotionFrameCoverage(t *testing.T) {
	p := Placement{Query: Query{40, 100, "兔子"}, Motion: true}
	s := MotionStages(p)
	if len(s) != 7 || s[0].Start != p.Start || s[6].End != p.End || s[3].Opacity != 100 {
		t.Fatal(s)
	}
	for i, v := range s {
		if v.End <= v.Start || (i > 0 && s[i-1].End != v.Start) {
			t.Fatal("gap or overlap", s)
		}
	}
	p.Motion = false
	if len(MotionStages(p)) != 1 {
		t.Fatal("legacy mode changed")
	}
}

func TestMotionDecodedFrames(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg unavailable")
	}
	a := fixture(t).Assets[0]
	p := Placement{Query: Query{0, 60, "美债市场走势"}, ID: a.ID, SHA: a.SHA, JPEG: a.JPEG, Score: 1000, Motion: true}
	for _, animated := range []bool{true, false} {
		filters := []string{}
		for _, v := range MotionStages(p) {
			o := v.Opacity
			if !animated {
				o = 100
			}
			c := fmt.Sprintf("0x%02x%02x%02x", (255*o+16*(100-o))/100, 23*(100-o)/100, 34*(100-o)/100)
			filters = append(filters, fmt.Sprintf("drawbox=x=72:y=300:w=576:h=300:color=%s:t=fill:enable='between(n,%d,%d)'", c, v.Start, v.End-1))
		}
		video := filepath.Join(t.TempDir(), "motion.mp4")
		cmd := exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", "color=0x101722:s=720x1280:r=30:d=2", "-vf", strings.Join(filters, ","), "-c:v", "mpeg4", "-q:v", "2", "-threads", "1", video)
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, b)
		}
		obs, err := MeasureRect(context.Background(), ff, video, []Placement{p}, 72, 300, 576, 300)
		if err != nil || len(obs) != 5 {
			t.Fatal(obs, err)
		}
		pass := true
		for _, o := range obs {
			pass = pass && o.Passed
		}
		if pass != animated {
			t.Fatal("motion gate", animated, obs)
		}
	}
}

func TestVisualRankingPreservesAmbiguity(t *testing.T) {
	l := fixture(t)
	art, err := conceptImage("Rabbit animal")
	if err != nil {
		t.Fatal(err)
	}
	l.Assets[1].JPEG, l.Assets[1].SHA = art, Digest(art)
	l.Assets[0].Description = "兔子森林"
	q := []Query{{0, 90, "兔子森林"}}
	e := Ledger{Schema: Schema, Method: "lexical", Queries: q}
	if p, err := Match(l, q, e); err != nil || len(p) != 0 {
		t.Fatal("legacy ambiguity", p, err)
	}
	e.Ranker, e.Motion = VisualRanker, true
	p, err := Match(l, q, e)
	if err != nil || len(p) != 1 || p[0].ID != "rabbit" || !p[0].Motion || p[0].Quality <= 0 {
		t.Fatal("quality ranking", p, err)
	}
	l.Assets[0].Description = "兔子花园"
	e.Method, e.Model, e.ModelDigest = "ollama-local", "mock", Digest([]byte("mock"))
	e.Vectors = [][]float32{{1, 0}, {1, 0}, {1, 0}}
	if p, err := Match(l, q, e); err != nil || len(p) != 0 {
		t.Fatal("different subjects resolved by quality", len(p), err)
	}
}
