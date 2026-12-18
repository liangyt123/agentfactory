package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/agentfactory/fineedit"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

// Keep the live fixture opt-in; the source photographs remain outside Git.
func TestDocumentaryMobileActualHyperFrames(t *testing.T) {
	manifest, cas, source := os.Getenv("AF_DOCUMENTARY_MANIFEST"), os.Getenv("AF_DOCUMENTARY_CAS"), os.Getenv("AF_DOCUMENTARY_TEST_CLIP")
	node, entry, root := os.Getenv("AF_HF_NODE"), os.Getenv("AF_HF_ENTRY"), os.Getenv("AF_DOCUMENTARY_TEST_OUTPUT")
	if manifest == "" || cas == "" || node == "" || entry == "" || source == "" {
		t.Skip("provide a reviewed documentary manifest/CAS and offline HyperFrames fixture")
	}
	if root == "" {
		root = t.TempDir()
	}
	var m struct {
		Schema string             `json:"schema"`
		ID     string             `json:"asset_id"`
		Panels []documentaryPanel `json:"panels"`
	}
	if err := readNarrativeFile(manifest, 16<<10, &m); err != nil || m.Schema != "agentfactory.document-comparison/v1" {
		t.Fatalf("bad reviewed manifest: %v", err)
	}
	ctx := t.Context()
	store, err := artifact.NewFilesystem(cas, maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	base, err := composeDocumentaryComparison(ctx, store, m.Panels)
	if err != nil {
		t.Fatal(err)
	}
	id, frames, err := videoingest.InspectEditingSource(ctx, source, videoingest.FFmpegToolchain{})
	if err != nil || frames != 180 {
		t.Fatalf("preview needs 180 normalized frames, got %d: %v", frames, err)
	}
	// Preview only: bind the same two excerpts to the test timeline, not to a
	// user clip. No source pixels or written data have been changed.
	fields := []documentaryField{{0, m.Panels[0].Field.Excerpt}, {1, m.Panels[1].Field.Excerpt}}
	m.Panels[0].Field, m.Panels[1].Field = fields[0], fields[1]
	cues := []videoingest.EditingCaption{{StartFrame: 0, EndFrame: 25, Text: fields[0].Excerpt},
		{StartFrame: 25, EndFrame: 49, Text: fields[1].Excerpt}, {StartFrame: 50, EndFrame: 113, Text: "把两个已经公开的数字放在一起看"},
		{StartFrame: 114, EndFrame: 175, Text: "这里用一张插画帮助说明"}}
	illustration, err := fineassets.DrawEditorialDiagram([]fineassets.DiagramShape{
		{Kind: "box", Color: "support", X: 8, Y: 10, U: 32, V: 42},
		{Kind: "line", Color: "light", X: 32, Y: 26, U: 58, V: 26},
		{Kind: "ellipse", Color: "accent", X: 58, Y: 9, U: 92, V: 42},
	})
	if err != nil {
		t.Fatal(err)
	}
	sha := digest(base)
	plan := videoingest.EditingPlan{SchemaVersion: videoingest.EditingPlanSchema, SourceSHA256: id.SHA256, SourceDurationMS: id.DurationMS,
		Frames: frames, FPS: 30, Width: 720, Height: 1280, Layout: "explain-semantic", SceneImagesOnly: true,
		SceneAssetQueryPolicy: fineassets.SceneCaptionRanker, Captions: cues, Assets: []fineassets.Placement{
			{Query: fineassets.Query{Start: 50, End: 113, Text: cues[2].Text}, ID: m.ID, SHA: sha, JPEG: base, Score: 1000},
			{Query: fineassets.Query{Start: 114, End: 175, Text: cues[3].Text}, ID: "synthetic-figure", SHA: digest(illustration), JPEG: illustration, Score: 1000, Synthetic: true},
		}}
	var semanticCues []fineedit.Cue
	for _, c := range cues {
		semanticCues = append(semanticCues, fineedit.Cue{Start: c.StartFrame, End: c.EndFrame, Text: c.Text})
	}
	cards, err := fineedit.Plan(frames, semanticCues)
	if err != nil {
		t.Fatal(err)
	}
	for _, card := range cards {
		plan.Cards = append(plan.Cards, videoingest.EditingCard{StartFrame: card.Start, EndFrame: card.End, Text: card.Text})
	}
	approval, err := saveJSON(ctx, store, assetRevealApproval{Images: []assetRevealImage{{ID: m.ID, SHA: sha, Cue: 2, Mode: "facts", Documentary: m.Panels}}})
	if err != nil {
		t.Fatal(err)
	}
	verified, err := verifyDocumentaryComparisons(ctx, store, &paragraphVisualPlan{Beats: []paragraphVisualBeat{{ImageSlots: []paragraphImageSlot{{Cue: 2, Use: "document_compare", Fields: fields}}}}}, plan, &approval)
	if err != nil || len(verified) != 1 {
		t.Fatalf("original crop verification: %v", err)
	}
	box, presenter := videoingest.PrivateDocumentaryComparisonBoxes()
	photo, photoPresenter := videoingest.PrivateScenePhotoBoxes()
	useInset := os.Getenv("AF_DOCUMENTARY_TEST_INSET") == "1"
	if useInset {
		box, presenter = videoingest.PrivateExhibitInsetBoxes(true)
		photo, photoPresenter = videoingest.PrivateExhibitInsetBoxes(false)
	}
	plan.SceneProgram = &videoingest.SceneProgram{Scenes: []videoingest.Scene{
		{StartFrame: 0, EndFrame: 50, Presenter: videoingest.FullScenePresenter(), Background: "#101722"},
		{StartFrame: 50, EndFrame: 113, Presenter: presenter, Background: "#101722", Layers: []videoingest.SceneLayer{{Kind: "image", Box: box, Asset: 1, Color: "#FFFFFF"}}},
		{StartFrame: 113, EndFrame: 114, Presenter: videoingest.FullScenePresenter(), Background: "#101722"},
		{StartFrame: 114, EndFrame: 175, Presenter: photoPresenter, Background: "#101722", Layers: []videoingest.SceneLayer{{Kind: "image", Box: photo, Asset: 2, Color: "#FFFFFF"}}},
		{StartFrame: 175, EndFrame: frames, Presenter: videoingest.FullScenePresenter(), Background: "#101722"},
	}}
	plan.PrivateImageRanges = []videoingest.PrivateImageRange{{Asset: 1, Start: 50, End: 113, Comparison: true, Document: verified[1], ExhibitInset: useInset}, {Asset: 2, Start: 114, End: 175, ExhibitInset: useInset}}
	if useInset {
		for i, q := range plan.PrivateImageRanges {
			plan.PrivateImageRanges[i].ExhibitTiming = &videoingest.PrivateExhibitTiming{Dwell: 12, Enter: 8, Stable: q.End - q.Start - 20}
		}
	}
	out := filepath.Join(root, "project")
	receipt, err := videoingest.RenderHyperFrames(ctx, videoingest.HyperFrames{Executable: node, Entry: entry}, videoingest.FFmpegToolchain{}, plan, source, out)
	if err != nil {
		t.Fatal(err)
	}
	if receipt.VideoFrames != 180 || len(receipt.Assets) != 2 || !receipt.Assets[0].Passed || !receipt.Assets[1].Passed || receipt.Assets[0].SHA != verified[1].SHA256 {
		t.Fatalf("did not render both bound projections: %+v", receipt.Assets)
	}
	if err := verifyEditorialImagePixels(ctx, filepath.Join(out, "final.mp4"), plan); err != nil {
		t.Fatal(err)
	}
	// Assert the actual final MP4 carries only the relevant label, not
	// just its HTML sibling. In the fixture both label regions sit on a
	// dark, blank background when the opposite scene is active.
	docROI, artROI := [4]int{38, 158, 56, 18}, [4]int{280, 459, 39, 16}
	if useInset {
		artROI = [4]int{298, 346, 43, 16}
		for _, edge := range []int64{50, 114} {
			probeExhibitPresenter(t, ctx, filepath.Join(out, "final.mp4"), edge)
		}
		if got := phoneRegionWarmPixels(t, ctx, filepath.Join(out, "final.mp4"), 175, [4]int{16, 30, 96, 96}); got < 6000 {
			t.Fatalf("full presenter failed to return cleanly: warm pixels %d", got)
		}
	}
	for i, r := range [][4]int{docROI, artROI} {
		visible := phoneLabelPixelCount(t, ctx, filepath.Join(out, "final.mp4"), receipt.Assets[i].Frame, r)
		hidden := phoneLabelPixelCount(t, ctx, filepath.Join(out, "final.mp4"), receipt.Assets[1-i].Frame, r)
		if visible < 16 || !useInset && hidden > 4 {
			t.Fatalf("incorrect final-frame label visibility for type %d: visible=%d opposite=%d", i, visible, hidden)
		}
		t.Logf("360px final label %d: %d light glyph pixels, %d on the opposite treatment", i, visible, hidden)
	}
	t.Logf("actual frames: comparison %d, illustration %d; staged identity %s, phone projection %s", receipt.Assets[0].Frame, receipt.Assets[1].Frame, sha, verified[1].SHA256)
}

func phoneLabelPixelCount(t *testing.T, ctx context.Context, mp4 string, frame int64, roi [4]int) int {
	t.Helper()
	filter := fmt.Sprintf("select='eq(n,%d)',scale=360:640:flags=lanczos,crop=%d:%d:%d:%d:exact=1,format=rgb24", frame, roi[2], roi[3], roi[0], roi[1])
	pixels, err := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-threads", "1", "-i", mp4, "-vf", filter,
		"-frames:v", "1", "-threads", "1", "-f", "rawvideo", "pipe:1").Output()
	if err != nil || len(pixels) != roi[2]*roi[3]*3 {
		t.Fatalf("cannot inspect the exact rendered phone label frame: %v", err)
	}
	lit := 0
	for i := 0; i < len(pixels); i += 3 {
		if pixels[i] > 165 && pixels[i+1] > 165 && pixels[i+2] > 165 {
			lit++
		}
	}
	return lit
}

// Only exercised in the opt-in real rendering fixture with a warm stand-in
// presenter. Test actual decoded pixels, not HTML or rendered metadata.
func probeExhibitPresenter(t *testing.T, ctx context.Context, path string, start int64) {
	t.Helper()
	box := [4]int{16, 30, 96, 96}
	before := phoneRegionWarmPixels(t, ctx, path, start+11, box)
	during := phoneRegionWarmPixels(t, ctx, path, start+16, box)
	after := phoneRegionWarmPixels(t, ctx, path, start+22, box)
	outside := phoneRegionWarmPixels(t, ctx, path, start+22, [4]int{145, 30, 110, 100})
	if before > 32 || after < 4000 || outside > 32 {
		t.Fatalf("presenter must emerge once inside the circle; frame %d warm pixels before=%d fade=%d at endpoint=%d outside=%d", start, before, during, after, outside)
	}
	t.Logf("actual exhibit %d: warm pixels before/fade/settle/outside %d/%d/%d/%d", start, before, during, after, outside)
}

func phoneRegionWarmPixels(t *testing.T, ctx context.Context, path string, frame int64, roi [4]int) int {
	t.Helper()
	filter := fmt.Sprintf("select='eq(n,%d)',scale=360:640:flags=lanczos,crop=%d:%d:%d:%d:exact=1,format=rgb24", frame, roi[2], roi[3], roi[0], roi[1])
	pixels, err := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-i", path, "-vf", filter,
		"-frames:v", "1", "-threads", "1", "-f", "rawvideo", "pipe:1").Output()
	if err != nil || len(pixels) != roi[2]*roi[3]*3 {
		t.Fatalf("cannot inspect actual rendered frame %d: %v", frame, err)
	}
	count := 0
	for i := 0; i < len(pixels); i += 3 {
		r, g, b := int(pixels[i]), int(pixels[i+1]), int(pixels[i+2])
		if r > 130 && r > g+32 && g > b+12 {
			count++
		}
	}
	return count
}
