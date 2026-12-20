package main

import (
	"errors"
	"io"
	"os"

	"github.com/liangyt123/agentfactory/internal/frameproof"
	"github.com/liangyt123/agentfactory/internal/strictyaml"
	"github.com/liangyt123/agentfactory/videoingest"
)

// Candidate-only extension, deliberately unknown to the production project decoder.
type candidateProject struct {
	videoProject
	Candidate *candidateDecision `json:"narrative_candidate"`
}

type candidateDecision struct {
	frameproof.DecisionEvidence
	Decision        string                `json:"decision"`
	PresenterReveal *projectReadingWindow `json:"presenter_reveal,omitempty"`
}

func lockDirectorCandidate(spec, pin, source, rule, projectPath, targetPath string) (*frameproof.CandidateVerifier, string, error) {
	var t narrativeTarget
	if err := readNarrativeFile(targetPath, 2<<20, &t); err != nil {
		return nil, "", err
	}
	if err := verifyNarrativeTarget(t); err != nil {
		return nil, "", err
	}
	fi, err := os.Lstat(projectPath)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > videoProjectLimit {
		return nil, "", errors.New("expected bounded candidate project")
	}
	f, err := os.Open(projectPath)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	fi, err = f.Stat()
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > videoProjectLimit {
		return nil, "", errors.New("expected bounded candidate project")
	}
	raw, err := io.ReadAll(io.LimitReader(f, videoProjectLimit+1))
	if err != nil {
		return nil, "", err
	}
	var p candidateProject
	if err = strictyaml.Decode(raw, videoProjectLimit, &p); err != nil {
		return nil, "", err
	}
	base, err := strictyaml.Encode(p.videoProject)
	if err != nil {
		return nil, "", err
	}
	if _, err = decodeVideoProject(base); err != nil {
		return nil, "", err
	}
	c := p.Candidate
	if err = validateParagraphVisualPlan(p.Paragraph, videoingest.EditingPlan{SourceSHA256: source, Captions: t.Cues}, rule); err != nil {
		return nil, "", err
	}
	if c == nil || c.Cue == nil || *c.Cue < 0 || *c.Cue >= len(t.Cues) {
		return nil, "", errors.New("candidate requires the approved project source, cue and caption clock")
	}
	h, err := narrativeTargetDigest(t)
	if err != nil {
		return nil, "", err
	}
	q := t.Cues[*c.Cue]
	check := frameproof.DirectorCheck{DirectorBasis: frameproof.DirectorBasis{DecisionEvidence: c.DecisionEvidence, Target: h, Study: p.Paragraph.EvidenceStudy.SHA256}, Decision: c.Decision, Frames: t.Frames, CueStart: q.StartFrame, CueEnd: q.EndFrame}
	if c.SetupCue != nil {
		prior := *c.SetupCue
		if c.Decision != "match" || prior < 0 || prior != *c.Cue-1 || t.Cues[prior].EndFrame > q.StartFrame {
			return nil, "", errors.New("setup cue must be the previous nonoverlapping cue on the approved clock")
		}
		check.CueStart = t.Cues[prior].StartFrame
	}
	var count int
	for _, beat := range p.Paragraph.Beats {
		for _, m := range beat.Audience.Moments {
			if m.Cue != *c.Cue {
				continue
			}
			if c.Decision == "reject" {
				if c.PresenterReveal != nil || m.Treatment != "presenter" && m.Treatment != "caption_tail" {
					return nil, "", errors.New("rejected cue cannot request a new exhibit")
				}
				count++
				continue
			}
			w := c.PresenterReveal
			if c.Decision != "match" || m.Treatment != "presenter" || len(c.Words) != 2 || validateProjectReadingWindow(w) != nil || w.Clock != "word" || w.Exit != "same_scene" || t.ClockBasis != "approved-word-clock" {
				return nil, "", errors.New("matched presenter emphasis requires a word-bound same-scene reading window")
			}
			shot, err := narrativeWindow(t, narrativeAnnotation{Cue: m.Cue, First: c.Words[0], Last: c.Words[1], Quote: m.Anchor})
			if err != nil {
				return nil, "", err
			}
			// Underlying presenter declares no material; its emphasis is the exact approved words.
			measure := m
			measure.Readable = m.Anchor
			hold := briefReadFrames(measure)
			if (w.Trigger != "" && w.Trigger != m.Anchor) || *w.Open != shot.Start || *w.Close > q.EndFrame || *w.Until-*w.Ready < hold {
				return nil, "", errors.New("reveal must open at the approved words and retain its stable reading budget")
			}
			check.Onset, check.StableFrom, check.StableUntil = shot.Start, *w.Ready, *w.Until
			count++
		}
	}
	if count == 0 || c.Decision == "match" && count != 1 {
		return nil, "", errors.New("candidate needs an unambiguous director moment")
	}
	l, err := frameproof.LockCandidate(spec, pin, source, rule, check)
	return l, c.Decision, err
}
