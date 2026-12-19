package main

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/liangyt123/agentfactory/videoingest"
	"os"
	"strings"
	"testing"
)

func TestSpokenTableBindsNewNarrationNotTreasuryOffsets(t *testing.T) {
	for _, sample := range []struct {
		subject, anchor, field, metric string
		intro, reveal                  int64
	}{
		{"用水", "每户二十吨", "20吨", "用量", 0, 84}, {"半导体", "本季利用率", "93.7%", "利用率", 35, 159},
	} {
		t.Run(sample.subject, func(t *testing.T) {
			intro, row := 0, 1
			open, until := sample.reveal, sample.reveal+131
			origin := "https://example.org/report"
			captions := []videoingest.EditingCaption{{StartFrame: sample.intro, EndFrame: open, Text: sample.subject + "的数据怎么看？"}, {StartFrame: open, EndFrame: until, Text: sample.anchor + "，再看具体口径。"}}
			m := audienceMoment{Cue: 1, Anchor: sample.anchor, Treatment: "evidence", Readable: sample.field, ProjectProof: &projectMomentProof{Scope: &projectSourceScope{URL: origin}, Window: &projectReadingWindow{Open: &open, Ready: &open, Until: &until, Close: &until}}}
			b := paragraphVisualBeat{Audience: &paragraphAudience{Moments: []audienceMoment{m}}}
			p := paragraphVisualPlan{SourcePresentation: spokenTablePolicy, SpokenTables: []projectSpokenTable{{Intro: &intro, Title: sample.subject, Rows: []projectSpokenRow{{Cue: &row, Anchor: sample.anchor}}}}, Beats: []paragraphVisualBeat{b}}
			edit := videoingest.EditingPlan{Captions: captions, Frames: until}
			a := assetRevealApproval{Images: []assetRevealImage{{ID: "verified", Cue: 1, SHA: "bound-sha", Anchors: []assetRevealAnchor{{Words: sample.anchor, Frame: open}}, SourceEvidence: &sourceEvidenceApproval{Rows: []documentaryPanel{{}}, Origin: origin, Display: videoingest.SourceEvidenceScene{Job: videoingest.EvidenceActual, Title: sample.subject, Metric: sample.metric, Source: "公告", Period: "本季", Value: sample.field, Context: "已报告"}}}}}
			w := []privateCarryWindow{{Asset: 1, AssetSHA: "bound-sha", Cue: 1, Start: open, End: until}}
			run := func() ([]videoingest.SourceTable, error) {
				return bindSpokenTables(p, edit, a, w, directorClock{Cues: edit.Captions})
			}
			v, err := run()
			if err != nil || len(v) != 1 || v[0].Open != sample.intro || v[0].Rows[0].Reveal != open || v[0].Rows[0].Until != until {
				t.Fatalf("wrong compiled clock: %+v %v", v, err)
			}
			if v[0].LeadUntil <= v[0].Open || v[0].LeadUntil >= open {
				t.Fatal("empty shell remained until the first number", v[0])
			}
			reject := func(why string) {
				t.Helper()
				if _, err := run(); err == nil {
					t.Fatalf("accepted %s", why)
				}
			}
			t.Run("separate topic and ledger", func(t *testing.T) {
				opening, ask, ledger, fact := 0, 1, 2, 3
				shift := sample.intro
				cues := []videoingest.EditingCaption{{StartFrame: shift, EndFrame: shift + 40, Text: sample.subject + "怎么样？"}, {StartFrame: shift + 41, EndFrame: shift + 81, Text: "这是另外一个问题。"}, {StartFrame: shift + 82, EndFrame: shift + 146, Text: "接下来，翻开" + sample.subject + "清单。"}, {StartFrame: shift + 148, EndFrame: shift + 350, Text: sample.anchor + "，再看具体口径。"}}
				c := directorClock{Cues: cues, Words: []sourceOnset{{shift + 83, "接下来，"}, {shift + 90, "翻开"}, {shift + 105, sample.subject}, {shift + 126, "清单。"}}}
				edit := videoingest.EditingPlan{Captions: cues, Frames: shift + 350}
				ft, end := cues[fact].StartFrame, cues[fact].EndFrame
				m := m
				m.Cue = fact
				m.ProjectProof = &projectMomentProof{Scope: m.ProjectProof.Scope, Window: &projectReadingWindow{Open: &ft, Ready: &ft, Until: &end, Close: &end}}
				offer := a.Images[0]
				offer.Cue = fact
				offer.Anchors = []assetRevealAnchor{{Words: sample.anchor, Frame: ft}}
				w := []privateCarryWindow{{Asset: 1, AssetSHA: offer.SHA, Cue: fact, Start: ft, End: end}}
				g := projectSpokenTable{Intro: &ledger, Title: sample.subject + "清单", Entry: "翻开" + sample.subject + "清单", Opening: &projectOpeningTitle{Cue: &opening, Text: sample.subject, Clear: "cue_end"}, Rows: []projectSpokenRow{{Cue: &fact, Anchor: sample.anchor}}}
				run := func(g projectSpokenTable) ([]videoingest.SourceTable, error) {
					return bindSpokenTables(paragraphVisualPlan{SourcePresentation: spokenTablePolicy, SpokenTables: []projectSpokenTable{g}, Beats: []paragraphVisualBeat{{Audience: &paragraphAudience{Moments: []audienceMoment{m}}}}}, edit, assetRevealApproval{Images: []assetRevealImage{offer}}, w, c)
				}
				new, err := run(g)
				if err != nil || new[0].Opening == nil || new[0].Opening.Clear != shift+40 || new[0].Open != shift+90 || new[0].Rows[0].Reveal != ft {
					t.Fatal(new, err)
				}
				old := g
				old.Intro = &opening
				old.Title = sample.subject
				old.Opening = nil
				old.Entry = ""
				if _, err := run(old); err == nil {
					t.Fatal("legacy empty table persisted through a change of subject")
				}
				late := g
				late.Opening = &projectOpeningTitle{Cue: &ask, Text: sample.subject, Clear: "cue_end"}
				if _, err := run(late); err == nil {
					t.Fatal("invented or late opening accepted")
				}
				no := g
				no.Entry = ""
				if _, err := run(no); err == nil {
					t.Fatal("unanchored re-entry accepted")
				}
			})
			a.Images[0].Anchors[0].Frame--
			reject("guessed frame")
			a.Images[0].Anchors[0].Frame++
			p.SpokenTables[0].Rows[0].Anchor = "臆造"
			reject("fabricated anchor")
			p.SpokenTables[0].Rows[0].Anchor = sample.anchor
			a.Images[0].SourceEvidence.Origin = ""
			reject("unproven source")
			a.Images[0].SourceEvidence.Origin = origin
			late := 1
			p.SpokenTables[0].Intro = &late
			edit.Captions[1].Text += sample.subject
			reject("late opening")
			p.SpokenTables[0].Intro = &intro
			m.ProjectProof.Window.Until = new(int64)
			*m.ProjectProof.Window.Until = open + 4
			reject("flash instead of reading window")
			m.ProjectProof.Window.Until = &until
			p.Beats[0].Audience.Moments = append(p.Beats[0].Audience.Moments, audienceMoment{Cue: 2, Treatment: "evidence"})
			reject("uncovered required source")
			p.Beats[0].Audience.Moments = p.Beats[0].Audience.Moments[:1]
			p.SpokenTables[0].Title = "20"
			edit.Captions[0].Text += "20"
			reject("leak in title")
		})
	}
}
func TestSpokenTableSkillIsADownstreamAuthorContract(t *testing.T) {
	for _, s := range []string{"intro_cue", "title_anchor", "spoken_anchor", "No screenshot fallback"} {
		if !strings.Contains(spokenTableSkill, s) {
			t.Fatal(s)
		}
	}
}

func TestTableCellsRejectMissingAndEarlyValue(t *testing.T) {
	blank := make([]byte, editorialPixelW*editorialPixelH*3)
	active := append([]byte(nil), blank...)
	for y := 25; y < 29; y++ {
		for x := 72; x < 85; x++ {
			k := 3 * (y*editorialPixelW + x)
			active[k], active[k+1], active[k+2] = 212, 239, 225
		}
	}
	if !tableCellsVisible(active, active) || !tableCellsVisible(blank, blank) || tableCellsVisible(blank, active) || tableCellsVisible(active, blank) {
		t.Fatal("field-level visibility not enforced")
	}
}

// Optional, read-only replay on a native production plan and its exact MP4.
func TestRealSpokenTableFinalFrames(t *testing.T) {
	file, video := os.Getenv("AF_TEST_TABLE_PLAN"), os.Getenv("AF_TEST_TABLE_MP4")
	if file == "" && video == "" {
		t.Skip("set AF_TEST_TABLE_PLAN and AF_TEST_TABLE_MP4 to play back a real release")
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var record hfPlanRecord
	if err = json.Unmarshal(raw, &record); err != nil {
		t.Fatal(err)
	}
	if len(record.Plan.SourceTables) == 0 {
		t.Fatal("not a source-table production")
	}
	if err = verifyEditorialImagePixels(context.Background(), video, record.Plan); err != nil {
		t.Fatal(err)
	}
}

func TestSpokenTableContextChangesWithVerifiedNarration(t *testing.T) {
	for _, shift := range []int64{0, 92} {
		lead := 1
		period := "二零二五年九月末"
		c := directorClock{
			Cues:  []videoingest.EditingCaption{{StartFrame: shift, EndFrame: shift + 400, Text: "本地用水怎么看？"}, {StartFrame: shift + 400, EndFrame: shift + 550, Text: "这是水务局" + period + "的数据。"}, {StartFrame: shift + 550, EndFrame: shift + 680, Text: "每户用量二十吨。"}},
			Words: []sourceOnset{{shift + 405, "这是"}, {shift + 425, "水务局"}, {shift + 486, period}, {shift + 513, "的数据"}, {shift + 555, "每户"}},
		}
		source := videoingest.SourceEvidenceScene{Source: "水务局·用水公报", Period: "2025.9.30"}
		request := &projectSpokenContext{Cue: &lead, Publisher: "水务局", Period: period}
		v, err := bindTableContext(request, 0, 2, shift+555, source, c)
		if err != nil || v == nil || v.PublisherFrame != shift+425 || v.PeriodFrame == nil || *v.PeriodFrame != shift+486 || v.Period != "2025年9月末" {
			t.Fatalf("lost source/date progression: %+v %v", v, err)
		}
		if _, err = bindTableContext(nil, 0, 2, shift+555, source, c); err == nil {
			t.Fatal("old unchanged intro->amount failed to catch missed source presentation")
		}
		request.Period = "二零二四年九月末"
		if _, err = bindTableContext(request, 0, 2, shift+555, source, c); err == nil {
			t.Fatal("unauthorized period accepted")
		}
		c.Cues[1].Text = "先把每户的口径弄清楚。"
		if v, err = bindTableContext(nil, 0, 2, shift+555, source, c); err != nil || v != nil {
			t.Fatal("quiet explanatory hold now demands decoration")
		}
	}
	for _, v := range []struct {
		text, verified string
		yes            bool
	}{
		{"二零二四年二月末", "2024.2.29", true}, {"二零二四年二月末", "2024.2.28", false}, {"2026年10月30日", "2026.10.31", false}, {"二零二五年十二月", "2025年12月31日", true},
	} {
		if (spokenTablePeriod(v.text, v.verified) != "") != v.yes {
			t.Fatalf("wrong period match %+v", v)
		}
	}
}

func TestStoryBeatCoverageQuietAllowedAndDecorationCannotStandForProof(t *testing.T) {
	z, o := 0, 1
	plan := videoingest.EditingPlan{Captions: []videoingest.EditingCaption{{StartFrame: 0, EndFrame: 355}, {StartFrame: 355, EndFrame: 600}}}
	p := paragraphVisualPlan{CueActions: []cueVisualAction{{cueVisualIntent: cueVisualIntent{Cue: &z, Kind: cueScene}}, {cueVisualIntent: cueVisualIntent{Cue: &o, Kind: cueScene, Material: "evidence"}}}}
	prog := videoingest.SceneProgram{Scenes: []videoingest.Scene{{StartFrame: 0, EndFrame: 355}, {StartFrame: 355, EndFrame: 600}}}
	if err := checkStoryBeatSurfaces(p, plan, prog, nil); err == nil {
		t.Fatal("no actual evidence delivered")
	}
	seen := []filmCoverageRealization{{Cue: 1, AssetSHA: "verified", Channel: "evidence", Surface: "native_table"}}
	if err := checkStoryBeatSurfaces(p, plan, prog, seen); err != nil {
		t.Fatal(err)
	}
	prog.Scenes[0].Layers = []videoingest.SceneLayer{{Kind: "shape", MoveX: 30}}
	if err := checkStoryBeatSurfaces(p, plan, prog, seen); err == nil {
		t.Fatal("pointless motion was accepted as editorial progress")
	}
}

func TestWholeStoryPlaybackCannotPassWithStillsOrPartial(t *testing.T) {
	beats := []storyPlaybackBeat{{Cue: 0, Start: 0, End: 355}, {Cue: 4, Start: 355, End: 600}}
	known := []string{"clip-bytes-hash"}
	r := storyPlaybackVerdict{Access: "continuous_av", Status: "pass", Media: known, Observations: []storyPlaybackIssue{{Frame: 205, Reason: "The presenter poses the question."}, {Frame: 453, Reason: "The source is legible before the disclosure."}}, Reason: "The actual cut answers the opening question."}
	if err := validateStoryPlayback(r, known, beats); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*storyPlaybackVerdict){
		func(v *storyPlaybackVerdict) { v.Access = "stills_and_audio" },
		func(v *storyPlaybackVerdict) { v.Media = []string{} },
		func(v *storyPlaybackVerdict) { v.Observations = v.Observations[:1] },
		func(v *storyPlaybackVerdict) { v.Status = "uncertain"; v.Access = "unavailable" },
	} {
		u := r
		change(&u)
		if err := validateStoryPlayback(u, known, beats); err == nil {
			t.Fatal("fallback claimed complete evidence")
		}
	}
	if err := validateStoryPlayback(storyPlaybackVerdict{Access: "unavailable", Status: "uncertain", Reason: "This reviewer cannot play the provided video."}, known, beats); err != nil {
		t.Fatal(err)
	}
}

func TestAbsentComponentChecksEveryDecodedFrame(t *testing.T) {
	base := bytes.Repeat([]byte{25}, 3*editorialPixelW*editorialPixelH)
	actual := bytes.Repeat([]byte{128}, len(base))
	c := editorialPixelCheck{absent: true, ranges: []videoingest.PrivateImageRange{{Start: 83, End: 85}}, refs: [][]byte{base}}
	if err := c.decodedFrames(bytes.NewReader(bytes.Repeat(actual, 2))); err != nil {
		t.Fatal(err)
	}
	if err := c.decodedFrames(bytes.NewReader(append(actual, base...))); err == nil || !strings.Contains(err.Error(), "84") {
		t.Fatalf("failed to block single lingering frame: %v", err)
	}
}
