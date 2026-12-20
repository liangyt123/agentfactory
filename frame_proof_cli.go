package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/liangyt123/agentfactory/internal/frameproof"
	"github.com/liangyt123/agentfactory/internal/strictyaml"
)

type candidateFrameReport struct {
	Scope    string            `json:"scope"`
	Decision string            `json:"decision"`
	Frames   frameproof.Report `json:"frames"`
}

func runFrameProof(args []string, w io.Writer) error {
	fs := flag.NewFlagSet("video-frame-proof", flag.ContinueOnError)
	spec := fs.String("spec", "", "prelocked YAML")
	pin := fs.String("spec-sha256", "", "independent contract pin")
	source := fs.String("source-sha256", "", "original source digest")
	rule := fs.String("rule-sha256", "", "frozen rule digest")
	video := fs.String("video", "", "candidate MP4")
	project := fs.String("candidate-director-yaml", "", "opt-in: private director project with narrative_candidate")
	film := fs.Bool("whole-film-review", false, "opt-in standalone style coverage/replay contract; not production acceptance")
	target := fs.String("candidate-target", "", "approved narrative target for the candidate word clock")
	if e := fs.Parse(args); e != nil {
		return e
	}
	if fs.NArg() != 0 || *video == "" {
		return errors.New("candidate MP4 required")
	}
	var l interface {
		Verify(context.Context, string) (frameproof.Report, error)
		Digest() string
	}
	var e error
	var decision string
	if *film {
		if *project != "" || *target != "" {
			return errors.New("film review and opening director binding are separate scopes")
		}
		l, e = frameproof.LockFilmReview(*spec, *pin, *source, *rule)
	} else if *project == "" && *target == "" {
		l, e = frameproof.Lock(*spec, *pin, *source, *rule)
	} else {
		l, decision, e = lockDirectorCandidate(*spec, *pin, *source, *rule, *project, *target)
	}
	if e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	r, e := l.Verify(ctx, *video)
	if e != nil {
		return e
	}
	var result any = r
	if decision != "" {
		result = candidateFrameReport{"candidate-only; not publication or style acceptance", decision, r}
	}
	b, e := strictyaml.Encode(result)
	if e != nil {
		return e
	}
	if _, e = w.Write(b); e != nil {
		return e
	}
	if !r.Passed {
		return fmt.Errorf("decoded video failed pinned frame contract %s", l.Digest())
	}
	return nil
}

func proveDelivery(ctx context.Context, lock *frameproof.Locked, video, expectedSHA string) (frameproof.Report, error) {
	if lock == nil {
		return frameproof.Report{}, errors.New("delivery blocked: no independent prelocked frame contract; candidate retained")
	}
	r, e := lock.Verify(ctx, video)
	if e != nil {
		return r, e
	}
	if !r.Passed || r.Video != expectedSHA {
		return r, errors.New("delivery blocked: rendered bytes failed prelocked frame contract")
	}
	return r, nil
}

// Do not expose the checker's masks, specimen files, thresholds or expected outputs to repair.
func repairFrameDefects(r *frameproof.Report) []map[string]any {
	var out []map[string]any
	if r != nil {
		for _, o := range r.Cases {
			if !o.Passed {
				out = append(out, map[string]any{"kind": o.Check, "start_frame": o.Start, "end_frame": o.End})
			}
		}
	}
	return out
}
