package videoingest

import (
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/fineassets"
)

func TestLicensedPhotoCreditPersistsInNativeImageLayer(t *testing.T) {
	prog, cues, query := privateScenePhotoFixture("the approved observed object")
	query.End = cues[0].EndFrame
	q := LicensedPhoto{Subject: "实物", Page: "https://commons.wikimedia.org/wiki/File:Approved.jpg", License: "CC BY 4.0", Creator: "Author & Co", Changes: "resized", OriginalSHA: strings.Repeat("a", 64)}
	p := EditingPlan{Frames: 120, Captions: cues, Assets: []fineassets.Placement{{Query: query}}, SceneImagesOnly: true, SceneProgram: &prog, SceneAssetQueryPolicy: fineassets.SceneCaptionRanker}
	p.PrivateImageRanges = []PrivateImageRange{{Start: prog.Scenes[1].StartFrame, End: prog.Scenes[1].EndFrame, Asset: 1, Photo: &q}}
	if e := prog.Validate(p); e != nil {
		t.Fatal(e)
	}
	var b strings.Builder
	compileSceneProgram(&b, p)
	for _, x := range []string{"实物示例 · 非交易或供货证据", "Author &amp; Co", "https://creativecommons.org/licenses/by/4.0/", "Approved.jpg", "缩放"} {
		if !strings.Contains(b.String(), x) {
			t.Fatalf("native HTML lost %q", x)
		}
	}
	if strings.Contains(b.String(), "示意图") {
		t.Fatal("a real photo became synthetic")
	}
	p.Assets[0].Synthetic = true
	if prog.Validate(p) == nil {
		t.Fatal("licensed layer admitted synthetic proxy")
	}
}
