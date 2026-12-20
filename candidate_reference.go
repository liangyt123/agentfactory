package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/liangyt123/agentfactory/videoingest"
	"math"
)

// This is a measured association, not an inferred cut or inferred edit intent.
type candidateRefCue struct {
	ID    string `json:"id"`
	Quote string `json:"quote"`
	Start int    `json:"start_frame"`
	End   int    `json:"end_exclusive"`
	Peaks []int  `json:"measured_peak_frames"`
}
type candidateCitation struct {
	ID    string `json:"id"`
	Quote string `json:"quote"`
}
type candidateRefPair struct {
	Report  candidateCitation `json:"reported_claim"`
	Reframe candidateCitation `json:"reframe"`
	Peak    *int              `json:"measured_peak_frame"`
}
type candidatePairedResult struct {
	Target    narrativeClassifierResult `json:"target"`
	Reference *candidateRefPair         `json:"reference,omitempty"`
}

func referenceCueWindows(s videoingest.Speech, src videoingest.Source, obs candidateObservation) ([]candidateRefCue, error) {
	if e := videoingest.ValidateSpeech(s, src); e != nil || obs.Source != src.SHA256 {
		return nil, errors.New("reference_speech_source_mismatch")
	}
	out := []candidateRefCue{}
	for i, seg := range s.Segments {
		lo, hi := int(math.Ceil(seg.Start*30-1e-8)), int(math.Ceil(seg.End*30-1e-8))
		if lo >= obs.Frames {
			break
		}
		if hi > obs.Frames || lo >= hi {
			continue
		} // don't cite a clipped sentence
		if narrativeTainted.MatchString(seg.Text) || len(seg.Text) > 2048 || len(out) >= 96 {
			return nil, fmt.Errorf("reference_speech_outside_candidate_budget [%d,%d)", lo, hi)
		}
		q := candidateRefCue{fmt.Sprintf("r%03d", i+1), seg.Text, lo, hi, []int{}}
		for _, e := range obs.Edges {
			if lo <= e.Peak && e.Peak < hi {
				q.Peaks = append(q.Peaks, e.Peak)
			}
		}
		out = append(out, q)
	}
	if len(out) < 2 {
		return nil, fmt.Errorf("reference_speech_insufficient [0,%d)", obs.Frames)
	}
	return out, nil
}
func attachCandidateSpeech(ctx context.Context, path, speechPath, pin string, o *candidateObservation) error {
	if !canonicalEditorialHash(pin) {
		return errors.New("reference_speech requires exact independently supplied ASR file digest")
	}
	if e := checkMediaDigest(speechPath, pin); e != nil {
		return e
	}
	var s videoingest.Speech
	if e := readNarrativeFile(speechPath, 12<<20, &s); e != nil {
		return e
	}
	src, e := videoingest.RoughCutSource(ctx, path, videoingest.FFmpegToolchain{})
	if e != nil {
		return e
	}
	o.Cues, e = referenceCueWindows(s, src, *o)
	if e != nil {
		return e
	}
	o.SpeechSHA = pin
	return checkMediaDigest(speechPath, pin)
}

// The opaque provider supplies interpretation. Quotes, order and a real visual
// change inside one of those two cues are checked locally against reference bytes.
func validateCandidatePair(r candidatePairedResult, o candidateObservation) error {
	if r.Target.Status == "no_match" && r.Reference == nil {
		return nil
	}
	if r.Target.Status != "identified" || r.Reference == nil || r.Reference.Peak == nil {
		return fmt.Errorf("reference_pair_missing [0,%d)", o.Frames)
	}
	p := r.Reference
	var a, b *candidateRefCue
	for i := range o.Cues {
		q := &o.Cues[i]
		if q.ID == p.Report.ID && q.Quote == p.Report.Quote {
			a = q
		}
		if q.ID == p.Reframe.ID && q.Quote == p.Reframe.Quote {
			b = q
		}
	}
	if a == nil || b == nil || a.End > b.Start || b.End-a.Start > 900 {
		return fmt.Errorf("reference_quote_or_order_mismatch [0,%d)", o.Frames)
	}
	for _, q := range []*candidateRefCue{a, b} {
		for _, v := range q.Peaks {
			if v == *p.Peak {
				return nil
			}
		}
	}
	return fmt.Errorf("reference_visual_witness_mismatch report=[%d,%d) reframe=[%d,%d)", a.Start, a.End, b.Start, b.End)
}
