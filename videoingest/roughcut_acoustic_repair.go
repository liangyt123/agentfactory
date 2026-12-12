package videoingest

import (
	"encoding/binary"
	"math"
)

// Repair only an existing lexical retake that conflicts with a retained
// neighbor by one frame. The original transcript is never rewritten.
// The only permitted omission is a quiet fraction of an edge token's
// nominal frame enclosure. Never use quietness to authorize deleting text.
type retakeFrameBounds struct {
	nominal, core FrameRange
	left, right   int64
	first, last   int
}

func retakeRepairBounds(c CutCandidate, tokens []CutToken, sourceFrames int64) (retakeFrameBounds, bool) {
	var out retakeFrameBounds
	if c.Kind != "retake" || len(c.Tokens) < 1 || len(c.Compare) == 0 {
		return out, false
	}
	first, last := c.Tokens[0], c.Tokens[len(c.Tokens)-1]
	if first < 0 || last >= len(tokens) || last-first+1 != len(c.Tokens) {
		return out, false
	}
	for i, t := range c.Tokens {
		if t != first+i {
			return out, false
		}
	}
	for _, t := range c.Compare {
		if t < 0 || t >= len(tokens) || (t >= first && t <= last) {
			return out, false
		}
	}
	if c.Range.StartMS != tokens[first].StartMS || c.Range.EndMS != tokens[last].EndMS {
		return out, false
	}
	a, b := frameFloor(c.Range.StartMS), frameCeil(c.Range.EndMS)
	lo, hi := int64(0), sourceFrames
	if first > 0 {
		lo = frameCeil(tokens[first-1].EndMS)
	}
	if last+1 < len(tokens) {
		hi = frameFloor(tokens[last+1].StartMS)
	}
	x, y := max(a, lo), min(b, hi)
	if a < 0 || b > sourceFrames || x-a > 1 || b-y > 1 || (x == a && y == b) ||
		x >= y || x >= frameCeil(tokens[first].EndMS) || y <= frameFloor(tokens[last].StartMS) {
		return out, false
	}
	return retakeFrameBounds{nominal: FrameRange{a, b}, core: FrameRange{x, y},
		left: max(lo, a-9), right: min(hi, b+9), first: first, last: last}, true
}

// All twelve 10ms windows of the 120ms neighborhood must be quiet,
// including a peak bound. No acoustic claim is made outside that window.
func quietRetakeFrame(pcm []byte, frame int64) bool {
	center := (frame*16000 + 15) / 30
	start := center - 960
	if start < 0 || center+960 > int64(len(pcm)/2) || len(pcm)%2 != 0 {
		return false
	}
	rmsLimit := math.Pow(10, -45.0/20)
	peakLimit := math.Pow(10, -35.0/20)
	for j := int64(0); j < 12; j++ {
		var sum float64
		for i := start + j*160; i < start+(j+1)*160; i++ {
			x := float64(int16(binary.LittleEndian.Uint16(pcm[i*2:i*2+2]))) / 32768
			if math.Abs(x) > peakLimit {
				return false
			}
			sum += x * x
		}
		if math.Sqrt(sum/160) > rmsLimit {
			return false
		}
	}
	return true
}

// Verify precisely the portion of the deleted word which remains in a
// frame shared with retained speech. A full 120ms quiet neighborhood is
// not required if the omitted fraction itself is quiet. Retained speech
// is never cropped. The rendered splice still requires independent review.
func quietOmittedSamples(pcm []byte, start, end int64) bool {
	if start < 0 || end < start || end > int64(len(pcm)/2) || len(pcm)%2 != 0 {
		return false
	}
	rmsLimit := math.Pow(10, -45.0/20)
	peakLimit := math.Pow(10, -35.0/20)
	for a := start; a < end; a += 160 {
		b := min(a+160, end)
		var sum float64
		for i := a; i < b; i++ {
			x := float64(int16(binary.LittleEndian.Uint16(pcm[i*2:i*2+2]))) / 32768
			if math.Abs(x) > peakLimit {
				return false
			}
			sum += x * x
		}
		if math.Sqrt(sum/float64(b-a)) > rmsLimit {
			return false
		}
	}
	return true
}

func quietSharedFrameEdges(pcm []byte, c CutCandidate, b retakeFrameBounds) bool {
	// Floor/ceil cover every sample that intersects the omitted fraction.
	start := c.Range.StartMS * 16
	end := c.Range.EndMS * 16
	if b.core.Start > b.nominal.Start && !quietOmittedSamples(pcm, start, min(end, (b.core.Start*16000+29)/30)) {
		return false
	}
	if b.core.End < b.nominal.End && !quietOmittedSamples(pcm, max(start, b.core.End*16000/30), end) {
		return false
	}
	return true
}

func deriveRetakeRepair(pcm []byte, c CutCandidate, tokens []CutToken, frames int64) (FrameRange, bool) {
	b, ok := retakeRepairBounds(c, tokens, frames)
	if !ok {
		return FrameRange{}, false
	}
	start, end := b.core.Start, b.core.End
	for start >= b.left && !quietRetakeFrame(pcm, start) {
		start--
	}
	for end <= b.right && !quietRetakeFrame(pcm, end) {
		end++
	}
	if start < b.left || end > b.right || start >= end {
		if quietSharedFrameEdges(pcm, c, b) {
			return b.core, true
		}
		return FrameRange{}, false
	}
	return FrameRange{Start: start, End: end}, true
}

func validRetakeRepair(c CutCandidate, tokens []CutToken, frames int64) bool {
	b, ok := retakeRepairBounds(c, tokens, frames)
	if !ok || c.AcousticFrames == nil {
		return false
	}
	a := *c.AcousticFrames
	return a.Start >= b.left && a.Start <= b.core.Start &&
		a.End >= b.core.End && a.End <= b.right && a.Start < a.End
}

func refineRetakeRepairs(pcm []byte, cs []CutCandidate, tokens []CutToken, frames int64) {
	for i := range cs {
		if f, ok := deriveRetakeRepair(pcm, cs[i], tokens, frames); ok {
			cs[i].AcousticFrames = &f
		}
	}
}
