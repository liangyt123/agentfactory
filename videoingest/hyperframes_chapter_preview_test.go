package videoingest

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"regexp"
	"strings"
	"testing"
)

func chapterImage(t *testing.T, shade uint8) ChapterEvidenceImage {
	t.Helper()
	p := image.NewRGBA(image.Rect(0, 0, 160, 160))
	p.Set(0, 0, color.RGBA{R: shade, A: 255})
	var b bytes.Buffer
	if err := png.Encode(&b, p); err != nil {
		t.Fatal(err)
	}
	return ChapterEvidenceImage{Image: b.Bytes(), SHA256: fmt.Sprintf("%x", sha256.Sum256(b.Bytes()))}
}

func TestHostChapterOwnership(t *testing.T) {
	a, b := chapterImage(t, 10), chapterImage(t, 20)
	a.Start, a.End = 60, 90
	b.Start, b.End = 90, 120
	p := EditingPlan{SchemaVersion: EditingPlanSchema, SourceSHA256: strings.Repeat("a", 64), SourceDurationMS: 6000, Frames: 180, FPS: 30, Width: 720, Height: 1280, Layout: "full",
		Captions: []EditingCaption{{StartFrame: 30, EndFrame: 120, Text: "Caption remains"}},
		ChapterPreview: &ChapterPreview{Sections: []ChapterSection{
			{Card: &DataCardPreview{Start: 10, End: 60}},
			{Split: &ChapterUpperSplit{Evidence: []ChapterEvidenceImage{a, b}}},
		}}}
	h, err := CompileHyperFrames(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, needle := range []string{"chapter-upper-0", "chapter-upper-1", "host-data-card", "Caption remains", a.name(), b.name()} {
		if !strings.Contains(h, needle) {
			t.Fatal("missing compiled piece", needle)
		}
	}
	if strings.Count(h, `data-has-audio="true"`) != 1 || strings.Count(h, "const tl=") != 1 ||
		strings.Count(h, "top:460,width:292,height:519") != 1 {
		t.Fatal("not one tempo, presenter, or owner")
	}
	wire, err := json.Marshal(p)
	if err != nil || bytes.Contains(wire, []byte(a.SHA256)) {
		t.Fatal("host variant was emitted in model plan")
	}
	p.ChapterPreview.Sections[0].Card.End = 61
	if _, err = CompileHyperFrames(p); err == nil {
		t.Fatal("accepted overlap")
	}
	p.ChapterPreview.Sections[0].Card.End = 60
	p.ChapterPreview.Sections[1].Split.Evidence[1].Start = 91
	if _, err = CompileHyperFrames(p); err == nil {
		t.Fatal("accepted upper evidence gap")
	}
	p.ChapterPreview.Sections[1].Split.Evidence[1].Start = 90
	p.ChapterPreview.Sections[1].Split.Evidence[1].SHA256 = a.SHA256
	if _, err = CompileHyperFrames(p); err == nil {
		t.Fatal("accepted changed or repeating bytes")
	}
}

func TestHostChapterPaperAndClosingUseSamePresenter(t *testing.T) {
	a, b, d := chapterImage(t, 10), chapterImage(t, 20), chapterImage(t, 30)
	a.Start, a.End = 20, 40
	b.Start, b.End = 40, 60
	d.Start, d.End = 76, 130
	o := &ChapterClosingDissolve{Asset: d, FadeFrames: 18}
	p := EditingPlan{SchemaVersion: EditingPlanSchema, SourceSHA256: strings.Repeat("b", 64), SourceDurationMS: 6000, Frames: 180, FPS: 30, Width: 720, Height: 1280, Layout: "full",
		Captions:       []EditingCaption{{StartFrame: 70, EndFrame: 160, Text: "Last question stays"}},
		ChapterPreview: &ChapterPreview{Sections: []ChapterSection{{Split: &ChapterUpperSplit{Evidence: []ChapterEvidenceImage{a, b}, Paper: true}}, {Closing: o}}}}
	h, err := CompileHyperFrames(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"chapter-paper-shell", "chapter-closing-metaphor", "Last question stays", "duration:0.600000,ease:'none'"} {
		if strings.Count(h, q) != 1 {
			t.Fatal("missing or duplicated chapter visual witness", q)
		}
	}
	if strings.Count(h, `data-has-audio="true"`) != 1 || strings.Count(h, "<video") != 1 || strings.Contains(h, "volume:") || strings.Contains(h, "#caption-") {
		t.Fatal("closing altered sole audio owner or captions")
	}
	o.Asset.Start = 59
	if _, err = CompileHyperFrames(p); err == nil {
		t.Fatal("overlap with paper shell accepted")
	}
	o.Asset.Start = 76
	o.FadeFrames = 25
	if _, err = CompileHyperFrames(p); err == nil {
		t.Fatal("out-of-range dissolve accepted")
	}
}

func TestCompileChapterSurveyFourteenMinutesNoRenderer(t *testing.T) {
	img := func(i uint8, a, b int64) ChapterEvidenceImage {
		x := chapterImage(t, i)
		x.Start = a
		x.End = b
		return x
	}
	on := img(1, 20, 240)
	p := EditingPlan{SchemaVersion: EditingPlanSchema, SourceSHA256: strings.Repeat("b", 64), SourceDurationMS: 848000, Frames: 25440, FPS: 30, Width: 720, Height: 1280, Layout: "full",
		Captions: []EditingCaption{{StartFrame: 25111, EndFrame: 25434, Text: "Question at the end"}},
		ChapterPreview: &ChapterPreview{Sections: []ChapterSection{
			{Opening: &OpeningBackdrop{Intro: 20, Foreground: 80, Pivot: 150, Release: 240, ImageSHA256: on.SHA256, Image: on.Image}},
			{Card: &DataCardPreview{Start: 240, End: 360}},
			{Split: &ChapterUpperSplit{Evidence: []ChapterEvidenceImage{img(2, 360, 435), img(3, 435, 510)}}},
			{Fallback: &ChapterPresenterOnly{Start: 900, End: 1200, Reason: "missing_approved_asset"}},
			{Card: &DataCardPreview{Start: 15000, End: 15068}},
			{Split: &ChapterUpperSplit{Paper: true, Evidence: []ChapterEvidenceImage{img(4, 20000, 20500), img(5, 20500, 21000)}}},
			{Closing: &ChapterClosingDissolve{Asset: img(6, 24800, 25200), FadeFrames: 18}},
		}}}
	if _, err := CompileHyperFrames(p); err == nil {
		t.Fatal("bounded native preview accepted long survey")
	}
	x, err := CompileChapterSurvey(p)
	if err != nil {
		t.Fatal(err)
	}
	var end int64
	var counts = map[string]int{}
	ids := map[string]bool{}
	for _, v := range x.Spans {
		if v.Start != end || v.End <= v.Start || ids[v.ID] {
			t.Fatalf("ownership not gapless+unique %#v", v)
		}
		ids[v.ID] = true
		counts[v.Family]++
		end = v.End
	}
	if end != 25440 || counts["card"] != 2 || counts["split"] != 2 || counts["closing"] != 1 {
		t.Fatalf("lost role or total runtime: %d %#v", end, counts)
	}
	for _, id := range []string{"af-chapter-card-00240-panel", "af-chapter-card-15000-panel", "af-chapter-split-00360-0", "af-chapter-split-20000-1", "af-chapter-opening-00020", "af-chapter-closing-24800"} {
		if strings.Count(x.HTML, `id="`+id+`"`) != 1 {
			t.Fatal("missing DOM scope", id)
		}
	}
	scanned := map[string]bool{}
	for _, m := range regexp.MustCompile(` id="([^"]+)"`).FindAllStringSubmatch(x.HTML, -1) {
		if scanned[m[1]] {
			t.Fatal("duplicate DOM id", m[1])
		}
		scanned[m[1]] = true
	}
	if strings.Count(x.HTML, `data-has-audio="true"`) != 1 || strings.Count(x.HTML, "const tl=") != 1 || !strings.Contains(x.HTML, "Question at the end") {
		t.Fatal("survey changed program voice or captions")
	}
	p.ChapterPreview.Sections[4].Card.Start = 1100
	if _, err := CompileChapterSurvey(p); err == nil {
		t.Fatal("overlap through fallback accepted")
	}
	p.ChapterPreview.Sections[4].Card.Start = 15000
	p.ChapterPreview.Sections[5].Split.Evidence[0].Image[0] ^= 1
	if _, err := CompileChapterSurvey(p); err == nil {
		t.Fatal("damaged evidence was silently treated like missing evidence")
	}
}
