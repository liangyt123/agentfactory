package videoingest

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/liangyt123/agentfactory/fineassets"
)

func privateScenePhotoFixture(cue string) (SceneProgram, []EditingCaption, fineassets.Query) {
	image, presenter := PrivateScenePhotoBoxes()
	q := fineassets.Query{Start: 25, End: 115, Text: cue}
	return SceneProgram{Scenes: []Scene{
		{StartFrame: 0, EndFrame: 25, Presenter: FullScenePresenter(), Background: "#101722"},
		{StartFrame: 25, EndFrame: 100, Presenter: presenter, Background: "#101722", Layers: []SceneLayer{
			{Kind: "image", Box: image, Asset: 1, Color: "#FFFFFF"},
		}},
		{StartFrame: 100, EndFrame: 120, Presenter: FullScenePresenter(), Background: "#101722"},
	}}, []EditingCaption{{StartFrame: 25, EndFrame: 100, Text: cue}}, q
}

func TestPrivateScenePhotoStrictClip(t *testing.T) {
	program, cues, q := privateScenePhotoFixture("Source cue illustrates the foundry")
	p := EditingPlan{Frames: 120, Captions: cues, Assets: []fineassets.Placement{{Query: q}}, SceneImagesOnly: true, SceneProgram: &program}
	if err := program.Validate(p); err != nil {
		t.Fatal(err)
	}
	if !PrivateScenePresenterClear(program.Scenes[1]) || PrivateScenePhotoEnd(p, p.Assets[0]) != 100 {
		t.Fatal("source clip or separate layout lost")
	}
	var b strings.Builder
	compileEditingAssets(&b, p)
	if b.Len() != 0 {
		t.Fatal("legacy independent overlay emitted")
	}
	compileSceneProgram(&b, p)
	if strings.Count(b.String(), "assets/illustration-001.jpg") != 1 {
		t.Fatal("expected exactly one scene-owned photo")
	}
	program.Scenes[1].Presenter = FullScenePresenter()
	if program.Validate(p) == nil || PrivateScenePresenterClear(program.Scenes[1]) {
		t.Fatal("photo over the presenter accepted")
	}
	p.SceneImagesOnly = false
	if err := program.Validate(p); err != nil {
		t.Fatalf("legacy scene unexpectedly changed: %v", err)
	}
	p.SceneImagesOnly = true
	program.Scenes[1].Presenter = privatePhotoPresenter
	p.Captions[0].EndFrame = 95
	if program.Validate(p) == nil {
		t.Fatal("photo continued beyond its source cue")
	}
	p.Captions[0].EndFrame = 100
	p.Assets[0].Text = "a different cue"
	if program.Validate(p) == nil {
		t.Fatal("photo no longer bound to exact source cue")
	}
}

func TestPrivateScenePhotoActualHyperFrames(t *testing.T) {
	node, entry := os.Getenv("AF_HF_NODE"), os.Getenv("AF_HF_ENTRY")
	source, photo := os.Getenv("AF_PRIVATE_PHOTO_CLIP"), os.Getenv("AF_PRIVATE_PHOTO_JPEG")
	if node == "" || entry == "" || source == "" || photo == "" {
		t.Skip("pinned renderer and private source/photo fixtures not supplied")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	id, frames, err := InspectEditingSource(ctx, source, FFmpegToolchain{})
	if err != nil || frames != 120 {
		t.Fatalf("input must be the designated normalized 120-frame clip, got %d: %v", frames, err)
	}
	b, err := os.ReadFile(photo)
	if err != nil {
		t.Fatal(err)
	}
	program, cues, q := privateScenePhotoFixture("观察晶圆制造")
	expectedFrame := int64(62)
	if os.Getenv("AF_PRIVATE_TIMED_PHOTO") == "1" {
		program.Scenes[1].Layers[0].Delay = 24
		program.Scenes[1].Layers[0].End = 70
		program.Scenes[1], err = BindPrivatePresenterToVisual(program.Scenes[1])
		if err != nil {
			t.Fatal(err)
		}
		expectedFrame = 72
	}
	p := EditingPlan{SchemaVersion: EditingPlanSchema, SourceSHA256: id.SHA256, SourceDurationMS: id.DurationMS,
		Frames: frames, FPS: 30, Width: 720, Height: 1280, Layout: "explain-semantic",
		SceneImagesOnly: true, SceneProgram: &program, Captions: cues,
		Assets: []fineassets.Placement{{Query: q, ID: "approved-source-photo", SHA: fineassets.Digest(b), JPEG: b, Score: 1000}},
	}
	// Produce the source-approved query through the same placement function used by production.
	qq, err := EditingAssetQueries(p)
	if err != nil || len(qq) != 1 {
		t.Fatalf("query %v: %v", qq, err)
	}
	p.Assets[0].Query = qq[0]
	root := os.Getenv("AF_STYLE_TEST_RETAIN")
	if root == "" {
		root = t.TempDir()
	}
	out, err := RenderHyperFrames(ctx, HyperFrames{Executable: node, Entry: entry}, FFmpegToolchain{}, p, source, filepath.Join(root, "project"))
	if err != nil {
		t.Fatal(err)
	}
	if out.VideoFrames != 120 || len(out.Assets) != 1 || !out.Assets[0].Passed || out.Assets[0].Frame != expectedFrame {
		t.Fatalf("render evidence: frames=%d assets=%+v", out.VideoFrames, out.Assets)
	}
	t.Logf("rendered frames=%d image=%s observation=%+v", out.VideoFrames, p.Assets[0].SHA, out.Assets[0])
}

func TestTimedPrivateSceneUsesFullPresenterUntilVerifiedPhoto(t *testing.T) {
	program, cues, q := privateScenePhotoFixture("Source cue illustrates the foundry")
	s := program.Scenes[1]
	s.Layers[0].Delay, s.Layers[0].End = 23, 65
	got, err := BindPrivatePresenterToVisual(s)
	if err != nil || !got.PrivatePresenterDuringVisual {
		t.Fatalf("missing trusted visual timing: %+v %v", got, err)
	}
	program.Scenes[1] = got
	p := EditingPlan{Frames: 120, Captions: cues, Assets: []fineassets.Placement{{Query: q}}, SceneImagesOnly: true, SceneProgram: &program}
	if err := program.Validate(p); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	compileSceneProgram(&b, p)
	html := b.String()
	for _, part := range []string{
		"left:0,top:0,width:720,height:1280",
		"left:207,top:72,width:306,height:544",
		gsapFrameTime(48),
		gsapFrameTime(90),
		"data-start=\"" + hfSeconds(48) + "\"",
	} {
		if !strings.Contains(html, part) {
			t.Errorf("missing timed layout fragment %s", part)
		}
	}
	if strings.Index(html, "left:207,top:72,width:306,height:544") > strings.LastIndex(html, "left:0,top:0,width:720,height:1280") {
		t.Fatal("did not return to the presenter")
	}
	p.SceneImagesOnly = false
	if err := program.Validate(p); err == nil {
		t.Fatal("non-private scene accepted host-owned private timing")
	}
}
