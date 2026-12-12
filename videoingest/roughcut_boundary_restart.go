package videoingest

import (
	"errors"
	"fmt"
	"unicode"
)

// Recall short incomplete suffixes and corrected word order across ASR
// boundaries. Whole-segment comparisons miss a restarted tail of a sentence.
// All emitted spans are hypotheses, never automatic deletion approvals.
func recallBoundaryRestarts(tokens []CutToken, existing []CutCandidate) ([]CutCandidate, error) {
	out := append([]CutCandidate{}, existing...)
	covered := map[[2]int]bool{}
	for _, c := range out {
		if len(c.Tokens) != 0 {
			covered[[2]int{c.Tokens[0], c.Tokens[len(c.Tokens)-1]}] = true
		}
	}
	for boundary := 1; boundary < len(tokens); boundary++ {
		left, right := tokens[boundary-1], tokens[boundary]
		if left.Segment == right.Segment {
			continue
		}
		gap := right.StartMS - left.EndMS
		if gap < 0 || gap > 3000 {
			continue
		}
		type match struct {
			first, last int
			score       float64
		}
		var best match
		for a := boundary - 1; a >= max(0, boundary-16); a-- {
			if tokens[a].Segment != left.Segment || left.EndMS-tokens[a].StartMS > 10000 {
				break
			}
			if covered[[2]int{a, boundary - 1}] {
				continue
			}
			var earlier string
			for k := a; k < boundary; k++ {
				earlier += normalizedSpeech(tokens[k].Text)
			}
			ar := []rune(earlier)
			if len(ar) == 0 || len(ar) > 48 {
				continue
			}
			var later string
			for b := boundary; b < min(len(tokens), boundary+16); b++ {
				if tokens[b].EndMS-right.StartMS > 10000 {
					break
				}
				later += normalizedSpeech(tokens[b].Text)
				br := []rune(later)
				if len(br) > 48 {
					break
				}
				score := adjacentRetakeScore(ar, br)
				// A short interrupted token at a real segment break is a
				// review-worthy hypothesis even below lexical length limits.
				// Do not treat repeated numbers as partial-word evidence.
				if len(ar) < 4 && len(ar) > 0 && gap >= 600 && len(br) >= len(ar) {
					same := true
					for k, r := range ar {
						if unicode.IsDigit(r) || r != br[k] {
							same = false
							break
						}
					}
					if same {
						score = 0.7
					}
				}
				// Prefer a complete corrected suffix over a one-token
				// fragment where both explain the same interruption.
				score *= float64(len(ar))
				if score > best.score {
					best = match{first: a, last: b, score: score}
				}
			}
		}
		if best.score == 0 {
			continue
		}
		if len(out) >= 512 {
			return nil, errors.New("boundary restart recall exceeds review budget")
		}
		c := CutCandidate{
			ID: fmt.Sprintf("cut-%04d", len(out)+1), Kind: "retake",
			Range:  CutRange{StartMS: tokens[best.first].StartMS, EndMS: left.EndMS},
			Reason: "Interrupted suffix or corrected word order across an ASR boundary; semantic and acoustic review required.",
		}
		for k := best.first; k < boundary; k++ {
			c.Tokens = append(c.Tokens, k)
		}
		for k := boundary; k <= best.last; k++ {
			c.Compare = append(c.Compare, k)
		}
		out = append(out, c)
		covered[[2]int{best.first, boundary - 1}] = true
	}
	return out, nil
}
