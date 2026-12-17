package videoingest

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/png"
	"strings"
	"testing"
)

func TestHostOpeningBackdropKeepsOneNarratorAndNoPivotCueVisualMutation(t *testing.T) {
	var b bytes.Buffer
	if e := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 200, 200))); e != nil {
		t.Fatal(e)
	}
	sum := sha256.Sum256(b.Bytes())
	a := &OpeningBackdrop{Intro: 30, Foreground: 60, Pivot: 90, Release: 120, ImageSHA256: hex.EncodeToString(sum[:]), Image: b.Bytes()}
	p := EditingPlan{SchemaVersion: EditingPlanSchema, SourceSHA256: strings.Repeat("a", 64), SourceDurationMS: 5000, Frames: 150, FPS: 30, Width: 720, Height: 1280, Layout: "full", Captions: []EditingCaption{{StartFrame: 0, EndFrame: 150, Text: "Fixture speech"}}, OpeningBackdrop: a}
	html, e := CompileHyperFrames(p)
	if e != nil {
		t.Fatal(e)
	}
	if strings.Count(html, `data-has-audio="true"`) != 1 || strings.Count(html, `id="opening-backdrop"`) != 1 ||
		!strings.Contains(html, `data-start="1.000000" data-duration="3.000000" data-track-index="32"`) ||
		!strings.Contains(html, `tl.set('#presenter-wrap',{opacity:0},1.000000)`) ||
		!strings.Contains(html, `width:306,height:544,borderRadius:0,opacity:1},2.000000)`) ||
		!strings.Contains(html, `width:720,height:1280,borderRadius:0,opacity:1},4.000000)`) ||
		strings.Contains(html, `},3.000000)`) {
		t.Fatal("opening lane geometry or event ownership drift")
	}
	p.SceneProgram = &SceneProgram{}
	if _, e := CompileHyperFrames(p); e == nil {
		t.Fatal("host lane and model scene program overlap")
	}
	p.SceneProgram = nil
	a.ImageSHA256 = strings.Repeat("2", 64)
	if _, e := CompileHyperFrames(p); e == nil {
		t.Fatal("unverified image bytes were emitted")
	}
}

func TestExplicitOpeningStyleBindsCircularCropWithoutLayerAtPivot(t *testing.T) {
	var imageBytes bytes.Buffer
	if e := png.Encode(&imageBytes, image.NewRGBA(image.Rect(200, 200, 560, 840))); e != nil {
		t.Fatal(e)
	}
	sum := sha256.Sum256(imageBytes.Bytes())
	style := &OpeningForegroundStyle{CenterX: 550, CenterY: 470, Diameter: 520, Blur: 12, Brightness: 64, Crop: OpeningInputCrop{X: 88, Y: 212, Size: 364}, SourceWidth: 540, SourceHeight: 960}
	a := &OpeningBackdrop{Intro: 81, Foreground: 181, Pivot: 313, Release: 375, ImageSHA256: hex.EncodeToString(sum[:]), Image: imageBytes.Bytes(), Style: style}
	p := EditingPlan{SchemaVersion: EditingPlanSchema, SourceSHA256: strings.Repeat("a", 64), SourceDurationMS: 20867, Frames: 626, FPS: 30, Width: 720, Height: 1280, Layout: "full", Captions: []EditingCaption{{StartFrame: 0, EndFrame: 626, Text: "Fixture caption"}}, OpeningBackdrop: a}
	html, e := CompileHyperFrames(p)
	if e != nil {
		t.Fatal(e)
	}
	for _, expected := range []string{
		"left:209,top:414,width:374,height:374,borderRadius:187,opacity:1},6.033333)",
		"filter:'blur(12px) brightness(0.64)'},6.033333)",
		"width:'100%',height:'100%',objectFit:'cover'},12.500000)",
	} {
		if !strings.Contains(html, expected) {
			t.Fatal("missing guarded opening effect", expected)
		}
	}
	if strings.Count(html, `data-has-audio="true"`) != 1 || strings.Contains(html, "},10.433333)") {
		t.Fatal("extra audio or pivot visual effect")
	}
	style.Crop.X = 200
	if _, e := CompileHyperFrames(p); e == nil {
		t.Fatal("out-of-source crop accepted")
	}
	a.Style = nil
	html, e = CompileHyperFrames(p)
	if e != nil || strings.Contains(html, "brightness(0.64)") || strings.Contains(html, "borderRadius:187") {
		t.Fatal("unapproved style affected default", e)
	}
}
