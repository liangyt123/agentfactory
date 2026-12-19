package main

import (
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestLocalDirectorBoundsKeepOriginalHoldPermissions(t *testing.T) {
	cues := []int{0, 1, 2, 3, 4}
	inv := filmCoverageInventory{CueIntents: []cueVisualIntent{
		{Cue: &cues[0], Kind: cueScene, Material: "evidence", Subject: "original question"},
		{Cue: &cues[1], Kind: cueScene, Subject: "next topic"},
		{Cue: &cues[2], Kind: cueScene, Material: "evidence", Subject: "reported earnings"},
		{Cue: &cues[3], Kind: cueContinue, Subject: "reported earnings"},
		{Cue: &cues[4], Kind: cueScene, Subject: "another new topic"},
	}}
	r := assetRevealApproval{Images: []assetRevealImage{
		{Cue: 0, HoldThrough: &cues[1], SourceEvidence: &sourceEvidenceApproval{}},
		{Cue: 2, HoldThrough: &cues[4], SourceEvidence: &sourceEvidenceApproval{}},
	}}
	_, holds, err := localDirectorBlocks(r, nil, inv)
	if err != nil || len(holds) != 1 || holds[2] != 3 {
		t.Fatalf("clipped approvals = %v, %v", holds, err)
	}
	p := paragraphVisualPlan{LocalDirector: localDirectorPolicy}
	for _, x := range inv.CueIntents {
		p.CueActions = append(p.CueActions, cueVisualAction{cueVisualIntent: x})
	}
	if localEvidenceHold(p, 0, &cues[1]) || localEvidenceHold(p, 2, &cues[4]) || !localEvidenceHold(p, 2, &cues[3]) {
		t.Fatal("local director moved a required exhibit across a locked topic")
	}
	p.LocalDirector = ""
	if localEvidenceHold(p, 2, &cues[3]) {
		t.Fatal("ordinary planner unexpectedly gained the private clipping override")
	}
}

func TestLocalDirectorCannotNarrowWordProofToHideClaim(t *testing.T) {
	cue := videoingest.EditingCaption{Text: "The target is about 80%, not achieved yet."}
	intent := cueVisualIntent{Anchor: "about 80%"}
	inv := filmCoverageInventory{Items: []filmCoverageItem{
		{Cue: 0, Anchor: "about 80%", Channel: "evidence"},
		{Cue: 0, Anchor: "not achieved yet", Channel: "caption"},
	}}
	im := assetRevealImage{Mode: "facts", Anchors: []assetRevealAnchor{{Words: "about 80%", Frame: 20}}}
	if _, err := localMoment(0, cue, intent, inv, &im); err == nil || !strings.Contains(err.Error(), "all its coverage anchors") {
		t.Fatalf("the amount cannot stand in for the full required claim: %v", err)
	}
	im.Anchors[0].Words = "80%, not achieved yet"
	if _, err := localMoment(0, cue, intent, inv, &im); err == nil {
		t.Fatal("protected about qualifier was removed")
	}
}

func TestLocalDirectorBindsEveryRequiredWordWithoutSubstitutingCopy(t *testing.T) {
	cue := videoingest.EditingCaption{Text: "Use a small clock for timing."}
	intent := cueVisualIntent{Anchor: "small clock"}
	inv := filmCoverageInventory{Items: []filmCoverageItem{
		{Cue: 0, Anchor: "small clock", Channel: licensedPhoto},
		{Cue: 0, Anchor: "for timing", Channel: "caption"},
	}}
	const exact = "small clock for timing"
	im := assetRevealImage{Mode: "illustrative_photo", Anchors: []assetRevealAnchor{{Words: exact, Frame: 12}}}
	m, err := localMoment(0, cue, intent, inv, &im)
	if err != nil || m.Anchor != exact || strings.Join(m.CoverageIDs, ",") != "cover-001,cover-002" {
		t.Fatalf("incorrect source coverage: %+v (%v)", m, err)
	}
}

func TestLocalDirectorProducesExactYAMLAndBlocksAnUnreadableSlot(t *testing.T) {
	h, err := decodeVideoProject([]byte(videoProjectSample()))
	if err != nil {
		t.Fatal(err)
	}
	im, photo, _ := fixturePhoto(t)
	im.Anchors[0].Frame = 10
	i := 0
	cues := []videoingest.EditingCaption{{StartFrame: 0, EndFrame: 100, Text: "这是这个机械轮的用途"}}
	clock := directorClock{Cues: cues, Words: []sourceOnset{{0, "这是"}, {10, "这个机械轮"}, {54, "的用途"}}}
	inv := filmCoverageInventory{Items: []filmCoverageItem{{Cue: 0, Anchor: "这个机械轮", Channel: licensedPhoto}},
		CueIntents: []cueVisualIntent{{Cue: &i, Kind: cueScene, Material: licensedPhoto, Anchor: "这个机械轮", Subject: "Show the verified example"}}}
	h.Paragraph.LocalDirector, h.Paragraph.Beats = localDirectorPolicy, nil
	coverage := *h.Paragraph.EvidenceStudy
	coverage.MediaType = filmCoverageMedia
	h.Paragraph.CoverageInventory = &coverage
	h.Paragraph.CaptionSHA, _ = captionClockSHA(cues)
	photo.Start, photo.End, photo.Text = 0, 100, cues[0].Text
	p := videoingest.EditingPlan{SourceSHA256: h.Paragraph.SourceSHA, Captions: cues, Frames: 100, Layout: h.Layout}
	p.Assets = append(p.Assets, photo)
	r := assetRevealApproval{Images: []assetRevealImage{im}}
	rule := templaterules.Rule{}
	out, err := compileLocalDirector(h, p, clock, inv, r, nil, nil, map[int]int64{1: 10}, nil, rule)
	if err != nil {
		t.Fatal(err)
	}
	y, err := validateDirectorProjectAnswer(out, h, p, rule)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = bindFilmCoverageParagraph(y.Paragraph, inv); err != nil {
		t.Fatal(err)
	}
	got := y.Paragraph.Beats[0].Audience.Moments[0]
	if got.Treatment != licensedPhoto || got.Readable != "机械轮" || *got.ProjectProof.Window.Open != 10 || *got.ProjectProof.Window.Close != 100 {
		t.Fatalf("director changed the approved subject or editing clock: %+v", got)
	}
	if _, err = compileLocalDirector(h, p, clock, inv, r, nil, nil, map[int]int64{1: 90}, nil, rule); err == nil || !strings.Contains(err.Error(), "cue 0") {
		t.Fatalf("a too-short required slot should block, got %v", err)
	}
}

func TestLocalDirectorSeparatesApprovedFactOnsetFromRhetoricalAnchor(t *testing.T) {
	i := 0
	c := videoingest.EditingCaption{StartFrame: 0, EndFrame: 113, Text: "Can the future margin reach 80%?"}
	intent := cueVisualIntent{Cue: &i, Kind: cueScene, Material: "evidence", Anchor: "future margin"}
	inv := filmCoverageInventory{Items: []filmCoverageItem{{Cue: i, Anchor: "future margin", Channel: "evidence"}}}
	f := assetRevealAnchor{Claim: c.Text, Words: "80%", First: 1, Last: 2, Frame: 67}
	im := assetRevealImage{ID: "quarterly-report", SHA: strings.Repeat("a", 64), Mode: "facts",
		SourceEvidence: &sourceEvidenceApproval{}, Anchors: []assetRevealAnchor{f}}
	m, err := localMoment(i, c, intent, inv, &im)
	if err != nil || m.Anchor != intent.Anchor {
		t.Fatalf("lost rhetorical anchor while binding documentary proof: %+v (%v)", m, err)
	}
	a := cueVisualAction{cueVisualIntent: intent, In: &cueLayerRef{ID: im.ID, SHA: im.SHA}, Clock: "word", MaterialTrigger: &f}
	clock := directorClock{Cues: []videoingest.EditingCaption{c}, Words: []sourceOnset{{3, "Can the future margin reach"}, {67, "80"}, {68, "%"}}}
	at, err := cueActionFrame(a, clock)
	if err != nil || at != 67 {
		t.Fatalf("must wait for the actual approved amount (not the question): got %d (%v)", at, err)
	}
	m.Treatment = "evidence"
	m.ProjectProof.Window = &projectReadingWindow{Trigger: f.Words, Open: &at}
	p := paragraphVisualPlan{LocalDirector: localDirectorPolicy, CueActions: []cueVisualAction{a}}
	if err := verifyLocalMaterialTrigger(p, m, im); err != nil {
		t.Fatal(err)
	}
	f.Frame = 3
	if cue, err := cueActionFrame(a, clock); err == nil {
		t.Fatalf("moving the amount to rhetorical opening unexpectedly passed: f%d", cue)
	}
	if err := verifyLocalMaterialTrigger(p, m, im); err == nil {
		t.Fatal("changing the actual approved asset onset unexpectedly passed")
	}
}

func TestPrivatePhotoAlternateSelectsOnlyExactApprovedExpansion(t *testing.T) {
	first, _, _ := fixturePhoto(t)
	second := first
	first.Cue, second.Cue = 3, 4
	first.Anchors = []assetRevealAnchor{{Claim: "Rather, the clock", Words: "the clock", Frame: 120, First: 5, Last: 6}}
	second.Anchors = []assetRevealAnchor{{Claim: "the clock", Words: "the clock", Frame: 220, First: 15, Last: 16}}
	base := assetRevealApproval{Schema: assetRevealSchema, Images: []assetRevealImage{first, second}}
	alt := base
	alt.Images = append([]assetRevealImage(nil), base.Images...)
	alt.Images[1].Anchors = []assetRevealAnchor{{Claim: "Rather, the clock", Words: "Rather, the clock", Frame: 200, First: 14, Last: 16}}
	sel := privateRevealSelection{Primary: artifact.Ref{SHA256: strings.Repeat("a", 64)}, Alternate: artifact.Ref{SHA256: strings.Repeat("b", 64)}, Cues: []int{4}}
	out, err := selectedLicensedReveal(base, alt, sel)
	if err != nil || out.Images[0].Anchors[0] != base.Images[0].Anchors[0] || out.Images[1].Anchors[0] != alt.Images[1].Anchors[0] {
		t.Fatalf("approved selection must not touch the other cue: %+v (%v)", out, err)
	}
	alt.Images[1].Anchors[0].Claim, alt.Images[1].Anchors[0].Words = "Not the clock", "Not the clock"
	if _, err = selectedLicensedReveal(base, alt, sel); err == nil {
		t.Fatal("accepted a leading negation instead of a connective")
	}
	alt.Images[1].Anchors[0].Claim = "This changes the approved statement."
	if _, err = selectedLicensedReveal(base, alt, sel); err == nil {
		t.Fatal("accepted a rewritten original claim")
	}
	alt.Images[1] = base.Images[1]
	alt.Images[1].Anchors = []assetRevealAnchor{{Claim: "Rather, the clock", Words: "Rather, the clock", Frame: 200, First: 14, Last: 16}}
	alt.Images[1].SHA = strings.Repeat("c", 64)
	if _, err = selectedLicensedReveal(base, alt, sel); err == nil {
		t.Fatal("accepted a different photo derivative")
	}
}

func TestLocalCompactPublisherKeepsAllSourceSemantics(t *testing.T) {
	d := videoingest.SourceEvidenceScene{Job: videoingest.EvidenceForward, Title: "Acme", Source: "Acme annual report",
		Period: "2028–2030", Metric: "operating margin", Context: "indicative target, not actual", Value: "about 25%"}
	before, _, err := sourceReadingFrames(d, nil, 0, 70)
	if err != nil || !d.CanUsePublisherTitle() {
		t.Fatalf("valid duplicate publisher: %v", err)
	}
	d.PublisherAsTitle = true
	after, _, err := sourceReadingFrames(d, nil, 0, 70)
	fields, _ := sourceReadingFields(d)
	if err != nil || before-after != 2 || strings.Join(fields, "|") != "2028–2030|operating margin|indicative target, not actual|about 25%" || !strings.Contains(d.PublisherHeading().SVG, "Acme annual report") {
		t.Fatalf("dedup must retain all quantities, qualifiers, periods, and exact visible source: %v (%v)", fields, err)
	}
	d.Source = "Acme Inc. quarterly report"
	if !d.CanUsePublisherTitle() {
		t.Fatal("exact publisher label may preserve the longer registered entity name")
	}
	d.Source = "HKEX · Acme国际报告第3页"
	if !canCompactEvidencePublisher(d, "https://www1.hkexnews.hk/reports/fixture") || canCompactEvidencePublisher(d, "https://hkexnews.hk.example.org/reports/fixture") {
		t.Fatal("venue prefix must be the exact approved publisher from the official origin")
	}
	d.Source = "Acme Peer quarterly report"
	if d.CanUsePublisherTitle() {
		t.Fatal("an unverified intervening company name may not disguise a different publisher")
	}
	d.Title = "Acme2"
	if _, _, err := sourceReadingFrames(d, nil, 0, 70); err == nil {
		t.Fatal("an unbound original title may not be removed")
	}
}

func TestLocalExhibitTransitionUsesTheIndependentMaterialTrigger(t *testing.T) {
	i := 1
	layer := &cueLayerRef{ID: "second-state", SHA: strings.Repeat("b", 64)}
	p := paragraphVisualPlan{LocalDirector: localDirectorPolicy, Beats: []paragraphVisualBeat{{Visual: "required_progression", Family: "example", RevealCues: []int{0, 1}}},
		CueActions: []cueVisualAction{{}, {cueVisualIntent: cueVisualIntent{Cue: &i, Kind: cueReplace, Anchor: "Then", Material: "diagram"},
			Keep: "exhibit_backdrop", Clock: "word", In: layer, MaterialTrigger: &assetRevealAnchor{Claim: "Then the example changes", Words: "example changes", Frame: 100}}}}
	edit := videoingest.EditingPlan{PrivateImageRanges: []videoingest.PrivateImageRange{{Start: 100, End: 170, Asset: 1, ExhibitGroup: "example"}}}
	_, photo, _ := fixturePhoto(t)
	photo.ID, photo.SHA = layer.ID, layer.SHA
	edit.Assets = append(edit.Assets, photo)
	out, err := intendedTransitions(&p, &edit)
	if err != nil || len(out) != 1 || out[0].Evidence.Anchor != "example changes" || *out[0].Evidence.Frame != 100 {
		t.Fatalf("same-scene comparison lost the material's independent onset: %+v (%v)", out, err)
	}
}
