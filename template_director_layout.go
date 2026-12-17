package main

import (
	"errors"
	"fmt"

	"github.com/liangyt123/agentfactory/videoingest"
)

const chapterReferenceLayoutSchema = "agentfactory.chapter-reference-layout/v1"

// Rectangles are canvas-relative per mille, so the requested reference can
// have another resolution. Missing presenter means deliberately not visible.
type relativeChapterBox struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"width"`
	H int `json:"height"`
}

type chapterLayoutRequirement struct {
	Schema              string              `json:"schema"`
	ReferenceSHA        string              `json:"reference_sha256"`
	RuleSHA             string              `json:"resolved_rule_sha256"`
	Exhibit             relativeChapterBox  `json:"exhibit"`
	PresenterVisibility string              `json:"presenter_visibility"`
	Presenter           *relativeChapterBox `json:"presenter"`
}

func (b relativeChapterBox) valid() bool {
	return b.X >= 0 && b.Y >= 0 && b.W >= 1 && b.H >= 1 && b.W <= 1000 && b.H <= 1000 && b.X <= 1000-b.W && b.Y <= 1000-b.H
}

func relativeChapterBoxOf(b videoingest.SceneBox) relativeChapterBox {
	s := func(v, base int) int { return (v*1000 + base/2) / base }
	geometry := videoingest.SceneGeometryContract()
	return relativeChapterBox{s(b.X, geometry.CanvasWidth), s(b.Y, geometry.CanvasHeight), s(b.W, geometry.CanvasWidth), s(b.H, geometry.CanvasHeight)}
}
func chapterBoxMaxError(a, b relativeChapterBox) int {
	d := func(v int) int {
		if v < 0 {
			return -v
		}
		return v
	}
	return max(d(a.X-b.X), d(a.Y-b.Y), d(a.W-b.W), d(a.H-b.H))
}

func verifyChapterReferenceLayout(v chapterLayoutRequirement, ruleSHA string) error {
	return verifyChapterLayoutWithDocuments(v, ruleSHA, false)
}

func verifyChapterLayoutWithDocuments(v chapterLayoutRequirement, ruleSHA string, documentAssetsReady bool) error {
	if v.Schema != chapterReferenceLayoutSchema || !validDecisionSHA256(v.ReferenceSHA) || !validDecisionSHA256(v.RuleSHA) ||
		v.RuleSHA != ruleSHA || !v.Exhibit.valid() || (v.Presenter != nil && !v.Presenter.valid()) {
		return errors.New("reference layout needs verified reference/rule identities and bounded geometry")
	}
	if (v.PresenterVisibility != "visible" || v.Presenter == nil) && (v.PresenterVisibility != "hidden" || v.Presenter != nil) {
		return errors.New("reference layout requires explicit presenter visibility and matching geometry; unknown is not hidden")
	}
	exhibit, presenter := videoingest.PrivateChapterHeroBoxes()
	actual := relativeChapterBoxOf(exhibit)
	// At most 2.5% per edge/component. Never make visibility a soft tolerance.
	const maxDelta = 25
	if v.PresenterVisibility == "hidden" {
		if !documentAssetsReady {
			return errors.New("reference hides presenter; compatible square document derivatives are required; no fallback")
		}
		actualDoc := relativeChapterBoxOf(videoingest.PrivateChapterDocumentBox())
		if chapterBoxMaxError(v.Exhibit, actualDoc) > maxDelta {
			return fmt.Errorf("reference layout unsupported: presenter-free document rectangle differs from the available renderer layout; no fallback")
		}
		return nil
	}
	if chapterBoxMaxError(*v.Presenter, relativeChapterBoxOf(presenter)) > maxDelta || chapterBoxMaxError(v.Exhibit, actual) > maxDelta {
		return fmt.Errorf("reference layout unsupported: exhibit or presenter rectangle differs from the available renderer layout; no fallback")
	}
	return nil
}
