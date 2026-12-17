package main

import "github.com/liangyt123/agentfactory/templaterules"

const narrativeSubjectSchema = "agentfactory.approved-subject-continuity/v1"

// This is editor-approved identity evidence, not a classifier's inference or
// permission to display a reference image. Every cited cue binds verbatim.
type narrativeSubjectContinuity struct {
	Schema   string                `json:"schema"`
	Approval string                `json:"approval"`
	AssetID  string                `json:"asset_id"`
	Cues     []narrativeSubjectCue `json:"cues"`
}
type narrativeSubjectCue struct {
	Cue   int    `json:"cue_id"`
	Quote string `json:"quote"`
	State string `json:"state"`
}

// A complete episode may keep one background up to the exact pivot. A break
// or missing evidence never reuses the asset at the pivot. Separately return
// a valid initial neutral report, which can still be shown on its own.
func approvedNarrativeSubject(t narrativeTarget, n *templaterules.NarrativeGroup, report, pivot narrativeAnnotation) (assetID string, carry *int, allowPivot bool) {
	p := t.SubjectContinuity
	if p == nil || n.Policy != templaterules.NarrativeFusedOpening || p.Schema != narrativeSubjectSchema || p.Approval != "editor_approved" ||
		!narrativeAssetID.MatchString(p.AssetID) || len(p.Cues) == 0 || len(p.Cues) > 6 {
		return "", nil, false
	}
	r := p.Cues[0]
	if r.Cue != report.Cue || r.Cue < 0 || r.Cue >= len(t.Cues) || r.Quote != t.Cues[r.Cue].Text || r.State != "report_anchor" ||
		(report.AssetID != "" && report.AssetID != p.AssetID) {
		return "", nil, false
	}
	item := narrativeTargetAsset{}
	for _, a := range t.Assets {
		if a.ID == p.AssetID && a.Cue == report.Cue && a.Usage == "approved-target-asset" && a.Active != nil {
			item = a
			break
		}
	}
	base := report
	base.ThroughCue = nil
	a, e := narrativeWindow(t, base)
	if e != nil || item.ID == "" || !narrativeAssetCovers(item, a.Start, a.End) {
		return "", nil, false
	}
	assetID = item.ID
	b, e := narrativeWindow(t, pivot)
	if e != nil || pivot.PriorCue == nil || *pivot.PriorCue != report.Cue || pivot.Cue-report.Cue+1 != len(p.Cues) ||
		pivot.Cue <= report.Cue || b.Start < a.End || b.End-a.Start > narrativeRecallFrames ||
		!narrativeAssetCovers(item, a.Start, b.End) || (pivot.AssetID != "" && pivot.AssetID != assetID) {
		return assetID, nil, false
	}
	gap := int64(6)
	if t.Presentation != nil && t.Presentation.Schema == narrativePresentationSchema {
		// An editor-approved sequence can bridge the same existing short
		// pause budget that narrativeWindow already enforces.
		gap = narrativePresentationGap
	}
	for i, q := range p.Cues[1:] {
		want := report.Cue + i + 1
		state := "same_subject_context"
		if want == pivot.Cue {
			state = "same_subject_pivot"
		}
		if q.Cue != want || q.Quote != t.Cues[want].Text || q.State != state ||
			t.Cues[want].StartFrame-t.Cues[want-1].EndFrame > gap {
			return assetID, nil, false
		}
	}
	last := pivot.Cue - 1
	// The last approved backdrop ends at the actual pivot; a large pause
	// between the pivot cue and the cited first word is not speaker coverage.
	if b.Start-t.Cues[last].EndFrame > 6 {
		return assetID, nil, false
	}
	return assetID, &last, true
}
