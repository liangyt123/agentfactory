package frameproof

import (
	"bytes"
	"context"
	"errors"
	"image/png"
	"path/filepath"
	"slices"
)

// DirectorBasis is authored independently and pinned with the usual MP4 witnesses.
// ReferenceFrames are source-template frame indices [old explanation, turn, end-exclusive].
// The cue/word IDs address the separately approved target, never the source-template clock.
type DirectorBasis struct {
	Study  string `json:"study_sha256"`
	Target string `json:"target_sha256"`
	DecisionEvidence
}

type DecisionEvidence struct {
	Template        string `json:"template_sha256"`
	FrameSheet      string `json:"reference_frame_sheet_sha256"`
	ReferenceFrames []int  `json:"reference_frames"`
	Function        string `json:"sentence_function"`
	Cue             *int   `json:"cue"`
	SetupCue        *int   `json:"setup_cue,omitempty"`
	Words           []int  `json:"word_ids,omitempty"` // inclusive first and last, absent on rejection
}

// DirectorCheck includes host-derived shot times, not times proposed by the author.
type DirectorCheck struct {
	DirectorBasis
	Decision                                                 string
	Frames, CueStart, CueEnd, Onset, StableFrom, StableUntil int64
}

// CandidateVerifier cannot be passed to a delivery gate accepting *Locked.
type CandidateVerifier struct{ proof *Locked }

func (v *CandidateVerifier) Digest() string { return v.proof.Digest() }
func (v *CandidateVerifier) Verify(ctx context.Context, video string) (Report, error) {
	return v.proof.Verify(ctx, video)
}
func LockCandidate(path, pin, source, rule string, check DirectorCheck) (*CandidateVerifier, error) {
	l, err := lock(path, pin, source, rule, &check, false)
	if err != nil {
		return nil, err
	}
	return &CandidateVerifier{l}, nil
}

func (d DirectorCheck) bind(s *suite, dir string) error {
	b := s.DirectorBasis
	if (b.SetupCue == nil) != (d.SetupCue == nil) || b.SetupCue != nil && *b.SetupCue != *d.SetupCue || !valid(b.FrameSheet) || b.FrameSheet != d.FrameSheet || d.Frames != int64(s.Frames) || !valid(b.Template) || !valid(b.Study) || !valid(b.Target) ||
		b.Template != d.Template || b.Study != d.Study || b.Target != d.Target || b.Function != d.Function ||
		b.Cue == nil || d.Cue == nil || *b.Cue != *d.Cue || !slices.Equal(b.Words, d.Words) ||
		len(b.ReferenceFrames) != 3 || b.ReferenceFrames[0] < 0 || b.ReferenceFrames[0] >= b.ReferenceFrames[1] ||
		b.ReferenceFrames[1] >= b.ReferenceFrames[2] || !slices.Equal(b.ReferenceFrames, d.ReferenceFrames) {
		return errors.New("director evidence differs from independently pinned reference/target")
	}

	// Never trust a span label alone: require the separately prelocked study sheet.
	// Its extraction and attribution to the original belong to the reference study.
	raw, err := read(filepath.Join(dir, b.FrameSheet+".png"), 2<<20)
	if err != nil || digest(raw) != b.FrameSheet {
		return errors.New("missing or changed original frame sheet")
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width < 2 || cfg.Height < 1 || cfg.Width > 4096 || cfg.Height > 4096 {
		return errors.New("invalid original frame sheet")
	}
	if _, err = png.Decode(bytes.NewReader(raw)); err != nil {
		return errors.New("undecodable original frame sheet")
	}
	var before, visible *condition
	for i := range s.Cases {
		c := &s.Cases[i]
		switch c.ID {
		case "candidate_without_reveal":
			before = c
		case "candidate_stable_reveal":
			visible = c
		}
	}
	if before == nil || before.Check != "absent" || int64(before.Start) != d.CueStart {
		return errors.New("missing predeclared absence check at cue start")
	}
	switch b.Function {
	case "exclude_then_reveal":
		if d.Decision == "reject" && len(b.Words) == 0 && visible == nil && int64(before.End) == d.CueEnd {
			// A rejected candidate stays neutral even when there is not enough time.
			return nil
		}
		if d.Decision != "match" || len(b.Words) != 2 || d.CueStart >= d.Onset || int64(before.End) != d.Onset ||
			visible == nil || visible.Check != "visible" || visible.Witness != before.Witness ||
			!slices.Equal(visible.ROI, before.ROI) || int64(visible.Start) != d.StableFrom ||
			int64(visible.End) != d.StableUntil || visible.MinFrames != visible.End-visible.Start ||
			d.Onset > d.StableFrom || d.StableUntil > d.CueEnd {
			return errors.New("reveal needs an approved onset and full stable window for the same witness")
		}
	case "causal_question", "parallel", "other":
		if d.Decision != "reject" || len(b.Words) != 0 || visible != nil || int64(before.End) != d.CueEnd {
			return errors.New("nonmatching cue must reject, with no emphasis throughout")
		}
	default:
		return errors.New("unsupported candidate sentence function")
	}
	return nil
}
