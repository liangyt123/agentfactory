package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

const jointBaseline = "smooth-post"

var jointArms = []string{"smooth-post", "curve-post", "smooth-pre", "curve-pre"}

type jointObservation struct {
	ID       string `json:"id"`
	Passed   bool   `json:"passed"`
	Loss     int    `json:"loss"`
	VideoSHA string `json:"video_sha256"`
	Frames   int    `json:"frames"`
}

func jointCompare(raw json.RawMessage, candidate string, seeds []int) (string, int, error) {
	var all map[string][]jointObservation
	if err := json.Unmarshal(raw, &all); err != nil {
		return "", 0, err
	}
	base, child := all[jointBaseline], all[candidate]
	if len(base) != len(seeds) || len(child) != len(seeds) {
		return "", 0, errors.New("incomplete joint pairs")
	}
	rows := make([]map[string]any, 0, len(base))
	total := 0
	for i, a := range base {
		b := child[i]
		if a.ID != fmt.Sprint(seeds[i]) || a.ID != b.ID || a.Frames != 10 || b.Frames != 10 || a.Loss < 0 || a.Loss > 100000 || b.Loss < 0 || b.Loss > 100000 || !directorMonitorHash.MatchString(a.VideoSHA) || !directorMonitorHash.MatchString(b.VideoSHA) {
			return "", 0, errors.New("invalid joint receipt")
		}
		total += b.Loss
		rows = append(rows, map[string]any{"id": a.ID, "baseline": a, "candidate": b})
	}
	p, _ := json.Marshal(rows)
	d, e := directorSkillPolicy(p, false)
	return d, total, e
}

func jointSelect(raw json.RawMessage, seeds []int) (string, error) {
	best := jointBaseline
	bestLoss := 1 << 30
	for _, arm := range jointArms {
		d, loss, e := jointCompare(raw, arm, seeds)
		if e != nil {
			return "", e
		}
		if d == "promote" && loss < bestLoss {
			best, bestLoss = arm, loss
		}
	}
	return best, nil
}

func jointFileHash(path string) (string, error) {
	f, e := os.Open(path)
	if e != nil {
		return "", e
	}
	defer f.Close()
	h := sha256.New()
	if _, e = io.Copy(h, f); e != nil {
		return "", e
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func runDirectorJoint(args []string) error {
	fs := flag.NewFlagSet("director-joint-cycle", flag.ContinueOnError)
	suite := fs.String("suite", "", "synthetic development/holdout seed list")
	output := fs.String("output", "", "new private output directory")
	provider := fs.String("provider", "", "absolute trusted provider")
	python := fs.String("python", "", "absolute trusted Python executable")
	font := fs.String("font", "", "absolute trusted CJK font")
	if e := fs.Parse(args); e != nil {
		return e
	}
	if fs.NArg() != 0 || *suite == "" || *output == "" || !filepath.IsAbs(*provider) || !filepath.IsAbs(*python) || !filepath.IsAbs(*font) {
		return errors.New("require suite, output, absolute provider/python/font")
	}
	su, e := filepath.Abs(*suite)
	if e != nil {
		return e
	}
	out, e := filepath.Abs(*output)
	if e != nil {
		return e
	}
	prov, e := filepath.EvalSymlinks(*provider)
	if e != nil {
		return e
	}
	raw, e := readDecision(su)
	if e != nil {
		return e
	}
	var cases struct {
		Development []int `json:"development"`
		Holdout     []int `json:"holdout"`
	}
	if decodeDecision(raw, &cases) != nil || len(cases.Development) < 2 || len(cases.Development) > 4 || len(cases.Holdout) < 2 || len(cases.Holdout) > 4 {
		return errors.New("invalid joint suite")
	}
	seen := map[int]bool{}
	for _, n := range append(append([]int{}, cases.Development...), cases.Holdout...) {
		if n < 0 || n >= 1<<31 || seen[n] {
			return errors.New("reused or invalid seed")
		}
		seen[n] = true
	}
	sum := sha256.Sum256(raw)
	sh := hex.EncodeToString(sum[:])
	fh, e := jointFileHash(*font)
	if e != nil {
		return e
	}
	ph, e := directorProviderDigest(prov)
	if e != nil {
		return e
	}
	if e = os.Mkdir(out, 0700); e != nil {
		return e
	}
	initial, _ := json.Marshal(map[string]any{"suite": su, "suite_sha256": sh, "font": *font, "font_sha256": fh, "output": out, "provider_sha256": ph, "promotion_allowed": false})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	invoke := func(ctx context.Context, stage string, raw json.RawMessage) (json.RawMessage, error) {
		if h, e := directorProviderDigest(prov); e != nil || h != ph {
			return nil, errors.New("provider changed")
		}
		cmd := exec.CommandContext(ctx, *python, "-I", filepath.Join(prov, "director_joint_probe.py"), stage)
		cmd.Stdin = bytes.NewReader(raw)
		cmd.Stderr = os.Stderr
		b, e := cmd.Output()
		if e != nil {
			return nil, fmt.Errorf("%s: %w", stage, e)
		}
		if h, e := directorProviderDigest(prov); e != nil || h != ph {
			return nil, errors.New("provider changed")
		}
		var s map[string]json.RawMessage
		if len(b) > directorStateLimit || json.Unmarshal(b, &s) != nil || directorString(s, "output") != out || directorString(s, "suite_sha256") != sh || directorString(s, "font_sha256") != fh || directorString(s, "provider_sha256") != ph || string(s["promotion_allowed"]) != "false" {
			return nil, errors.New("invalid joint stage receipt")
		}
		switch stage {
		case "joint-develop":
			v, e := jointSelect(s["development"], cases.Development)
			if e != nil {
				return nil, e
			}
			directorSet(s, "selected", v)
		case "joint-holdout":
			selected, e := jointSelect(s["development"], cases.Development)
			if e != nil || selected != directorString(s, "selected") {
				return nil, errors.New("selection changed")
			}
			if _, _, e = jointCompare(s["holdout"], selected, cases.Holdout); e != nil {
				return nil, e
			}
		case "joint-reconcile":
			selected, e := jointSelect(s["development"], cases.Development)
			if e != nil || selected != directorString(s, "selected") || string(s["replayed"]) != "true" {
				return nil, errors.New("invalid joint replay")
			}
			d, _, e := jointCompare(s["holdout"], selected, cases.Holdout)
			if e != nil {
				return nil, e
			}
			status := "retain_baseline"
			if d == "promote" {
				status = "synthetic_joint_candidate"
			}
			directorSet(s, "decision", status)
			directorSet(s, "production_approved", false)
		}
		encoded, e := json.Marshal(s)
		if e != nil {
			return nil, e
		}
		if e = writeDirectorCheckpoint(filepath.Join(out, stage+".json"), encoded); e != nil {
			return nil, e
		}
		return encoded, nil
	}
	stages := []string{"joint-develop", "joint-holdout", "joint-reconcile"}
	p, h := directorCycleGraph(stages, invoke)
	results, _, e := executeBoundProductionTimed(ctx, p, "director", productionValues{"state": initial}, h, 5*time.Minute)
	if e != nil {
		return e
	}
	return json.NewEncoder(os.Stdout).Encode(json.RawMessage(results["joint-reconcile"]["state"]))
}
