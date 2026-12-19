// Package storyplayback is the typed receipt shared by editorial review and publication.
package storyplayback

import (
	"encoding/hex"
	"github.com/liangyt123/stepharbor/plugins/artifact"
	"slices"
	"strings"
)

const Schema = "agentfactory.story-playback/v3"

type Beat struct {
	Cue   int   `json:"first_cue"`
	Start int64 `json:"start_frame"`
	End   int64 `json:"end_exclusive"`
}
type Observation struct {
	ReferenceClip  string `json:"reference_clip_sha256,omitempty"`
	ReferenceFrame *int64 `json:"reference_frame,omitempty"`
	Role           string `json:"comparable_role,omitempty"`

	Issue  bool   `json:"issue,omitempty"`
	Frame  int64  `json:"frame"`
	Reason string `json:"reason"`
}
type Verdict struct {
	Reference string   `json:"reference_manifest_sha256,omitempty"`
	Aspects   []Aspect `json:"aesthetic_comparisons,omitempty"`

	Receipt      *artifact.Ref `json:"-"`
	Access       string        `json:"access"`
	Status       string        `json:"status"`
	Media        []string      `json:"played_clip_sha256"`
	Observations []Observation `json:"beat_observations,omitempty"`
	Reason       string        `json:"reason"`
}

type Clip struct {
	Start int64  `json:"start_frame"`
	End   int64  `json:"end_exclusive"`
	SHA   string `json:"sha256"`
}
type Receipt struct {
	Local     *LocalEvidence `json:"local_split_evidence,omitempty"`
	Reference *Reference     `json:"template_reference,omitempty"`

	Schema  string  `json:"schema"`
	Video   string  `json:"video_sha256"`
	Frames  int64   `json:"frame_count"`
	Holdout bool    `json:"holdout"`
	Beats   []Beat  `json:"beat_clock"`
	Clips   []Clip  `json:"clips"`
	Verdict Verdict `json:"verdict"`
}

// Accepted verifies the full 1x clip manifest and each observation, not just
// a scene's claimed "pass". The host creates the manifest, never the reviewer.
func (r Receipt) Accepted(video string, frames int64, holdout bool) bool {
	v := r.Verdict
	if r.Reference == nil || !r.Reference.Comparisons(v, frames) || r.Video != video || len(video) != 64 || frames <= 0 || r.Frames != frames || r.Holdout != holdout || v.Status != "pass" || strings.TrimSpace(v.Reason) == "" || len(r.Beats) == 0 || len(r.Beats) != len(v.Observations) {
		return false
	}
	if r.Schema == LocalSchema {
		if len(r.Clips) != 0 || len(v.Media) != 0 || !r.localValid() {
			return false
		}
	} else if r.Schema != Schema || r.Local != nil || v.Access != "continuous_av" || len(r.Clips) == 0 || len(r.Clips) > 6 || len(r.Clips) != len(v.Media) {
		return false
	}
	last := int64(0)
	for i, c := range r.Clips {
		h, err := hex.DecodeString(c.SHA)
		if err != nil || len(h) != 32 || c.Start != last || c.End <= last || c.End > frames || v.Media[i] != c.SHA {
			return false
		}
		last = c.End
	}
	if r.Schema == Schema && last != frames {
		return false
	}
	last = 0
	for i, b := range r.Beats {
		o := v.Observations[i]
		if b.End <= b.Start || b.Start < last || b.End > frames || i > 0 && b.Cue <= r.Beats[i-1].Cue || o.Frame < b.Start || o.Frame >= b.End || o.Issue || strings.TrimSpace(o.Reason) == "" {
			return false
		}
		last = b.End
	}
	return true
}
func (r Receipt) MatchesBeats(beats []Beat) bool { return slices.Equal(r.Beats, beats) }
