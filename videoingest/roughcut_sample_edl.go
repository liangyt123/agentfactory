package videoingest

import (
	"errors"
	"sort"
)

const samplesPerFrame int64 = 1600
const samplesPerMS int64 = 48

// The reviewed source ledger determines audio boundaries, not rounded video
// frames. Align picture to the nearest frame and pad each retained span by
// less than one frame. Independent actual-output ASR remains mandatory.
func buildSampleRoughCutEDL(plan RoughCutPlan, ids []string) (RoughCutEDL, error) {
	out := RoughCutEDL{FPS: roughCutFPS, SourceFrames: frameCeil(plan.Source.DurationMS), Delete: []FrameRange{}, Keep: []TimelineSpan{}, DeletedWords: []int{}}
	if plan.SchemaVersion != roughCutSchema || plan.SourceReview == nil || plan.SourceReview.Validate() != nil || !plan.Policy.RepairRetakeBoundaries || plan.Source.DurationMS <= 0 || plan.Source.DurationMS > roughCutMaxDuration || len(ids) > 128 || len(plan.Tokens) == 0 {
		return out, errors.New("sample cuts require reviewed source")
	}
	limit := out.SourceFrames * samplesPerFrame
	var prev int64
	for i, t := range plan.Tokens {
		if t.Index != i || t.StartMS < prev || t.EndMS <= t.StartMS || t.EndMS > plan.Source.DurationMS {
			return out, errors.New("invalid word ledger")
		}
		prev = t.EndMS
	}
	byID := map[string]CutCandidate{}
	for _, c := range plan.Candidates {
		if _, ok := byID[c.ID]; ok || c.ID == "" {
			return out, errors.New("duplicate candidate")
		}
		byID[c.ID] = c
	}
	seen, deleted := map[string]bool{}, map[int]bool{}
	var cuts []SampleRange
	for _, id := range ids {
		c, ok := byID[id]
		if !ok || seen[id] || c.Range.StartMS < 0 || c.Range.EndMS <= c.Range.StartMS || c.Range.EndMS > plan.Source.DurationMS {
			return out, errors.New("invalid sample cut")
		}
		seen[id] = true
		a, b := c.Range.StartMS*samplesPerMS, c.Range.EndMS*samplesPerMS
		switch c.Kind {
		case "pause":
			a, b = frameCeil(c.Range.StartMS)*samplesPerFrame, frameFloor(c.Range.EndMS)*samplesPerFrame
		case "retake", "semantic_retake", "filler", "fragment":
			if len(c.Tokens) == 0 {
				return out, errors.New("missing deletion words")
			}
			for _, i := range c.Tokens {
				if i < 0 || i >= len(plan.Tokens) {
					return out, errors.New("invalid deletion word")
				}
				deleted[i] = true
			}
		default:
			return out, errors.New("unknown sample cut kind")
		}
		if a >= b || b > limit {
			return out, errors.New("empty sample cut")
		}
		cuts = append(cuts, SampleRange{a, b})
	}
	for _, id := range ids {
		c := byID[id]
		if c.Kind == "retake" || c.Kind == "semantic_retake" {
			if len(c.Compare) == 0 {
				return out, errors.New("missing surviving comparison")
			}
			for _, i := range c.Compare {
				if i < 0 || i >= len(plan.Tokens) || deleted[i] {
					return out, errors.New("retake comparison also selected for deletion")
				}
			}
		}
	}
	sort.Slice(cuts, func(i, j int) bool { return cuts[i].Start < cuts[j].Start })
	for _, r := range cuts {
		if n := len(out.DeleteAudio); n > 0 && r.Start <= out.DeleteAudio[n-1].End {
			out.DeleteAudio[n-1].End = max(out.DeleteAudio[n-1].End, r.End)
		} else {
			out.DeleteAudio = append(out.DeleteAudio, r)
		}
	}
	j := 0
	for i, t := range plan.Tokens {
		a, b := t.StartMS*samplesPerMS, t.EndMS*samplesPerMS
		for j < len(out.DeleteAudio) && out.DeleteAudio[j].End <= a {
			j++
		}
		touch := j < len(out.DeleteAudio) && out.DeleteAudio[j].Start < b
		if deleted[i] {
			if !touch || out.DeleteAudio[j].Start > a || out.DeleteAudio[j].End < b {
				return out, errors.New("partially deleted word at sample clock")
			}
			out.DeletedWords = append(out.DeletedWords, i)
		} else if touch {
			return out, errors.New("sample cut would clip retained word")
		}
	}
	if len(out.DeletedWords) == len(plan.Tokens) {
		return out, errors.New("cannot delete all speech")
	}
	var cursor, videoCursor, removed int64
	add := func(a, b int64) error {
		if a >= b {
			return nil
		}
		n := (b - a + samplesPerFrame - 1) / samplesPerFrame
		start := min((a+samplesPerFrame/2)/samplesPerFrame, out.SourceFrames-n)
		delta := start*samplesPerFrame - a
		if start < videoCursor || start < 0 || start+n > out.SourceFrames || delta <= -samplesPerFrame || delta >= samplesPerFrame {
			return errors.New("cannot align distinct source picture spans")
		}
		if start > videoCursor {
			out.Delete = append(out.Delete, FrameRange{videoCursor, start})
		}
		out.Keep = append(out.Keep, TimelineSpan{Source: FrameRange{start, start + n}, Output: FrameRange{out.OutputFrames, out.OutputFrames + n}, AudioSource: &SampleRange{a, b}})
		out.OutputFrames += n
		videoCursor = start + n
		return nil
	}
	for _, r := range out.DeleteAudio {
		if err := add(cursor, r.Start); err != nil {
			return out, err
		}
		removed += r.End - r.Start
		cursor = r.End
	}
	if err := add(cursor, limit); err != nil {
		return out, err
	}
	if videoCursor < out.SourceFrames {
		out.Delete = append(out.Delete, FrameRange{videoCursor, out.SourceFrames})
	}
	if out.OutputFrames < roughCutFPS || out.OutputFrames*4 < out.SourceFrames*3 || removed*4 > limit || out.OutputFrames > out.SourceFrames {
		return out, errors.New("sample cuts exceed duration budget")
	}
	return out, nil
}

// MapSourceRange maps retained text on the actual audio clock.
func (s TimelineSpan) MapSourceRange(start, end int64) (int64, int64, bool) {
	if end <= start {
		return 0, 0, false
	}
	if s.AudioSource == nil {
		if frameFloor(start) < s.Source.Start || frameCeil(end) > s.Source.End {
			return 0, 0, false
		}
		shift := frameMS(s.Output.Start) - frameMS(s.Source.Start)
		return start + shift, end + shift, true
	}
	a, b := s.AudioSource.Start, s.AudioSource.End
	x, y := start*samplesPerMS, end*samplesPerMS
	if x < a || y > b {
		return 0, 0, false
	}
	shift := s.Output.Start*samplesPerFrame - a
	return (x + shift + samplesPerMS/2) / samplesPerMS, (y + shift + samplesPerMS/2) / samplesPerMS, true
}
