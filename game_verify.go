package main

import (
	"bytes"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

//go:embed runtimeverify/browser.cjs
var trustedBrowserVerifier string

var verifierImagePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9./:_-]{0,200}@sha256:[a-f0-9]{64}$`)
var verifierObservation = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)

type runtimeStep struct {
	Action     string `json:"action"`
	Key        string `json:"key,omitempty"`
	DurationMS int    `json:"duration_ms,omitempty"`
	Target     string `json:"target,omitempty"`
	Equals     string `json:"equals,omitempty"`
}

type runtimeCase struct {
	ID    string        `json:"id"`
	Steps []runtimeStep `json:"steps"`
}

type runtimeSuite struct {
	Cases []runtimeCase `json:"cases"`
}

type runtimeStepResult struct {
	Index    int    `json:"index"`
	Status   string `json:"status"`
	Observed string `json:"observed"`
}

type runtimeCaseResult struct {
	ID     string              `json:"id"`
	Status string              `json:"status"`
	Steps  []runtimeStepResult `json:"steps"`
}

type runtimeOutput struct {
	Results []runtimeCaseResult `json:"results"`
}

type runtimeReceipt struct {
	SchemaVersion string        `json:"schema_version"`
	Candidate     artifact.Ref  `json:"candidate"`
	Suite         artifact.Ref  `json:"suite"`
	Image         string        `json:"image"`
	HarnessSHA256 string        `json:"harness_sha256"`
	Status        string        `json:"status"`
	Results       runtimeOutput `json:"results"`
}

func runtimeKey(key string) bool {
	if len(key) == 1 && key[0] >= 'a' && key[0] <= 'z' {
		return true
	}
	switch key {
	case "ArrowUp", "ArrowDown", "ArrowLeft", "ArrowRight", "Enter", "Escape", "Space":
		return true
	}
	return false
}

func validateRuntimeSuite(suite runtimeSuite) error {
	if len(suite.Cases) < 1 || len(suite.Cases) > 8 {
		return errors.New("runtime suite requires 1..8 independently authored cases")
	}
	ids := map[string]bool{}
	total := 0
	for _, item := range suite.Cases {
		if !verifierObservation.MatchString(item.ID) || ids[item.ID] || len(item.Steps) < 2 || len(item.Steps) > 24 {
			return errors.New("invalid runtime case ID or step count")
		}
		ids[item.ID] = true
		total += len(item.Steps)
		if total > 64 {
			return errors.New("runtime suite exceeds 64 steps")
		}
		acted, asserted := false, false
		for _, step := range item.Steps {
			switch step.Action {
			case "press", "hold":
				if !runtimeKey(step.Key) || step.Target != "" || step.Equals != "" ||
					(step.Action == "press" && step.DurationMS != 0) ||
					(step.Action == "hold" && (step.DurationMS < 50 || step.DurationMS > 2000)) {
					return errors.New("invalid keyboard action")
				}
				acted = true
			case "click":
				if strings.TrimSpace(step.Target) == "" || len(step.Target) > 128 ||
					step.Key != "" || step.DurationMS != 0 || step.Equals != "" {
					return errors.New("invalid visible button action")
				}
				acted = true
			case "expect_text":
				if !verifierObservation.MatchString(step.Target) || strings.TrimSpace(step.Equals) == "" ||
					len(step.Equals) > 512 || step.Key != "" || step.DurationMS != 0 {
					return errors.New("invalid visible observation assertion")
				}
				if acted {
					asserted = true
				}
			default:
				return errors.New("unregistered browser action")
			}
		}
		if !asserted {
			return errors.New("case needs real user input followed by a visible assertion")
		}
	}
	return nil
}

func validateRuntimeOutput(suite runtimeSuite, out runtimeOutput) (string, error) {
	if len(out.Results) != len(suite.Cases) {
		return "", errors.New("verifier did not return every case")
	}
	status := "passed"
	for i, item := range suite.Cases {
		result := out.Results[i]
		if result.ID != item.ID || (result.Status != "passed" && result.Status != "failed") ||
			len(result.Steps) > len(item.Steps) {
			return "", errors.New("invalid verifier result")
		}
		if result.Status == "passed" && len(result.Steps) != len(item.Steps) {
			return "", errors.New("incomplete successful verifier result")
		}
		for j, step := range result.Steps {
			if step.Index != j || len(step.Observed) > 2048 || (step.Status != "passed" && step.Status != "failed") ||
				(step.Status == "failed" && (result.Status == "passed" || j != len(result.Steps)-1)) {
				return "", errors.New("invalid verifier step result")
			}
			if step.Status == "passed" && item.Steps[j].Action == "expect_text" && step.Observed != item.Steps[j].Equals {
				return "", errors.New("verifier assertion result does not match expected text")
			}
		}
		if result.Status == "failed" {
			status = "failed"
		}
	}
	return status, nil
}

func localDockerEndpoint() string {
	if runtime.GOOS == "windows" {
		return "npipe:////./pipe/dockerDesktopLinuxEngine"
	}
	return "unix:///var/run/docker.sock"
}

func dockerVerifierArgs(image, name string) []string {
	return []string{"--host", localDockerEndpoint(), "run", "--pull", "never", "--rm", "--name", name,
		"--network", "none", "--read-only", "--tmpfs", "/tmp:rw,nosuid,nodev,size=256m",
		"--cap-drop", "ALL", "--security-opt", "no-new-privileges=true",
		"--pids-limit", "256", "--memory", "768m", "--cpus", "1",
		"--user", "1000:1000", "--env", "HOME=/tmp", "--entrypoint", "node",
		"-i", image, "-e", trustedBrowserVerifier}
}

type boundedRuntimeBuffer struct {
	bytes.Buffer
	limit int
}

func (b *boundedRuntimeBuffer) Write(p []byte) (int, error) {
	if len(p) > b.limit-b.Len() {
		return 0, errors.New("verifier output limit exceeded")
	}
	return b.Buffer.Write(p)
}

func dockerLocalEnv() []string {
	var env []string
	for _, entry := range os.Environ() {
		key := strings.ToUpper(strings.SplitN(entry, "=", 2)[0])
		if !strings.HasPrefix(key, "DOCKER_") {
			env = append(env, entry)
		}
	}
	return env
}

func runIsolatedBrowser(ctx context.Context, image string, files map[string][]byte, suite runtimeSuite) (runtimeOutput, error) {
	var out runtimeOutput
	if !verifierImagePattern.MatchString(image) {
		return out, errors.New("an operator-approved, digest-pinned local verifier image is required")
	}
	if err := validateRuntimeSuite(suite); err != nil {
		return out, err
	}
	input, err := json.Marshal(struct {
		Files map[string][]byte `json:"files"`
		Suite runtimeSuite      `json:"suite"`
	}{files, suite})
	if err != nil || len(input) > 16<<20 {
		return out, errors.New("invalid or oversized verifier input")
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return out, err
	}
	name := "agentfactory-verify-" + hex.EncodeToString(nonce[:])
	docker, err := exec.LookPath("docker")
	if err != nil {
		return out, errors.New("local Docker executable is unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	defer func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		cleanup := exec.CommandContext(cleanupCtx, docker, "--host", localDockerEndpoint(), "rm", "-f", name)
		cleanup.Env = dockerLocalEnv()
		_ = cleanup.Run()
	}()
	cmd := exec.CommandContext(ctx, docker, dockerVerifierArgs(image, name)...)
	cmd.Env = dockerLocalEnv()
	cmd.Stdin = bytes.NewReader(input)
	stdout, stderr := &boundedRuntimeBuffer{limit: 512 << 10}, &boundedRuntimeBuffer{limit: 32 << 10}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Run(); err != nil {
		return out, fmt.Errorf("isolated browser execution incomplete: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(stdout.Bytes()))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&out); err != nil {
		return out, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return out, errors.New("trailing browser verifier output")
	}
	if _, err := validateRuntimeOutput(suite, out); err != nil {
		return out, err
	}
	return out, nil
}

type gameRuntimeVerifier func(context.Context, string, map[string][]byte, runtimeSuite) (runtimeOutput, error)

func verifyGameCandidate(ctx context.Context, store artifact.Store, candidate, suiteRef artifact.Ref, suite runtimeSuite, image string, verify gameRuntimeVerifier) (artifact.Ref, runtimeOutput, string, error) {
	var result runtimeOutput
	files, err := loadGameCandidateFiles(ctx, store, candidate)
	if err != nil {
		return artifact.Ref{}, result, "", err
	}
	result, err = verify(ctx, image, files, suite)
	if err != nil {
		return artifact.Ref{}, result, "", err
	}
	status, err := validateRuntimeOutput(suite, result)
	if err != nil {
		return artifact.Ref{}, result, "", err
	}
	receipt := runtimeReceipt{SchemaVersion: "agentfactory.runtime-receipt/v1", Candidate: candidate, Suite: suiteRef,
		Image: image, HarnessSHA256: digest([]byte(trustedBrowserVerifier)), Status: status, Results: result}
	ref, err := saveJSON(ctx, store, receipt)
	return ref, result, status, err
}

func readRuntimeSuite(path string) (runtimeSuite, error) {
	var suite runtimeSuite
	raw, err := readSource(path)
	if err != nil {
		return suite, err
	}
	if len(raw) > 128<<10 {
		return suite, errors.New("runtime suite exceeds size limit")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&suite); err != nil {
		return suite, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return suite, errors.New("trailing runtime suite data")
	}
	return suite, validateRuntimeSuite(suite)
}

func runGameVerify(args []string) error {
	fs := flag.NewFlagSet("game-verify", flag.ContinueOnError)
	from := fs.String("from", "", "game candidate reference")
	suitePath := fs.String("suite", "", "operator-authored private runtime suite")
	image := fs.String("image", "", "trusted local verifier image pinned by digest")
	artifactDir := fs.String("artifacts", "data/artifacts", "private artifact store")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 || *from == "" || *suitePath == "" || !verifierImagePattern.MatchString(*image) {
		return errors.New("game-verify requires -from, -suite and digest-pinned -image")
	}
	ref, err := parseRecipeArtifactRef(*from)
	if err != nil || ref == nil {
		return errors.New("invalid game candidate reference")
	}
	suite, err := readRuntimeSuite(*suitePath)
	if err != nil {
		return err
	}
	store, err := artifact.NewFilesystem(*artifactDir, maxArtifact)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	suiteRef, err := saveJSON(ctx, store, suite)
	if err != nil {
		return err
	}
	report, _, status, err := verifyGameCandidate(ctx, store, *ref, suiteRef, suite, *image, runIsolatedBrowser)
	if err != nil {
		return err
	}
	if err := json.NewEncoder(os.Stdout).Encode(report); err != nil {
		return err
	}
	if status != "passed" {
		return errors.New("runtime suite failed; receipt retained")
	}
	return nil
}
