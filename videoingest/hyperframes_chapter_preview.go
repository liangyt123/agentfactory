package videoingest

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
)

// ChapterPreview is an opt-in host-only plan after proof binding. It never
// deserializes from a model recipe. Unowned frames retain the full presenter.
type ChapterPreview struct{ Sections []ChapterSection }
type ChapterSection struct {
	Opening  *OpeningBackdrop
	Card     *DataCardPreview
	Split    *ChapterUpperSplit
	Closing  *ChapterClosingDissolve
	Fallback *ChapterPresenterOnly
}
type ChapterUpperSplit struct {
	Evidence []ChapterEvidenceImage
	Paper    bool
}
type ChapterClosingDissolve struct {
	Asset      ChapterEvidenceImage
	FadeFrames int64
}
type ChapterEvidenceImage struct {
	Start, End int64
	SHA256     string
	Image      []byte
}

// ChapterPresenterOnly explicitly records incomplete evidence. It cannot be a
// default treatment for invalid/falsified asset bytes or noncanonical clocks.
type ChapterPresenterOnly struct {
	Start, End int64
	Reason     string
}
type ChapterSurveySpan struct {
	ID     string `json:"id"`
	Family string `json:"family"`
	Start  int64  `json:"start_frame"`
	End    int64  `json:"end_exclusive"`
	Reason string `json:"reason,omitempty"`
}
type ChapterSurvey struct {
	HTML  string
	Spans []ChapterSurveySpan
}

// CompileChapterSurvey is an offline compiler, not a new long-render route.
// The private flag is only applied to this value copy, not to any model plan
// or caller-provided RenderHyperFrames entry object.
func CompileChapterSurvey(p EditingPlan) (ChapterSurvey, error) {
	if p.ChapterPreview == nil {
		return ChapterSurvey{}, errors.New("missing host-owned chapter")
	}
	p.chapterSurvey = true
	spans, e := p.ChapterPreview.schedule(p)
	if e != nil {
		return ChapterSurvey{}, e
	}
	page, e := CompileHyperFrames(p)
	if e != nil {
		return ChapterSurvey{}, e
	}
	return ChapterSurvey{HTML: page, Spans: spans}, nil
}

var chapterLowerPresenter = SceneBox{X: 214, Y: 460, W: 292, H: 519}

func (c *ChapterPreview) validate(p EditingPlan) error {
	if c == nil {
		return nil
	}
	_, err := c.schedule(p)
	return err
}
func (c *ChapterPreview) schedule(p EditingPlan) ([]ChapterSurveySpan, error) {
	limit := 4
	if p.chapterSurvey {
		limit = 256
	}

	if p.OpeningBackdrop != nil || p.DataCardPreview != nil || p.SceneProgram != nil || p.SceneImagesOnly || len(p.Assets) != 0 || len(p.Cards) != 0 || p.Title != "" || p.Layout != "full" || len(c.Sections) < 2 || len(c.Sections) > limit {
		return nil, errors.New("chapter needs exclusive host ownership")
	}
	last := int64(0)
	var spans []ChapterSurveySpan
	seen := map[string]bool{}
	for n, s := range c.Sections {
		variants := 0
		var from, to int64
		var family, reason string
		if s.Opening != nil {
			variants++
			family = "opening"
			from, to = s.Opening.Intro, s.Opening.Release
			if err := s.Opening.validate(p); err != nil {
				return nil, err
			}
		}
		if s.Card != nil {
			variants++
			family = "card"
			from, to = s.Card.Start, s.Card.End
			if err := s.Card.validate(p); err != nil {
				return nil, err
			}
		}
		if s.Split != nil {
			variants++
			family = "split"
			ev := s.Split.Evidence
			if len(ev) < 2 || len(ev) > 4 {
				return nil, errors.New("chapter split needs 2–4 upper evidence states")
			}
			from, to = ev[0].Start, ev[len(ev)-1].End
			hashes := map[string]bool{}
			for i, e := range ev {
				if e.Start < 6 || e.End-e.Start < 6 || e.End > p.Frames-6 || (i > 0 && ev[i-1].End != e.Start) || hashes[e.SHA256] || !e.valid() {
					return nil, errors.New("chapter upper evidence missing, repeated, or noncontiguous")
				}
				hashes[e.SHA256] = true
			}
		}
		if s.Closing != nil {
			variants++
			family = "closing"
			e := s.Closing.Asset
			from, to = e.Start, e.End
			if n != len(c.Sections)-1 || s.Closing.FadeFrames < 6 || s.Closing.FadeFrames > 24 || to-from < s.Closing.FadeFrames+6 || !e.valid() {
				return nil, errors.New("invalid final presenter dissolve")
			}
		}

		if s.Fallback != nil {
			variants++
			family = "presenter_only"
			reason = s.Fallback.Reason
			from, to = s.Fallback.Start, s.Fallback.End
			if !p.chapterSurvey || (reason != "missing_approved_asset" && reason != "insufficient_evidence") || to <= from {
				return nil, errors.New("invalid explicit chapter fallback")
			}
		}

		if variants != 1 || (!p.chapterSurvey && seen[family]) || (family == "opening" && (seen[family] || n != 0)) || (family == "closing" && seen[family]) || from < last || from < 6 || to > p.Frames-6 {
			return nil, errors.New("chapter sections must be distinct and ordered without conflicting ownership")
		}
		if from > last {
			spans = append(spans, ChapterSurveySpan{ID: chapterOccurrence("presenter", last), Family: "presenter_only", Start: last, End: from})
		}
		spans = append(spans, ChapterSurveySpan{ID: chapterOccurrence(family, from), Family: family, Start: from, End: to, Reason: reason})
		seen[family] = true
		last = to
	}
	if last < p.Frames {
		spans = append(spans, ChapterSurveySpan{ID: chapterOccurrence("presenter", last), Family: "presenter_only", Start: last, End: p.Frames})
	}
	return spans, nil
}
func chapterOccurrence(family string, from int64) string {
	return fmt.Sprintf("af-chapter-%s-%05d", family, from)
}

func (e ChapterEvidenceImage) valid() bool {
	if len(e.Image) == 0 || len(e.Image) > 24<<20 || fmt.Sprintf("%x", sha256.Sum256(e.Image)) != e.SHA256 {
		return false
	}
	cfg, codec, err := image.DecodeConfig(bytes.NewReader(e.Image))
	return err == nil && (codec == "png" || codec == "jpeg") && cfg.Width >= 160 && cfg.Height >= 160 && cfg.Width <= 4096 && cfg.Height <= 4096
}
func (e ChapterEvidenceImage) name() string {
	ext := ".jpg"
	if len(e.Image) > 0 && e.Image[0] == 0x89 {
		ext = ".png"
	}
	return "chapter-upper-" + e.SHA256 + ext
}
func (c *ChapterPreview) stage(dir string, verify bool) error {
	if c == nil {
		return nil
	}
	for _, s := range c.Sections {
		if verify {
			if err := s.Opening.verifyStaged(dir); err != nil {
				return err
			}
		} else if err := s.Opening.stage(dir); err != nil {
			return err
		}
		var images []ChapterEvidenceImage
		if s.Split != nil {
			images = s.Split.Evidence
		}
		if s.Closing != nil {
			images = append(images, s.Closing.Asset)
		}
		for _, e := range images {
			path := filepath.Join(dir, e.name())
			if verify {
				h, _, err := hashSource(path, 24<<20)
				if err != nil || h != e.SHA256 {
					return errors.New("chapter upper image changed during render")
				}
			} else if err := os.WriteFile(path, e.Image, 0600); err != nil {
				return err
			}
		}
	}
	return nil
}
func emitHostTimeline(b, t *strings.Builder) {
	b.WriteString(`<script src="assets/gsap.min.js"></script><script>window.__timelines=window.__timelines||{};const tl=gsap.timeline({paused:true});`)
	b.WriteString(t.String())
	b.WriteString("window.__timelines.root=tl;</script>")
}
func compileChapterPreview(b *strings.Builder, p EditingPlan) {
	var timeline strings.Builder
	for _, s := range p.ChapterPreview.Sections {
		if s.Opening != nil {
			id := "opening-backdrop"
			if p.chapterSurvey {
				id = chapterOccurrence("opening", s.Opening.Intro)
			}
			emitOpeningBackdrop(b, &timeline, s.Opening, id)
		}
		if s.Card != nil {
			card, panel := "host-data-card", "host-card-panel"
			if p.chapterSurvey {
				card = chapterOccurrence("card", s.Card.Start)
				panel = card + "-panel"
			}
			emitDataCardPreview(b, &timeline, s.Card, card, panel)
		}
		if s.Split != nil {
			ev := s.Split.Evidence
			splitID, paperID := "chapter-upper", "chapter-paper-shell"
			if p.chapterSurvey {
				splitID = chapterOccurrence("split", ev[0].Start)
				paperID = splitID + "-paper"
			}
			if s.Split.Paper {
				fmt.Fprintf(b, `<div id="%s" class="clip" style="left:36px;top:23px;width:648px;height:429px;background:repeating-linear-gradient(2deg,#dfd4b9,#e9dec5 3px,#e8ddc4 5px);border:1px solid #9c8058;border-radius:12px;z-index:0" data-start="%s" data-duration="%s" data-track-index="34" data-layout-allow-overlap="true"></div>`, paperID, hfSeconds(ev[0].Start), hfSeconds(ev[len(ev)-1].End-ev[0].Start))
			}
			for i, e := range ev {
				fmt.Fprintf(b, `<img id="%s-%d" class="clip" src="assets/%s" style="left:60px;top:40px;width:600px;height:400px;object-fit:contain;z-index:0" data-start="%s" data-duration="%s" data-track-index="33" data-layout-allow-overlap="true" alt="">`, splitID, i, e.name(), hfSeconds(e.Start), hfSeconds(e.End-e.Start))
			}
			compileOpeningPresenterBox(&timeline, chapterLowerPresenter, ev[0].Start)
			compileOpeningPresenterBox(&timeline, FullScenePresenter(), ev[len(ev)-1].End)
		}
		if s.Closing != nil {
			e := s.Closing.Asset
			fade := s.Closing.FadeFrames
			id := "chapter-closing-metaphor"
			if p.chapterSurvey {
				id = chapterOccurrence("closing", e.Start)
			}
			fmt.Fprintf(b, `<img id="%s" class="clip" src="assets/%s" style="left:0;top:0;width:720px;height:1280px;object-fit:cover;z-index:0" data-start="%s" data-duration="%s" data-track-index="35" data-layout-allow-overlap="true" alt="">`,
				id, e.name(), hfSeconds(e.Start), hfSeconds(e.End-e.Start))
			fmt.Fprintf(&timeline, "tl.set('#presenter-wrap',{opacity:0},%s);", gsapFrameTime(e.Start))
			fmt.Fprintf(&timeline, "tl.to('#presenter-wrap',{opacity:1,duration:%s,ease:'none'},%s);", hfSeconds(fade), gsapFrameTime(e.End-fade))
		}

	}
	emitHostTimeline(b, &timeline)
}
