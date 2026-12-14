// Package acpreview invokes an explicitly configured ACP agent over stdio.
// The client exposes no filesystem or terminal capabilities to the agent.
package acpreview

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/coder/acp-go-sdk"
)

const (
	defaultOutputLimit = 64 << 10
	maxMessageBytes    = 1 << 20
)

type Config struct {
	Command           string
	Args              []string
	Cwd               string
	Model             string
	ConfigOptionID    string
	ConfigOptionValue string
	OutputLimit       int
}

type Result struct {
	Text       string
	StopReason string
	SessionID  string
}

// Run preserves the existing text-only entry point.
func Run(ctx context.Context, cfg Config, prompt string) (Result, error) {
	return RunMedia(ctx, cfg, prompt, nil)
}

// RunMedia negotiates image/audio support before sending private evidence.
// Unsupported media never falls back to text-only review.
func RunMedia(ctx context.Context, cfg Config, prompt string, media []Attachment) (Result, error) {
	var result Result
	if strings.TrimSpace(cfg.Command) == "" || strings.TrimSpace(prompt) == "" || len(prompt) > maxMessageBytes {
		return result, errors.New("ACP command and bounded prompt are required")
	}
	limit := cfg.OutputLimit
	if limit == 0 {
		limit = defaultOutputLimit
	}
	if limit < 1 || limit > maxMessageBytes {
		return result, errors.New("ACP output limit must be 1..1048576 bytes")
	}
	if (cfg.ConfigOptionID == "") != (cfg.ConfigOptionValue == "") || (cfg.ConfigOptionID != "" && cfg.Model != "") {
		return result, errors.New("configure either an ACP model or a complete config option")
	}
	cwd := cfg.Cwd
	if cwd == "" {
		var err error
		cwd, err = os.Getwd()
		if err != nil {
			return result, err
		}
	}
	if !filepath.IsAbs(cwd) {
		return result, errors.New("ACP working directory must be absolute")
	}
	if err := validateMedia(media); err != nil {
		return result, err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, cfg.Command, cfg.Args...)
	cmd.Dir = cwd
	cmd.Stderr = io.Discard
	cmd.WaitDelay = time.Second
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return result, err
	}
	defer stdin.Close()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return result, err
	}
	defer stdout.Close()
	if err := cmd.Start(); err != nil {
		return result, fmt.Errorf("start ACP agent: %w", err)
	}
	defer func() {
		cancel()
		_ = stdin.Close()
		_ = stdout.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	client := &reviewClient{limit: limit, cancel: cancel}
	conn := acp.NewClientSideConnection(client, stdin, stdout)
	init, err := conn.Initialize(ctx, acp.InitializeRequest{
		ProtocolVersion: acp.ProtocolVersionNumber,
		ClientInfo:      &acp.Implementation{Name: "agentfactory", Version: "1"},
	})
	if err != nil {
		return result, fmt.Errorf("ACP initialize: %w", err)
	}
	if init.ProtocolVersion != acp.ProtocolVersionNumber {
		return result, fmt.Errorf("unsupported ACP protocol version %d", init.ProtocolVersion)
	}
	blocks, err := promptBlocks(prompt, media, init.AgentCapabilities.PromptCapabilities)
	if err != nil {
		return result, err
	}
	session, err := conn.NewSession(ctx, acp.NewSessionRequest{Cwd: cwd, McpServers: []acp.McpServer{}})
	if err != nil {
		return result, fmt.Errorf("ACP session/new: %w", err)
	}
	if session.SessionId == "" {
		return result, errors.New("ACP session/new returned empty sessionId")
	}
	result.SessionID = string(session.SessionId)
	if cfg.Model != "" || cfg.ConfigOptionID != "" {
		id, value, err := selectOption(cfg, session.ConfigOptions)
		if err != nil {
			return result, err
		}
		configured, err := conn.SetSessionConfigOption(ctx, acp.SetSessionConfigOptionRequest{ValueId: &acp.SetSessionConfigOptionValueId{
			SessionId: session.SessionId, ConfigId: id, Value: value,
		}})
		if err != nil {
			return result, fmt.Errorf("ACP session/set_config_option: %w", err)
		}
		confirmed := false
		for _, option := range configured.ConfigOptions {
			if option.Select != nil && option.Select.Id == id && option.Select.CurrentValue == value {
				confirmed = true
			}
		}
		if !confirmed {
			return result, errors.New("ACP agent did not confirm config selection")
		}
	}
	client.mu.Lock()
	client.session = session.SessionId
	client.mu.Unlock()
	request := acp.PromptRequest{SessionId: session.SessionId, Prompt: blocks}
	encoded, err := json.Marshal(request)
	if err != nil || len(encoded) > 9<<20 {
		return result, errors.New("ACP encoded prompt exceeds wire budget")
	}
	response, err := conn.Prompt(ctx, request)
	client.mu.Lock()
	defer client.mu.Unlock()
	if client.err != nil {
		return result, client.err
	}
	if err != nil {
		return result, fmt.Errorf("ACP session/prompt: %w", err)
	}
	result.Text, result.StopReason = client.output.String(), string(response.StopReason)
	if result.StopReason != "end_turn" || strings.TrimSpace(result.Text) == "" {
		return result, fmt.Errorf("ACP incomplete response (stop reason %q)", result.StopReason)
	}
	return result, nil
}

func promptBlocks(prompt string, media []Attachment, caps acp.PromptCapabilities) ([]acp.ContentBlock, error) {
	blocks := []acp.ContentBlock{acp.TextBlock(prompt)}
	for _, a := range media {
		blocks = append(blocks, acp.TextBlock("Evidence role: "+a.Role))
		switch a.Type {
		case "image/jpeg":
			if !caps.Image {
				return nil, errors.New("ACP agent did not advertise image input")
			}
			blocks = append(blocks, acp.ContentBlock{Image: &acp.ContentBlockImage{Type: "image", MimeType: a.Type, Data: base64.StdEncoding.EncodeToString(a.Bytes)}})
		case "audio/wav":
			if !caps.Audio {
				return nil, errors.New("ACP agent did not advertise audio input")
			}
			blocks = append(blocks, acp.ContentBlock{Audio: &acp.ContentBlockAudio{Type: "audio", MimeType: a.Type, Data: base64.StdEncoding.EncodeToString(a.Bytes)}})
		default:
			return nil, errors.New("ACP unsupported attachment")
		}
	}
	return blocks, nil
}

func selectOption(cfg Config, options []acp.SessionConfigOption) (acp.SessionConfigId, acp.SessionConfigValueId, error) {
	for _, option := range options {
		s := option.Select
		if s == nil {
			continue
		}
		value := cfg.ConfigOptionValue
		if cfg.Model != "" {
			if s.Category == nil || string(*s.Category) != "model" {
				continue
			}
			value = cfg.Model
		} else if string(s.Id) != cfg.ConfigOptionID {
			continue
		}
		matches := func(values []acp.SessionConfigSelectOption) bool {
			for _, v := range values {
				if string(v.Value) == value {
					return true
				}
			}
			return false
		}
		if s.Options.Ungrouped != nil && matches(*s.Options.Ungrouped) {
			return s.Id, acp.SessionConfigValueId(value), nil
		}
		if s.Options.Grouped != nil {
			for _, group := range *s.Options.Grouped {
				if matches(group.Options) {
					return s.Id, acp.SessionConfigValueId(value), nil
				}
			}
		}
	}
	return "", "", errors.New("ACP model/config option was not advertised by session/new")
}

type reviewClient struct {
	mu      sync.Mutex
	session acp.SessionId
	output  bytes.Buffer
	limit   int
	err     error
	cancel  context.CancelFunc
}

var _ acp.Client = (*reviewClient)(nil)

func (c *reviewClient) SessionUpdate(_ context.Context, p acp.SessionNotification) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return c.err
	}
	if c.session == "" || p.SessionId != c.session || p.Update.AgentMessageChunk == nil || p.Update.AgentMessageChunk.Content.Text == nil {
		return nil
	}
	text := p.Update.AgentMessageChunk.Content.Text.Text
	if len(text) > c.limit-c.output.Len() {
		c.err = errors.New("ACP output exceeds limit")
		c.cancel()
		return c.err
	}
	c.output.WriteString(text)
	return nil
}

func (*reviewClient) RequestPermission(context.Context, acp.RequestPermissionRequest) (acp.RequestPermissionResponse, error) {
	return acp.RequestPermissionResponse{Outcome: acp.RequestPermissionOutcome{Cancelled: &acp.RequestPermissionOutcomeCancelled{}}}, nil
}

var errCapability = errors.New("ACP client capability unavailable")

func (*reviewClient) ReadTextFile(context.Context, acp.ReadTextFileRequest) (acp.ReadTextFileResponse, error) {
	return acp.ReadTextFileResponse{}, errCapability
}
func (*reviewClient) WriteTextFile(context.Context, acp.WriteTextFileRequest) (acp.WriteTextFileResponse, error) {
	return acp.WriteTextFileResponse{}, errCapability
}
func (*reviewClient) CreateTerminal(context.Context, acp.CreateTerminalRequest) (acp.CreateTerminalResponse, error) {
	return acp.CreateTerminalResponse{}, errCapability
}
func (*reviewClient) KillTerminal(context.Context, acp.KillTerminalRequest) (acp.KillTerminalResponse, error) {
	return acp.KillTerminalResponse{}, errCapability
}
func (*reviewClient) TerminalOutput(context.Context, acp.TerminalOutputRequest) (acp.TerminalOutputResponse, error) {
	return acp.TerminalOutputResponse{}, errCapability
}
func (*reviewClient) ReleaseTerminal(context.Context, acp.ReleaseTerminalRequest) (acp.ReleaseTerminalResponse, error) {
	return acp.ReleaseTerminalResponse{}, errCapability
}
func (*reviewClient) WaitForTerminalExit(context.Context, acp.WaitForTerminalExitRequest) (acp.WaitForTerminalExitResponse, error) {
	return acp.WaitForTerminalExitResponse{}, errCapability
}
