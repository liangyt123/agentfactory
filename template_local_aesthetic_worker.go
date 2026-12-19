package main

import (
	"bufio"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/liangyt123/agentfactory/internal/storyplayback"
)

//go:embed tools/video/local-aesthetic-qwen.py
var qwenWorker string

type qwenSample struct {
	storyplayback.PhoneSample
	Path  string `json:"path"`
	Label string `json:"label"`
}

type qwenEnvironment struct {
	python string
	model  string
}

func checkedQwenEnvironment() (qwenEnvironment, error) {
	var q qwenEnvironment
	if !isolatedReviewNetwork() {
		return q, errors.New("local reviewer requires an isolated Linux namespace with only loopback")
	}
	q = qwenEnvironment{python: os.Getenv("AF_LOCAL_AESTHETIC_PYTHON"), model: os.Getenv("AF_LOCAL_AESTHETIC_MODEL")}
	if !filepath.IsAbs(q.python) || !filepath.IsAbs(q.model) {
		return q, errors.New("configure absolute AF_LOCAL_AESTHETIC_PYTHON and AF_LOCAL_AESTHETIC_MODEL paths")
	}
	for _, path := range []string{q.python, filepath.Join(q.model, "config.json"), filepath.Join(q.model, "tokenizer.json")} {
		st, err := os.Stat(path)
		if err != nil || !st.Mode().IsRegular() {
			return q, errors.New("local Python or approved model snapshot is missing")
		}
	}
	// Verify the complete published configuration, not only the tensor file.
	// These are publisher Git blob object IDs for the fixed HF revision.
	files := [][2]string{
		{"chat_template.json", "e49e75bdda104c8de941eb20e0b3765184fb27bc"},
		{"config.json", "0cd8c646eb55794594b14fefcd1d3acea5cc000f"},
		{"generation_config.json", "7bb37933d2d86e4ceaabcc6540be989658f238e9"},
		{"merges.txt", "20024bfe7c83998e9aeaf98a0cd6a2ce6306c2f0"},
		{"preprocessor_config.json", "2ea84a437d448ff71b08df68fdd949d5cc4ebb64"},
		{"tokenizer.json", "c6cc1014128b19d1fc46b1d30a23e3b1d35db421"},
		{"tokenizer_config.json", "d3d3763207692c78780f4bf42d4dadf49a5c8012"},
		{"video_preprocessor_config.json", "3ba673a5ad7d4d13f54155ecd38b2a94a6dac8fe"},
		{"vocab.json", "4783fe10ac3adce15ac8f358ef5462739852c569"},
	}
	for _, file := range files {
		path := filepath.Join(q.model, file[0])
		st, err := os.Stat(path)
		if err != nil || !st.Mode().IsRegular() || st.Size() < 1 || st.Size() > 8<<20 {
			return q, fmt.Errorf("official model configuration missing: %s", file[0])
		}
		raw, err := os.ReadFile(path)
		h := sha1.New()
		fmt.Fprintf(h, "blob %d%c", len(raw), 0)
		h.Write(raw)
		if err != nil || hex.EncodeToString(h.Sum(nil)) != file[1] {
			return q, fmt.Errorf("official model configuration changed: %s", file[0])
		}
	}
	weights, err := os.Open(filepath.Join(q.model, "model.safetensors"))
	if err != nil {
		return q, err
	}
	defer weights.Close()
	st, err := weights.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() != 4255140312 {
		return q, errors.New("unexpected official Qwen weights file size")
	}
	h := sha256.New()
	if _, err = io.Copy(h, weights); err != nil || hex.EncodeToString(h.Sum(nil)) != storyplayback.QwenWeights {
		return q, errors.New("official Qwen model digest mismatch")
	}
	return q, nil
}

type qwenProcess struct {
	cmd     *exec.Cmd
	send    io.WriteCloser
	receive *bufio.Scanner
}

func startQwen(ctx context.Context, q qwenEnvironment) (*qwenProcess, error) {
	cmd := exec.CommandContext(ctx, q.python, "-I", "-u", "-c", qwenWorker, q.model)
	// Do not inherit source-related environment, credentials or proxies.
	for _, key := range []string{"PATH", "LANG", "LD_LIBRARY_PATH", "SYSTEMROOT", "TMPDIR"} {
		if value, ok := os.LookupEnv(key); ok {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
	}
	cmd.Env = append(cmd.Env, "HF_HUB_OFFLINE=1", "TRANSFORMERS_OFFLINE=1", "HF_HUB_DISABLE_TELEMETRY=1")
	cmd.Stderr = os.Stderr
	p := &qwenProcess{cmd: cmd}
	var err error
	if p.send, err = cmd.StdinPipe(); err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		p.send.Close()
		return nil, err
	}
	p.receive = bufio.NewScanner(out)
	p.receive.Buffer(make([]byte, 4096), 112<<10)
	if err = cmd.Start(); err != nil {
		p.send.Close()
		out.Close()
		return nil, err
	}
	var ready struct {
		Ready      bool   `json:"ready"`
		ModelType  string `json:"model_type"`
		VisualOnly bool   `json:"visual_only"`
	}
	if !p.receive.Scan() || decodeDecision(p.receive.Bytes(), &ready) != nil || !ready.Ready || !ready.VisualOnly || ready.ModelType != "qwen3_vl" {
		p.close()
		return nil, errors.New("local Qwen runtime did not initialize the pinned visual-only model")
	}
	return p, nil
}

func (p *qwenProcess) close() {
	_ = p.send.Close()
	_ = p.cmd.Process.Kill()
	_ = p.cmd.Wait()
}

func (p *qwenProcess) ask(prompt string, samples []qwenSample, dest any) error {
	if len(samples) < 2 || len(samples) > 48 {
		return errors.New("inadequate or over-budget visual sample coverage")
	}
	b, err := json.Marshal(map[string]any{"prompt": prompt, "samples": samples})
	if err != nil || len(b) > 128<<10 {
		return errors.New("invalid local visual prompt")
	}
	if _, err = p.send.Write(append(b, '\n')); err != nil || !p.receive.Scan() {
		return errors.New("local visual inference interrupted")
	}
	var reply struct {
		Response     json.RawMessage `json:"response"`
		Error        string          `json:"error"`
		VisualTokens int             `json:"visual_tokens"`
	}
	if decodeDecision(p.receive.Bytes(), &reply) != nil || reply.Error != "" || reply.VisualTokens <= 0 ||
		reply.VisualTokens > 32768 || decodeDecision(reply.Response, dest) != nil {
		return errors.New("local visual model produced no verifiable structured observation: " + reply.Error)
	}
	return nil
}

func labeledSequence(role string, s []qwenSample) []qwenSample {
	out := append([]qwenSample(nil), s...)
	for i := range out {
		out[i].Label = fmt.Sprintf("%s FRAME %d (chronological)", role, out[i].Frame)
	}
	return out
}

func sortedUniqueFrames(v []int64, start, end int64) []int64 {
	sort.Slice(v, func(i, j int) bool { return v[i] < v[j] })
	var out []int64
	for _, at := range v {
		if at >= start && at < end && (len(out) == 0 || out[len(out)-1] != at) {
			out = append(out, at)
		}
	}
	return out
}

func latestMeaning(s string) bool {
	n := len([]rune(strings.TrimSpace(s)))
	return n >= 5 && n <= 350
}
