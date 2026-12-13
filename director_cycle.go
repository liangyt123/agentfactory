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
	"sort"
	"strings"
	"time"
)

const directorStateLimit = 32 << 10

type directorStageFunc func(context.Context, string, json.RawMessage) (json.RawMessage, error)

// Each invocation is a finite StepHarbor DAG. External review is a durable
// handoff, not a worker waiting on a chat session. No model controls commands.
func directorCycleGraph(stages []string, invoke directorStageFunc) (recipeProposal, []productionHandler) {
	fields := []recipeField{contractField("state", "object")}
	p := recipeProposal{Inputs: fields}
	var handlers []productionHandler
	for i, stage := range stages {
		stage := stage
		binding := recipeBinding{Input: "state", Source: "request", Output: "state"}
		var parents []string
		if i > 0 {
			parents = []string{stages[i-1]}
			binding.Source, binding.StepID = "step_output", parents[0]
		}
		p.Steps = append(p.Steps, recipeStep{ID: stage, Owner: "plugin", Execution: "tool", CapabilityID: stage,
			Inputs: fields, Outputs: fields, DependsOn: parents, Bindings: []recipeBinding{binding}})
		handlers = append(handlers, productionHandler{Descriptor: productionCapabilityDescriptor{
			Domain: "director", ID: stage, Version: "v1", Purpose: "Execute a trusted offline director stage", Inputs: fields, Outputs: fields},
			Execute: func(ctx context.Context, in productionValues) (productionValues, error) {
				out, err := invoke(ctx, stage, in["state"])
				if err != nil {
					return nil, err
				}
				return productionValues{"state": out}, nil
			}})
	}
	return p, handlers
}

func readDirectorState(path string) (map[string]json.RawMessage, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, directorStateLimit+1))
	var out map[string]json.RawMessage
	if err != nil || len(raw) > directorStateLimit || json.Unmarshal(raw, &out) != nil || out == nil {
		return nil, errors.New("invalid bounded director state")
	}
	return out, nil
}

func directorString(s map[string]json.RawMessage, key string) string {
	var out string
	_ = json.Unmarshal(s[key], &out)
	return out
}

func directorSet(s map[string]json.RawMessage, key string, value any) {
	s[key], _ = json.Marshal(value)
}

// Resolve the provider once. A local operator explicitly chooses this trusted
// code; model responses are only input JSON and cannot change these paths.
func directorProviderDigest(provider string) (string, error) {
	h := sha256.New()
	entries, err := os.ReadDir(provider)
	if err != nil {
		return "", err
	}
	var names []string
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".py") {
			if !entry.Type().IsRegular() {
				return "", errors.New("provider module must be a regular file")
			}
			names = append(names, entry.Name())
		}
	}
	if len(names) < 6 || len(names) > 128 {
		return "", errors.New("invalid provider module count")
	}
	sort.Strings(names)
	for _, name := range names {
		f, err := os.Open(filepath.Join(provider, name))
		if err != nil {
			return "", err
		}
		_, _ = io.WriteString(h, name+"\x00")
		n, err := io.Copy(h, io.LimitReader(f, 1<<20+1))
		_ = f.Close()
		if err != nil || n <= 0 || n > 1<<20 {
			return "", errors.New("invalid director provider module")
		}
		_, _ = io.WriteString(h, "\x00")
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func directorContained(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func runDirectorCycle(args []string) error {
	fs := flag.NewFlagSet("director-cycle", flag.ContinueOnError)
	from := fs.String("state", "", "initial or completed private stage state JSON")
	output := fs.String("output", "", "new private stage directory within state workspace")
	provider := fs.String("provider", "", "absolute trusted Python provider directory")
	python := fs.String("python", "", "absolute trusted Python executable")
	response := fs.String("response", "", "external review response JSON, only for pending review")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 || *from == "" || *output == "" || !filepath.IsAbs(*provider) || !filepath.IsAbs(*python) {
		return errors.New("require -state, -output, absolute -provider and -python")
	}
	s, err := readDirectorState(*from)
	if err != nil {
		return err
	}
	root, err := filepath.EvalSymlinks(directorString(s, "workspace"))
	if err != nil || !filepath.IsAbs(root) {
		return errors.New("state requires an absolute existing workspace")
	}
	out, err := filepath.Abs(*output)
	if err != nil {
		return err
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(out))
	if err != nil {
		return err
	}
	out = filepath.Join(parent, filepath.Base(out))
	if !directorContained(root, out) {
		return errors.New("output must be inside workspace")
	}
	prov, err := filepath.EvalSymlinks(*provider)
	if err != nil {
		return err
	}
	digest, err := directorProviderDigest(prov)
	if err != nil {
		return err
	}
	if prior := directorString(s, "provider_sha256"); prior != "" && prior != digest {
		return errors.New("provider changed since the completed stage; start a new run")
	}
	status := directorString(s, "status")
	var stages []string
	if strings.HasPrefix(status, "auto_") {
		stages, err = directorAutoStages(s)
		if err != nil {
			return err
		}
	} else {
		switch status {
		case "render_pending":
			stages = []string{"render", "request"}
		case "request_pending":
			stages = []string{"request"}
		case "awaiting_external_review":
			stages = []string{"apply", "render", "request"}
			if *response == "" {
				return errors.New("pending external review requires -response")
			}
		default:
			return errors.New("state is not a resumable production stage")
		}
	}
	if status != "awaiting_external_review" && *response != "" {
		return errors.New("response is only permitted for a pending external review")
	}
	if *response != "" {
		path, err := filepath.Abs(*response)
		if err != nil {
			return err
		}
		directorSet(s, "response", path)
	}
	directorSet(s, "workspace", root)
	directorSet(s, "output", out)
	directorSet(s, "provider_sha256", digest)
	directorSet(s, "promotion_allowed", false)
	if err := os.Mkdir(out, 0700); err != nil {
		return err
	}
	initial, err := json.Marshal(s)
	if err != nil || len(initial) > directorStateLimit {
		return errors.New("director input exceeds limit")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Minute)
	defer cancel()
	invoke := func(ctx context.Context, stage string, raw json.RawMessage) (json.RawMessage, error) {
		if now, err := directorProviderDigest(prov); err != nil || now != digest {
			return nil, errors.New("trusted director provider changed")
		}
		if strings.HasPrefix(stage, "auto-gaps-") {
			next, err := directorResearchGapStage(ctx, stage, raw)
			if err != nil {
				return nil, err
			}
			if len(next) > directorStateLimit {
				return nil, errors.New("research state exceeds limit")
			}
			if err = writeDirectorCheckpoint(filepath.Join(out, "stage-"+stage+".json"), next); err != nil {
				return nil, err
			}
			return next, nil
		}
		script := "director_cycle.py"
		if strings.HasPrefix(stage, "auto-") {
			script = "director_auto.py"
		}
		if strings.HasPrefix(stage, "auto-experiment-") {
			script = "director_experiment.py"
		}
		cmd := exec.CommandContext(ctx, *python, "-I", filepath.Join(prov, script), stage, "--provider", prov)
		cmd.Stdin = bytes.NewReader(raw)
		cmd.Stderr = os.Stderr
		stdout, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("director stage %s failed: %w", stage, err)
		}
		var next map[string]json.RawMessage
		if len(stdout) > directorStateLimit || json.Unmarshal(stdout, &next) != nil || next == nil ||
			directorString(next, "provider_sha256") != digest || directorString(next, "workspace") != root || directorString(next, "output") != out ||
			string(next["promotion_allowed"]) != "false" {
			return nil, errors.New("invalid director stage output")
		}
		if now, err := directorProviderDigest(prov); err != nil || now != digest {
			return nil, errors.New("trusted director provider changed during stage")
		}
		// Completed stage checkpoints are immutable, private and independently
		// resumable in a new run directory. A partial stage is not a checkpoint.
		if err := writeDirectorCheckpoint(filepath.Join(out, "stage-"+stage+".json"), stdout); err != nil {
			return nil, err
		}
		return json.RawMessage(stdout), nil
	}
	p, handlers := directorCycleGraph(stages, invoke)
	results, _, err := executeBoundProductionTimed(ctx, p, "director", productionValues{"state": initial}, handlers, 30*time.Minute)
	if err != nil {
		return err
	}
	last := results[stages[len(stages)-1]]["state"]
	if err := writeDirectorCheckpoint(filepath.Join(out, "state.json"), last); err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(json.RawMessage(last))
}

func writeDirectorCheckpoint(path string, raw []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if _, err := f.Write(raw); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}
