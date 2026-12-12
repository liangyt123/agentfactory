package videoingest

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

// SourceRetakeProposal uses inclusive ORIGINAL word indices, not model
// timestamps or text substituted into the ASR. A later complete take must
// survive. Several abandoned attempts may be one contiguous deletion.
type SourceRetakeProposal struct {
	First        int    `json:"first"`
	Last         int    `json:"last"`
	CompareFirst int    `json:"compare_first"`
	CompareLast  int    `json:"compare_last"`
	Earlier      string `json:"earlier"`
	Later        string `json:"later"`
	Reason       string `json:"reason"`
}

func SourceReviewCandidates(base RoughCutPlan, proposals []SourceRetakeProposal) ([]CutCandidate, error) {
	if len(proposals) > 128 || len(base.Candidates)+len(proposals) > 512 {
		return nil, errors.New("source retake proposal budget exceeded")
	}
	out := []CutCandidate{}
	seen := map[[4]int]bool{}
	text := func(a, b int) string {
		var s strings.Builder
		for i := a; i <= b; i++ {
			s.WriteString(base.Tokens[i].Text)
		}
		return s.String()
	}
	for _, p := range proposals {
		if p.First < 0 || p.Last < p.First || p.CompareFirst <= p.Last ||
			p.CompareLast < p.CompareFirst || p.CompareLast >= len(base.Tokens) ||
			p.Last-p.First >= 180 || p.CompareLast-p.CompareFirst >= 180 ||
			strings.TrimSpace(p.Reason) == "" || len(p.Reason) > 1500 ||
			strings.TrimSpace(p.Earlier) == "" || strings.TrimSpace(p.Later) == "" ||
			text(p.First, p.Last) != p.Earlier || text(p.CompareFirst, p.CompareLast) != p.Later {
			return nil, errors.New("unbound source retake proposal")
		}
		a, b := base.Tokens[p.First].StartMS, base.Tokens[p.Last].EndMS
		if b <= a || b-a > 25000 || base.Tokens[p.CompareFirst].StartMS < b ||
			base.Tokens[p.CompareFirst].StartMS-b > 30000 ||
			base.Tokens[p.CompareLast].EndMS-base.Tokens[p.CompareFirst].StartMS > 25000 {
			return nil, errors.New("source retake outside bounded local restart window")
		}
		key := [4]int{p.First, p.Last, p.CompareFirst, p.CompareLast}
		if seen[key] {
			return nil, errors.New("duplicate source retake proposal")
		}
		seen[key] = true
		c := CutCandidate{ID: fmt.Sprintf("cut-%04d", len(base.Candidates)+len(out)+1), Kind: "retake",
			Range: CutRange{StartMS: a, EndMS: b}, Reason: "Original speech semantic review: " + p.Reason}
		for i := p.First; i <= p.Last; i++ {
			c.Tokens = append(c.Tokens, i)
		}
		for i := p.CompareFirst; i <= p.CompareLast; i++ {
			c.Compare = append(c.Compare, i)
		}
		out = append(out, c)
	}
	return out, nil
}

// ApplySourceReview remeasures candidate edge repairs on the immutable
// original PCM, using the existing quiet-edge validator, never loosening EDL
// retained-word protection or interpolating character timestamps.
func ApplySourceReview(ctx context.Context, path string, tools FFmpegToolchain, base RoughCutPlan, proposals []SourceRetakeProposal, ref artifact.Ref) (RoughCutPlan, error) {
	if base.SourceReview != nil || base.SchemaVersion != roughCutSchema || ref.Validate() != nil {
		return base, errors.New("invalid source review base")
	}
	cs, err := SourceReviewCandidates(base, proposals)
	if err != nil {
		return base, err
	}
	before, err := RoughCutSource(ctx, path, tools)
	if err != nil || before != base.Source {
		return base, errors.New("source review media mismatch")
	}
	if len(cs) != 0 && base.Policy.RepairRetakeBoundaries {
		ff, _ := tools.binaries()
		pcm, _, err := runProcess(ctx, ff, []string{"-protocol_whitelist", "file,pipe", "-hide_banner", "-loglevel", "error", "-nostdin",
			"-copyts", "-start_at_zero", "-i", path, "-map", "0:a:0", "-vn", "-af", "aresample=16000:async=1:first_pts=0",
			"-ac", "1", "-c:a", "pcm_s16le", "-f", "s16le", "-"}, 64<<20)
		if err != nil {
			return base, err
		}
		refineRetakeRepairs(pcm, cs, base.Tokens, frameCeil(base.Source.DurationMS))
	}
	after, err := RoughCutSource(ctx, path, tools)
	if err != nil || after != before {
		return base, errors.New("source changed during semantic review")
	}
	out := base
	out.Candidates = append(append([]CutCandidate{}, base.Candidates...), cs...)
	out.SourceReview = &ref
	out.Limitations = append(append([]string{}, base.Limitations...), "External semantic review can propose new original-word spans; EDL validation and actual output review remain mandatory.")
	return out, nil
}
