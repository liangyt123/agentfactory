package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/liangyt123/agentfactory/internal/storyplayback"
	"github.com/liangyt123/agentfactory/internal/strictyaml"
)

type qwenTrialClip struct {
	Path  string `json:"path"`
	Start int64  `json:"start_frame"`
	End   int64  `json:"end_exclusive"`
}

type qwenTrialCase struct {
	Dimension string        `json:"dimension"`
	Reference qwenTrialClip `json:"reference"`
	Preferred qwenTrialClip `json:"preferred"`
	Rejected  qwenTrialClip `json:"rejected"`
}

type qwenTrialResult struct {
	Preference string `json:"preferred"`
	Reference  *int64 `json:"reference_frame"`
	A          *int64 `json:"a_frame"`
	B          *int64 `json:"b_frame"`
	Reason     string `json:"reason"`
}

type trialOutcome struct {
	Dimension string             `json:"dimension"`
	Evidence  [3]string          `json:"sample_set_digests"`
	Swaps     [2]qwenTrialResult `json:"swaps"`
}

type trialQualification struct {
	Schema string         `json:"schema"`
	Rule   string         `json:"frozen_rule_sha256"`
	Worker string         `json:"worker_sha256"`
	Model  string         `json:"official_model_revision"`
	Suite  string         `json:"predeclared_suite_sha256"`
	Cases  []trialOutcome `json:"cases"`
	Error  string         `json:"error,omitempty"`
}

func (q trialQualification) valid(rule string) bool {
	if q.Error != "" || q.Schema != "agentfactory.local-aesthetic-qualification/v1" || q.Rule != rule || q.Worker != digest([]byte(qwenWorker)) ||
		q.Model != storyplayback.QwenRevision || !canonicalEditorialHash(q.Suite) || len(q.Cases) < 3 || len(q.Cases) > 6 {
		return false
	}
	has := map[string]bool{}
	seen := map[[3]string]bool{}
	for _, x := range q.Cases {
		if has[x.Dimension] || seen[x.Evidence] || !slices.Contains(storyplayback.Dimensions(), x.Dimension) {
			return false
		}
		has[x.Dimension], seen[x.Evidence] = true, true
		for _, h := range x.Evidence {
			if !canonicalEditorialHash(h) {
				return false
			}
		}
		if x.Evidence[0] == x.Evidence[1] || x.Evidence[0] == x.Evidence[2] || x.Evidence[1] == x.Evidence[2] ||
			x.Swaps[0].Preference != "A" || x.Swaps[1].Preference != "B" {
			return false
		}
		for _, y := range x.Swaps {
			if !latestMeaning(y.Reason) || y.Reference == nil || y.A == nil || y.B == nil {
				return false
			}
		}
	}
	return has["focal_hierarchy_and_space"] && has["type_scale_and_readability"] && has["entry_hold_exit_and_motion"]
}

func runLocalAestheticTrial(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("video-aesthetic-trial", flag.ContinueOnError)
	db := fs.String("db", "", "closed production SQLite")
	pin := fs.String("pin", "", "exact frozen release pin")
	rule := fs.String("rule", "", "exact template selector")
	suitePath := fs.String("suite", "", "private YAML of predeclared editorial contrasts")
	suiteSHA := fs.String("suite-sha256", "", "predeclared raw YAML pin")
	output := fs.String("out", "", "new private result JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *suitePath == "" || *output == "" || !canonicalEditorialHash(*suiteSHA) {
		return errors.New("expected private pinned suite and new output")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Minute)
	defer cancel()
	ctx, err := bindFrozenTemplate(ctx, *db, *pin, *rule)
	if err != nil {
		return err
	}
	entered := runtimeRelease(ctx).active.rule
	raw, err := readDecision(*suitePath)
	var suite struct {
		Cases []qwenTrialCase `json:"cases"`
	}
	if err != nil || digest(raw) != *suiteSHA || strictyaml.Decode(raw, 16<<10, &suite) != nil || len(suite.Cases) < 1 || len(suite.Cases) > 6 {
		return errors.New("invalid blind trial suite or pin")
	}
	for _, c := range suite.Cases {
		if !slices.Contains(storyplayback.Dimensions(), c.Dimension) ||
			checkMediaDigest(c.Reference.Path, entered.TemplateSHA256) != nil {
			return errors.New("blind trial must compare the exact frozen reference and specified dimension")
		}
	}
	q, err := checkedQwenEnvironment()
	if err != nil {
		return err
	}
	p, err := startQwen(ctx, q)
	if err != nil {
		return err
	}
	defer p.close()
	report := trialQualification{Schema: "agentfactory.local-aesthetic-qualification/v1", Rule: entered.Digest, Worker: digest([]byte(qwenWorker)), Model: storyplayback.QwenRevision, Suite: *suiteSHA}
	for i, c := range suite.Cases {
		fmt.Fprintf(os.Stderr, "Local aesthetic blind trial %d/%d: %s\n", i+1, len(suite.Cases), c.Dimension)
		got, err := runTrialCase(ctx, p, c)
		report.Cases = append(report.Cases, got)
		if err != nil {
			report.Error = err.Error()
			break
		}
	}
	w, err := os.OpenFile(*output, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	err = json.NewEncoder(w).Encode(report)
	if err = errors.Join(err, w.Close()); err != nil {
		return err
	}
	passed := report.valid(entered.Digest)
	if err := json.NewEncoder(out).Encode(map[string]any{"qualified": passed, "cases": len(report.Cases)}); err != nil {
		return err
	}
	if !passed {
		if report.Error != "" {
			return errors.New(report.Error)
		}
		return errors.New("model did not pass all predeclared blind challenges in both orders; automatic release unavailable")
	}
	return nil
}

func runTrialCase(ctx context.Context, p *qwenProcess, c qwenTrialCase) (trialOutcome, error) {
	o := trialOutcome{Dimension: c.Dimension}
	root, err := os.MkdirTemp("", "af-review-trial-")
	if err != nil {
		return o, err
	}
	defer os.RemoveAll(root)
	var frames [3][]qwenSample
	for i, clip := range []qwenTrialClip{c.Reference, c.Preferred, c.Rejected} {
		if !filepath.IsAbs(clip.Path) || clip.Start < 0 || clip.End-clip.Start < 16 || clip.End-clip.Start > 120 {
			return o, errors.New("blind trial requires exact 16–120 frame clips")
		}
		dir, err := os.MkdirTemp(root, "witness-")
		if err != nil {
			return o, err
		}
		frames[i], err = phoneJPEGs(ctx, clip.Path, sampleClock(clip.Start, clip.End, 15), 0, dir)
		if err != nil {
			return o, err
		}
		var scene strings.Builder
		for _, s := range frames[i] {
			scene.WriteString(s.SHA)
		}
		o.Evidence[i] = digest([]byte(scene.String()))
	}
	for j := 0; j < len(o.Swaps); j++ {
		a, b := frames[1+j], frames[2-j]
		v := append(labeledSequence("REFERENCE", frames[0]), labeledSequence("A", a)...)
		v = append(v, labeledSequence("B", b)...)
		prompt := "Pick A, B, or uncertain. Which candidate best preserves REFERENCE's visual language for " + c.Dimension +
			"? Judge actual ordered phone pixels, not equal subject, color alone, crop alone, or number of images. " +
			`If motion/readability isn't evident, return uncertain. Return JSON only: {"preferred":"A|B|uncertain","reference_frame":<actual label>,"a_frame":<actual label>,"b_frame":<actual label>,"reason":"specific observed contrast between both films"}. Cite a visible fact from both alternatives.`
		y := &o.Swaps[j]
		if err := p.ask(prompt, v, y); err != nil {
			return o, err
		}
		if y.Preference == "uncertain" {
			continue
		}
		exists := func(ff []qwenSample, f *int64) bool {
			return f != nil && slices.ContainsFunc(ff, func(s qwenSample) bool { return s.Frame == *f })
		}
		if !exists(frames[0], y.Reference) || !exists(a, y.A) || !exists(b, y.B) || !latestMeaning(y.Reason) {
			y.Preference = "uncertain"
		}
	}
	return o, nil
}
