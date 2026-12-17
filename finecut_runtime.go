package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/liangyt123/agentfactory/finevisual"
	"github.com/liangyt123/agentfactory/productioncycle"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const fineCatalogSchema = "agentfactory.finecut-catalog/v1"
const fineEvaluationSchema = "agentfactory.finecut-evaluation/v1"

type fineCatalog struct {
	Schema   string        `json:"schema"`
	Active   int           `json:"active"`
	Versions []fineVersion `json:"versions"`
	Used     []string      `json:"used_sources"`
	Previous *artifact.Ref `json:"previous,omitempty"`
	Evidence *artifact.Ref `json:"evidence,omitempty"`
	Action   string        `json:"action"`
}

type fineVersion struct {
	Layout string `json:"layout"`
	Parent int    `json:"parent"`
}

func fineLayout(s string) bool { return videoingest.EditingLayoutValid(s) }

func loadFineCatalog(ctx context.Context, store artifact.Store, path string) (fineCatalog, *artifact.Ref, error) {
	var c fineCatalog
	var ref artifact.Ref
	if err := decodeCutFile(path, &ref); err != nil {
		return c, nil, err
	}
	if ref.Validate() != nil {
		return c, nil, errors.New("invalid finecut head")
	}
	c, err := artifact.ReadJSON[fineCatalog](ctx, store, ref, maxArtifact)
	if err != nil {
		return c, nil, err
	}
	if c.Schema != fineCatalogSchema || len(c.Versions) == 0 || len(c.Versions) > 256 || c.Active < 0 || c.Active >= len(c.Versions) || len(c.Used) > 4096 {
		return c, nil, errors.New("invalid finecut catalog")
	}
	for i, v := range c.Versions {
		if !fineLayout(v.Layout) || (i == 0 && (v.Layout != "explain" || v.Parent != -1)) || (i > 0 && (v.Parent < 0 || v.Parent >= i || c.Versions[v.Parent].Layout == v.Layout)) {
			return c, nil, errors.New("invalid finecut version lineage")
		}
	}
	return c, &ref, nil
}

func publishFineCatalog(ctx context.Context, store artifact.Store, path string, expected *artifact.Ref, c fineCatalog) (artifact.Ref, error) {
	var zero artifact.Ref
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return zero, err
	}
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return zero, err
	}
	defer os.Remove(path + ".lock")
	defer lock.Close()
	_, actual, err := loadFineCatalog(ctx, store, path)
	if expected == nil {
		if !errors.Is(err, os.ErrNotExist) {
			return zero, errors.New("finecut catalog already exists or is invalid")
		}
	} else if err != nil || actual == nil || *actual != *expected {
		return zero, errors.New("stale finecut evaluation")
	}
	c.Previous = expected
	ref, err := saveJSON(ctx, store, c)
	if err != nil {
		return zero, err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".finecut-*")
	if err != nil {
		return zero, err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(ref)
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return zero, err
	}
	return ref, os.Rename(f.Name(), path)
}

type fineCase struct {
	Source string `json:"source"`
	ASR    string `json:"asr"`
	Title  string `json:"title"`
}

type fineRun struct {
	Plan     artifact.Ref `json:"plan"`
	Render   artifact.Ref `json:"render"`
	Speech   artifact.Ref `json:"speech"`
	Video    string       `json:"video"`
	VideoSHA string       `json:"video_sha256"`
}

type finePair struct {
	Source    string  `json:"source"`
	SHA       string  `json:"source_sha256"`
	Baseline  fineRun `json:"baseline"`
	Candidate fineRun `json:"candidate"`
}

type fineEvaluation struct {
	Schema    string       `json:"schema"`
	Catalog   artifact.Ref `json:"catalog"`
	Baseline  int          `json:"baseline"`
	Candidate fineVersion  `json:"candidate"`
	Rollback  bool         `json:"rollback"`
	Pairs     []finePair   `json:"pairs"`
}

type fineVisual struct {
	VideoSHA string   `json:"video_sha256"`
	Issues   []string `json:"issues"`
}

type fineReview struct {
	Evaluation artifact.Ref `json:"evaluation"`
	Cases      []struct {
		SHA       string     `json:"source_sha256"`
		Baseline  fineVisual `json:"baseline"`
		Candidate fineVisual `json:"candidate"`
	} `json:"cases"`
}

// An explicit empty issue list is a review; a missing list is not. The
// first two defects are hard failures, style mismatch is a preference loss.
func fineVisualScore(v fineVisual, sha string) (bool, int, error) {
	if sha == "" || v.VideoSHA != sha || v.Issues == nil {
		return false, 0, errors.New("missing or mismatched visual review")
	}
	seen := map[string]bool{}
	pass := true
	for _, issue := range v.Issues {
		if seen[issue] {
			return false, 0, errors.New("duplicate visual issue")
		}
		seen[issue] = true
		switch issue {
		case "caption_unreadable", "subject_occluded":
			pass = false
		case "style_mismatch":
		default:
			return false, 0, errors.New("unknown visual issue")
		}
	}
	return pass, len(v.Issues), nil
}

func fineExecute(ctx context.Context, store artifact.Store, source string, transcript artifact.Ref, title, layout, root, python, model string, h videoingest.HyperFrames) (fineRun, error) {
	var r fineRun
	p, err := compileHFPlan(ctx, store, source, transcript, nil, title, layout)
	if err != nil {
		return r, err
	}
	r.Plan, err = saveJSON(ctx, store, p)
	if err != nil {
		return r, err
	}
	if err := os.Mkdir(root, 0700); err != nil {
		return r, err
	}
	result, err := renderHFPlan(ctx, store, r.Plan, p, source, filepath.Join(root, "render"), h)
	if err != nil {
		return r, err
	}
	r.Render, err = saveJSON(ctx, store, result)
	if err != nil {
		return r, err
	}
	r.Video, r.VideoSHA = filepath.Join(root, "render", "final.mp4"), result.Receipt.VideoSHA256
	original, err := artifact.ReadJSON[videoingest.Speech](ctx, store, transcript, maxArtifact)
	if err != nil {
		return r, err
	}
	r.Speech, _, err = localVideoASR(ctx, store, python, model, r.Video, root, "final", original.Language)
	return r, err
}

// Rebuild the plan and recheck actual source/output hashes and transcript
// agreement. Missing or changed evidence is not a quality regression.
func verifyFinePairInputs(ctx context.Context, store artifact.Store, p finePair) error {
	a, err := artifact.ReadJSON[hfPlanRecord](ctx, store, p.Baseline.Plan, maxArtifact)
	if err != nil {
		return err
	}
	b, err := artifact.ReadJSON[hfPlanRecord](ctx, store, p.Candidate.Plan, maxArtifact)
	if err != nil {
		return err
	}
	if a.Transcript != b.Transcript || a.Plan.Title != b.Plan.Title || a.Media != nil || b.Media != nil {
		return errors.New("finecut pair must share the identical source transcript and title")
	}
	return nil
}

func verifyFineRun(ctx context.Context, store artifact.Store, pair finePair, r fineRun, layout string) (bool, error) {
	p, err := artifact.ReadJSON[hfPlanRecord](ctx, store, r.Plan, maxArtifact)
	if err != nil || p.Plan.Layout != layout || p.Plan.SourceSHA256 != pair.SHA {
		return false, errors.New("finecut plan provenance mismatch")
	}
	rebuilt, err := compileHFPlan(ctx, store, pair.Source, p.Transcript, nil, p.Plan.Title, layout)
	if err != nil || !sameRecipeJSON(p, rebuilt) {
		return false, errors.New("finecut plan no longer matches source")
	}
	render, err := artifact.ReadJSON[hfRenderRecord](ctx, store, r.Render, maxArtifact)
	if err != nil || render.Plan != r.Plan || render.Receipt.VideoSHA256 != r.VideoSHA || render.Receipt.Version != videoingest.HyperFramesVersion {
		return false, errors.New("finecut render provenance mismatch")
	}
	a, err := artifact.ReadJSON[videoingest.Speech](ctx, store, p.Transcript, maxArtifact)
	if err != nil {
		return false, err
	}
	b, err := artifact.ReadJSON[videoingest.Speech](ctx, store, r.Speech, maxArtifact)
	if err != nil {
		return false, err
	}
	check, err := videoingest.ReviewPresentationSpeech(ctx, pair.Source, r.Video, videoingest.FFmpegToolchain{}, render.Receipt, a, b)
	return check.Status == "retained_text_agrees_with_output_asr", err
}

func runFineCutRuntime(command string, args []string) error {
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	head := fs.String("catalog", "data/finecut-runtime.json", "private catalog head")
	dir := fs.String("artifacts", "data/artifacts", "private artifact store")
	suite := fs.String("suite", "", "2..8 clean source/ASR/title cases")
	layout := fs.String("candidate", "", "candidate layout")
	rollback := fs.Bool("rollback-test", false, "compare active child with approved parent")
	output := fs.String("output", "", "new evaluation directory")
	python := fs.String("python", "python3", "local Python")
	model := fs.String("model-dir", "", "local faster-whisper model")
	exe := fs.String("hf-executable", "", "absolute trusted HyperFrames executable")
	entry := fs.String("hf-entry", "", "absolute trusted CLI entry")
	reviewPath := fs.String("review", "", "explicit visual review JSON")
	autoVisual := fs.Bool("auto-visual", false, "reconcile with scoped automatic pixel gates only")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("unexpected finecut arguments")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Hour)
	defer cancel()
	store, err := artifact.NewFilesystem(*dir, maxArtifact)
	if err != nil {
		return err
	}
	emit := func(v any) error { return json.NewEncoder(os.Stdout).Encode(v) }
	if command == "finecut-runtime-init" {
		ref, err := publishFineCatalog(ctx, store, *head, nil, fineCatalog{Schema: fineCatalogSchema, Versions: []fineVersion{{Layout: "explain", Parent: -1}}, Action: "init"})
		if err != nil {
			return err
		}
		return emit(ref)
	}
	c, ref, err := loadFineCatalog(ctx, store, *head)
	if err != nil {
		return err
	}
	if command == "finecut-runtime-status" {
		return emit(c)
	}
	if command == "finecut-runtime-discard" {
		if c.Action != "pending_review" && c.Action != "evaluating" && c.Action != "training" {
			return errors.New("no pending finecut evaluation")
		}
		c.Action = "discarded"
		updated, err := publishFineCatalog(ctx, store, *head, ref, c)
		if err != nil {
			return err
		}
		return emit(updated)
	}
	if command == "finecut-runtime-evaluate" || command == "finecut-runtime-propose" {
		training := command == "finecut-runtime-propose"
		if c.Action == "pending_review" || c.Action == "evaluating" || c.Action == "training" {
			return errors.New("reconcile or discard the pending evaluation first")
		}
		if *suite == "" || *output == "" || *model == "" || (training && (*rollback || *layout != "")) || (!training && (*rollback == (*layout != ""))) {
			return errors.New("require suite, output, local model and candidate or rollback-test")
		}
		if *layout == "auto" {
			if c.Action != "proposed" || c.Evidence == nil || c.Previous == nil {
				return errors.New("fresh training proposal required")
			}
			proposal, err := artifact.ReadJSON[fineProposal](ctx, store, *c.Evidence, maxArtifact)
			if err != nil || proposal.Schema != "agentfactory.finecut-proposal/v1" || proposal.Catalog != *c.Previous || proposal.Active != c.Active || proposal.Selected == "" || proposal.Selected != fineTrainingChoice(proposal.Trials) {
				return errors.New("no eligible training proposal")
			}
			*layout = proposal.Selected
		}
		base := c.Active
		child := fineVersion{Layout: *layout, Parent: base}
		if *rollback {
			child = c.Versions[c.Active]
			base = child.Parent
		}
		if !training && (base < 0 || !fineLayout(child.Layout) || child.Layout == c.Versions[base].Layout) {
			return errors.New("invalid finecut comparison")
		}
		var cases []fineCase
		if err := decodeCutFile(*suite, &cases); err != nil {
			return err
		}
		if len(cases) < 2 || len(cases) > 8 || len(c.Used)+len(cases) > 4096 {
			return errors.New("require 2..8 independent source cases")
		}
		h := videoingest.HyperFrames{Executable: *exe, Entry: *entry}
		if err := h.CheckVersion(ctx); err != nil {
			return err
		}
		root, err := filepath.Abs(*output)
		if err != nil {
			return err
		}
		if err := os.Mkdir(root, 0700); err != nil {
			return err
		}
		prepared, err := prepareFineCases(ctx, store, &c, cases)
		if err != nil {
			return err
		}
		c.Action = "evaluating"
		if training {
			c.Action = "training"
		}
		c.Evidence = nil
		reserved, err := publishFineCatalog(ctx, store, *head, ref, c)
		if err != nil {
			return err
		}
		ref = &reserved
		if training {
			proposal, err := trainFineProposal(ctx, store, c, reserved, prepared, root, *python, *model, h)
			if err != nil {
				return err
			}
			pr, err := saveJSON(ctx, store, proposal)
			if err != nil {
				return err
			}
			if err := writeLocalVideoJSON(filepath.Join(root, "proposal.json"), proposal); err != nil {
				return err
			}
			c.Action, c.Evidence = "proposed", &pr
			if _, err := publishFineCatalog(ctx, store, *head, ref, c); err != nil {
				return err
			}
			return emit(pr)
		}
		e := fineEvaluation{Schema: fineEvaluationSchema, Catalog: *ref, Baseline: base, Candidate: child, Rollback: *rollback}
		for i, item := range prepared {
			p := finePair{Source: item.source, SHA: item.sha}
			p.Baseline, err = fineExecute(ctx, store, item.source, item.transcript, item.title, c.Versions[base].Layout, filepath.Join(root, fmt.Sprintf("%02d-base", i)), *python, *model, h)
			if err != nil {
				return err
			}
			p.Candidate, err = fineExecute(ctx, store, item.source, item.transcript, item.title, child.Layout, filepath.Join(root, fmt.Sprintf("%02d-child", i)), *python, *model, h)
			if err != nil {
				return err
			}
			e.Pairs = append(e.Pairs, p)
		}
		er, err := saveJSON(ctx, store, e)
		if err != nil {
			return err
		}
		if err := writeLocalVideoJSON(filepath.Join(root, "evaluation.json"), e); err != nil {
			return err
		}
		c.Action, c.Evidence = "pending_review", &er
		if _, err := publishFineCatalog(ctx, store, *head, ref, c); err != nil {
			return err
		}
		return emit(er)
	}
	if command != "finecut-runtime-reconcile" || (*autoVisual == (*reviewPath != "")) {
		return errors.New("unknown finecut command or missing review")
	}
	var review fineReview
	if *autoVisual {
		if c.Evidence == nil {
			return errors.New("no pending evaluation")
		}
		review.Evaluation = *c.Evidence
	} else if err := decodeCutFile(*reviewPath, &review); err != nil {
		return err
	}
	e, err := artifact.ReadJSON[fineEvaluation](ctx, store, review.Evaluation, maxArtifact)
	if err != nil || e.Schema != fineEvaluationSchema || c.Action != "pending_review" || c.Evidence == nil || *c.Evidence != review.Evaluation || c.Previous == nil || e.Catalog != *c.Previous || len(e.Pairs) < 2 || len(e.Pairs) > 8 || (!*autoVisual && len(e.Pairs) != len(review.Cases)) {
		return errors.New("invalid, stale or incomplete finecut evaluation")
	}
	if e.Baseline < 0 || e.Baseline >= len(c.Versions) || !fineLayout(e.Candidate.Layout) || e.Candidate.Parent != e.Baseline || e.Candidate.Layout == c.Versions[e.Baseline].Layout || (e.Rollback && c.Versions[c.Active] != e.Candidate) || (!e.Rollback && c.Active != e.Baseline) {
		return errors.New("finecut comparison lineage mismatch")
	}
	seen := map[string]bool{}
	for _, sha := range c.Used {
		seen[sha] = true
	}
	reviewed := map[string]bool{}
	pairs := []productioncycle.RuntimePair{}
	machine := [][2]finevisual.Report{}
	discourseEvidence := []*fineDiscoursePair{}
	for i, p := range e.Pairs {
		if p.SHA == "" || !seen[p.SHA] || reviewed[p.SHA] || (!*autoVisual && review.Cases[i].SHA != p.SHA) {
			return errors.New("unreserved, duplicate or mismatched finecut review case")
		}
		reviewed[p.SHA] = true
		if err := verifyFinePairInputs(ctx, store, p); err != nil {
			return err
		}
		b, err := verifyFineRun(ctx, store, p, p.Baseline, c.Versions[e.Baseline].Layout)
		if err != nil {
			return err
		}
		d, err := verifyFineRun(ctx, store, p, p.Candidate, e.Candidate.Layout)
		if err != nil {
			return err
		}
		bm, err := measureFineRun(ctx, store, p, p.Baseline)
		if err != nil {
			return err
		}
		dm, err := measureFineRun(ctx, store, p, p.Candidate)
		if err != nil {
			return err
		}
		machine = append(machine, [2]finevisual.Report{bm, dm})
		discourse, err := fineDiscourse(ctx, store, p)
		if err != nil {
			return err
		}
		discourseEvidence = append(discourseEvidence, discourse)
		bl, dl := fineLoss(bm, dm, discourse)
		bp, dp := bm.Passed, dm.Passed
		if !*autoVisual {
			v := review.Cases[i]
			hp, hl, err := fineVisualScore(v.Baseline, p.Baseline.VideoSHA)
			if err != nil {
				return err
			}
			cp, cl, err := fineVisualScore(v.Candidate, p.Candidate.VideoSHA)
			if err != nil {
				return err
			}
			bp, dp = bp && hp, dp && cp
			bl, dl = bl+hl, dl+cl
		}
		pairs = append(pairs, productioncycle.RuntimePair{ID: p.SHA, BaselinePassed: b && bp, CandidatePassed: d && dp, BaselineLoss: bl, CandidateLoss: dl})
	}
	if len(c.Used) > 4096 {
		return errors.New("finecut source history exhausted")
	}
	c.Action = productioncycle.DecideRuntimePairs(pairs, len(e.Pairs), e.Rollback)
	switch c.Action {
	case "promote":
		if len(c.Versions) >= 256 {
			return errors.New("finecut history exhausted")
		}
		c.Versions = append(c.Versions, e.Candidate)
		c.Active = len(c.Versions) - 1
	case "rollback":
		c.Active = e.Baseline
	case "retain_active":
	default:
		return errors.New("incomplete finecut comparison")
	}
	evidence, err := saveJSON(ctx, store, struct {
		Review    fineReview                    `json:"review"`
		Pairs     []productioncycle.RuntimePair `json:"pairs"`
		Decision  string                        `json:"decision"`
		Machine   [][2]finevisual.Report        `json:"machine"`
		AutoOnly  bool                          `json:"auto_only"`
		Discourse []*fineDiscoursePair          `json:"discourse"`
	}{review, pairs, c.Action, machine, *autoVisual, discourseEvidence})
	if err != nil {
		return err
	}
	c.Evidence = &evidence
	updated, err := publishFineCatalog(ctx, store, *head, ref, c)
	if err != nil {
		return err
	}
	return emit(updated)
}
