package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/liangyt123/agentfactory/mcpclient"
	"github.com/liangyt123/stepharbor"
	"github.com/liangyt123/stepharbor/plugins/codec/record"
	"github.com/liangyt123/stepharbor/plugins/storage/memory"
	"github.com/liangyt123/stepharbor/plugins/storage/sqlite"
	"github.com/liangyt123/stepharbor/plugins/workflow"
	"github.com/liangyt123/stepharbor/src/dag"
	"github.com/liangyt123/stepharbor/src/scheduler"
	operatorservice "github.com/liangyt123/stepharbor/src/service"
	"github.com/liangyt123/stepharbor/src/service/wire"
)

const maxConfigBytes = 1 << 20

var (
	envNamePattern    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	serverPattern     = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)
	toolPattern       = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9_.-]{0,127}$`)
	capabilityPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]*(\.[a-z][a-z0-9_-]*)*$`)
)

type config struct {
	Listen          string         `json:"listen"`
	ServiceTokenEnv string         `json:"service_token_env"`
	Storage         storageConfig  `json:"storage"`
	MaxNodes        int            `json:"max_nodes,omitempty"`
	MaxParallel     int            `json:"max_parallel,omitempty"`
	Servers         []serverConfig `json:"servers"`
	Tools           []toolConfig   `json:"tools"`
}

type storageConfig struct {
	Kind string `json:"kind"`
	Path string `json:"path,omitempty"`
}

type serverConfig struct {
	Name      string   `json:"name"`
	Revision  string   `json:"revision"`
	Transport string   `json:"transport"`
	Endpoint  string   `json:"endpoint,omitempty"`
	TokenEnv  string   `json:"token_env,omitempty"`
	Command   string   `json:"command,omitempty"`
	Args      []string `json:"args,omitempty"`
	Env       []string `json:"env,omitempty"`
}

type toolConfig struct {
	Server                 string `json:"server"`
	Name                   string `json:"name"`
	Capability             string `json:"capability"`
	Description            string `json:"description,omitempty"`
	AllowIdempotentEffects bool   `json:"allow_idempotent_effects,omitempty"`
	AllowOpenWorld         bool   `json:"allow_open_world,omitempty"`
}

type runtime struct {
	app      *stepharbor.App
	cancel   context.CancelFunc
	clients  []*mcpclient.Client
	handler  http.Handler
	registry *operatorservice.Registry
}

func (r *runtime) Close() error {
	if r == nil {
		return nil
	}
	if r.cancel != nil {
		r.cancel()
	}
	var err error
	if r.app != nil {
		err = errors.Join(err, r.app.Close())
	}
	for i := len(r.clients) - 1; i >= 0; i-- {
		err = errors.Join(err, r.clients[i].Close())
	}
	return err
}

func main() {
	configPath := flag.String("config", "agentfactory-mcp.json", "private AgentFactory MCP service configuration")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, *configPath); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, path string) error {
	cfg, err := loadConfig(path)
	if err != nil {
		return err
	}
	token := os.Getenv(cfg.ServiceTokenEnv)
	rt, err := buildRuntime(ctx, cfg, token, os.LookupEnv)
	if err != nil {
		return err
	}
	defer rt.Close()

	server := &http.Server{
		Addr: cfg.Listen, Handler: rt.handler,
		ReadHeaderTimeout: 5 * time.Second, MaxHeaderBytes: 16 << 10,
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.ListenAndServe() }()
	fmt.Fprintf(os.Stderr, "AgentFactory StepHarbor service listening on %s (storage=%s)\n", cfg.Listen, cfg.Storage.Kind)

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return server.Shutdown(shutdownCtx)
	case err := <-serveErr:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

func loadConfig(path string) (config, error) {
	var cfg config
	file, err := os.Open(path)
	if err != nil {
		return cfg, err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, maxConfigBytes+1))
	if err != nil || len(raw) == 0 || len(raw) > maxConfigBytes {
		return cfg, errors.New("agentfactory-service: configuration is empty, unreadable or oversized")
	}
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&cfg); err != nil {
		return cfg, errors.New("agentfactory-service: invalid configuration JSON")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return cfg, errors.New("agentfactory-service: trailing configuration data")
	}
	if err := cfg.validate(); err != nil {
		return cfg, err
	}
	return cfg, nil
}

func (c *config) validate() error {
	if c.Listen == "" {
		c.Listen = "127.0.0.1:8787"
	}
	if !loopbackAddress(c.Listen) || !envNamePattern.MatchString(c.ServiceTokenEnv) {
		return errors.New("agentfactory-service: a literal loopback listen address and service_token_env are required")
	}
	if c.Storage.Kind != "memory" && c.Storage.Kind != "sqlite" {
		return errors.New("agentfactory-service: storage.kind must be memory or sqlite")
	}
	if c.Storage.Kind == "memory" && c.Storage.Path != "" {
		return errors.New("agentfactory-service: memory storage cannot have a path")
	}
	if c.Storage.Kind == "sqlite" && (strings.TrimSpace(c.Storage.Path) == "" || strings.Contains(c.Storage.Path, "?") || c.Storage.Path == ":memory:") {
		return errors.New("agentfactory-service: sqlite storage requires a dedicated file path")
	}
	if c.MaxNodes == 0 {
		c.MaxNodes = 100
	}
	if c.MaxParallel == 0 {
		c.MaxParallel = 4
	}
	if c.MaxNodes < 1 || c.MaxNodes > 1000 || c.MaxParallel < 1 || c.MaxParallel > c.MaxNodes {
		return errors.New("agentfactory-service: graph limits must be 1..1000 and parallelism cannot exceed nodes")
	}
	if len(c.Servers) == 0 || len(c.Tools) == 0 {
		return errors.New("agentfactory-service: at least one MCP server and one explicitly allowlisted tool are required")
	}
	servers := make(map[string]serverConfig, len(c.Servers))
	for _, server := range c.Servers {
		if !serverPattern.MatchString(server.Name) || server.Revision == "" || len(server.Revision) > 128 {
			return errors.New("agentfactory-service: each MCP server needs a valid name and pinned revision")
		}
		if _, exists := servers[server.Name]; exists {
			return errors.New("agentfactory-service: duplicate MCP server name")
		}
		if server.Transport != mcpclient.TransportHTTP && server.Transport != mcpclient.TransportStdio {
			return errors.New("agentfactory-service: MCP transport must be http or stdio")
		}
		if server.TokenEnv != "" && !envNamePattern.MatchString(server.TokenEnv) {
			return errors.New("agentfactory-service: invalid MCP token_env name")
		}
		seenEnv := map[string]bool{}
		for _, name := range server.Env {
			if !envNamePattern.MatchString(name) || seenEnv[name] {
				return errors.New("agentfactory-service: invalid or duplicate MCP environment allowlist")
			}
			seenEnv[name] = true
		}
		servers[server.Name] = server
	}
	seenCapabilities := map[string]bool{}
	seenTools := map[string]bool{}
	for _, tool := range c.Tools {
		if _, ok := servers[tool.Server]; !ok {
			return errors.New("agentfactory-service: tool references an unknown MCP server")
		}
		if !toolPattern.MatchString(tool.Name) || !capabilityPattern.MatchString(tool.Capability) {
			return errors.New("agentfactory-service: invalid tool or capability name")
		}
		key := tool.Server + "\x00" + tool.Name
		if seenTools[key] || seenCapabilities[tool.Capability] {
			return errors.New("agentfactory-service: duplicate MCP tool or capability mapping")
		}
		seenTools[key], seenCapabilities[tool.Capability] = true, true
	}
	return nil
}

func loopbackAddress(address string) bool {
	host, port, err := net.SplitHostPort(address)
	if err != nil || port == "" {
		return false
	}
	number, err := strconv.Atoi(port)
	if err != nil || number < 1 || number > 65535 {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func buildRuntime(ctx context.Context, cfg config, token string, lookup func(string) (string, bool)) (*runtime, error) {
	if ctx == nil || !wire.ValidToken(token) {
		return nil, errors.New("agentfactory-service: a valid 32-512 byte service token is required")
	}
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	rt := &runtime{}
	fail := func(err error) (*runtime, error) {
		_ = rt.Close()
		return nil, err
	}

	clients := make(map[string]*mcpclient.Client, len(cfg.Servers))
	for _, server := range cfg.Servers {
		env := make(map[string]string, len(server.Env))
		for _, name := range server.Env {
			value, ok := lookup(name)
			if !ok {
				return fail(fmt.Errorf("agentfactory-service: required MCP environment variable %s is not set", name))
			}
			env[name] = value
		}
		serverToken := ""
		if server.TokenEnv != "" {
			serverToken, _ = lookup(server.TokenEnv)
		}
		client, err := mcpclient.Connect(ctx, mcpclient.Config{
			Name: server.Name, Revision: server.Revision, Transport: server.Transport,
			Endpoint: server.Endpoint, Token: serverToken,
			Command: server.Command, Args: server.Args, Env: env,
		})
		if err != nil {
			return fail(fmt.Errorf("agentfactory-service: MCP server %s failed to connect: %w", server.Name, err))
		}
		clients[server.Name] = client
		rt.clients = append(rt.clients, client)
	}

	var storage stepharbor.Storage
	switch cfg.Storage.Kind {
	case "memory":
		storage = memory.Storage()
	case "sqlite":
		storage = sqlite.Storage(cfg.Storage.Path)
	}
	app, err := stepharbor.Open(ctx, stepharbor.Config{
		Storage: storage, RecordCodec: record.RecordOptions{}, Workers: cfg.MaxParallel,
		Resources: scheduler.ResourceConfig{LiveSlots: cfg.MaxParallel, ComputeOnly: true},
	})
	if err != nil {
		return fail(err)
	}
	rt.app = app
	appCtx, cancel := context.WithCancel(context.Background())
	rt.cancel = cancel

	capabilities := workflow.NewRegistry()
	for _, item := range cfg.Tools {
		client := clients[item.Server]
		if err := client.RegisterWorkflowCapability(capabilities, mcpclient.WorkflowBinding{
			Capability: item.Capability, Tool: item.Name, Description: item.Description,
			AllowIdempotentEffects: item.AllowIdempotentEffects, AllowOpenWorld: item.AllowOpenWorld,
		}); err != nil {
			return fail(fmt.Errorf("agentfactory-service: register %s.%s: %w", item.Server, item.Name, err))
		}
	}
	limits := dag.Limits{MaxNodes: cfg.MaxNodes, MaxParallel: cfg.MaxParallel}
	binding, err := workflow.BindDAG(app, record.RecordOptions{}, "agentfactory-workflow", "1", limits, capabilities)
	if err != nil {
		return fail(err)
	}
	registry := operatorservice.NewRegistry()
	descriptor := operatorservice.Descriptor{
		Name:        "agentfactory-workflow",
		Description: "Execute version-pinned AgentFactory capabilities through StepHarbor DAG orchestration.",
		InputSchema: binding.InputSchema(), MaxNodes: cfg.MaxNodes, MaxParallel: cfg.MaxParallel,
	}
	if err := operatorservice.RegisterGraph(registry, descriptor, binding.Handle, binding.ValidateInvocation); err != nil {
		return fail(err)
	}
	handler, err := operatorservice.Handler(registry, token)
	if err != nil {
		return fail(err)
	}
	if err := ctx.Err(); err != nil {
		return fail(err)
	}
	if err := app.Start(appCtx); err != nil {
		return fail(err)
	}
	rt.handler, rt.registry = handler, registry
	return rt, nil
}
