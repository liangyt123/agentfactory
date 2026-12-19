package videoingest

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"os/exec"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/agentfactory/templaterules"
)

func TestSpokenSourceTableNoEarlyRowsOrRasterFallback(t *testing.T) {
	crop := new(bytes.Buffer)
	if err := jpeg.Encode(crop, image.NewGray(image.Rect(0, 0, 576, 300)), nil); err != nil {
		t.Fatal(err)
	}
	data := crop.Bytes()
	mk := func(title, v string) *SourceEvidenceScene {
		return &SourceEvidenceScene{Job: EvidenceActual, Title: title, Source: "审定公报", Period: "本季", Metric: "美元", Value: v, Context: "约数", Crop: data, CropSHA: fineassets.Digest(data)}
	}
	a, b := mk("总量", "40.17万亿"), mk("分类", "32.4万亿美元")
	p := EditingPlan{Frames: 1000, SceneImagesOnly: true, Assets: make([]fineassets.Placement, 2), PrivateImageRanges: []PrivateImageRange{{Start: 80, End: 212, Asset: 1, EvidenceScene: a}, {Start: 250, End: 371, Asset: 2, EvidenceScene: b}}, SourceTables: []SourceTable{{Title: "总账", Open: 11, Rows: []SourceTableRow{{1, 80, 212}, {2, 250, 371}}}}}
	states, err := p.TableStates()
	if err != nil || len(states) != 3 {
		t.Fatal(states, err)
	}
	if states[0].Start != 11 || states[0].End != 80 || !strings.Contains(states[0].SVG, "总账") || strings.Contains(states[0].SVG, "40.17") || states[0].Box().H >= states[1].Box().H {
		t.Fatal("bad early compact shell")
	}
	if states[1].End != 250 || !strings.Contains(states[1].SVG, "40.17万亿美元") || strings.Contains(states[1].SVG, "32.4") || !strings.Contains(states[2].SVG, "40.17万亿美元") || !strings.Contains(states[2].SVG, "32.4万亿美元") || states[2].End != 371 {
		t.Fatal("missing progressive data, units or hold")
	}
	p.SceneProgram = &SceneProgram{Scenes: []Scene{{StartFrame: 80, EndFrame: 212, Layers: []SceneLayer{{Kind: "image", Asset: 1}}}, {StartFrame: 250, EndFrame: 371, Layers: []SceneLayer{{Kind: "image", Asset: 2}}}}}
	var html strings.Builder
	compileSceneProgram(&html, p)
	if !strings.Contains(html.String(), "source-table-0") || strings.Contains(html.String(), "data:image/jpeg") || strings.Contains(html.String(), "经审核的原文摘录") {
		t.Fatal("fell back to raster")
	}
	if ff, err := exec.LookPath("ffmpeg"); err == nil {
		for _, s := range states {
			raw, e := s.ReferenceJPEG(context.Background(), ff)
			if e != nil {
				t.Fatal(e)
			}
			im, e := jpeg.DecodeConfig(bytes.NewReader(raw))
			if e != nil || im.Width != 576 || im.Height*s.Box().W != im.Width*s.Box().H {
				t.Fatal("wrong table reference", im, e)
			}
		}
	}
	p.SourceTables[0].Rows[1].Reveal--
	if _, err = p.TableStates(); err == nil {
		t.Fatal("accepted unbound timing")
	}
	p.SourceTables[0].Rows = p.SourceTables[0].Rows[:1]
	if _, err = p.TableStates(); err == nil {
		t.Fatal("left a source screenshot uncovered")
	}
}

func TestSpokenSourceTableHeaderAndExactDisclosures(t *testing.T) {
	crop := new(bytes.Buffer)
	if err := jpeg.Encode(crop, image.NewGray(image.Rect(0, 0, 576, 300)), nil); err != nil {
		t.Fatal(err)
	}
	e := SourceEvidenceScene{Job: EvidenceActual, Title: "本地用水", Source: "水务局·用水公报", Period: "2025.9.30", Value: "23吨", Metric: "户均", Context: "全市", Crop: crop.Bytes(), CropSHA: fineassets.Digest(crop.Bytes())}
	period := int64(248)
	p := EditingPlan{Frames: 447, Assets: make([]fineassets.Placement, 1), PrivateImageRanges: []PrivateImageRange{{Asset: 1, Start: 350, End: 430, EvidenceScene: &e}}, SourceTables: []SourceTable{{Title: "用水", Open: 0, Rows: []SourceTableRow{{1, 350, 430}}, Context: &SourceTableContext{PublisherFrame: 207, PeriodFrame: &period, Period: "二零二五年九月末"}}}}
	a, err := p.TableStates()
	if err != nil || len(a) != 4 {
		t.Fatal(a, err)
	}
	expect := []struct {
		f                    int64
		source, date, number bool
	}{{0, false, false, false}, {207, true, false, false}, {248, true, true, false}, {350, true, false, true}}
	for i, w := range expect {
		if a[i].Start != w.f || strings.Contains(a[i].SVG, "水务局") != w.source || strings.Contains(a[i].SVG, "二零二五年九月末") != w.date || strings.Contains(a[i].SVG, "23吨") != w.number {
			t.Fatalf("bad stage %d", i)
		}
	}
	if !(a[0].Box().H < a[1].Box().H && a[1].Box().H < a[3].Box().H) {
		t.Fatal("source stages did not progress")
	}
}

func TestPhoneLedgerRetainsExactSourceAndHoldsNumbersUntilDisclosure(t *testing.T) {
	p := templaterules.Palette{Background: "#102028", Primary: "#FFFFFF", Body: "#EAF2EF", Accent: "#97E8CF"}
	e := SourceEvidenceScene{Job: EvidenceForward, Title: "Sample Industry", Source: "Sample release p. 7", Period: "FY48–49",
		Value: "about 31%", Context: "illustrative target, not actual", Metric: "operating margin"}
	before, after := phoneLedgerSVG("Sample Industry", nil, p, ""), phoneLedgerSVG("Sample Industry", &e, p, "")
	for _, x := range []string{e.Value, e.Context, e.Metric, e.Source, e.Period} {
		if strings.Contains(before, x) || !strings.Contains(after, x) || strings.Contains(after, "data:image") {
			t.Fatalf("row lost verified copy, showed it early, or rendered a screenshot: %q", x)
		}
	}
	leadSVG := phoneLedgerSVG("Sample Industry", nil, p, e.Source)
	if !strings.Contains(leadSVG, e.Source) || strings.Contains(leadSVG, e.Value) || strings.Contains(leadSVG, e.Period) {
		t.Fatal("measured attribution lead may not publish its future row")
	}
	lead := (TableState{Ledger: true}).Box()
	value := (TableState{Asset: 1, Ledger: true}).Box()
	if lead.X != value.X || lead.Y != value.Y || value.Y+value.H > 930 {
		t.Fatal("ledger forces a focal jump or covers the existing subtitle lane")
	}
}
