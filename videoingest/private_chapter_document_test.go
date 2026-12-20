package videoingest

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/fineassets"
)

func chapterDocumentTestJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	var out bytes.Buffer
	im := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(im, im.Bounds(), image.NewUniform(color.RGBA{120, 150, 240, 255}), image.Point{}, draw.Src)
	if err := jpeg.Encode(&out, im, nil); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestChapterDocumentIsHostOnlyAndRestoresPresenter(t *testing.T) {
	program, cues, q := privateScenePhotoFixture("Exact approved source claim")
	q.End = 100
	photo := chapterDocumentTestJPEG(t, 576, 300)
	doc := chapterDocumentTestJPEG(t, 600, 600)
	derivative := &PrivateChapterDocument{SHA256: fineassets.Digest(doc), JPEG: doc}
	p := EditingPlan{Frames: 120, Captions: cues, Assets: []fineassets.Placement{{ID: "photo", Query: q, SHA: fineassets.Digest(photo), JPEG: photo}},
		SceneImagesOnly: true, SceneProgram: &program, SceneAssetQueryPolicy: fineassets.SceneCaptionRanker}
	p.PrivateImageRanges = []PrivateImageRange{{Asset: 1, Start: 25, End: 100, Document: derivative}}
	program.Scenes[1].Layers[0].Box, program.Scenes[1].Presenter = PrivateChapterDocumentBox(), FullScenePresenter()
	if err := program.Validate(p); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	compileSceneProgram(&b, p)
	html := b.String()
	hide := "tl.set('#presenter-wrap',{opacity:0}," + gsapFrameTime(25)
	full := "width:720,height:1280,borderRadius:0,x:0,y:0,z:0,rotationX:0,rotationY:0,rotation:0,scale:1,opacity:1}," + gsapFrameTime(100)
	if strings.Count(html, "assets/chapter-document-001.jpg") != 1 || strings.Contains(html, "assets/illustration-001.jpg") ||
		!strings.Contains(html, "left:58px;top:250px;width:600px;height:600px") ||
		strings.Index(html, hide) < 0 || strings.Index(html, full) <= strings.Index(html, hide) {
		t.Fatalf("untrusted layout or incorrect motion: %s", html)
	}
	groups, err := editingAssetMeasurementGroups(p)
	if err != nil || len(groups) != 1 || groups[0].crop != (editingAssetCrop{58, 250, 600, 600}) || len(groups[0].placements) != 1 ||
		groups[0].placements[0].SHA != derivative.SHA256 || groups[0].placements[0].ID != p.Assets[0].ID || p.Assets[0].SHA == derivative.SHA256 {
		t.Fatalf("document pixels were not independently scoped: %+v %v", groups, err)
	}
	for _, r := range []PrivateImageRange{
		{Asset: 1, Start: 25, End: 100},
		{Asset: 1, Start: 25, End: 100, Hero: true, Document: derivative},
		{Asset: 1, Start: 26, End: 100, Document: derivative},
		{Asset: 1, Start: 25, End: 99, Document: derivative},
		{Asset: 1, Start: 25, End: 100, Document: &PrivateChapterDocument{SHA256: fineassets.Digest(photo), JPEG: photo}},
		{Asset: 1, Start: 25, End: 100, Document: &PrivateChapterDocument{SHA256: fineassets.Digest(photo), JPEG: doc}},
	} {
		p := p
		p.PrivateImageRanges = []PrivateImageRange{r}
		if err := program.Validate(p); err == nil {
			t.Fatalf("accepted unapproved document")
		}
	}
	raw, err := json.Marshal(PrivateImageRange{Asset: 1, Start: 25, End: 100, Hero: true})
	if err != nil || strings.Contains(string(raw), "document") {
		t.Fatalf("changed old plan shape: %s %v", raw, err)
	}
	out := t.TempDir()
	dir := filepath.Join(out, "assets")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := stageEditingAssets(dir, p); err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct{ name, hash string }{
		{editingAssetFilename(0), fineassets.Digest(photo)}, {editingDocumentFilename(0), derivative.SHA256},
	} {
		raw, err := os.ReadFile(filepath.Join(dir, item.name))
		if err != nil || fineassets.Digest(raw) != item.hash {
			t.Fatalf("asset staged with incorrect bytes: %v", err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, editingDocumentFilename(0)), photo, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := verifyEditingAssets(context.Background(), "", out, "", p, nil); err == nil || !strings.Contains(err.Error(), "chapter document changed") {
		t.Fatalf("modified derivative was not rejected before measurement: %v", err)
	}
}
