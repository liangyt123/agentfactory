package main

import (
	"bytes"
	"image"
	"image/jpeg"
	"os"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/agentfactory/videoingest"
)

func fixturePhoto(t *testing.T) (assetRevealImage, fineassets.Placement, []fineassets.Asset) {
	t.Helper()
	var img bytes.Buffer
	if e := jpeg.Encode(&img, image.NewRGBA(image.Rect(0, 0, fineassets.Width, fineassets.Height)), nil); e != nil {
		t.Fatal(e)
	}
	original, rendered := strings.Repeat("a", 64), digest(img.Bytes())
	p := fineassets.Placement{ID: "wheel", SHA: rendered, JPEG: img.Bytes()}
	a := []fineassets.Asset{{ID: p.ID, OriginalSHA: original, SHA: p.SHA, JPEG: p.JPEG}}
	x := &videoingest.LicensedPhoto{OriginalSHA: original, Subject: "机械轮", Creator: "Photo Author", License: "CC BY 4.0", Changes: "resized", Page: "https://commons.wikimedia.org/wiki/File:Example-wheel.jpg"}
	return assetRevealImage{Photo: x, ID: p.ID, SHA: p.SHA, Mode: "illustrative_photo", Anchors: []assetRevealAnchor{{Claim: "这个机械轮", Words: "这个机械轮"}}}, p, a
}

func TestLicensedPhotoAdmissionRejectsWrongRightsAndClaim(t *testing.T) {
	im, p, a := fixturePhoto(t)
	if e := checkLicensedPhoto(im, p, a, "这个机械轮"); e != nil {
		t.Fatal(e)
	}
	for _, tc := range []struct {
		name   string
		change func(*assetRevealImage, *fineassets.Placement)
	}{
		{"wrong license", func(i *assetRevealImage, _ *fineassets.Placement) { i.Photo.License = "CC BY-NC" }},
		{"missing attribution", func(i *assetRevealImage, _ *fineassets.Placement) { i.Photo.Creator = "" }},
		{"wrong provider", func(i *assetRevealImage, _ *fineassets.Placement) {
			i.Photo.Page = "https://other.example/wiki/File:Wheel.jpg"
		}},
		{"wrong original", func(i *assetRevealImage, _ *fineassets.Placement) { i.Photo.OriginalSHA = strings.Repeat("b", 64) }},
		{"wrong derivative", func(_ *assetRevealImage, p *fineassets.Placement) { p.JPEG = []byte("different legitimate old image") }},
		{"no authorized subject", func(i *assetRevealImage, _ *fineassets.Placement) { i.Photo.Subject = "飞船" }},
		{"promoted to evidence", func(i *assetRevealImage, _ *fineassets.Placement) { i.SourceEvidence = &sourceEvidenceApproval{} }},
		{"synthetic", func(_ *assetRevealImage, p *fineassets.Placement) { p.Synthetic = true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			i, p, a := fixturePhoto(t)
			tc.change(&i, &p)
			if checkLicensedPhoto(i, p, a, "这个机械轮") == nil {
				t.Fatal("invalid licensing or use passed")
			}
		})
	}
	// Cannot satisfy a factual coverage row even beside a forged documentary projection.
	from, until := int64(0), int64(40)
	plan := videoingest.EditingPlan{Frames: 40, Captions: []videoingest.EditingCaption{{StartFrame: from, EndFrame: until, Text: "这个机械轮31万元"}}, Assets: []fineassets.Placement{p}, PrivateImageRanges: []videoingest.PrivateImageRange{{Asset: 1, Start: from, End: until, Photo: im.Photo}}}
	prog := videoingest.SceneProgram{Scenes: []videoingest.Scene{{StartFrame: from, EndFrame: until, Layers: []videoingest.SceneLayer{{Kind: "image", Asset: 1, Box: videoingest.SceneBox{W: 576, H: 300}}}}}}
	m := []audienceMoment{{ProjectProof: &projectMomentProof{Window: &projectReadingWindow{Ready: &from, Until: &until}}}}
	inv := filmCoverageInventory{Items: []filmCoverageItem{{Cue: 0, Anchor: "机械轮", Channel: licensedPhoto}}}
	if _, e := bindFilmCoverageScenes(inv, m, plan, prog); e != nil {
		t.Fatal(e)
	}
	plan.PrivateImageRanges[0].EvidenceScene = &videoingest.SourceEvidenceScene{}
	inv.Items[0].Channel = "evidence"
	inv.Items[0].Anchor = "31万元"
	if _, e := bindFilmCoverageScenes(inv, m, plan, prog); e == nil {
		t.Fatal("photo filled factual evidence")
	}
}

func TestLicensedPhotoWithRecordedRealInputs(t *testing.T) {
	root := os.Getenv("AF_LICENSED_PHOTO_FIXTURE")
	if root == "" {
		t.Skip("real public photo fixture not installed")
	}
	l, e := fineassets.Index(root, []fineassets.Input{{ID: "disk", File: "hdd-original.jpg", Description: "Marus mechanical disk photo"}, {ID: "flash", File: "flash-example.png", Description: "PantheraLeo1359531 SSD photo"}})
	if e != nil {
		t.Fatal(e)
	}
	mk := func(a fineassets.Asset, r videoingest.LicensedPhoto) assetRevealImage {
		p := fineassets.Placement{ID: a.ID, SHA: a.SHA, JPEG: a.JPEG}
		i := assetRevealImage{ID: a.ID, SHA: a.SHA, Mode: "illustrative_photo", Photo: &r, Anchors: []assetRevealAnchor{{Claim: "例子是" + r.Subject, Words: "例子是" + r.Subject}}}
		if e := checkLicensedPhoto(i, p, l.Assets, r.Subject); e != nil {
			t.Fatal(e)
		}
		return i
	}
	disk := mk(l.Assets[0], videoingest.LicensedPhoto{Subject: "硬盘", Creator: "Marus", License: "Public domain", Page: "https://commons.wikimedia.org/wiki/File:Hard_disk_drive_system.jpg", OriginalSHA: "4852ab35a58bc7c11cece87a0be2d62d44a72d4b4babca3a7f86b9c943fc56bb", Changes: "resized_and_cropped"})
	flash := mk(l.Assets[1], videoingest.LicensedPhoto{Subject: "高端闪存", Creator: "PantheraLeo1359531", License: "CC BY 4.0", Page: "https://commons.wikimedia.org/wiki/File:Samsung_MZ-V9P4T0_(Samsung_990_PRO_4TB)_20250226_001.png", OriginalSHA: "c6db89f16d737dd2df7d4ddb9c24f43629ff5ecb92bfadda359a0b72c6e2cfba", IntakeSHA: "5b9e51f5947fd0ab8304b90e59de89158e387fb695860c77a7d911cfebf5164c", Changes: "resized_and_cropped"})
	if !adjacentReplacement(privateCarryWindow{Photo: disk.Photo}, privateCarryWindow{Photo: flash.Photo}, licensedPhoto) || adjacentReplacement(privateCarryWindow{Photo: disk.Photo}, privateCarryWindow{Photo: disk.Photo}, licensedPhoto) {
		t.Fatal("different approved photos can replace, but duplicate example cannot")
	}
}

func TestLicensedPhotoBoundEarlyWordAndCompleteContrast(t *testing.T) {
	i, p, a := fixturePhoto(t)
	i.Anchors[0].Claim = "这不是普通机械轮"
	i.Anchors[0].Words = "这不是"
	if e := checkLicensedPhoto(i, p, a, "这不是"); e != nil {
		t.Fatal(e)
	}
	i.Anchors[0].Claim = "这不是普通快门"
	if checkLicensedPhoto(i, p, a, "这不是") == nil {
		t.Fatal("uncorrected subject accepted by unrelated prefix")
	}
	idx := 0
	c := directorClock{
		Cues:  []videoingest.EditingCaption{{StartFrame: 390, EndFrame: 438, Text: "而是高端闪存"}},
		Words: []sourceOnset{{393, "而是"}, {411, "高端"}, {424, "闪存"}},
	}
	act := cueVisualAction{Clock: "word", cueVisualIntent: cueVisualIntent{Cue: &idx, Kind: cueReplace, Anchor: "而是高端闪存", Material: licensedPhoto}}
	if when, e := cueActionFrame(act, c); e != nil || when != 393 {
		t.Fatalf("exact approved word onset: %d %v", when, e)
	}
	c.Words[2].Text = "硬盘"
	if _, e := cueActionFrame(act, c); e == nil {
		t.Fatal("accepted uncertain clock")
	}
}
