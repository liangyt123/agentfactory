package videoingest

import (
	"encoding/binary"
	"math"
	"strings"
)

// Bounded rune edit distance. It compares lexical hypotheses, not semantics.
func editDistance(a, b []rune) int {
	prev := make([]int, len(b)+1)
	next := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i, x := range a {
		next[0] = i + 1
		for j, y := range b {
			cost := 0
			if x != y {
				cost = 1
			}
			next[j+1] = min(prev[j+1]+1, next[j]+1, prev[j]+cost)
		}
		prev, next = next, prev
	}
	return prev[len(b)]
}

func retakeSimilarity(a, b []rune) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	if len(b) >= len(a) && string(a) == string(b[:len(a)]) {
		return 1
	}
	if len(b)*2 < len(a) || len(a)*2 < len(b) {
		return 0
	}
	return 1 - float64(editDistance(a, b))/float64(max(len(a), len(b)))
}

func suspectFragment(s string) string {
	switch s {
	case "嗯", "呃", "额", "啊", "唔", "嗯嗯", "呃呃", "那个那个", "就是就是", "um", "uh", "erm":
		return "filler"
	}
	// Only repeated filler strings, not ordinary conjunctions or short
	// statements. Incomplete semantic clauses need model/human review.
	for _, prefix := range []string{"嗯", "呃", "那个", "就是"} {
		if len(s) > len(prefix) && strings.Trim(strings.ReplaceAll(s, prefix, ""), " ") == "" {
			return "fragment"
		}
	}
	return ""
}

func pcmRMS(pcm []byte, ms int64) float64 {
	start := ms * 32
	if start < 0 || start+320 > int64(len(pcm)) {
		return math.Inf(1)
	}
	var sum float64
	for i := start; i < start+320; i += 2 {
		x := float64(int16(binary.LittleEndian.Uint16(pcm[i:i+2]))) / 32768
		sum += x * x
	}
	return math.Sqrt(sum / 160)
}

// Move only inward, within already-approved quiet candidate bounds.
// Retake/filler boundaries are left to the whole-token frame safety check.
// A measurable 6dB improvement is required to avoid arbitrary movement.
func refineQuietCandidates(pcm []byte, candidates []CutCandidate, tokens []CutToken, p RoughCutPolicy) {
	for i := range candidates {
		c := &candidates[i]
		if c.Kind != "pause" {
			continue
		}
		a, b := c.Range.StartMS, c.Range.EndMS
		bestA, bestB := a, b
		left, right := pcmRMS(pcm, a), pcmRMS(pcm, b-10)
		for delta := int64(10); delta <= 120 && b-a-delta >= 100; delta += 10 {
			if rms := pcmRMS(pcm, a+delta); rms < left*0.5 {
				bestA, left = a+delta, rms
			}
			if rms := pcmRMS(pcm, b-delta-10); rms < right*0.5 {
				bestB, right = b-delta, rms
			}
		}
		if bestB-bestA < 100 {
			continue
		}
		safe := true
		for _, t := range tokens {
			if overlap(CutRange{bestA, bestB}, CutRange{max(0, t.StartMS-p.GuardMS), t.EndMS + p.GuardMS}) {
				safe = false
				break
			}
		}
		if safe {
			c.Range = CutRange{bestA, bestB}
		}
	}
}
