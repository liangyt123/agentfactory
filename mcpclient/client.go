// Package mcpclient connects to explicitly configured MCP servers and exposes
// reviewed read-only tools as typed StepHarbor workflow capabilities.
package mcpclient

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/liangyt123/stepharbor/plugins/workflow"
	"github.com/liangyt123/stepharbor/src/dag"
)

const (
	TransportHTTP  = "http"
	TransportStdio = "stdio"

	defaultTimeout       = 45 * time.Second
	maxTimeout           = 5 * time.Minute
	defaultMaxResponse   = 1 << 20
	maxMaxResponse       = 8 << 20
	maxDiscoveryPages    = 16
	maxStdioLineLength   = 8 << 20
	maxToolSchemaBytes   = 16 << 10
	maxToolArgumentBytes = 1 << 20
)

var (
	serverNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)
	toolNamePattern   = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9_.-]{0,127}$`)
	envNamePattern    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// Config is trusted operator configuration. Stdio commands are executed
// directly (never through a shell) and inherit only the explicitly supplied
// environment map.
type Config struct {
	Name             string
	Revision         string
	Transport        string
	Endpoint         string
	Token            string
	Command          string
	Args             []string
	Env              map[string]string
	Timeout          time.Duration
	MaxResponseBytes int
}

// Tool is the discovered, immutable view of an MCP tool used by the adapter.
type Tool struct {
	Name        string
	Description string
	InputSchema json.RawMessage
	ReadOnly    bool
	Destructive bool
	Idempotent  bool
	OpenWorld   bool
}

// WorkflowBinding pins one discovered MCP tool to one StepHarbor capability.
// The capability version is derived from the operator revision, input schema,
// advertised effects and the explicit operator approval policy.
type WorkflowBinding struct {
	Capability             string
	Tool                   string
	Description            string
	AllowIdempotentEffects bool
	AllowOpenWorld         bool
}

type Client struct {
	cfg         Config
	session     *mcp.ClientSession
	tools       map[string]Tool
	identity    string
	command     *exec.Cmd
	stdin       io.WriteCloser
	processDone <-chan error

	closeOnce sync.Once
	closeErr  error
}

type endpointTransport struct {
	endpoint string
	token    string
	base     http.RoundTripper
	limit    int64
}

func (t endpointTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.String() != t.endpoint {
		return nil, errors.New("mcpclient: request outside configured endpoint")
	}
	copy := req.Clone(req.Context())
	if t.token != "" {
		copy.Header.Set("Authorization", "Bearer "+t.token)
	}
	response, err := t.base.RoundTrip(copy)
	if err != nil {
		return nil, err
	}
	response.Body = http.MaxBytesReader(nil, response.Body, t.limit)
	return response, nil
}

func normalizeConfig(cfg Config) (Config, error) {
	if !serverNamePattern.MatchString(cfg.Name) {
		return cfg, errors.New("mcpclient: invalid server name")
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = defaultTimeout
	}
	if cfg.Timeout < time.Second || cfg.Timeout > maxTimeout {
		return cfg, errors.New("mcpclient: timeout must be between 1 second and 5 minutes")
	}
	if cfg.MaxResponseBytes == 0 {
		cfg.MaxResponseBytes = defaultMaxResponse
	}
	if cfg.MaxResponseBytes < 1024 || cfg.MaxResponseBytes > maxMaxResponse {
		return cfg, errors.New("mcpclient: response limit must be between 1 KiB and 8 MiB")
	}

	switch cfg.Transport {
	case TransportHTTP:
		u, err := url.Parse(cfg.Endpoint)
		if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" {
			return cfg, errors.New("mcpclient: invalid HTTP MCP endpoint")
		}
		ip := net.ParseIP(u.Hostname())
		loopback := ip != nil && ip.IsLoopback()
		if u.Scheme != "https" && !(u.Scheme == "http" && loopback) {
			return cfg, errors.New("mcpclient: HTTP MCP requires HTTPS or literal loopback HTTP")
		}
		if (!loopback && cfg.Token == "") || strings.ContainsAny(cfg.Token, "\r\n") {
			return cfg, errors.New("mcpclient: remote HTTPS MCP requires a bearer token")
		}
		if cfg.Command != "" || len(cfg.Args) != 0 || len(cfg.Env) != 0 {
			return cfg, errors.New("mcpclient: stdio settings are not valid for HTTP transport")
		}
	case TransportStdio:
		if !filepath.IsAbs(cfg.Command) || strings.ContainsRune(cfg.Command, 0) || cfg.Endpoint != "" || cfg.Token != "" {
			return cfg, errors.New("mcpclient: stdio requires an absolute command and no HTTP endpoint or token")
		}
		if len(cfg.Args) > 32 {
			return cfg, errors.New("mcpclient: too many stdio arguments")
		}
		for _, arg := range cfg.Args {
			if len(arg) > 4096 || strings.ContainsRune(arg, 0) {
				return cfg, errors.New("mcpclient: invalid stdio argument")
			}
		}
		for key, value := range cfg.Env {
			if !envNamePattern.MatchString(key) || strings.ContainsRune(value, 0) {
				return cfg, errors.New("mcpclient: invalid stdio environment")
			}
		}
	default:
		return cfg, errors.New("mcpclient: transport must be http or stdio")
	}
	return cfg, nil
}

// Connect starts the configured MCP transport, initializes the protocol
// session and discovers all tools before returning. The context bounds
// initialization; the returned session remains alive until Close.
func Connect(ctx context.Context, config Config) (*Client, error) {
	if ctx == nil {
		return nil, errors.New("mcpclient: context required")
	}
	cfg, err := normalizeConfig(config)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	client := &Client{cfg: cfg, tools: make(map[string]Tool)}
	client.identity = serverIdentity(cfg)

	var transport mcp.Transport
	if cfg.Transport == TransportHTTP {
		u, _ := url.Parse(cfg.Endpoint)
		httpClient := &http.Client{
			Timeout: cfg.Timeout,
			Transport: endpointTransport{
				endpoint: u.String(), token: cfg.Token,
				base: http.DefaultTransport, limit: int64(cfg.MaxResponseBytes),
			},
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
		transport = &mcp.StreamableClientTransport{
			Endpoint: u.String(), HTTPClient: httpClient, MaxRetries: -1,
			DisableStandaloneSSE: true, MaxEventSize: cfg.MaxResponseBytes,
		}
	} else {
		cmd := exec.Command(cfg.Command, cfg.Args...)
		cmd.Env = []string{}
		keys := make([]string, 0, len(cfg.Env))
		for key := range cfg.Env {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			cmd.Env = append(cmd.Env, key+"="+cfg.Env[key])
		}
		cmd.Stderr = io.Discard
		stdin, pipeErr := cmd.StdinPipe()
		if pipeErr != nil {
			return nil, errors.New("mcpclient: could not open stdio input")
		}
		stdout, pipeErr := cmd.StdoutPipe()
		if pipeErr != nil {
			_ = stdin.Close()
			return nil, errors.New("mcpclient: could not open stdio output")
		}
		if err := cmd.Start(); err != nil {
			_ = stdin.Close()
			return nil, errors.New("mcpclient: could not start configured MCP process")
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		client.command, client.stdin, client.processDone = cmd, stdin, done
		transport = &mcp.IOTransport{
			Reader: stdout, Writer: stdin, MaxLineLength: min(cfg.MaxResponseBytes, maxStdioLineLength),
		}
	}

	session, err := mcp.NewClient(
		&mcp.Implementation{Name: "agentfactory-" + cfg.Name, Version: "1"},
		&mcp.ClientOptions{Capabilities: &mcp.ClientCapabilities{}},
	).Connect(ctx, transport, nil)
	if err != nil {
		_ = client.Close()
		return nil, errors.New("mcpclient: MCP initialization failed")
	}
	client.session = session
	if err := client.discover(ctx); err != nil {
		_ = client.Close()
		return nil, err
	}
	return client, nil
}

func serverIdentity(cfg Config) string {
	keys := make([]string, 0, len(cfg.Env))
	for key := range cfg.Env {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	identity, _ := json.Marshal(struct {
		Name      string
		Revision  string
		Transport string
		Endpoint  string
		Command   string
		Args      []string
		EnvNames  []string
	}{cfg.Name, cfg.Revision, cfg.Transport, cfg.Endpoint, cfg.Command, cfg.Args, keys})
	sum := sha256.Sum256(identity)
	return hex.EncodeToString(sum[:])
}

func (c *Client) discover(ctx context.Context) error {
	cursor := ""
	seenCursors := map[string]bool{}
	for page := 0; page < maxDiscoveryPages; page++ {
		list, err := c.session.ListTools(ctx, &mcp.ListToolsParams{Cursor: cursor})
		if err != nil || list == nil {
			return errors.New("mcpclient: tool discovery failed")
		}
		for _, item := range list.Tools {
			if item == nil || !toolNamePattern.MatchString(item.Name) {
				return errors.New("mcpclient: server returned an invalid tool descriptor")
			}
			if _, exists := c.tools[item.Name]; exists {
				return errors.New("mcpclient: server returned a duplicate tool name")
			}
			schema, err := json.Marshal(item.InputSchema)
			if err != nil || len(schema) == 0 || len(schema) > maxToolSchemaBytes {
				return errors.New("mcpclient: invalid or oversized tool schema")
			}
			var object map[string]any
			if json.Unmarshal(schema, &object) != nil || object == nil || object["type"] != "object" {
				return errors.New("mcpclient: tool input schema must be a JSON object")
			}
			tool := Tool{
				Name: item.Name, Description: item.Description, InputSchema: bytes.Clone(schema),
				Destructive: true, OpenWorld: true,
			}
			if item.Annotations != nil {
				tool.ReadOnly = item.Annotations.ReadOnlyHint
				tool.Idempotent = item.Annotations.IdempotentHint
				tool.Destructive = (item.Annotations.DestructiveHint != nil && *item.Annotations.DestructiveHint) ||
					(item.Annotations.DestructiveHint == nil && !tool.ReadOnly)
				tool.OpenWorld = item.Annotations.OpenWorldHint == nil || *item.Annotations.OpenWorldHint
			}
			c.tools[tool.Name] = tool
		}
		cursor = list.NextCursor
		if cursor == "" {
			return nil
		}
		if seenCursors[cursor] || page == maxDiscoveryPages-1 {
			return errors.New("mcpclient: tool discovery pagination limit exceeded")
		}
		seenCursors[cursor] = true
	}
	return errors.New("mcpclient: tool discovery pagination limit exceeded")
}

// Tools returns a stable, sorted copy of the discovered tool catalog.
func (c *Client) Tools() []Tool {
	if c == nil {
		return nil
	}
	out := make([]Tool, 0, len(c.tools))
	for _, tool := range c.tools {
		tool.InputSchema = bytes.Clone(tool.InputSchema)
		out = append(out, tool)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Tool returns one discovered tool without exposing the client's internal schema bytes.
func (c *Client) Tool(name string) (Tool, bool) {
	if c == nil {
		return Tool{}, false
	}
	tool, ok := c.tools[name]
	tool.InputSchema = bytes.Clone(tool.InputSchema)
	return tool, ok
}

// Call invokes only a tool discovered during Connect. Arguments must be a
// bounded JSON object and satisfy the tool's top-level required/type schema.
// The MCP server remains authoritative for full JSON Schema validation.
func (c *Client) Call(ctx context.Context, name string, arguments json.RawMessage) (json.RawMessage, error) {
	if c == nil || c.session == nil || ctx == nil {
		return nil, errors.New("mcpclient: client and context required")
	}
	tool, ok := c.tools[name]
	if !ok {
		return nil, errors.New("mcpclient: tool is not in the discovered catalog")
	}
	if err := ValidateArguments(tool.InputSchema, arguments); err != nil {
		return nil, err
	}
	callCtx, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
	defer cancel()
	var args map[string]any
	decoder := json.NewDecoder(bytes.NewReader(arguments))
	decoder.UseNumber()
	if err := decoder.Decode(&args); err != nil || args == nil {
		return nil, errors.New("mcpclient: tool arguments must be a JSON object")
	}
	result, err := c.session.CallTool(callCtx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil || result == nil || result.IsError || len(result.InputRequests) != 0 ||
		(len(result.Content) == 0 && result.StructuredContent == nil) {
		return nil, errors.New("mcpclient: tool call failed or returned an incomplete result")
	}
	raw, err := json.Marshal(result)
	if err != nil || len(raw) > c.cfg.MaxResponseBytes {
		return nil, errors.New("mcpclient: tool response is invalid or exceeds the configured limit")
	}
	return raw, nil
}

// RegisterWorkflowCapability registers one explicitly selected MCP tool after
// enforcing its advertised effects and the operator's per-tool approvals. The
// endpoint and tool name are closed over by the handler; workflow data cannot
// select another server, tool or command.
func (c *Client) RegisterWorkflowCapability(registry *workflow.Registry, binding WorkflowBinding) error {
	if c == nil || registry == nil || !toolNamePattern.MatchString(binding.Tool) {
		return errors.New("mcpclient: invalid workflow capability binding")
	}
	if c.cfg.Revision == "" {
		return errors.New("mcpclient: a pinned server revision is required for workflow registration")
	}
	tool, ok := c.Tool(binding.Tool)
	if !ok {
		return errors.New("mcpclient: configured workflow tool was not discovered")
	}
	if tool.Destructive {
		return errors.New("mcpclient: destructive MCP tools cannot be registered as workflow capabilities")
	}
	if !tool.ReadOnly && (!binding.AllowIdempotentEffects || !tool.Idempotent) {
		return errors.New("mcpclient: non-read-only tools require explicit approval and idempotentHint")
	}
	if tool.OpenWorld && !binding.AllowOpenWorld {
		return errors.New("mcpclient: open-world tools require explicit operator approval")
	}
	description := strings.TrimSpace(binding.Description)
	if description == "" {
		description = strings.TrimSpace(tool.Description)
	}
	if description == "" {
		description = "Operator-approved MCP tool " + tool.Name + " from " + c.cfg.Name
	}
	fingerprintInput, _ := json.Marshal(struct {
		ServerIdentity         string
		Tool                   string
		Schema                 json.RawMessage
		ReadOnly               bool
		Destructive            bool
		Idempotent             bool
		OpenWorld              bool
		AllowIdempotentEffects bool
		AllowOpenWorld         bool
	}{
		c.identity, tool.Name, tool.InputSchema, tool.ReadOnly, tool.Destructive,
		tool.Idempotent, tool.OpenWorld, binding.AllowIdempotentEffects, binding.AllowOpenWorld,
	})
	fingerprint := sha256.Sum256(fingerprintInput)
	version := "mcp-" + hex.EncodeToString(fingerprint[:8])

	return registry.Register(workflow.Capability{
		Name: binding.Capability, Version: version, Description: description,
		InputSchema: bytes.Clone(tool.InputSchema),
		Validate: func(raw json.RawMessage) error {
			return ValidateArguments(tool.InputSchema, raw)
		},
		Execute: func(ctx context.Context, raw json.RawMessage, parents []dag.Parent[workflow.Result]) (json.RawMessage, error) {
			if len(parents) != 0 {
				return nil, errors.New("mcpclient: direct MCP tool capabilities do not accept parent outputs")
			}
			result, err := c.Call(ctx, tool.Name, raw)
			if err != nil {
				return nil, err
			}
			if len(result) > workflow.MaxNodeInput {
				return nil, errors.New("mcpclient: MCP result exceeds the StepHarbor node output limit; store large results as artifacts")
			}
			return result, nil
		},
	})
}

// ValidateArguments performs bounded, top-level schema validation before a
// request enters StepHarbor. Nested constraints remain enforced by the MCP server.
func ValidateArguments(schema, arguments json.RawMessage) error {
	if len(arguments) == 0 || len(arguments) > maxToolArgumentBytes {
		return errors.New("mcpclient: missing or oversized tool arguments")
	}
	var definition struct {
		Type                 string                     `json:"type"`
		Required             []string                   `json:"required"`
		Properties           map[string]json.RawMessage `json:"properties"`
		AdditionalProperties *bool                      `json:"additionalProperties"`
	}
	if err := json.Unmarshal(schema, &definition); err != nil || definition.Type != "object" {
		return errors.New("mcpclient: invalid tool input schema")
	}
	var values map[string]any
	decoder := json.NewDecoder(bytes.NewReader(arguments))
	decoder.UseNumber()
	if err := decoder.Decode(&values); err != nil || values == nil {
		return errors.New("mcpclient: tool arguments must be a JSON object")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("mcpclient: trailing tool argument data")
	}
	for _, name := range definition.Required {
		if _, ok := values[name]; !ok {
			return fmt.Errorf("mcpclient: missing required tool argument %q", name)
		}
	}
	for name, value := range values {
		property, ok := definition.Properties[name]
		if !ok {
			if definition.AdditionalProperties != nil && !*definition.AdditionalProperties {
				return fmt.Errorf("mcpclient: unexpected tool argument %q", name)
			}
			continue
		}
		var propertySchema struct {
			Type string            `json:"type"`
			Enum []json.RawMessage `json:"enum"`
		}
		if json.Unmarshal(property, &propertySchema) != nil || !matchesType(value, propertySchema.Type) {
			return fmt.Errorf("mcpclient: invalid type for tool argument %q", name)
		}
		if len(propertySchema.Enum) != 0 {
			raw, _ := json.Marshal(value)
			matched := false
			for _, allowed := range propertySchema.Enum {
				if bytes.Equal(bytes.TrimSpace(raw), bytes.TrimSpace(allowed)) {
					matched = true
					break
				}
			}
			if !matched {
				return fmt.Errorf("mcpclient: unsupported value for tool argument %q", name)
			}
		}
	}
	return nil
}

func matchesType(value any, expected string) bool {
	switch expected {
	case "", "any":
		return true
	case "string":
		_, ok := value.(string)
		return ok
	case "boolean":
		_, ok := value.(bool)
		return ok
	case "number":
		_, ok := value.(json.Number)
		return ok
	case "integer":
		number, ok := value.(json.Number)
		if !ok {
			return false
		}
		_, err := number.Int64()
		return err == nil
	case "object":
		_, ok := value.(map[string]any)
		return ok
	case "array":
		_, ok := value.([]any)
		return ok
	case "null":
		return value == nil
	default:
		return true
	}
}

// Close shuts down the MCP session and, for stdio, its explicitly configured
// child process. It is safe to call more than once.
func (c *Client) Close() error {
	if c == nil {
		return nil
	}
	c.closeOnce.Do(func() {
		if c.session != nil {
			c.closeErr = errors.Join(c.closeErr, c.session.Close())
		}
		if c.stdin != nil {
			_ = c.stdin.Close()
		}
		if c.command != nil && c.processDone != nil {
			select {
			case <-c.processDone:
			case <-time.After(2 * time.Second):
				if c.command.Process != nil {
					_ = c.command.Process.Kill()
				}
				<-c.processDone
			}
		}
	})
	return c.closeErr
}
