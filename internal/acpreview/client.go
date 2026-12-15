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
	// OutputLimit bounds bytes received through ACP message chunks. It does not
	// configure or increase the agent model's generated-token budget.
	OutputLimit int
}

type Result struct {
	Text        string
	StopReason  string
	SessionID   string
	Usage       *acp.Usage
	Turn        int
	Chunks      int
	Messages    int
	OutputBytes int
}

// Capabilities reports media types advertised by the ACP agent. Probe starts
// the configured host, initializes ACP and opens a session, but sends no prompt.
type Capabilities struct {
	Image bool
	Audio bool
}

func Probe(ctx context.Context, cfg Config) (Capabilities, error) {
	r, err := openSession(ctx, ctx, cfg, nil)
	if err != nil {
		return Capabilities{}, err
	}
	defer r.close()
	return Capabilities{Image: r.caps.Image, Audio: r.caps.Audio}, nil
}

// Run preserves the existing text-only entry point.
func Run(ctx context.Context, cfg Config, prompt string) (Result, error) {
	return RunMedia(ctx, cfg, prompt, nil)
}

// RunMedia negotiates image/audio support before sending private evidence.
// Unsupported media never falls back to text-only review.
func RunMedia(ctx context.Context, cfg Config, prompt string, media []Attachment) (Result, error) {

	stage := NewStage(ctx, 1)
	defer stage.Close()
	return stage.run(ctx, cfg, prompt, media)
}

// Stage belongs to one sequential planning loop. Its lifetime spans the
// individual decision deadlines. Never share a stage across reviewers.
type Stage struct {
	lifetime       context.Context
	maxTurns, turn int
	runner         *sessionRunner
}
type sessionRunner struct {
	conn   *acp.ClientSideConnection
	client *reviewClient
	id     acp.SessionId
	caps   acp.PromptCapabilities
	close  func()
}

func NewStage(ctx context.Context, maxTurns int) *Stage {
	return &Stage{lifetime: ctx, maxTurns: maxTurns}
}
func (s *Stage) Close() {
	if s.runner != nil {
		s.runner.close()
		s.runner = nil
	}
	s.turn = 0
}
func (s *Stage) Text(ctx context.Context, cfg Config, prompt string) (Result, error) {
	return s.run(ctx, cfg, prompt, nil)
}
func (s *Stage) run(ctx context.Context, cfg Config, prompt string, media []Attachment) (Result, error) {
	if strings.TrimSpace(prompt) == "" || len(prompt) > maxMessageBytes {
		return Result{}, errors.New("invalid ACP prompt")
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if s.runner == nil {
		r, err := openSession(ctx, s.lifetime, cfg, media)
		if err != nil {
			return Result{}, err
		}
		s.runner = r
	}
	s.turn++
	result, err := s.runner.prompt(ctx, prompt, media, s.turn)
	if err != nil || s.turn >= s.maxTurns {
		s.Close()
	}
	return result, err
}
func openSession(ctx, lifetime context.Context, cfg Config, media []Attachment) (*sessionRunner, error) {
	ready := false
	var result *sessionRunner
	if strings.TrimSpace(cfg.Command) == "" {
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
	processCtx, cancel := context.WithCancel(lifetime)
	defer func() {
		if !ready {
			cancel()
		}
	}()
	stopSetup := context.AfterFunc(ctx, cancel)
	defer stopSetup()
	cmd := exec.CommandContext(processCtx, cfg.Command, cfg.Args...)
	cmd.Dir = cwd
	cmd.Stderr = io.Discard
	cmd.WaitDelay = time.Second
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return result, err
	}
	defer func() {
		if !ready {
			stdin.Close()
		}
	}()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return result, err
	}
	defer func() {
		if !ready {
			stdout.Close()
		}
	}()
	if err := cmd.Start(); err != nil {
		return result, fmt.Errorf("start ACP agent: %w", err)
	}
	closeProcess := func() {
		cancel()
		_ = stdin.Close()
		_ = stdout.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}
	defer func() {
		if !ready {
			closeProcess()
		}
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
	caps := init.AgentCapabilities.PromptCapabilities
	for _, a := range media {
		if a.Type == "audio/wav" && !caps.Audio || a.Type == "image/jpeg" && !caps.Image {
			return result, fmt.Errorf("ACP agent did not advertise %s input", a.Type)
		}
	}
	session, err := conn.NewSession(ctx, acp.NewSessionRequest{Cwd: cwd, McpServers: []acp.McpServer{}})
	if err != nil {
		return result, fmt.Errorf("ACP session/new: %w", err)
	}
	if session.SessionId == "" {
		return result, errors.New("ACP session/new returned empty sessionId")
	}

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

	ready = true
	return &sessionRunner{conn, client, session.SessionId, init.AgentCapabilities.PromptCapabilities, closeProcess}, nil
}
func (r *sessionRunner) prompt(ctx context.Context, prompt string, media []Attachment, turn int) (Result, error) {
	stopTurn := context.AfterFunc(ctx, r.client.cancel)
	defer stopTurn()
	result := Result{SessionID: string(r.id), Turn: turn}
	blocks, err := promptBlocks(prompt, media, r.caps)
	if err != nil {
		return result, err
	}
	client := r.client
	client.mu.Lock()
	client.output.Reset()
	client.session = r.id
	client.messageID = ""
	client.haveMessage = false
	client.messages = 0
	client.chunks = 0
	client.mu.Unlock()
	request := acp.PromptRequest{SessionId: r.id, Prompt: blocks}
	encoded, err := json.Marshal(request)
	if err != nil || len(encoded) > 9<<20 {
		return result, errors.New("ACP encoded prompt exceeds wire budget")
	}
	response, err := r.conn.Prompt(ctx, request)
	client.mu.Lock()
	defer client.mu.Unlock()
	client.session = ""
	result.Usage = response.Usage
	if client.err != nil {
		return result, client.err
	}
	if err != nil {
		return result, fmt.Errorf("ACP session/prompt: %w", err)
	}
	result.Text, result.StopReason = client.output.String(), string(response.StopReason)
	result.Chunks, result.Messages, result.OutputBytes = client.chunks, client.messages, client.output.Len()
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
	mu          sync.Mutex
	session     acp.SessionId
	messageID   string
	haveMessage bool
	messages    int
	chunks      int
	output      bytes.Buffer
	limit       int
	err         error
	cancel      context.CancelFunc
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
	if p.Update.AgentMessageChunk.MessageId != nil {
		id := *p.Update.AgentMessageChunk.MessageId
		if c.messageID != "" && id != c.messageID {
			// ACP chunks append within a message. A changed messageId starts a
			// new message; keep the latest complete agent message for JSON calls.
			c.output.Reset()
			c.messages++
		} else if !c.haveMessage {
			c.messages++
		}
		c.messageID = id
		c.haveMessage = true
	} else if !c.haveMessage {
		c.messages++
		c.haveMessage = true
	}
	text := p.Update.AgentMessageChunk.Content.Text.Text
	if len(text) > c.limit-c.output.Len() {
		c.err = errors.New("ACP output exceeds limit")
		c.cancel()
		return c.err
	}
	c.output.WriteString(text)
	c.chunks++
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
