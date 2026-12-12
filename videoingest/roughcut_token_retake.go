package videoingest

import (
	"errors"
	"fmt"
	"unicode/utf8"
)

// Recall exact adjacent repeats at word-token boundaries, independent of ASR
// segmentation. A repeat inside a single indivisible token requires review;
// never invent character timestamps or authorize a deletion here.
func recallTokenRetakes(tokens []CutToken, existing []CutCandidate) ([]CutCandidate, error) {
	if len(tokens) > 60000 || len(existing) > 512 {
		return nil, errors.New("token retake review budget exceeded")
	}
	out := append([]CutCandidate{}, existing...)
	seen := map[[4]int]bool{}
	for _, c := range existing {
		if len(c.Tokens) > 0 && len(c.Compare) > 0 {
			seen[[4]int{c.Tokens[0], c.Tokens[len(c.Tokens)-1], c.Compare[0], c.Compare[len(c.Compare)-1]}] = true
		}
	}
	words := make([]string, len(tokens))
	for i, t := range tokens {
		words[i] = normalizedSpeech(t.Text)
	}
	for i := 0; i < len(tokens); i++ {
		var a string
		bestEnd, bestCompare := -1, -1
		for j := i; j < min(i+16, len(tokens)-1); j++ {
			if tokens[j].EndMS-tokens[i].StartMS > 10000 {
				break
			}
			a += words[j]
			n := utf8.RuneCountInString(a)
			if n > 48 {
				break
			}
			if n < 4 || tokens[j+1].StartMS-tokens[j].EndMS > 2000 {
				continue
			}
			var b string
			for k := j + 1; k < min(j+17, len(tokens)); k++ {
				if tokens[k].EndMS-tokens[j+1].StartMS > 10000 {
					break
				}
				b += words[k]
				if b == a {
					bestEnd, bestCompare = j, k
					break
				}
				if len(b) >= len(a) {
					break
				}
			}
		}
		if bestEnd < 0 {
			continue
		}
		key := [4]int{i, bestEnd, bestEnd + 1, bestCompare}
		if !seen[key] {
			if len(out) >= 512 {
				return nil, errors.New("token retake recall exceeds review budget")
			}
			c := CutCandidate{
				ID: fmt.Sprintf("cut-%04d", len(out)+1), Kind: "retake",
				Range:  CutRange{StartMS: tokens[i].StartMS, EndMS: tokens[bestEnd].EndMS},
				Reason: "Exact adjacent token repetition independent of ASR segment boundaries; semantic review required.",
			}
			for k := i; k <= bestEnd; k++ {
				c.Tokens = append(c.Tokens, k)
			}
			for k := bestEnd + 1; k <= bestCompare; k++ {
				c.Compare = append(c.Compare, k)
			}
			out = append(out, c)
			seen[key] = true
		}
		i = bestEnd
	}
	return out, nil
}
