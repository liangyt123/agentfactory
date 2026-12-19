package storyplayback

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
)

// Reference is review-only. Generation consumes the closed rule, never these
// source clips. Frames describe a 30fps reference clock, not target shot times.
type Reference struct {
	Schema   string `json:"schema"`
	Selector string `json:"selector"`
	Rule     string `json:"rule_sha256"`
	Source   string `json:"source_sha256"`
	Profile  string `json:"frozen_profile_sha256"`
	Frames   int64  `json:"reference_frames"`
	Clips    []Clip `json:"witnesses"`
}

func (r Reference) Digest() string {
	b, _ := json.Marshal(r)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func hexSHA(s string) bool {
	b, err := hex.DecodeString(s)
	return err == nil && len(b) == 32 && strings.ToLower(s) == s
}

func (r Reference) Valid() bool {
	if r.Schema != "agentfactory.reference-playback/v1" || !strings.Contains(r.Selector, "@") || !hexSHA(r.Rule) || !hexSHA(r.Source) || !hexSHA(r.Profile) || r.Frames <= 0 || len(r.Clips) == 0 || len(r.Clips) > 8 {
		return false
	}
	last := int64(0)
	for _, w := range r.Clips {
		if !hexSHA(w.SHA) || w.Start < last || w.End <= w.Start || w.End > r.Frames || w.End-w.Start > 900 {
			return false
		}
		last = w.End
	}
	return true
}

// These are review questions, not an invented template palette or timing.
func Dimensions() []string {
	return []string{"focal_hierarchy_and_space", "type_scale_and_readability", "palette_light_and_depth", "material_integration", "entry_hold_exit_and_motion", "continuity_and_narrative_roles"}
}

type Aspect struct {
	Dimension      string `json:"dimension"`
	Role           string `json:"comparable_role"`
	Witness        string `json:"reference_clip_sha256"`
	ReferenceFrame int64  `json:"reference_frame"`
	FilmFrame      int64  `json:"candidate_frame"`
	ReferenceEnd   int64  `json:"reference_end_exclusive,omitempty"`
	FilmEnd        int64  `json:"candidate_end_exclusive,omitempty"`
	Result         string `json:"result"`
	ReferenceFact  string `json:"observed_reference"`
	CandidateFact  string `json:"observed_candidate"`
	Rationale      string `json:"reason"`
}

func note(s string) bool {
	n := len(strings.TrimSpace(s))
	return n >= 6 && n <= 800
}

// The six comparisons cover the whole film, and the ordinary verdict covers
// every beat. No numeric similarity score can excuse a failed dimension.
func (r Reference) Comparisons(v Verdict, frames int64) bool {
	if !r.Valid() || v.Reference != r.Digest() || len(v.Aspects) != len(Dimensions()) {
		return false
	}
	for _, o := range v.Observations {
		if o.ReferenceFrame == nil || strings.TrimSpace(o.Role) == "" {
			return false
		}
		match := false
		for _, clip := range r.Clips {
			match = match || o.ReferenceClip == clip.SHA && *o.ReferenceFrame >= clip.Start && *o.ReferenceFrame < clip.End
		}
		if !match {
			return false
		}
	}
	return r.compareAspects(v.Aspects, frames)
}

func (r Reference) compareAspects(aspects []Aspect, frames int64) bool {
	if len(aspects) != len(Dimensions()) {
		return false
	}
	have := map[string]bool{}
	seen := map[[2]string]bool{}
	for _, a := range aspects {
		temporal := a.Dimension == "entry_hold_exit_and_motion" || a.Dimension == "continuity_and_narrative_roles"
		if temporal && (a.ReferenceEnd-a.ReferenceFrame < 2 || a.FilmEnd-a.FilmFrame < 2 || a.FilmEnd > frames) {
			return false
		}
		pair := [2]string{strings.TrimSpace(a.ReferenceFact), strings.TrimSpace(a.CandidateFact)}
		if seen[pair] {
			return false // repeating one generic comment six times is not evidence
		}
		seen[pair] = true
		found := false
		for _, clip := range r.Clips {
			if a.Witness == clip.SHA && a.ReferenceFrame >= clip.Start && a.ReferenceFrame < clip.End && (!temporal || a.ReferenceEnd <= clip.End) {
				found = true
				break
			}
		}
		if !found || have[a.Dimension] || strings.TrimSpace(a.Role) == "" || a.FilmFrame < 0 || a.FilmFrame >= frames ||
			!note(a.ReferenceFact) || !note(a.CandidateFact) || !note(a.Rationale) || strings.TrimSpace(a.ReferenceFact) == strings.TrimSpace(a.CandidateFact) ||
			(a.Result != "matches" && a.Result != "intentional_improvement") {
			return false
		}
		have[a.Dimension] = true
	}
	for _, d := range Dimensions() {
		if !have[d] {
			return false
		}
	}
	return true
}
