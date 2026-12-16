package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/liangyt123/agentfactory/fineedit"
	"path/filepath"
	"strings"

	"github.com/liangyt123/agentfactory/finevisual"
	"github.com/liangyt123/agentfactory/productioncycle"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func measureFinePlan(ctx context.Context, plan videoingest.EditingPlan, source, video, videoSHA string) (finevisual.Report, error) {
	if err := plan.Validate(); err != nil {
		return finevisual.Report{}, err
	}
	display, err := plan.DisplayCaptions()
	if err != nil {
		return finevisual.Report{}, err
	}
	intervals := make([]finevisual.Interval, 0, len(display))
	for _, c := range display {
		intervals = append(intervals, finevisual.Interval{Start: c.StartFrame, End: c.EndFrame})
	}
	rendered := plan.RenderedQuoteCards()
	cards := make([]finevisual.Interval, 0, len(rendered))
	for _, c := range rendered {
		cards = append(cards, finevisual.Interval{Start: c.StartFrame, End: c.EndFrame})
	}
	return finevisual.MeasureWithCards(ctx, "", source, video, plan.SourceSHA256, videoSHA, plan.Frames, intervals, cards)
}
func measureFineRun(ctx context.Context, store artifact.Store, p finePair, r fineRun) (finevisual.Report, error) {
	plan, err := artifact.ReadJSON[hfPlanRecord](ctx, store, r.Plan, maxArtifact)
	if err != nil {
		return finevisual.Report{}, err
	}
	return measureFinePlan(ctx, plan.Plan, p.Source, r.Video, r.VideoSHA)
}

type finePrepared struct {
	source, sha, title string
	transcript         artifact.Ref
}

// Reserve source hashes before rendering, including interrupted runs. The
// operator can discard an unfinished reservation, never unconsume its media.
func prepareFineCases(ctx context.Context, store artifact.Store, c *fineCatalog, cases []fineCase) ([]finePrepared, error) {
	if len(cases) < 2 || len(cases) > 8 || len(c.Used)+len(cases) > 4096 {
		return nil, errors.New("require 2..8 fresh source cases")
	}
	seen := map[string]bool{}
	for _, sha := range c.Used {
		seen[sha] = true
	}
	out := []finePrepared{}
	for _, item := range cases {
		source, err := filepath.Abs(item.Source)
		if err != nil {
			return nil, err
		}
		identity, _, err := videoingest.InspectEditingSource(ctx, source, videoingest.FFmpegToolchain{})
		if err != nil || seen[identity.SHA256] {
			return nil, errors.New("invalid or reused evaluation source")
		}
		seen[identity.SHA256] = true
		var speech videoingest.Speech
		if err := decodeCutFile(item.ASR, &speech); err != nil {
			return nil, err
		}
		tr, err := saveJSON(ctx, store, speech)
		if err != nil {
			return nil, err
		}
		if _, err := compileHFPlan(ctx, store, source, tr, nil, item.Title, "explain"); err != nil {
			return nil, err
		}
		out = append(out, finePrepared{source, identity.SHA256, item.Title, tr})
	}
	for _, p := range out {
		c.Used = append(c.Used, p.sha)
	}
	return out, nil
}

type fineTrainingTrial struct {
	Layout   string               `json:"layout"`
	Pairs    []finePair           `json:"pairs"`
	Metrics  []fineTrainingMetric `json:"metrics"`
	Decision string               `json:"decision"`
}
type fineDiscoursePair struct {
	Baseline  fineedit.Assessment `json:"baseline"`
	Candidate fineedit.Assessment `json:"candidate"`
}

// Compare lexical editorial loss only within the explanatory layout family;
// a full-screen presentation is not penalized for intentionally lacking cards.
func fineDiscourse(ctx context.Context, store artifact.Store, p finePair) (*fineDiscoursePair, error) {
	a, err := artifact.ReadJSON[hfPlanRecord](ctx, store, p.Baseline.Plan, maxArtifact)
	if err != nil {
		return nil, err
	}
	b, err := artifact.ReadJSON[hfPlanRecord](ctx, store, p.Candidate.Plan, maxArtifact)
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(a.Plan.Layout, "explain") || !strings.HasPrefix(b.Plan.Layout, "explain") {
		return nil, nil
	}
	if !sameRecipeJSON(a.Plan.Captions, b.Plan.Captions) {
		return nil, errors.New("discourse evaluation requires identical source captions")
	}
	x, err := videoingest.EditingDiscourseAssessment(a.Plan)
	if err != nil {
		return nil, err
	}
	y, err := videoingest.EditingDiscourseAssessment(b.Plan)
	if err != nil {
		return nil, err
	}
	return &fineDiscoursePair{x, y}, nil
}
func fineLoss(bm, dm finevisual.Report, discourse *fineDiscoursePair) (int, int) {
	b, d := bm.Defects, dm.Defects
	if discourse != nil {
		b += discourse.Baseline.Loss
		d += discourse.Candidate.Loss
	}
	return b, d
}

type fineTrainingMetric struct {
	Pair      productioncycle.RuntimePair `json:"pair"`
	Baseline  finevisual.Report           `json:"baseline"`
	Candidate finevisual.Report           `json:"candidate"`
	Discourse *fineDiscoursePair          `json:"discourse,omitempty"`
}
type fineProposal struct {
	Schema   string              `json:"schema"`
	Catalog  artifact.Ref        `json:"catalog"`
	Active   int                 `json:"active"`
	Selected string              `json:"selected,omitempty"`
	Trials   []fineTrainingTrial `json:"trials"`
}

// One font-size neighbor and one layout neighbor; deterministic, bounded
// search instead of arbitrary HTML/CSS or executable model output.
func fineNeighbors(active string) []string {
	const suffix = "-large-caption"
	stem := strings.TrimSuffix(active, suffix)
	large := stem != active
	withSize := func(s string) string {
		if large {
			return s + suffix
		}
		return s
	}
	toggle := stem
	if !large {
		toggle += suffix
	}
	switch stem {
	case "explain":
		return []string{toggle, withSize("full"), withSize("explain-semantic")}
	case "explain-semantic":
		return []string{toggle, withSize("explain")}
	case "full":
		return []string{toggle, withSize("panel")}
	case "panel":
		return []string{toggle, withSize("explain")}
	}
	return nil
}
func fineTrainingChoice(trials []fineTrainingTrial) string {
	best := ""
	bestGain := 0
	for _, t := range trials {
		pairs := []productioncycle.RuntimePair{}
		gain := 0
		for _, m := range t.Metrics {
			pairs = append(pairs, m.Pair)
			gain += m.Pair.BaselineLoss - m.Pair.CandidateLoss
		}
		if len(t.Pairs) != len(pairs) || t.Decision != "promote" || productioncycle.DecideRuntimePairs(pairs, len(t.Pairs), false) != "promote" {
			continue
		}
		if best == "" || gain > bestGain || (gain == bestGain && t.Layout < best) {
			best, bestGain = t.Layout, gain
		}
	}
	return best
}
func trainFineProposal(ctx context.Context, store artifact.Store, c fineCatalog, ref artifact.Ref, prepared []finePrepared, root, python, model string, h videoingest.HyperFrames) (fineProposal, error) {
	p := fineProposal{Schema: "agentfactory.finecut-proposal/v1", Catalog: ref, Active: c.Active, Trials: []fineTrainingTrial{}}
	base := c.Versions[c.Active].Layout
	for j, layout := range fineNeighbors(base) {
		trial := fineTrainingTrial{Layout: layout}
		for i, item := range prepared {
			pair := finePair{Source: item.source, SHA: item.sha}
			var err error
			if j == 0 {
				pair.Baseline, err = fineExecute(ctx, store, item.source, item.transcript, item.title, base, filepath.Join(root, fmt.Sprintf("%02d-base", i)), python, model, h)
			} else {
				pair.Baseline = p.Trials[0].Pairs[i].Baseline
			}
			if err != nil {
				return p, err
			}
			pair.Candidate, err = fineExecute(ctx, store, item.source, item.transcript, item.title, layout, filepath.Join(root, fmt.Sprintf("%02d-trial-%d", i, j)), python, model, h)
			if err != nil {
				return p, err
			}
			if err := verifyFinePairInputs(ctx, store, pair); err != nil {
				return p, err
			}
			b, err := verifyFineRun(ctx, store, pair, pair.Baseline, base)
			if err != nil {
				return p, err
			}
			d, err := verifyFineRun(ctx, store, pair, pair.Candidate, layout)
			if err != nil {
				return p, err
			}
			bm, err := measureFineRun(ctx, store, pair, pair.Baseline)
			if err != nil {
				return p, err
			}
			dm, err := measureFineRun(ctx, store, pair, pair.Candidate)
			if err != nil {
				return p, err
			}
			discourse, err := fineDiscourse(ctx, store, pair)
			if err != nil {
				return p, err
			}
			bl, dl := fineLoss(bm, dm, discourse)
			trial.Pairs = append(trial.Pairs, pair)
			trial.Metrics = append(trial.Metrics, fineTrainingMetric{Pair: productioncycle.RuntimePair{ID: pair.SHA, BaselinePassed: b && bm.Passed, CandidatePassed: d && dm.Passed, BaselineLoss: bl, CandidateLoss: dl}, Baseline: bm, Candidate: dm, Discourse: discourse})
		}
		pairs := []productioncycle.RuntimePair{}
		for _, m := range trial.Metrics {
			pairs = append(pairs, m.Pair)
		}
		trial.Decision = productioncycle.DecideRuntimePairs(pairs, len(prepared), false)
		p.Trials = append(p.Trials, trial)
	}
	p.Selected = fineTrainingChoice(p.Trials)
	return p, nil
}
