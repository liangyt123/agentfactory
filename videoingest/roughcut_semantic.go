package videoingest

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const SemanticSchema = "agentfactory.roughcut-semantic/v1"

type SemanticUtterance struct {
	First int    `json:"first_token"`
	Last  int    `json:"last_token"`
	Text  string `json:"text"`
}

type SemanticEvidence struct {
	SchemaVersion string              `json:"schema_version"`
	Base          artifact.Ref        `json:"base_plan"`
	Provider      string              `json:"provider"`
	Model         string              `json:"model"`
	ModelDigest   string              `json:"model_digest"`
	Threshold     float64             `json:"threshold"`
	Utterances    []SemanticUtterance `json:"utterances"`
	Vectors       [][]float32         `json:"vectors"`
}

// Bound the exact source text sent for embedding. Preserve punctuation,
// numbers, negation and the original word intervals.
func SemanticUtterances(tokens []CutToken) ([]SemanticUtterance, error) {
	out := []SemanticUtterance{}
	if len(tokens) == 0 || len(tokens) > 60000 {
		return nil, errors.New("invalid semantic token ledger")
	}
	for i := 0; i < len(tokens); {
		j := i
		var b strings.Builder
		for j < len(tokens) && tokens[j].Segment == tokens[i].Segment {
			t := tokens[j]
			if t.Index != j || t.EndMS <= t.StartMS || t.StartMS < 0 ||
				(j > 0 && t.StartMS < tokens[j-1].EndMS) {
				return nil, errors.New("invalid semantic token interval")
			}
			b.WriteString(t.Text)
			j++
		}
		text := strings.TrimSpace(b.String())
		n := utf8.RuneCountInString(normalizedSpeech(text))
		if n >= 4 && n <= 120 && len(text) <= 2048 &&
			tokens[j-1].EndMS-tokens[i].StartMS >= int64(n)*60 {
			out = append(out, SemanticUtterance{First: i, Last: j - 1, Text: text})
		}
		if len(out) > 512 {
			return nil, errors.New("semantic utterance budget exceeded; split the source")
		}
		i = j
	}
	return out, nil
}

func validSemanticDigest(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9') && !(c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func cosineVectors(vectors [][]float32) ([][]float64, error) {
	if len(vectors) == 0 {
		return nil, errors.New("empty embedding response")
	}
	d := len(vectors[0])
	if d < 2 || d > 2048 || len(vectors) > 512 {
		return nil, errors.New("embedding dimension or count exceeds bounds")
	}
	out := make([][]float64, len(vectors))
	for i, v := range vectors {
		if len(v) != d {
			return nil, errors.New("embedding dimension mismatch")
		}
		row := make([]float64, d)
		var sum float64
		for j, f := range v {
			x := float64(f)
			if !finite(x) {
				return nil, errors.New("nonfinite embedding")
			}
			row[j] = x
			sum += x * x
		}
		if sum <= 1e-20 || !finite(sum) {
			return nil, errors.New("zero or invalid embedding norm")
		}
		norm := math.Sqrt(sum)
		for j := range row {
			row[j] /= norm
		}
		out[i] = row
	}
	return out, nil
}

// Reproduce candidate decisions from immutable embeddings, never by
// calling the model a second time. Lexical retakes retain priority; a
// semantic candidate uses a distinct kind excluded from existing auto-cut
// policies and requires explicit human approval.
func ApplySemanticEvidence(base RoughCutPlan, evidence SemanticEvidence, ref artifact.Ref) (RoughCutPlan, error) {
	if base.Semantic != nil || base.SchemaVersion != roughCutSchema || ref.Validate() != nil ||
		evidence.Base.Validate() != nil || evidence.SchemaVersion != SemanticSchema ||
		evidence.Provider != "ollama-local" || strings.TrimSpace(evidence.Model) == "" ||
		len(evidence.Model) > 128 || !validSemanticDigest(evidence.ModelDigest) ||
		!finite(evidence.Threshold) || evidence.Threshold < 0.75 || evidence.Threshold > 0.99 {
		return base, errors.New("invalid semantic evidence")
	}
	utterances, err := SemanticUtterances(base.Tokens)
	if err != nil {
		return base, err
	}
	if len(utterances) != len(evidence.Utterances) || len(utterances) != len(evidence.Vectors) || len(utterances) < 2 {
		return base, errors.New("embedding coverage does not match source utterances")
	}
	for i, u := range utterances {
		if u != evidence.Utterances[i] {
			return base, errors.New("embedding text differs from source tokens")
		}
	}
	vectors, err := cosineVectors(evidence.Vectors)
	if err != nil {
		return base, err
	}
	out := base
	out.Candidates = append([]CutCandidate{}, base.Candidates...)
	occupied := map[int]bool{}
	for _, c := range base.Candidates {
		for _, index := range c.Tokens {
			occupied[index] = true
		}
	}
	for i, a := range utterances {
		if occupied[a.First] {
			continue
		}
		best, bestScore := -1, 0.0
		for j := i + 1; j < min(i+9, len(utterances)); j++ {
			b := utterances[j]
			gap := base.Tokens[b.First].StartMS - base.Tokens[a.Last].EndMS
			if gap > 30000 {
				break
			}
			if gap < 0 {
				continue
			}
			var score float64
			for k, x := range vectors[i] {
				score += x * vectors[j][k]
			}
			score = min(1, max(-1, score))
			if score >= evidence.Threshold && score > bestScore {
				best, bestScore = j, score
			}
		}
		if best < 0 {
			continue
		}
		b := utterances[best]
		c := CutCandidate{ID: fmt.Sprintf("cut-%04d", len(out.Candidates)+1), Kind: "semantic_retake",
			Range:  CutRange{StartMS: base.Tokens[a.First].StartMS, EndMS: base.Tokens[a.Last].EndMS},
			Reason: fmt.Sprintf("Embedding cosine %.4f; possible paraphrased retake, not verified equivalent. Check facts, negation, numbers and intent.", bestScore)}
		for k := a.First; k <= a.Last; k++ {
			c.Tokens = append(c.Tokens, k)
		}
		for k := b.First; k <= b.Last; k++ {
			c.Compare = append(c.Compare, k)
		}
		out.Candidates = append(out.Candidates, c)
		if len(out.Candidates) > 512 {
			return base, errors.New("combined candidate review budget exceeded")
		}
	}
	out.Semantic = &ref
	out.Limitations = append(append([]string{}, base.Limitations...), "Embedding similarity is recall evidence only. Semantic candidates require human review and are excluded from existing automatic deletion policies.")
	return out, nil
}
