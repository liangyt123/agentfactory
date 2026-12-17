package main

import "errors"

const narrativeMinShot int64 = 6

func narrativeSpeaker(s narrativeShot) bool {
	return s.Composition == "speaker" || s.Composition == "full_speaker"
}
func narrativeFallback(a, b int64) narrativeShot {
	return narrativeShot{Start: a, End: b, Role: "fallback", Composition: "speaker", Cue: -1, First: -1, Last: -1}
}

// Fallback may cover a little extra ground; an editorial reveal must never
// move earlier, stretch past its proof, or survive as a tiny flash. Pieces
// completely clipped by another role are converted to presentation, not facts.
func normalizeNarrativeCoverage(p *narrativePlan, frames int64) error {
	xs := p.Shots
	covered := int64(0)
	for _, s := range xs {
		if s.Start != covered || s.End <= s.Start || s.End > frames {
			return errors.New("narrative_clock_invalid: generated timeline has a gap or overlap")
		}
		covered = s.End
	}
	if covered != frames {
		return errors.New("narrative_clock_invalid: generated timeline is incomplete")
	}
	short := []narrativeSkip{}
	for i := 0; i < len(xs); {
		s := xs[i]
		if s.End-s.Start >= narrativeMinShot {
			i++
			continue
		}
		if s.Role != "fallback" {
			short = append(short, narrativeSkip{s.Role, "shot_below_minimum_after_clipping"})
		}
		if i > 0 && narrativeSpeaker(xs[i-1]) {
			xs[i-1].End = s.End
			xs = append(xs[:i], xs[i+1:]...)
		} else if i+1 < len(xs) && xs[i+1].Role == "fallback" {
			xs[i+1].Start = s.Start
			xs = append(xs[:i], xs[i+1:]...)
		} else if i > 0 {
			short = append(short, narrativeSkip{xs[i-1].Role, "speaker_safe_cut_after_short_clip"})
			xs[i-1] = narrativeFallback(xs[i-1].Start, s.End)
			xs = append(xs[:i], xs[i+1:]...)
			i--
		} else if len(xs) > 1 {
			if xs[1].Role != "fallback" {
				short = append(short, narrativeSkip{xs[1].Role, "speaker_safe_cut_after_short_clip"})
			}
			xs[1] = narrativeFallback(s.Start, xs[1].End)
			xs = xs[1:]
		} else {
			return errors.New("narrative_clock_invalid: cannot cover a short target")
		}
	}
	out := make([]narrativeShot, 0, len(xs))
	for _, s := range xs {
		if len(out) > 0 && s.Role == "fallback" && out[len(out)-1].Role == "fallback" {
			out[len(out)-1].End = s.End
			continue
		}
		if s.Role == "reframe" {
			// A live handoff needs adjacency. A recall after speaker-only
			// coverage is a fresh cut, never an interpolation across that gap.
			adjacent := len(out) > 0 && sameNarrativeSubject(out[len(out)-1], s)
			recalled := !adjacent && s.subjectRecall && len(out) >= 2 &&
				out[len(out)-1].Role == "fallback" && sameNarrativeSubject(out[len(out)-2], s)
			if recalled {
				s.Handoff, s.HandoffFrames = "same_subject_recall_cut", 0
			} else if !adjacent {
				short = append(short, narrativeSkip{s.Role, "no_adjacent_bound_subject_after_clipping"})
				s = narrativeFallback(s.Start, s.End)
				if len(out) > 0 && out[len(out)-1].Role == "fallback" {
					out[len(out)-1].End = s.End
					continue
				}
			} else if s.HandoffFrames > 0 && s.End-s.Start < int64(s.HandoffFrames)+narrativeMinShot {
				s.Handoff, s.HandoffFrames = "same_subject_cut", 0
			}
		}
		out = append(out, s)
	}
	p.Shots = out
	p.Skipped = append(p.Skipped, short...)
	return nil
}

func sameNarrativeSubject(report, pivot narrativeShot) bool {
	return report.Role == "reported_claim" && report.AssetID != "" &&
		report.AssetID == pivot.AssetID && report.AssetSHA256 != "" && report.AssetSHA256 == pivot.AssetSHA256
}
