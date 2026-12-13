package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"github.com/liangyt123/agentfactory/productioncycle"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// The technical skill lifecycle is a finite StepHarbor DAG. The trusted local
// provider owns encoded-media measurements and catalog artifacts, not scheduling.
func runDirectorSkill(args []string) error {
	return runDirectorSkillTo(args, os.Stdout, nil)
}

func runDirectorSkillTo(args []string, resultWriter io.Writer, expectedHead *string) error {
	fs := flag.NewFlagSet("director-skill-cycle", flag.ContinueOnError)
	catalog := fs.String("catalog", "", "private catalog directory")
	suite := fs.String("suite", "", "synthetic fixture suite JSON")
	output := fs.String("output", "", "private new or checkpointed run directory")
	provider := fs.String("provider", "", "absolute trusted provider")
	python := fs.String("python", "", "absolute trusted Python executable")
	font := fs.String("font", "", "absolute trusted font for joint transition-caption qualification")
	rollback := fs.Bool("rollback-test", false, "evaluate active child against parent")
	resume := fs.Bool("resume", false, "resume completed checkpoints")
	checkpoint := fs.String("checkpoint-after", "", "optional bounded stop after develop or holdout")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *catalog == "" || *suite == "" || *output == "" || !filepath.IsAbs(*provider) || !filepath.IsAbs(*python) {
		return errors.New("require -catalog -suite -output -provider -python")
	}
	if *font != "" && !filepath.IsAbs(*font) {
		return errors.New("font must be absolute")
	}
	root, err := filepath.Abs(*catalog)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		return err
	}
	lock, err := os.OpenFile(filepath.Join(root, "writer.lock"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer func() { lock.Close(); os.Remove(lock.Name()) }()
	if expectedHead != nil && !*resume {
		current, err := directorMonitorHead(root)
		if err != nil {
			return err
		}
		if current != *expectedHead {
			return errors.New("catalog head changed before skill reservation")
		}
	}
	prov, err := filepath.EvalSymlinks(*provider)
	if err != nil {
		return err
	}
	digest, err := directorProviderDigest(prov)
	if err != nil {
		return err
	}
	out, err := filepath.Abs(*output)
	if err != nil {
		return err
	}
	su, err := filepath.Abs(*suite)
	if err != nil {
		return err
	}
	if !*resume {
		if err = os.Mkdir(out, 0700); err != nil {
			return err
		}
	} else if st, e := os.Stat(out); e != nil || !st.IsDir() {
		return errors.New("resume output missing")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	initial, _ := json.Marshal(map[string]any{"catalog": root, "font": *font, "suite": su, "output": out, "provider_sha256": digest, "rollback": *rollback, "resume": *resume, "promotion_allowed": false})
	stages := []string{"skill-reserve", "skill-develop", "skill-holdout", "skill-reconcile", "skill-publish"}
	switch *checkpoint {
	case "":
	case "develop":
		stages = stages[:2]
	case "holdout":
		stages = stages[:3]
	default:
		return errors.New("invalid checkpoint stage")
	}

	invoke := func(ctx context.Context, stage string, raw json.RawMessage) (json.RawMessage, error) {
		if now, e := directorProviderDigest(prov); e != nil || now != digest {
			return nil, errors.New("provider changed")
		}
		cmd := exec.CommandContext(ctx, *python, "-I", filepath.Join(prov, "director_skill_cycle.py"), stage)
		cmd.Stdin = bytes.NewReader(raw)
		cmd.Stderr = os.Stderr
		stdout, e := cmd.Output()
		if e != nil {
			return nil, fmt.Errorf("%s: %w", stage, e)
		}
		var next map[string]json.RawMessage
		if len(stdout) > directorStateLimit || json.Unmarshal(stdout, &next) != nil || directorString(next, "provider_sha256") != digest || directorString(next, "catalog") != root || directorString(next, "output") != out || string(next["promotion_allowed"]) != "false" {
			return nil, errors.New("invalid skill stage output")
		}
		if now, e := directorProviderDigest(prov); e != nil || now != digest {
			return nil, errors.New("provider changed during stage")
		}
		if stage == "skill-develop" || stage == "skill-reconcile" {
			var terminal bool
			_ = json.Unmarshal(next["terminal"], &terminal)
			if !terminal {
				var rollback bool
				_ = json.Unmarshal(next["rollback"], &rollback)
				if stage == "skill-develop" {
					if !rollback {
						d, e := directorSkillPolicy(next["development"], false)
						if e != nil {
							return nil, e
						}
						directorSet(next, "development_decision", d)
					}
				} else {
					if !rollback {
						d, e := directorSkillPolicy(next["development"], false)
						if e != nil {
							return nil, e
						}
						if d != directorString(next, "development_decision") {
							return nil, errors.New("development decision mismatch")
						}
						if d != "promote" {
							directorSet(next, "decision", "retain_active_development")
						}
					}
					if rollback || directorString(next, "development_decision") == "promote" {
						d, e := directorSkillPolicy(next["holdout"], rollback)
						if e != nil {
							return nil, e
						}
						directorSet(next, "decision", d)
					}
				}
			}
			return json.Marshal(next)
		}
		return json.RawMessage(stdout), nil
	}
	p, handlers := directorCycleGraph(stages, invoke)
	result, _, err := executeBoundProductionTimed(ctx, p, "director", productionValues{"state": initial}, handlers, 5*time.Minute)
	if err != nil {
		return err
	}
	return json.NewEncoder(resultWriter).Encode(json.RawMessage(result[stages[len(stages)-1]]["state"]))
}

func directorSkillPolicy(raw json.RawMessage, rollback bool) (string, error) {
	var rows []struct {
		ID       string `json:"id"`
		Baseline struct {
			Passed bool `json:"passed"`
			Loss   int  `json:"loss"`
		} `json:"baseline"`
		Candidate struct {
			Passed bool `json:"passed"`
			Loss   int  `json:"loss"`
		} `json:"candidate"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		return "", err
	}
	pairs := make([]productioncycle.RuntimePair, 0, len(rows))
	for _, r := range rows {
		pairs = append(pairs, productioncycle.RuntimePair{ID: r.ID, BaselinePassed: r.Baseline.Passed, CandidatePassed: r.Candidate.Passed, BaselineLoss: r.Baseline.Loss, CandidateLoss: r.Candidate.Loss})
	}
	d := productioncycle.DecideRuntimePairs(pairs, len(rows), rollback)
	if d == "incomplete" {
		return "", errors.New("incomplete skill evidence")
	}
	return d, nil
}
