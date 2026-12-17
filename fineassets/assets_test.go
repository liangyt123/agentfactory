package fineassets

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/liangyt123/agentfactory/fineedit"
)

func fixture(t *testing.T) Library {
	t.Helper()
	d := t.TempDir()
	for _, v := range []struct {
		name string
		c    color.RGBA
	}{{"a.png", color.RGBA{255, 0, 0, 255}}, {"b.png", color.RGBA{0, 255, 0, 255}}} {
		m := image.NewRGBA(image.Rect(0, 0, 576, 300))
		for y := 0; y < 300; y++ {
			for x := 0; x < 576; x++ {
				m.SetRGBA(x, y, v.c)
			}
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, m); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, v.name), buf.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
	l, err := Index(d, []Input{{"bond", "a.png", "美债市场走势"}, {"rabbit", "b.png", "兔子森林"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Index(d, []Input{{"bad", "../a.png", "测试"}}); err == nil {
		t.Fatal("path traversal accepted")
	}
	return l
}
func TestMatchingAndAbstention(t *testing.T) {
	l := fixture(t)
	c := []fineedit.Cue{{Start: 0, End: 75, Text: "美债市场走势"}, {Start: 180, End: 245, Text: "兔子森林"}, {Start: 360, End: 440, Text: "天气晴朗"}}
	q, err := Queries(500, c, nil)
	if err != nil || len(q) != 3 {
		t.Fatal(q, err)
	}
	e := Ledger{Schema: Schema, Method: "lexical", Queries: q}
	p, err := Match(l, q, e)
	if err != nil || len(p) != 2 || p[0].ID != "bond" || p[1].ID != "rabbit" {
		t.Fatal(len(p), err)
	}
	if err := ValidatePlacements(500, c, nil, p); err != nil {
		t.Fatal(err)
	}
	p[0].Start++
	if ValidatePlacements(500, c, nil, p) == nil {
		t.Fatal("invented timing accepted")
	}
	e.Queries = append([]Query(nil), q...)
	e.Queries[0].Text = "invented"
	if _, err := Match(l, q, e); err == nil {
		t.Fatal("altered query accepted")
	}
	l.Assets[0].JPEG[1] ^= 1
	if l.Validate() == nil {
		t.Fatal("tampered image accepted")
	}
}
func TestEmbeddingAndCardExclusion(t *testing.T) {
	l := fixture(t)
	c := []fineedit.Cue{{Start: 0, End: 75, Text: "美债市场走势"}, {Start: 180, End: 245, Text: "兔子森林"}}
	q, err := Queries(300, c, c[:1])
	if err != nil || len(q) != 1 || q[0].Start != 180 {
		t.Fatal(q, err)
	}
	e := Ledger{Schema: Schema, Method: "ollama-local", Model: "test:latest", ModelDigest: Digest([]byte("model")), Queries: q, Vectors: [][]float32{{1, 0}, {0, 1}, {0, 1}}}
	p, err := Match(l, q, e)
	if err != nil || len(p) != 1 || p[0].ID != "rabbit" {
		t.Fatal(len(p), err)
	}
	e.Vectors[2] = []float32{1, 1}
	p, err = Match(l, q, e)
	if err != nil || len(p) != 0 {
		t.Fatal("ambiguous match not skipped", err)
	}
	e.Vectors[2] = []float32{0, 0}
	if _, err := Match(l, q, e); err == nil {
		t.Fatal("zero vector accepted")
	}
}
func TestActualRenderRegion(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg unavailable")
	}
	l := fixture(t)
	a := l.Assets[0]
	p := Placement{Query: Query{0, 60, "美债市场走势"}, ID: a.ID, SHA: a.SHA, JPEG: a.JPEG, Score: 1000}
	d := t.TempDir()
	for _, tc := range []struct {
		col  string
		pass bool
	}{{"red", true}, {"blue", false}} {
		file := filepath.Join(d, tc.col+".mp4")
		cmd := exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", "color=black:s=720x1280:r=30:d=2", "-vf", "drawbox=x=72:y=300:w=576:h=300:color="+tc.col+":t=fill", "-c:v", "mpeg4", "-q:v", "2", "-threads", "1", file)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("fixture %v %s", err, out)
		}
		o, err := MeasureRect(context.Background(), ff, file, []Placement{p}, 72, 300, 576, 300)
		if err != nil || len(o) != 1 || o[0].Passed != tc.pass {
			t.Fatal(o, err)
		}
	}
}
