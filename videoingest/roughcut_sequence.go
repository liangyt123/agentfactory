package videoingest

import (
	"errors"
	"fmt"
	"strings"
)

// Recall adjacent multi-segment retakes and local word-order repairs. These
// are hypotheses for semantic review, never authorization to remove speech.
func recallAdjacentRetakes(tokens []CutToken, existing []CutCandidate) ([]CutCandidate, error) {
	type span struct {
		first, last int
		text        []rune
	}
	var segments []span
	for i := 0; i < len(tokens); {
		j := i + 1
		var text strings.Builder
		text.WriteString(tokens[i].Text)
		for j < len(tokens) && tokens[j].Segment == tokens[i].Segment {
			text.WriteString(tokens[j].Text)
			j++
		}
		segments = append(segments, span{i, j - 1, []rune(normalizedSpeech(text.String()))})
		i = j
	}
	// Only windows of up to three consecutive ASR segments and 18 seconds.
	group := func(i, n int) (span, bool) {
		if n < 1 || i+n > len(segments) {
			return span{}, false
		}
		a, b := segments[i].first, segments[i+n-1].last
		if tokens[b].EndMS-tokens[a].StartMS > 18000 {
			return span{}, false
		}
		var text []rune
		for k := i; k < i+n; k++ {
			if k > i && tokens[segments[k].first].StartMS-tokens[segments[k-1].last].EndMS > 3000 {
				return span{}, false
			}
			text = append(text, segments[k].text...)
			if len(text) > 100 {
				return span{}, false
			}
		}
		return span{a, b, text}, len(text) >= 5
	}
	covered := map[[2]int]bool{}
	for _, c := range existing {
		if (c.Kind == "retake" || c.Kind == "semantic_retake") && len(c.Tokens) > 0 {
			covered[[2]int{c.Tokens[0], c.Tokens[len(c.Tokens)-1]}] = true
		}
	}
	out := append([]CutCandidate(nil), existing...)
	for i := range segments {
		for n := 1; n <= 3; n++ {
			a, ok := group(i, n)
			if !ok || covered[[2]int{a.first, a.last}] {
				continue
			}
			bestScore := 0.0
			var best span
			// The next take must immediately follow the earlier span. This
			// intentionally avoids searching the entire narrative for repeats.
			for m := 1; m <= 3; m++ {
				b, ok := group(i+n, m)
				if !ok || tokens[b.first].StartMS-tokens[a.last].EndMS > 3000 {
					continue
				}
				score := adjacentRetakeScore(a.text, b.text)
				if score > bestScore {
					best, bestScore = b, score
				}
			}
			if bestScore == 0 {
				continue
			}
			if len(out) >= 512 {
				return nil, errors.New("adjacent retake recall exceeds review budget")
			}
			c := CutCandidate{ID: fmt.Sprintf("cut-%04d", len(out)+1), Kind: "retake",
				Range:  CutRange{tokens[a.first].StartMS, tokens[a.last].EndMS},
				Reason: fmt.Sprintf("Adjacent sequence or word-order similarity %.2f; semantic review required.", bestScore)}
			for k := a.first; k <= a.last; k++ {
				c.Tokens = append(c.Tokens, k)
			}
			for k := best.first; k <= best.last; k++ {
				c.Compare = append(c.Compare, k)
			}
			out = append(out, c)
			covered[[2]int{a.first, a.last}] = true
		}
	}
	out, err := recallTokenRetakes(tokens, out)
	if err != nil {
		return nil, err
	}
	return recallBoundaryRestarts(tokens, out)
}

func adjacentRetakeScore(a, b []rune) float64 {
	if len(a) < 5 || len(b) < 5 || len(a)*4 < len(b)*3 || len(b)*4 < len(a)*3 {
		return 0
	}
	lex := retakeSimilarity(a, b)
	if lex >= .78 {
		return lex
	}
	// Order-insensitive recall catches corrections such as "而是显示屏高端的"
	// versus "而是高端显示屏". The semantic reviewer must reject changed facts.
	counts := map[rune]int{}
	for _, x := range a {
		counts[x]++
	}
	common := 0
	for _, x := range b {
		if counts[x] > 0 {
			counts[x]--
			common++
		}
	}
	bag := float64(2*common) / float64(len(a)+len(b))
	if bag >= .82 {
		return bag
	}
	prefix := 0
	for prefix < min(len(a), len(b)) && a[prefix] == b[prefix] {
		prefix++
	}
	if prefix >= 4 && lex >= .70 {
		return lex
	}
	return 0
}
