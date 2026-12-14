package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/liangyt123/agentfactory/mcpclient"
	"github.com/liangyt123/stepharbor/plugins/workflow"
	"github.com/liangyt123/stepharbor/src/dag"
)

type decisionBridge struct {
	stageTurns          int
	slots               chan struct{}
	text, review, audio func(context.Context, string, string) (json.RawMessage, error)
}

func connectDecisionBridge(ctx context.Context, path string, p *decisionProvider) (func() error, error) {
	var cfg struct {
		Command, Revision, Tool, AudioTool, Transport string
		Args                                          []string
		Parallel                                      int
		ACP                                           *acpDecisionConfig
	}
	raw, err := readDecision(path)
	if err != nil {
		return nil, err
	}
	if err = decodeDecision(raw, &cfg); err != nil {
		return nil, err
	}
	if p == nil || p.kind != "external" || p.bridge != nil || cfg.Parallel < 1 || cfg.Parallel > 8 {
		return nil, errors.New("decision bridge requires external autonomous execution and parallel 1..8")
	}
	b := &decisionBridge{slots: make(chan struct{}, cfg.Parallel)}
	if cfg.ACP != nil {
		b.stageTurns = cfg.ACP.StageTurns
		if b.stageTurns == 0 {
			b.stageTurns = 2
		}
		b.text, err = acpDecisionCall(*cfg.ACP)
		if err != nil {
			return nil, err
		}
	}
	if cfg.Transport == "acp" {
		if b.text == nil || cfg.Command != "" || cfg.Revision != "" || cfg.Tool != "" || cfg.AudioTool != "" || len(cfg.Args) != 0 {
			return nil, errors.New("ACP-only bridge requires ACP config and no MCP fields")
		}
		b.review, b.audio = b.text, b.text
		p.bridge = b
		return func() error { return nil }, nil
	}
	if (cfg.Transport != "" && cfg.Transport != "mcp") || cfg.Tool == "" || cfg.Revision == "" {
		return nil, errors.New("decision MCP requires revision and tool")
	}
	c, err := mcpclient.Connect(ctx, mcpclient.Config{Name: "decision", Revision: cfg.Revision, Transport: mcpclient.TransportStdio, Command: cfg.Command, Args: cfg.Args, Timeout: min(p.wait, 5*time.Minute), MaxResponseBytes: decisionLimit})
	if err != nil {
		return nil, err
	}
	for i, name := range []string{cfg.Tool, cfg.AudioTool} {
		if name == "" {
			continue
		}
		r := workflow.NewRegistry()
		if err := c.RegisterWorkflowCapability(r, mcpclient.WorkflowBinding{Tool: name, Capability: "decision.review"}); err != nil {
			c.Close()
			return nil, err
		}
		d := r.Descriptors()[0]
		invoke := func(ctx context.Context, path, hash string) (json.RawMessage, error) {
			args, _ := json.Marshal(map[string]string{"request_path": path, "request_sha256": hash})
			result, err := r.Execute(ctx, dag.Task[workflow.Invocation, workflow.Result]{ID: hash, GraphID: "decision", Input: workflow.Invocation{WorkflowID: "decision", WorkflowVersion: "v1", WorkflowDigest: hash, Capability: d.Name, CapabilityVersion: d.Version, Input: args}})
			if err != nil {
				return nil, err
			}
			var packet struct {
				Response json.RawMessage `json:"structuredContent"`
			}
			if json.Unmarshal(result.Output, &packet) != nil || len(packet.Response) == 0 {
				return nil, errors.New("missing MCP structured decision")
			}
			return packet.Response, nil
		}
		if i == 0 {
			b.review = invoke
		} else {
			b.audio = invoke
		}
	}
	p.bridge = b
	return c.Close, nil
}

func (b *decisionBridge) dispatch(ctx context.Context, path, hash string, media []decisionAttachment) error {
	call := b.review
	if len(media) == 0 && b.text != nil {
		call = b.text
	}
	for _, a := range media {
		if a.Type == "audio/wav" {
			call = b.audio
		}
	}
	if call == nil {
		return errors.New("audio review uncertain: no authorized audio tool")
	}
	select {
	case b.slots <- struct{}{}:
		defer func() { <-b.slots }()
	case <-ctx.Done():
		return ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := checkDecisionMedia(dir, media); err != nil {
		return err
	}
	raw, err := readDecision(path)
	if err != nil || digest(raw) != hash {
		return errors.New("changed decision request")
	}
	response := filepath.Join(dir, "response.json")
	if _, err := os.Lstat(response); !os.IsNotExist(err) {
		return errors.New("decision response already present or inaccessible")
	}
	if err := writeDecision(filepath.Join(dir, "dispatch.json"), map[string]string{"request_sha256": hash}); err != nil {
		return err
	}
	result, err := call(ctx, path, hash)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return writeDecision(response, result)
}
