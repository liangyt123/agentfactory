package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/liangyt123/agentfactory/internal/frameproof"
	"github.com/liangyt123/agentfactory/internal/strictyaml"
	"github.com/liangyt123/agentfactory/videoingest"
)

func TestDirectorCandidateThroughFrameProof(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	dir := t.TempDir()
	put := func(name string, data []byte) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	h := strings.Repeat("a", 64)
	template := strings.Repeat("b", 64)
	// Independently authored synthetic specimens. Source frame sheet is not
	// sampled from the candidate. Target blue patch witnesses use prior fixtures.
	im := image.NewRGBA(image.Rect(0, 0, 36, 12))
	for x := 0; x < 36; x++ {
		for y := 0; y < 12; y++ {
			im.Set(x, y, color.RGBA{uint8(30 + x*3), uint8(5 + x), uint8(20 + y), 255})
		}
	}
	var sheet bytes.Buffer
	if e := png.Encode(&sheet, im); e != nil {
		t.Fatal(e)
	}
	sheetID := digest(sheet.Bytes())
	sheetPath := put(sheetID+".png", sheet.Bytes())
	const mark = "32dbe6072768cea44bae69ddcc6c5b84265428f72282a813cec403011e6adc10"
	wb, err := os.ReadFile(filepath.Join("testdata", "frame-behavior", mark+".png"))
	if err != nil {
		t.Fatal(err)
	}
	put(mark+".png", wb)
	clip := func(kind string) string {
		return renderDecodedFrameSpecimen(t, ctx, kind, 90, func(n int, fill func(image.Rectangle, color.Color)) {
			// Stationary presenter silhouette remains in the shot; the blue
			// foreground witness is the only change on the new spoken turn.
			fill(image.Rect(81, 48, 98, 69), color.RGBA{164, 128, 99, 255})
			fill(image.Rect(71, 70, 108, 136), color.RGBA{110, 121, 137, 255})
			if kind == "correct" && n >= 20 && n < 62 || kind == "early" && n >= 19 && n < 62 {
				fill(image.Rect(44, 58, 64, 70), color.RGBA{0, 0, 255, 255})
			}
		})
	}
	neutral, good, early := clip("neutral"), clip("correct"), clip("early")
	var scenarios struct {
		Reference []int `json:"reference_frames"`
		Cases     []struct {
			Function string `json:"function"`
			First    string `json:"first"`
			Turn     string `json:"turn"`
			Expected string `json:"expected"`
		} `json:"cases"`
	}
	data, err := os.ReadFile(".agents/skills/agentfactory-video-storyboard/references/sentence-function-candidates.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err = strictyaml.Decode(data, 16<<10, &scenarios); err != nil || len(scenarios.Cases) != 3 {
		t.Fatal("invalid semantic fixtures", err)
	}
	for _, sc := range scenarios.Cases {
		t.Run(sc.Function, func(t *testing.T) {
			role, first, turn := sc.Function, sc.First, sc.Turn
			match := sc.Expected == "match"
			target := narrativeTarget{Schema: narrativeTargetSchema, ClockBasis: "approved-word-clock", Frames: 90, Cues: []videoingest.EditingCaption{{StartFrame: 0, EndFrame: 90, Text: first + " " + turn + "."}}, Words: []narrativeWord{{At: 0, Text: first}, {At: 20, Text: turn}}}
			if match {
				target.Cues = []videoingest.EditingCaption{{StartFrame: 0, EndFrame: 10, Text: first}, {StartFrame: 20, EndFrame: 90, Text: turn + "."}}
			}
			data, _ := json.Marshal(target)
			targetPath := put("target.json", data)
			targetID, _ := narrativeTargetDigest(target)
			clock, _ := captionClockSHA(target.Cues)
			project := strings.Replace(videoProjectSample(), "caption_clock_sha256: "+h, "caption_clock_sha256: "+clock, 1)
			base, err := decodeVideoProject([]byte(project))
			if err != nil {
				t.Fatal(err)
			}
			beat := &base.Paragraph.Beats[0]
			beat.Visual = "presenter"
			beat.ImageSlots = nil
			m := audienceMoment{Anchor: turn, Treatment: "presenter", ProjectProof: &projectMomentProof{Asset: "not_applicable"}}
			cue := 0
			if match {
				cue = 1
				m.Cue = 1
				beat.LastCue = 1
				beat.Audience.Moments = []audienceMoment{{Cue: 0, Anchor: first, Treatment: "presenter", ProjectProof: &projectMomentProof{Asset: "not_applicable"}}, m}
			} else {
				beat.Audience.Moments = []audienceMoment{m}
			}
			var window *projectReadingWindow
			ev := frameproof.DecisionEvidence{Template: template, FrameSheet: sheetID, ReferenceFrames: scenarios.Reference, Function: role, Cue: &cue}
			p := candidateProject{videoProject: base}
			makeProject := func(action string, refs frameproof.DecisionEvidence) []byte {
				t.Helper()
				p.Candidate = &candidateDecision{DecisionEvidence: refs, Decision: action, PresenterReveal: window}
				out, e := strictyaml.Encode(p)
				if e != nil {
					t.Fatal(e)
				}
				return out
			}
			action := "reject"
			end := 90
			extra := ""
			if match {
				ev.Words = []int{1, 1}
				setup := 0
				ev.SetupCue = &setup
				action = "match"
				end = 20
				x, y := int64(20), int64(62)
				window = &projectReadingWindow{Open: &x, Ready: &x, Until: &y, Close: &y, Clock: "word", Exit: "same_scene"}
				extra = fmt.Sprintf("  - {id: candidate_stable_reveal, check: visible, start: 20, end: 62, roi: [44, 58, 20, 12], witness: %s, min_frames: 42}\n", mark)
			}
			basis := frameproof.DirectorBasis{Study: h, Target: targetID, DecisionEvidence: ev}
			braw, _ := json.Marshal(basis)
			spec := fmt.Sprintf("schema: agentfactory.frame-contract/v1\nsource_sha256: %s\nrule_sha256: %s\nfps: 30\nframes: 90\ndirector_candidate_basis: %s\ncases:\n  - {id: candidate_without_reveal, check: absent, start: 0, end: %d, roi: [44, 58, 20, 12], witness: %s}\n%s", h, h, braw, end, mark, extra)
			path := put("contract.yaml", []byte(spec))
			pin := digest([]byte(spec))
			if _, e := frameproof.Lock(path, pin, h, h); e == nil {
				t.Fatal("candidate contract accepted by delivery")
			}
			original := makeProject(action, ev)
			if _, e := decodeVideoProject(original); e == nil {
				t.Fatal("candidate YAML accepted as production")
			}
			run := func(body []byte, film string) (string, error) {
				t.Helper()
				var out bytes.Buffer
				err := runFrameProof([]string{"-spec", path, "-spec-sha256", pin, "-source-sha256", h, "-rule-sha256", h, "-candidate-director-yaml", put("director.yaml", body), "-candidate-target", targetPath, "-video", film}, &out)
				return out.String(), err
			}
			film := neutral
			if match {
				film = good
			}
			out, e := run(original, film)
			var receipt candidateFrameReport
			if e != nil || strictyaml.Decode([]byte(out), 64<<10, &receipt) != nil || !receipt.Frames.Passed || receipt.Frames.Frames != 90 || receipt.Decision != sc.Expected || !strings.Contains(receipt.Scope, "candidate-only") {
				t.Fatalf("expected candidate pass: %v %s", e, out)
			}
			out, e = run(original, early)
			if e == nil || strictyaml.Decode([]byte(out), 64<<10, &receipt) != nil || receipt.Frames.Passed || len(receipt.Frames.Cases) == 0 || receipt.Frames.Cases[0].Passed || receipt.Frames.Cases[0].ID != "candidate_without_reveal" {
				t.Fatalf("early/forbidden reveal missed: %v %s", e, out)
			}
			bad := ev
			bad.ReferenceFrames = []int{110, 174, 131}
			if _, e := run(makeProject(action, bad), film); e == nil {
				t.Fatal("rewritten template order passed")
			}
			if match {
				bad = ev
				bad.Words = nil
				if _, e := run(makeProject(action, bad), film); e == nil {
					t.Fatal("missing word IDs passed")
				}
				for _, change := range [][2]string{{`"spoken_anchor": "Blue"`, `"spoken_anchor": "X"`}, {`"open_frame": 20`, `"open_frame": 19`}, {`"stable_until_frame": 62`, `"stable_until_frame": 22`}} {
					mod := strings.Replace(string(original), change[0], change[1], 1)
					if mod == string(original) {
						t.Fatalf("bad fixture replacement %s", change[0])
					}
					if _, e := run([]byte(mod), film); e == nil {
						t.Fatalf("accepted %s", change[1])
					}
				}
				if err := os.WriteFile(sheetPath, []byte("changed"), 0600); err != nil {
					t.Fatal(err)
				}
				if _, e := run(original, film); e == nil {
					t.Fatal("changed original frame sheet accepted")
				}
				put(sheetID+".png", sheet.Bytes())
			} else if _, e := run(makeProject("match", ev), film); e == nil {
				t.Fatal("matched a nonmatching sentence")
			}
		})
	}
}
