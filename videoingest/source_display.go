package videoingest

import (
	"errors"
	"strings"
	"unicode/utf8"
)

// SourceDisplayText is a host-owned projection of externally verified facts.
// It is never a SceneProgram authoring field; applications must replay the
// evidence and regenerate the complete list before rendering.
type SourceDisplayText struct {
	Start       int64  `json:"start"`
	End         int64  `json:"end"`
	Text        string `json:"text"`
	EvidenceSHA string `json:"evidence_sha256"`
}

func (p EditingPlan) validateSourceDisplay() error {
	if len(p.SourceDisplay) > 32 {
		return errors.New("too many host-verified source captions")
	}
	seen := map[SourceDisplayText]bool{}
	for _, c := range p.SourceDisplay {
		if c.Start < 0 || c.End > p.Frames || c.End <= c.Start || c.End-c.Start > 240 || strings.TrimSpace(c.Text) != c.Text || strings.ContainsAny(c.Text, "\r\n\x00") ||
			utf8.RuneCountInString(c.Text) < 2 || utf8.RuneCountInString(c.Text) > 28 || !validSemanticDigest(c.EvidenceSHA) || seen[c] {
			return errors.New("invalid host-verified source caption")
		}
		seen[c] = true
	}
	return nil
}
func (p EditingPlan) allowsSourceDisplay(start, end int64, text string) bool {
	if p.validateSourceDisplay() != nil {
		return false
	}
	for _, r := range p.SourceDisplay {
		if r.Start == start && r.End == end && r.Text == text {
			return true
		}
	}
	return false
}
