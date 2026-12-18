package main

import (
	"context"
	"errors"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestReadingRevisionCannotChangeFactsOrExistingGoodSelection(t *testing.T) {
	parent := artifact.Ref{SHA256: strings.Repeat("a", 64), Size: 100, MediaType: "application/json"}
	failed := shortMaterialWindows{{Cue: 1, Start: 50, End: 60, Focus: 30}}
	old := assetRevealApproval{Images: []assetRevealImage{{Cue: 1, SourceEvidence: &sourceEvidenceApproval{Display: videoingest.SourceEvidenceScene{Title: "原始题目", Context: "不仅有数字", Value: "45.7%"}, Rows: []documentaryPanel{{Crop: [4]int{10, 60, 260, 64}}}}, Anchors: []assetRevealAnchor{{Claim: "数值", Words: "数值", Frame: 50}}}}}
	copyOffer := func() assetRevealApproval {
		out := old
		out.Images = slices.Clone(old.Images)
		s := *old.Images[0].SourceEvidence
		out.Images[0].SourceEvidence = &s
		out.Images[0].Anchors = slices.Clone(old.Images[0].Anchors)
		out.ReadingRevision = &assetReadingRevision{Previous: parent.SHA256}
		return out
	}
	for _, tc := range []struct {
		name string
		edit func(*assetRevealApproval)
		ok   bool
	}{
		{"shorter", func(a *assetRevealApproval) { a.Images[0].SourceEvidence.Display.Title = "题目" }, true},
		{"drop negation", func(a *assetRevealApproval) { a.Images[0].SourceEvidence.Display.Context = "有数字" }, false},
		{"new fact", func(a *assetRevealApproval) { a.Images[0].SourceEvidence.Display.Value = "46%" }, false},
		{"fresh parent", func(a *assetRevealApproval) { a.ReadingRevision.Previous = strings.Repeat("b", 64) }, false},
		{"original source strip", func(a *assetRevealApproval) { a.Images[0].SourceEvidence.VisibleRows = [][2]int{{65, 90}} }, true},
		{"unbound source strip", func(a *assetRevealApproval) { a.Images[0].SourceEvidence.VisibleRows = [][2]int{{50, 95}} }, false},
		{"stolen word", func(a *assetRevealApproval) { a.Images[0].Anchors[0].Frame = 45 }, false},
		{"numeric advance", func(a *assetRevealApproval) {
			a.ReadingRevision.HeadingOnlyCues = []int{1}
			a.Images[0].Anchors[0].Frame = 45
			a.Images[0].Anchors[0].Words = "先看数值"
		}, false},
		{"changed pixels", func(a *assetRevealApproval) { a.Images[0].SHA = "other" }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := copyOffer()
			tc.edit(&a)
			err := checkReadingRevision(old, a, parent, failed)
			if (err == nil) != tc.ok {
				t.Fatalf("allowed=%t; got %v", tc.ok, err)
			}
		})
	}
	a := copyOffer()
	a.Images[0].SourceEvidence.Display.Title = "题目"
	if checkReadingRevision(old, a, parent, shortMaterialWindows{{Cue: 4}}) == nil {
		t.Fatal("text on a passing cue changed")
	}
	if checkReadingRevision(old, a, parent, nil) == nil {
		t.Fatal("passing parent replaced")
	}
}

func TestPresenterNarrativeChangeRequiresActualPresenterNotAnInventedCut(t *testing.T) {
	i := 1
	c := directorClock{Cues: []videoingest.EditingCaption{{StartFrame: 0, EndFrame: 35, Text: "旧主题"}, {StartFrame: 45, EndFrame: 90, Text: "新主题"}}}
	a := cueVisualAction{cueVisualIntent: cueVisualIntent{Cue: &i, Kind: cueScene, Anchor: "新主题"}, Clock: "cue"}
	p := paragraphVisualPlan{CueActions: []cueVisualAction{a}}
	prog := videoingest.SceneProgram{Scenes: []videoingest.Scene{{StartFrame: 0, EndFrame: 90, Presenter: videoingest.FullScenePresenter()}}}
	if err := checkCompiledCueActions(&p, videoingest.EditingPlan{}, prog, c); err != nil {
		t.Fatal(err)
	}
	p.CueActions[0].Out = &cueLayerRef{ID: "invented"}
	if err := checkCompiledCueActions(&p, videoingest.EditingPlan{}, prog, c); err == nil {
		t.Fatal("nonexistent outgoing graphic accepted")
	}
	p.CueActions[0].Out = nil
	prog.Scenes[0].FlashFrames = 3
	if err := checkCompiledCueActions(&p, videoingest.EditingPlan{}, prog, c); err == nil {
		t.Fatal("invented presenter flash accepted")
	}
}

// Private production regression. Never uploads media, edits a run, or invokes ASR.
// Checks original immutability and revised bounds using the identical render reading formulas.
func TestPrivateTreasuryReadingBeforeAndAfter(t *testing.T) {
	cas, receipt, manifest := os.Getenv("AF_READING_CAS"), os.Getenv("AF_READING_RECEIPT"), os.Getenv("AF_READING_REVEAL")
	if cas == "" || receipt == "" || manifest == "" {
		t.Skip("explicit CAS, original prepared receipt, and reviewed revision required")
	}
	ctx := context.Background()
	store, err := artifact.NewFilesystem(cas, maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	var original productionValues
	if err = decodeCutFile(receipt, &original); err != nil {
		t.Fatal(err)
	}
	parent, err := capabilityRef(original, "prepared_assets")
	if err != nil {
		t.Fatal(err)
	}
	b, err := artifact.ReadJSON[hfPlanRecord](ctx, store, parent, maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	old, w, err := readingSelection(ctx, store, b)
	if err != nil {
		t.Fatal(err)
	}
	s := shortReadings(w)
	var failures []int
	for _, x := range s {
		failures = append(failures, x.Cue)
	}
	if len(w) != 7 || !slices.Equal(failures, []int{6, 7, 11, 13}) {
		t.Fatalf("got %+v %+v", w, s)
	}
	t.Logf("prior exact failure: %v", s)
	var new assetRevealApproval
	if err = decodeCutFile(manifest, &new); err != nil {
		t.Fatal(err)
	}
	if err = checkReadingRevision(old, new, parent, s); err != nil {
		t.Fatal(err)
	}
	e, err := readFineAssetEvidence(ctx, store, *b.AssetEvidence)
	if err != nil {
		t.Fatal(err)
	}
	clock, err := loadDirectorClock(ctx, store, b)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = bindAssetRevealLimits(new, b, clock, e); err != nil {
		t.Fatal(err)
	}
	revised, err := materialReadingWindows(ctx, store, b, new, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("revised windows: %+v", revised)
	if len(revised) != 7 || len(shortReadings(revised)) != 0 {
		t.Fatal(shortReadings(revised))
	}
	for _, img := range new.Images {
		if img.SourceEvidence != nil {
			src := img.SourceEvidence
			if _, err = projectSourceEvidenceRows(ctx, store, src.Rows, src.VisibleRows); err != nil {
				t.Fatal(err)
			}
		}
	}
	{

		_, err := resumeReadingSelection(ctx, store, t.TempDir()+"/parent", original, parent, b, productionResources{}, nil)
		var short shortMaterialWindows
		if !errors.As(err, &short) || len(short) != 4 {
			t.Fatal("missing revision must report all original short reads", err)
		}
	}
	if releasePath := os.Getenv("AF_READING_RELEASE"); releasePath != "" {
		var release readingRelease
		if err := decodeCutFile(releasePath, &release); err != nil {
			t.Fatal(err)
		}
		path := t.TempDir() + "/receipt"
		if err := writeDecision(path, original); err != nil {
			t.Fatal(err)
		}
		if err := writeDecision(path+".reading-revision.json", release); err != nil {
			t.Fatal(err)
		}
		sealed, err := resumeReadingSelection(ctx, store, path, original, parent, b, productionResources{}, func() (productionValues, error) { t.Fatal("republished old receipt"); return nil, nil })
		if err != nil {
			t.Fatal(err)
		}
		after, err := capabilityRef(sealed, "prepared_assets")
		if err != nil || after != release.Next {
			t.Fatal("revision replay changed CAS", err)
		}
		var same productionValues
		if err := decodeCutFile(path, &same); err != nil || !sameRecipeJSON(original, same) {
			t.Fatal("old receipt changed")
		}
	}
}

func TestLockedReadingLocatorAllowsOnlyOneRealField(t *testing.T) {
	mk := func(text string) videoProject {
		return videoProject{Paragraph: paragraphVisualPlan{Beats: []paragraphVisualBeat{{Audience: &paragraphAudience{Moments: []audienceMoment{{Cue: 6, Treatment: "evidence", Readable: text}}}}}}}
	}
	fields := map[int]videoingest.SourceEvidenceScene{6: {Title: "TIC", Metric: "持仓"}}
	old := mk("TIC持仓")
	next := mk("持仓")
	if !hasUnboundFocus(old, fields) || hasUnboundFocus(next, fields) || checkFocusRepair(old, next, fields) != nil {
		t.Fatal("valid focus repair rejected")
	}
	if checkFocusRepair(old, old, fields) == nil {
		t.Fatal("compound focus not rejected")
	}
	next.Paragraph.Beats[0].Audience.Keep = "changed shot"
	if checkFocusRepair(old, next, fields) == nil {
		t.Fatal("unrelated edit allowed")
	}
}
