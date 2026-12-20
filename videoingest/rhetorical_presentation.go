package videoingest

import (
	"errors"
	"fmt"
	"html"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/liangyt123/agentfactory/templaterules"
)

// RhetoricalPresentation is a host-derived spoken timeline obligation, not
// candidate HTML, a director choice of labels, or a reference clip timestamp.
type RhetoricalPresentation struct {
	Cue           int                   `json:"first_cue"`
	Exclusion     int64                 `json:"exclusion_frame"`
	Turn          int64                 `json:"turn_frame"`
	Return        int64                 `json:"answer_frame"`
	Exit          int64                 `json:"exit_frame_exclusive"`
	Push          int64                 `json:"push_frames"`
	Enter         int64                 `json:"label_enter_frames"`
	Hold          int64                 `json:"readable_frames"`
	Scale         int                   `json:"camera_scale_percent"`
	Label         string                `json:"approved_label"`
	Palette       templaterules.Palette `json:"reveal_palette"`
	PresenterOnly bool                  `json:"presenter_only,omitempty"`
	WordAccent    bool                  `json:"full_ink_on_word,omitempty"`
}

func RhetoricalLabelValid(s string) bool {
	if !utf8.ValidString(s) || strings.TrimSpace(s) != s || utf8.RuneCountInString(s) < 2 || utf8.RuneCountInString(s) > 10 {
		return false
	}
	for _, r := range s {
		if !unicode.IsLetter(r) && r != ' ' {
			return false
		}
	}
	return true
}

func (p EditingPlan) validateRhetoricalPresentation() error {
	if err := p.ValidatePresenterOnlyRhetoric(); err != nil {
		return err
	}
	if err := p.ValidateRhetoricalEvidencePair(); err != nil {
		return err
	}
	last := int64(-1)
	for _, r := range p.RhetoricalPresentation {
		if p.SceneProgram == nil || !RhetoricalLabelValid(r.Label) || !r.Palette.Safe() || r.Cue < 0 || r.Cue >= len(p.Captions) ||
			r.Exclusion <= last || r.Exclusion < 0 || r.Exclusion > r.Turn || r.Turn < 1 || r.Turn+r.Push >= r.Return || r.Return+r.Enter+r.Hold > r.Exit ||
			r.Exit >= p.Frames || r.Push < 2 || r.Push > 24 || (r.WordAccent && (!r.PresenterOnly || r.Enter != 0 || r.Hold < 24) || !r.WordAccent && (r.Enter < 2 || r.Enter > 30)) || r.Hold < 12 || r.Scale < 106 || r.Scale > 145 {
			return fmt.Errorf("invalid omit-or-reveal obligation at cue %d frames [%d,%d)", r.Cue, r.Turn, r.Exit)
		}
		window := false
		for _, c := range p.Captions {
			window = window || c.StartFrame <= r.Return && r.Return < c.EndFrame && c.EndFrame == r.Exit && strings.Contains(c.Text, r.Label)
		}
		if !window {
			return errors.New("rhetorical emphasis is not an exact approved target phrase")
		}
		for _, s := range p.SceneProgram.Scenes {
			if s.StartFrame < r.Exit && s.EndFrame > r.Turn-1 &&
				(s.Presenter != FullScenePresenter() || len(s.PresenterMotion) > 0 || s.FlashFrames > 0 || s.PrivatePresenterDuringVisual || s.PresenterContinuity != nil || s.StylePresenterFit || len(s.Layers) > 0 && !privateImageRangeScene(p, s).RhetoricalInset) {
				return fmt.Errorf("exclude_then_reveal cue %d changes the required presenter-led scene at [%d,%d)", r.Cue, s.StartFrame, s.EndFrame)
			}
		}
		last = r.Exit
	}
	return nil
}

// A template that witnessed an unobstructed presenter cannot pass by retaining a
// hidden photo declaration or by smuggling a new layer into the generic scene.
func (p EditingPlan) ValidatePresenterOnlyRhetoric() error {
	for _, beat := range p.RhetoricalPresentation {
		if !beat.PresenterOnly {
			continue
		}
		overlap := func(start, end int64) bool { return start < beat.Exit && beat.Exclusion < end }
		bad := func(kind string, start, end int64) error {
			return fmt.Errorf("presenter-only exclude_then_reveal cue %d has competing %s at [%d,%d)", beat.Cue, kind, start, end)
		}
		for _, a := range p.PrivateImageRanges {
			if overlap(a.Start, a.End) {
				return bad("image", a.Start, a.End)
			}
		}
		for _, t := range p.SourceTables {
			if start, end, ok := tablePresenterWindow(t); ok && overlap(start, end) {
				return bad("source table (including lead)", start, end)
			}
		}
		if p.SceneProgram == nil {
			continue // the scene compiler independently repeats this check after building the program
		}
		for _, s := range p.SceneProgram.Scenes {
			if overlap(s.StartFrame, s.EndFrame) && (s.Presenter != FullScenePresenter() ||
				len(s.Layers) > 0 || len(s.PresenterMotion) > 0 || s.FlashFrames > 0 ||
				s.PrivatePresenterDuringVisual || s.PresenterContinuity != nil || s.StylePresenterFit) {
				return bad("scene composition", s.StartFrame, s.EndFrame)
			}
		}
	}
	return nil
}

// Phone-scale 144×75 immutable photo crop, plus a separate bounded credit
// lane. Neither touches the face, answer lettering or subtitle track.
func RhetoricalEvidenceInsetBox() SceneBox  { return SceneBox{X: 402, Y: 64, W: 288, H: 150} }
func RhetoricalEvidenceInsetClearance() int { return 302 }

func (p EditingPlan) ValidateRhetoricalEvidencePair() error {
	for i := 0; i < len(p.PrivateImageRanges); i++ {
		a := p.PrivateImageRanges[i]
		if !a.RhetoricalInset {
			continue
		}
		if i+1 >= len(p.PrivateImageRanges) {
			return errors.New("rhetorical evidence inset missing the incoming photo")
		}
		b := p.PrivateImageRanges[i+1]
		valid := func(q PrivateImageRange) bool {
			return q.RhetoricalInset && q.Photo != nil && q.Photo.Validate() == nil && q.Stage == nil && q.Matte == nil && q.Focus == nil &&
				q.Document == nil && q.EvidenceScene == nil && !q.ExhibitInset && !q.CenteredExhibit && !q.FullGraphic && !q.Hero
		}
		if !valid(a) || !valid(b) || a.Asset == b.Asset || a.End != b.Start {
			return errors.New("rhetorical evidence requires the exact contiguous authorized photo pair")
		}
		videoBound := false
		for _, beat := range p.RhetoricalPresentation {
			videoBound = videoBound || a.Start >= beat.Exclusion && a.End == beat.Turn && b.Start == beat.Turn && b.End == beat.Exit
		}
		if !videoBound {
			return errors.New("rhetorical evidence cannot change the approved original words or exit")
		}
		i++
	}
	return nil
}

func (r RhetoricalPresentation) Box() SceneBox { return SceneBox{X: 84, Y: 916, W: 552, H: 114} }

func (r RhetoricalPresentation) SVG() string {
	n := utf8.RuneCountInString(r.Label)
	size := min(65, 482/n)
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="552" height="114" viewBox="0 0 552 114"><path d="M6 20H526L546 99H18Z" fill="#DCECF3"/><path d="M0 13H520L544 91H12Z" fill="%s"/><text x="273" y="74" text-anchor="middle" font-family="AFCaption,Noto Sans CJK SC,sans-serif" font-size="%d" font-weight="900" fill="%s">%s</text></svg>`, r.Palette.Background, size, r.Palette.Accent, html.EscapeString(r.Label))
}

func compileRhetoricalPresentation(b, js *strings.Builder, p EditingPlan) {
	for i, r := range p.RhetoricalPresentation {
		id := fmt.Sprintf("host-rhetorical-%d", i)
		box := r.Box()
		fmt.Fprintf(b, `<div id="%s" class="clip" style="left:%dpx;top:%dpx;width:%dpx;height:%dpx;overflow:hidden;z-index:92" data-start="%s" data-duration="%s" data-track-index="45" data-layout-allow-overlap="true">%s</div>`,
			id, box.X, box.Y, box.W, box.H, hfSeconds(r.Return), hfSeconds(r.Exit-r.Return), r.SVG())
		if r.WordAccent {
			continue
		}
		fmt.Fprintf(js, "tl.fromTo('#%s',{clipPath:'inset(0%% 100%% 0%% 0%%)'},{clipPath:'inset(0%% 0%% 0%% 0%%)',duration:%s,ease:'none',immediateRender:false},%s);",
			id, hfSeconds(r.Enter), gsapFrameTime(r.Return))
	}
}
