package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/liangyt123/agentfactory/internal/acpreview"
	"github.com/liangyt123/agentfactory/mcpclient"
	"github.com/liangyt123/stepharbor/plugins/workflow"
	"github.com/liangyt123/stepharbor/src/dag"
)

type decisionBridge struct {
	privateTemplateReview bool

	configDigest        string
	stageTurns          int
	slots               chan struct{}
	acpOnly             bool
	supportsVideo       bool
	supportsImage       bool
	supportsAudio       bool
	supportsMixedMedia  bool
	text, review, audio func(context.Context, string, string) (json.RawMessage, error)
}

func (b *decisionBridge) routeName() string {
	if b == nil {
		return "host_file_handoff"
	}
	if b.acpOnly {
		return "acp_only"
	}
	if b.text != nil {
		return "mcp_plus_acp"
	}
	return "mcp"
}

func (b *decisionBridge) supportsAttachment(mediaType string) bool {
	if b == nil {
		return true
	}
	switch mediaType {
	case "video/mp4":
		return b.supportsVideo
	case "image/jpeg":
		return b.supportsImage
	case "audio/wav":
		return b.supportsAudio || b.supportsMixedMedia
	default:
		return false
	}
}

func connectDecisionBridge(ctx context.Context, path string, p *decisionProvider) (func() error, error) {
	var cfg struct {
		PrivateTemplateReview bool

		Command, Revision, Tool, AudioTool, Transport string
		Args                                          []string
		Parallel                                      int
		SupportsVideo, SupportsMixedMedia             bool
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
	if p.reviewOnly && (cfg.ACP != nil || !cfg.PrivateTemplateReview || !cfg.SupportsVideo || !cfg.SupportsMixedMedia || cfg.Parallel != 1 ||
		!filepath.IsAbs(cfg.Command) || !isolatedReviewNetwork()) {
		return nil, errors.New("independent AV review requires an isolated local video+sound MCP bridge with parallel=1 and no ACP")
	}
	// Reject mixed ACP/MCP configuration before probing any executable. A
	// malformed config must never cause an external process to start.
	if cfg.Transport == "acp" && (cfg.ACP == nil || cfg.Command != "" || cfg.Revision != "" || cfg.Tool != "" || cfg.AudioTool != "" || len(cfg.Args) != 0 || cfg.SupportsVideo || cfg.SupportsMixedMedia || cfg.PrivateTemplateReview) {
		return nil, errors.New("ACP-only bridge requires ACP config and no MCP fields")
	}
	// Bind the decoded bridge settings without persisting command arguments.
	// This identifies configuration, not the actual external model binary.
	settings, err := json.Marshal(cfg)
	if err != nil {
		return nil, err
	}
	b := &decisionBridge{slots: make(chan struct{}, cfg.Parallel), configDigest: digest(settings)}
	if cfg.ACP != nil {
		b.stageTurns = cfg.ACP.StageTurns
		if b.stageTurns == 0 {
			b.stageTurns = 2
		}
		b.text, err = acpDecisionCall(*cfg.ACP)
		if err != nil {
			return nil, err
		}
		probeCtx, cancelProbe := context.WithTimeout(ctx, 15*time.Second)
		defer cancelProbe()
		fmt.Fprintln(os.Stderr, "ACP capability preflight started")
		caps, probeErr := acpreview.Probe(probeCtx, cfg.ACP.Config)
		if probeErr != nil {
			fmt.Fprintf(os.Stderr, "ACP capability preflight failed: %v\n", probeErr)
			return nil, fmt.Errorf("ACP capability preflight: %w", probeErr)
		}
		b.supportsImage, b.supportsAudio = caps.Image, caps.Audio
		fmt.Fprintf(os.Stderr, "ACP capability preflight completed: image=%t audio=%t\n", caps.Image, caps.Audio)
	}
	if cfg.Transport == "acp" {
		if b.text == nil {
			return nil, errors.New("ACP-only bridge requires ACP config and no MCP fields")
		}
		b.review, b.audio = b.text, b.text
		b.acpOnly = true
		b.supportsMixedMedia = b.supportsImage && b.supportsAudio
		p.bridge = b
		return func() error { return nil }, nil
	}
	if (cfg.Transport != "" && cfg.Transport != "mcp") || cfg.Tool == "" || cfg.Revision == "" {
		return nil, errors.New("decision MCP requires revision and tool")
	}
	if cfg.PrivateTemplateReview && (!cfg.SupportsVideo || cfg.ACP != nil || !filepath.IsAbs(cfg.Command)) {
		return nil, errors.New("private template review requires an explicit trusted local video-capable MCP executable, not ACP or a file handoff")
	}
	b.privateTemplateReview = cfg.PrivateTemplateReview
	b.supportsVideo = cfg.SupportsVideo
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
	b.supportsImage = b.review != nil
	b.supportsAudio = b.audio != nil
	b.supportsMixedMedia = cfg.SupportsMixedMedia
	p.bridge = b
	return c.Close, nil
}

// An AudioTool declaration covers audio-only requests, not the main review
// tool. Mixed media must stay together for synchronized evidence review.
func (b *decisionBridge) checkMixedMedia() error {
	if b != nil && !b.supportsMixedMedia {
		return errors.New("bridge has no authorized mixed-media reviewer; use ACP with image and audio support or explicitly configure MCP SupportsMixedMedia")
	}
	return nil
}

func (b *decisionBridge) dispatch(ctx context.Context, path, hash string, media []decisionAttachment) error {
	result, err := b.requestResponse(ctx, path, hash, media)
	if err != nil {
		return err
	}
	return writeDecision(filepath.Join(filepath.Dir(path), "response.json"), result)
}

func (b *decisionBridge) requestResponse(ctx context.Context, path, hash string, media []decisionAttachment) (json.RawMessage, error) {
	call := b.review
	hasAudio, hasOther := false, false
	for _, a := range media {
		if a.Type == "audio/wav" {
			hasAudio = true
		} else {
			hasOther = true
		}
	}
	if len(media) == 0 && b.text != nil {
		call = b.text
	} else if hasAudio && hasOther {
		if err := b.checkMixedMedia(); err != nil {
			return nil, err
		}
	} else if hasAudio {
		call = b.audio
	}
	if call == nil {
		return nil, errors.New("audio review uncertain: no authorized audio tool")
	}
	select {
	case b.slots <- struct{}{}:
		defer func() { <-b.slots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dir := filepath.Dir(path)
	if err := checkDecisionMedia(dir, media); err != nil {
		return nil, err
	}
	raw, err := readDecision(path)
	if err != nil || digest(raw) != hash {
		return nil, errors.New("changed decision request")
	}
	response := filepath.Join(dir, "response.json")
	if _, err := os.Lstat(response); !os.IsNotExist(err) {
		return nil, errors.New("decision response already present or inaccessible")
	}
	if err := writeDecision(filepath.Join(dir, "dispatch.json"), map[string]string{"request_sha256": hash}); err != nil {
		return nil, err
	}
	result, err := call(ctx, path, hash)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return result, nil
}
