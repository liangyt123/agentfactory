package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/liangyt123/agentfactory/mcpclient"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

type researchOptions struct {
	from    string
	execute bool
	budget  int
}

func researchFlags() *researchOptions {
	o := &researchOptions{}
	flag.StringVar(&o.from, "research-from", "", "learning report artifact reference JSON file; plan only by default")
	flag.BoolVar(&o.execute, "research", false, "authorize sending research questions to configured MCP server")
	flag.IntVar(&o.budget, "research-max-calls", 0, "maximum MCP tool calls, 1..100")
	return o
}

var mcpName = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9_.-]{0,127}$`)

type mcpResearchConfig struct {
	Endpoint, Token, Tool, Parameter string
}

func (c mcpResearchConfig) validate() (*url.URL, error) {
	u, err := url.Parse(c.Endpoint)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" {
		return nil, errors.New("invalid MCP endpoint")
	}
	ip := net.ParseIP(u.Hostname())
	loopback := ip != nil && ip.IsLoopback()
	if u.Scheme != "https" && !(u.Scheme == "http" && loopback) {
		return nil, errors.New("MCP requires HTTPS or literal loopback HTTP")
	}
	if (!loopback && c.Token == "") || strings.ContainsAny(c.Token, "\r\n") || !mcpName.MatchString(c.Tool) || !mcpName.MatchString(c.Parameter) {
		return nil, errors.New("invalid MCP credential, tool or query parameter configuration")
	}
	return u, nil
}

// The annotation is advisory, not a sandbox. The operator must independently
// trust and permission-restrict the configured server and selected tool.
func validateResearchTool(tool mcpclient.Tool, parameter string) error {
	if !tool.ReadOnly || tool.Destructive || tool.OpenWorld {
		return errors.New("research MCP tool must be read-only, non-destructive and closed-world")
	}
	var schema struct {
		Type       string                     `json:"type"`
		Properties map[string]json.RawMessage `json:"properties"`
		Required   []string                   `json:"required"`
	}
	if json.Unmarshal(tool.InputSchema, &schema) != nil || schema.Type != "object" {
		return errors.New("MCP tool needs an object input schema")
	}
	var property struct {
		Type string `json:"type"`
	}
	raw, ok := schema.Properties[parameter]
	if !ok || json.Unmarshal(raw, &property) != nil || property.Type != "string" {
		return errors.New("MCP query parameter must be a string")
	}
	var propertyFields map[string]json.RawMessage
	if json.Unmarshal(raw, &propertyFields) != nil {
		return errors.New("invalid MCP query parameter schema")
	}
	if _, exists := propertyFields["x-mcp-header"]; exists {
		return errors.New("MCP query cannot be a header parameter")
	}
	if len(schema.Required) > 1 {
		return errors.New("MCP tool requires additional input parameters")
	}
	for _, name := range schema.Required {
		if name != parameter {
			return errors.New("MCP tool requires additional input parameters")
		}
	}
	return nil
}

func connectResearch(ctx context.Context, cfg mcpResearchConfig) (researchQuery, func() error, error) {
	u, err := cfg.validate()
	if err != nil {
		return nil, nil, err
	}
	client, err := mcpclient.Connect(ctx, mcpclient.Config{
		Name: "research", Transport: mcpclient.TransportHTTP,
		Endpoint: u.String(), Token: cfg.Token,
		Timeout: 45 * time.Second, MaxResponseBytes: maxResearchResult,
	})
	if err != nil {
		return nil, nil, errors.New("MCP initialization or tool discovery failed")
	}
	tool, ok := client.Tool(cfg.Tool)
	if !ok {
		_ = client.Close()
		return nil, nil, errors.New("configured MCP tool was not discovered")
	}
	if err := validateResearchTool(tool, cfg.Parameter); err != nil {
		_ = client.Close()
		return nil, nil, err
	}
	query := func(ctx context.Context, question string) (json.RawMessage, error) {
		arguments, err := json.Marshal(map[string]string{cfg.Parameter: question})
		if err != nil {
			return nil, err
		}
		return client.Call(ctx, cfg.Tool, arguments)
	}
	return query, client.Close, nil
}

func (o *researchOptions) run(artifactDir string) error {
	if o.from == "" {
		return errors.New("-research-from is required")
	}
	raw, err := readSource(o.from)
	if err != nil {
		return err
	}
	var ref artifact.Ref
	if json.Unmarshal(raw, &ref) != nil || ref.Validate() != nil {
		return errors.New("invalid learning report artifact reference")
	}
	store, err := artifact.NewFilesystem(artifactDir, maxArtifact)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Minute)
	defer cancel()
	plan, err := collectResearchPlan(ctx, store, ref)
	if err != nil {
		return err
	}
	if !o.execute {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(plan)
	}
	if len(plan.Items) == 0 {
		report, err := executeResearch(ctx, store, plan, "", "", "", 0, nil)
		if err != nil {
			return err
		}
		out, err := saveJSON(ctx, store, report)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(out)
	}
	if o.budget < 1 || o.budget > maxResearchCalls {
		return fmt.Errorf("research needs -research-max-calls 1..%d", maxResearchCalls)
	}
	cfg := mcpResearchConfig{Endpoint: os.Getenv("AF_MCP_ENDPOINT"), Token: os.Getenv("AF_MCP_TOKEN"), Tool: os.Getenv("AF_MCP_TOOL"), Parameter: os.Getenv("AF_MCP_QUERY_PARAMETER")}
	if cfg.Parameter == "" {
		cfg.Parameter = "query"
	}
	query, closeSession, err := connectResearch(ctx, cfg)
	if err != nil {
		return err
	}
	defer closeSession()
	report, err := executeResearch(ctx, store, plan, cfg.Endpoint, cfg.Tool, cfg.Parameter, o.budget, query)
	if err != nil {
		return err
	}
	out, err := saveJSON(ctx, store, report)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(out)
}
