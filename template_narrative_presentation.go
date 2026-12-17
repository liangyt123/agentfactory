package main

const narrativePresentationSchema = "agentfactory.approved-opening-presentation/v1"
const narrativePresentationGap int64 = 18

type narrativePresentationCue struct {
	Cue   int    `json:"cue_id"`
	Quote string `json:"quote"`
}
type narrativePresentationRequest struct {
	Schema     string                   `json:"schema"`
	Intro      narrativePresentationCue `json:"intro"`
	Foreground narrativePresentationCue `json:"foreground"`
	Pivot      narrativePresentationCue `json:"pivot"`
	Release    narrativePresentationCue `json:"release"`
}
type narrativePresentationEvent struct {
	Frame           int64  `json:"frame"`
	Cue             int    `json:"cue_id"`
	Action          string `json:"action"`
	BackgroundAsset string `json:"background_asset_id,omitempty"`
	BackgroundSHA   string `json:"background_asset_sha256,omitempty"`
}
type narrativePresentationPlan struct {
	Schema string                       `json:"schema"`
	Status string                       `json:"status"`
	Reason string                       `json:"reason,omitempty"`
	Events []narrativePresentationEvent `json:"events"`
}

// Events describe picture roles, not physical rendering effects. The neutral
// entry may lead the attributed words, never the attribution cue itself. The
// foreground change is not permission to expose the upcoming conclusion.
func bindNarrativePresentation(t narrativeTarget, roles map[string]narrativeAnnotation, guardedPivot bool, p narrativePlan) *narrativePresentationPlan {
	spec := t.Presentation
	if spec == nil {
		return nil
	}
	out := &narrativePresentationPlan{Schema: "agentfactory.opening-presentation-plan/v1", Status: "presenter_only", Events: []narrativePresentationEvent{}}
	if spec.Schema != narrativePresentationSchema || !guardedPivot || t.SubjectContinuity == nil {
		out.Reason = "subject_or_presentation_not_approved"
		return out
	}
	report, pivot := roles["reported_claim"], roles["reframe"]
	// The report and pivot must actually have survived full plan compilation,
	// including local CAS presence, clock checks, and normalized coverage.
	var reportShot, pivotShot narrativeShot
	for _, s := range p.Shots {
		switch s.Role {
		case "reported_claim":
			reportShot = s
		case "reframe":
			pivotShot = s
		}
	}
	if !sameNarrativeSubject(reportShot, pivotShot) || reportShot.End != pivotShot.Start {
		out.Reason = "same_asset_not_compiled"
		return out
	}
	ordered := []narrativePresentationCue{spec.Intro, spec.Foreground, spec.Pivot, spec.Release}
	frames := [4]int64{}
	for i, a := range ordered {
		if a.Cue < 0 || a.Cue >= len(t.Cues) || a.Quote != t.Cues[a.Cue].Text || (i > 0 && a.Cue <= ordered[i-1].Cue) {
			out.Reason = "unbound_or_unordered_presentation_cue"
			return out
		}
		f, _, ok := autoWordIDs(t, a.Cue, a.Quote)
		if !ok {
			out.Reason = "unbound_presentation_clock"
			return out
		}
		frames[i] = t.Words[f].At
		if i > 0 && frames[i]-frames[i-1] < narrativeMinShot {
			out.Reason = "presentation_window_too_short"
			return out
		}
	}
	if spec.Intro.Cue != report.Cue-1 || frames[0] >= reportShot.Start ||
		reportShot.Start-t.Cues[spec.Intro.Cue].EndFrame > narrativePresentationGap ||
		spec.Foreground.Cue <= report.Cue || spec.Foreground.Cue >= pivot.Cue ||
		spec.Pivot.Cue != pivot.Cue || frames[2] != pivotShot.Start ||
		spec.Release.Cue != pivot.Cue+1 || frames[3] < pivotShot.End ||
		frames[3]-pivotShot.End > narrativePresentationGap || frames[3]-frames[0] > narrativeRecallFrames {
		out.Reason = "presentation_does_not_match_supported_discourse"
		return out
	}
	active := false
	for _, a := range t.Assets {
		if a.ID == reportShot.AssetID && a.Evidence.SHA256 == reportShot.AssetSHA256 && a.Active != nil &&
			(a.Evidence.MediaType == "image/jpeg" || a.Evidence.MediaType == "image/png") &&
			narrativeAssetCovers(a, frames[0], frames[3]) {
			active = true
			break
		}
	}
	if !active {
		out.Reason = "asset_not_approved_for_full_presentation"
		return out
	}
	out.Status = "identified"
	actions := []string{"establish_neutral_subject", "bring_presenter_forward_same_subject", "spoken_pivot_keep_composition", "release_to_full_presenter"}
	for i, action := range actions {
		e := narrativePresentationEvent{Frame: frames[i], Cue: ordered[i].Cue, Action: action}
		if i < 3 {
			e.BackgroundAsset, e.BackgroundSHA = reportShot.AssetID, reportShot.AssetSHA256
		}
		out.Events = append(out.Events, e)
	}
	return out
}
