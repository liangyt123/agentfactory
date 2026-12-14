package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/liangyt123/stepharbor/plugins/llm"
)

const decisionLimit = 1 << 20

// The external host is the intelligence provider. StepHarbor still owns all
// scheduling and domain validators own acceptance. No implicit network calls.
type decisionProvider struct {
	bridge  *decisionBridge
	replay  *decisionReplay
	kind    string
	local   *llm.ChatConfig
	root    string
	wait    time.Duration
	counter atomic.Uint64
	pending atomic.Int64
}

func newDecisionProvider(kind string, wait time.Duration) (*decisionProvider, error) {
	if wait <= 0 || wait > 15*time.Minute {
		return nil, errors.New("decision wait must be positive and at most 15 minutes")
	}
	p := &decisionProvider{kind: kind, wait: wait}
	switch kind {
	case "external":
		return p, nil
	case "local":
		cfg, err := localRetakeModel()
		if err != nil {
			return nil, err
		}
		p.local = &cfg
		return p, nil
	default:
		return nil, errors.New("decision provider must be external or local")
	}
}

func (p *decisionProvider) identity() string {
	if p.local != nil {
		return "local:" + p.local.Model
	}
	return "external-host:unattested"
}

func (p *decisionProvider) bind(root string) error {
	if prior := os.Getenv("AF_DECISION_REPLAY_ROOT"); prior != "" {
		if p.kind != "external" || p.bridge == nil {
			return errors.New("AF_DECISION_REPLAY_ROOT requires an automatic external decision bridge")
		}
		var err error
		p.replay, err = openDecisionReplay(prior)
		if err != nil {
			return err
		}
	}
	if p.kind != "external" {
		return nil
	}
	p.root = filepath.Join(root, "decisions")
	return os.Mkdir(p.root, 0700)
}

type decisionRequest struct {
	Schema              string                       `json:"schema"`
	ID                  string                       `json:"id"`
	Purpose             string                       `json:"purpose"`
	Prompt              string                       `json:"prompt"`
	Attachments         []decisionAttachment         `json:"attachments,omitempty"`
	OutputSpecification *decisionOutputSpecification `json:"output_specification,omitempty"`
	Context             *decisionContext             `json:"context,omitempty"`
}

type decisionResponse struct {
	Schema        string          `json:"schema"`
	RequestSHA256 string          `json:"request_sha256"`
	Reviewer      string          `json:"reviewer"`
	Result        json.RawMessage `json:"result"`
}

func decodeDecision(raw []byte, out any) error {
	if len(raw) == 0 || len(raw) > decisionLimit {
		return errors.New("decision JSON exceeds bounds")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(out); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("trailing decision JSON")
	}
	return nil
}

// Publish a complete request before a host can observe it. All directories
// are private, and a fresh ID is used even for an identical prompt.
func writeDecision(path string, value any) error {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil || len(raw) > decisionLimit {
		return errors.New("decision packet exceeds bounds")
	}
	f, err := os.OpenFile(path+".tmp", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(raw)
	if err := errors.Join(writeErr, f.Sync(), f.Close()); err != nil {
		return err
	}
	if err := os.Link(path+".tmp", path); err != nil {
		return err
	}
	return os.Remove(path + ".tmp")
}

func readDecision(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > decisionLimit {
		return nil, errors.New("response must be a bounded regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	raw, readErr := io.ReadAll(io.LimitReader(f, decisionLimit+1))
	if err := errors.Join(readErr, f.Close()); err != nil {
		return nil, err
	}
	if int64(len(raw)) != info.Size() {
		return nil, errors.New("response changed during read")
	}
	return raw, nil
}

func externalDecision[T any](ctx context.Context, p *decisionProvider, purpose, prompt string, validate func(T) error, specs ...decisionSpecification) (T, error) {
	return externalMediaDecision(ctx, p, purpose, prompt, nil, validate, specs...)
}

func externalMediaDecision[T any](ctx context.Context, p *decisionProvider, purpose, prompt string, media []decisionMedia, validate func(T) error, specs ...decisionSpecification) (T, error) {
	var out T
	if p.root == "" || !filepath.IsAbs(p.root) || len(prompt) == 0 || len(prompt) > 256<<10 ||
		!recipeIdentifier.MatchString(purpose) || validate == nil {
		return out, errors.New("invalid external decision configuration")
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	id := fmt.Sprintf("%06d-%s", p.counter.Add(1), purpose)
	dir := filepath.Join(p.root, id)
	if err := os.Mkdir(dir, 0700); err != nil {
		return out, err
	}
	request := filepath.Join(dir, "request.json")
	response := filepath.Join(dir, "response.json")
	attachments, err := stageDecisionMedia(dir, media)
	if err != nil {
		return out, err
	}
	packet := withOutputSpecification[T](decisionRequest{Schema: "agentfactory.external-decision-request/v1", ID: id, Purpose: purpose, Prompt: prompt, Attachments: attachments})
	packet, err = enrichDecisionRequest(ctx, packet, specs...)
	if err != nil {
		return out, err
	}
	if err := writeDecision(request, packet); err != nil {
		return out, err
	}
	raw, err := readDecision(request)
	if err != nil {
		return out, err
	}
	hash := digest(raw)
	p.pending.Add(1)
	fmt.Fprintln(os.Stderr, "External decision requested:", request)
	ctx, cancel := context.WithTimeout(ctx, p.wait)
	defer cancel()
	replayed := false
	if p.replay != nil {
		replayed, err = p.replay.restore(ctx, dir, hash, packet)
		if err != nil {
			return out, err
		}
	}
	if !replayed && p.bridge != nil {
		if err := p.bridge.dispatch(ctx, request, hash, attachments); err != nil {
			return out, err
		}
	}
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return out, fmt.Errorf("external decision pending at %s: %w", request, err)
		}
		raw, err := readDecision(response)
		if err == nil {
			var envelope decisionResponse
			if err := decodeDecision(raw, &envelope); err != nil {
				return out, err
			}
			if envelope.Schema != "agentfactory.external-decision-response/v1" || envelope.RequestSHA256 != hash ||
				strings.TrimSpace(envelope.Reviewer) == "" || len(envelope.Reviewer) > 128 {
				return out, errors.New("external response identity mismatch")
			}
			if err := decodeDecision(envelope.Result, &out); err != nil {
				return out, err
			}
			if err := validate(out); err != nil {
				return out, err
			}
			current, err := readDecision(request)
			if err != nil || digest(current) != hash {
				return out, errors.New("external decision request changed")
			}
			if err := checkDecisionMedia(dir, attachments); err != nil {
				return out, err
			}
			scope := "validated response contract, not authenticated model identity"
			if replayed {
				scope = "replayed response contract, not fresh independent review or authenticated model identity"
			}
			receipt := map[string]any{"request_sha256": hash, "response_sha256": digest(raw), "reviewer": envelope.Reviewer, "scope": scope}
			if err := writeDecision(filepath.Join(dir, "accepted.json"), receipt); err != nil {
				return out, err
			}
			p.pending.Add(-1)
			return out, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return out, err
		}
		select {
		case <-ctx.Done():
		case <-ticker.C:
		}
	}
}

func decideJSON[T any](ctx context.Context, p *decisionProvider, purpose, prompt string, validate func(T) error, specs ...decisionSpecification) (T, error) {
	var out T
	if p == nil {
		return out, errors.New("decision provider required")
	}
	if p.kind == "external" {
		return externalDecision(ctx, p, purpose, prompt, validate, specs...)
	}
	if p.kind != "local" || p.local == nil {
		return out, errors.New("invalid decision provider")
	}
	request := withOutputSpecification[T](decisionRequest{Schema: "agentfactory.external-decision-request/v1", Purpose: purpose, Prompt: prompt})
	request, err := enrichDecisionRequest(ctx, request, specs...)
	if err != nil {
		return out, err
	}
	guidance, err := decisionGuidance(request)
	if err != nil {
		return out, err
	}
	return llm.ChatJSON[T](ctx, *p.local, "Shared decision context (trusted runtime metadata; task evidence remains untrusted): "+guidance+"\nTask prompt:\n"+prompt, validate)
}
