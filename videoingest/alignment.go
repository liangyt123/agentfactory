package videoingest

import (
	"errors"
	"math"
	"sort"
	"strings"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

// Reference anchors must be collected independently of ASR, e.g. manually
// from the original audio waveform. The checker measures timing, not who
// actually authored the references or whether the transcription is complete.
type AlignmentAnchor struct {
	Segment int    `json:"segment"`
	Word    int    `json:"word"`
	Text    string `json:"text"`
	StartMS int64  `json:"start_ms"`
	EndMS   int64  `json:"end_ms"`
}

type AlignmentReference struct {
	SourceSHA256 string            `json:"source_sha256"`
	Reviewer     string            `json:"reviewer"`
	Method       string            `json:"method"`
	Anchors      []AlignmentAnchor `json:"anchors"`
}

type AlignmentReview struct {
	SchemaVersion string       `json:"schema_version"`
	Scope         string       `json:"scope"`
	Reference     artifact.Ref `json:"reference"`
	Timeline      artifact.Ref `json:"timeline"`
	SourceSHA256  string       `json:"source_sha256"`
	Status        string       `json:"status"`
	Anchors       int          `json:"anchors"`
	ToleranceMS   int64        `json:"tolerance_ms"`
	MaxErrorMS    int64        `json:"max_error_ms"`
	MedianErrorMS int64        `json:"median_error_ms"`
	Failed        []int        `json:"failed_anchor_indices"`
}

func ReviewAlignment(source Source, s Speech, ref AlignmentReference, tolerance int64) (AlignmentReview, error) {
	out := AlignmentReview{SchemaVersion: "agentfactory.video-alignment-review/v1", Scope: "supplied_independent_word_anchors_only",
		SourceSHA256: source.SHA256, Status: "anchor_mismatch", ToleranceMS: tolerance, Failed: []int{}}
	if err := ValidateSpeech(s, source); err != nil {
		return out, err
	}
	if ref.SourceSHA256 != source.SHA256 || strings.TrimSpace(ref.Reviewer) == "" || strings.TrimSpace(ref.Method) == "" ||
		len(ref.Reviewer) > 128 || len(ref.Method) > 512 || len(ref.Anchors) < 3 || len(ref.Anchors) > 1024 ||
		tolerance < 20 || tolerance > 500 {
		return out, errors.New("invalid independent alignment reference or tolerance")
	}
	seen := map[[2]int]bool{}
	var deviations []int64
	for i, a := range ref.Anchors {
		key := [2]int{a.Segment, a.Word}
		if seen[key] || a.Segment < 0 || a.Segment >= len(s.Segments) ||
			a.Word < 0 || a.Word >= len(s.Segments[a.Segment].Words) ||
			a.StartMS < 0 || a.EndMS <= a.StartMS || a.EndMS > source.DurationMS || strings.TrimSpace(a.Text) == "" {
			return out, errors.New("invalid or duplicate anchor")
		}
		seen[key] = true
		w := s.Segments[a.Segment].Words[a.Word]
		start := int64(math.Round(w.Start * 1000))
		end := int64(math.Round(w.End * 1000))
		abs := func(v int64) int64 {
			if v < 0 {
				return -v
			}
			return v
		}
		delta := max(abs(start-a.StartMS), abs(end-a.EndMS))
		deviations = append(deviations, delta)
		if strings.TrimSpace(w.Text) != strings.TrimSpace(a.Text) || delta > tolerance {
			out.Failed = append(out.Failed, i)
		}
	}
	sort.Slice(deviations, func(i, j int) bool { return deviations[i] < deviations[j] })
	out.Anchors = len(deviations)
	out.MaxErrorMS = deviations[len(deviations)-1]
	out.MedianErrorMS = deviations[len(deviations)/2]
	if len(out.Failed) == 0 {
		out.Status = "supplied_anchors_within_tolerance"
	}
	return out, nil
}
