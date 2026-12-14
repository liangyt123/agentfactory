// Package acpreview is a small, bounded ACP stdio client for invoking a
// configured coding-agent harness. It deliberately exposes no filesystem or
// terminal capabilities to the agent.
package acpreview

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"
)

const (
	protocolVersion    = 1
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

type rpcMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}
type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}
type inbound struct {
	msg rpcMessage
	err error
}

type client struct {
	cmd         *exec.Cmd
	stdin       io.WriteCloser
	out         chan inbound
	writeMu     sync.Mutex
	nextID      int
	outputLimit int
	output      bytes.Buffer
}

// Run starts a single ACP agent process, initializes one session, and returns
// only bounded agent_message_chunk text. The agent receives no client tools.
func Run(ctx context.Context, cfg Config, prompt string) (Result, error) {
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
	if cfg.ConfigOptionID != "" && cfg.Model != "" {
		return result, errors.New("configure either ACP model or config option, not both")
	}
	cmd := exec.Command(cfg.Command, cfg.Args...)
	if cfg.Cwd != "" {
		cmd.Dir = cfg.Cwd
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return result, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return result, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &limitedWriter{w: &stderr, n: 16 << 10}
	if err := cmd.Start(); err != nil {
		return result, fmt.Errorf("start ACP agent: %w", err)
	}
	c := &client{cmd: cmd, stdin: stdin, out: make(chan inbound, 16), outputLimit: limit}
	go c.readLoop(stdout)
	defer func() { _ = stdin.Close(); _ = cmd.Process.Kill(); _ = cmd.Wait() }()

	var init struct {
		ProtocolVersion int `json:"protocolVersion"`
	}
	if err := c.request(ctx, "initialize", map[string]any{
		"protocolVersion":    protocolVersion,
		"clientCapabilities": map[string]any{},
		"clientInfo":         map[string]string{"name": "agentfactory", "version": "1"},
	}, &init); err != nil {
		return result, fmt.Errorf("ACP initialize: %w", err)
	}
	if init.ProtocolVersion != protocolVersion {
		return result, fmt.Errorf("unsupported ACP protocol version %d", init.ProtocolVersion)
	}
	var session struct {
		SessionID     string `json:"sessionId"`
		ConfigOptions []struct {
			ID      string `json:"id"`
			Options []struct {
				Value string `json:"value"`
			} `json:"options"`
		} `json:"configOptions"`
	}
	if err := c.request(ctx, "session/new", map[string]any{"cwd": cfg.Cwd, "mcpServers": []any{}}, &session); err != nil {
		return result, fmt.Errorf("ACP session/new: %w", err)
	}
	if session.SessionID == "" {
		return result, errors.New("ACP session/new returned empty sessionId")
	}
	result.SessionID = session.SessionID
	if cfg.Model != "" {
		var ignored json.RawMessage
		if err := c.request(ctx, "session/set_model", map[string]any{"sessionId": session.SessionID, "modelId": cfg.Model}, &ignored); err != nil {
			return result, fmt.Errorf("ACP session/set_model: %w", err)
		}
	}
	if cfg.ConfigOptionID != "" {
		valid := false
		for _, option := range session.ConfigOptions {
			if option.ID == cfg.ConfigOptionID {
				for _, v := range option.Options {
					if v.Value == cfg.ConfigOptionValue {
						valid = true
					}
				}
			}
		}
		if !valid {
			return result, errors.New("ACP config option/value was not advertised by session/new")
		}
		var ignored json.RawMessage
		if err := c.request(ctx, "session/set_config_option", map[string]any{"sessionId": session.SessionID, "configId": cfg.ConfigOptionID, "value": cfg.ConfigOptionValue}, &ignored); err != nil {
			return result, fmt.Errorf("ACP session/set_config_option: %w", err)
		}
	}
	var promptResult struct {
		StopReason string `json:"stopReason"`
	}
	id, err := c.sendRequest("session/prompt", map[string]any{"sessionId": session.SessionID, "prompt": []any{map[string]string{"type": "text", "text": prompt}}})
	if err != nil {
		return result, err
	}
	for {
		select {
		case <-ctx.Done():
			_ = c.notify("$/cancel_request", map[string]any{"requestId": id})
			select {
			case <-c.out:
			case <-time.After(300 * time.Millisecond):
			}
			return result, ctx.Err()
		case event := <-c.out:
			if event.err != nil {
				return result, event.err
			}
			msg := event.msg
			if msg.Method != "" {
				if err := c.handleAgentMessage(msg, session.SessionID); err != nil {
					return result, err
				}
				continue
			}
			if !bytes.Equal(msg.ID, id) {
				continue
			}
			if msg.Error != nil {
				return result, fmt.Errorf("ACP session/prompt: %s (%d)", msg.Error.Message, msg.Error.Code)
			}
			if err := json.Unmarshal(msg.Result, &promptResult); err != nil {
				return result, fmt.Errorf("decode ACP prompt result: %w", err)
			}
			result.Text, result.StopReason = c.output.String(), promptResult.StopReason
			return result, nil
		}
	}
}

func (c *client) request(ctx context.Context, method string, params, result any) error {
	id, err := c.sendRequest(method, params)
	if err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case event := <-c.out:
			if event.err != nil {
				return event.err
			}
			if event.msg.Method != "" {
				if err := c.handleAgentMessage(event.msg, ""); err != nil {
					return err
				}
				continue
			}
			if !bytes.Equal(event.msg.ID, id) {
				continue
			}
			if event.msg.Error != nil {
				return fmt.Errorf("%s: %s (%d)", method, event.msg.Error.Message, event.msg.Error.Code)
			}
			if result != nil && len(event.msg.Result) > 0 {
				return json.Unmarshal(event.msg.Result, result)
			}
			return nil
		}
	}
}

func (c *client) sendRequest(method string, params any) (json.RawMessage, error) {
	c.nextID++
	id, _ := json.Marshal(c.nextID)
	if err := c.send(rpcMessage{JSONRPC: "2.0", ID: id, Method: method, Params: mustJSON(params)}); err != nil {
		return nil, err
	}
	return id, nil
}
func (c *client) notify(method string, params any) error {
	return c.send(rpcMessage{JSONRPC: "2.0", Method: method, Params: mustJSON(params)})
}
func (c *client) send(m rpcMessage) error {
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if len(raw) > maxMessageBytes {
		return errors.New("ACP outbound message exceeds limit")
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_, err = c.stdin.Write(append(raw, '\n'))
	return err
}
func mustJSON(v any) json.RawMessage { b, _ := json.Marshal(v); return b }

func (c *client) readLoop(r io.Reader) {
	s := bufio.NewScanner(r)
	s.Buffer(make([]byte, 4096), maxMessageBytes+1)
	for s.Scan() {
		if len(s.Bytes()) > maxMessageBytes {
			c.out <- inbound{err: errors.New("ACP inbound message exceeds limit")}
			return
		}
		var m rpcMessage
		if err := json.Unmarshal(s.Bytes(), &m); err != nil {
			c.out <- inbound{err: fmt.Errorf("invalid ACP JSON-RPC message: %w", err)}
			return
		}
		c.out <- inbound{msg: m}
	}
	if err := s.Err(); err != nil {
		c.out <- inbound{err: fmt.Errorf("read ACP stdout: %w", err)}
		return
	}
	c.out <- inbound{err: io.EOF}
}

func (c *client) handleAgentMessage(m rpcMessage, sessionID string) error {
	if m.ID == nil { // session/update notification
		if m.Method == "session/update" {
			var update struct {
				SessionID string `json:"sessionId"`
				Update struct {
					Kind string `json:"sessionUpdate"`
					Content struct {
						Type string `json:"type"`
						Text string `json:"text"`
					} `json:"content"`
				} `json:"update"`
			}
			if err := json.Unmarshal(m.Params, &update); err != nil {
				return err
			}
			if sessionID != "" && update.SessionID == sessionID && update.Update.Kind == "agent_message_chunk" && update.Update.Content.Type == "text" {
				if len(update.Update.Content.Text) > c.outputLimit-c.output.Len() {
					return errors.New("ACP output exceeds limit")
				}
				c.output.WriteString(update.Update.Content.Text)
			}
			return nil
		}
		return nil
	}
	// Never approve or execute agent-proposed work. Explicitly cancel any
	// permission request; other unsupported client requests fail closed.
	var result any
	if m.Method == "session/request_permission" {
		result = map[string]any{"outcome": "cancelled"}
	} else {
		return c.send(rpcMessage{JSONRPC: "2.0", ID: m.ID, Error: &rpcError{Code: -32601, Message: "client capability unavailable"}})
	}
	return c.send(rpcMessage{JSONRPC: "2.0", ID: m.ID, Result: mustJSON(result)})
}

type limitedWriter struct {
	w io.Writer
	n int
}

func (w *limitedWriter) Write(p []byte) (int, error) {
	if w.n <= 0 {
		return len(p), nil
	}
	if len(p) > w.n {
		p = p[:w.n]
	}
	n, e := w.w.Write(p)
	w.n -= n
	return n, e
}
