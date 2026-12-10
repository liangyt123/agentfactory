package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/liangyt123/stepharbor/plugins/artifact"
	"github.com/modelcontextprotocol/go-sdk/mcp"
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

// Keep credentials on the exact configured endpoint, never a redirect. Bound
// response bodies before the SDK decodes them, including non-SSE responses.
type researchTransport struct {
	endpoint *url.URL
	token    string
	base     http.RoundTripper
}

func (t researchTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.String() != t.endpoint.String() {
		return nil, errors.New("MCP request outside configured endpoint")
	}
	copy := r.Clone(r.Context())
	if t.token != "" {
		copy.Header.Set("Authorization", "Bearer "+t.token)
	}
	response, err := t.base.RoundTrip(copy)
	if err != nil {
		return nil, err
	}
	response.Body = http.MaxBytesReader(nil, response.Body, maxResearchResult)
	return response, nil
}

// The hint is advisory, not sandboxing. Only an explicitly trusted and
// independently permission-restricted server/tool may be configured.
func validateResearchTool(tool *mcp.Tool, parameter string) error {
	if tool == nil || tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
		return errors.New("configured MCP tool must advertise readOnlyHint")
	}
	schema, ok := tool.InputSchema.(map[string]any)
	if !ok || schema["type"] != "object" {
		return errors.New("MCP tool needs an object input schema")
	}
	props, ok := schema["properties"].(map[string]any)
	if !ok {
		return errors.New("MCP tool lacks input properties")
	}
	prop, ok := props[parameter].(map[string]any)
	if !ok || prop["type"] != "string" {
		return errors.New("MCP query parameter must be a string")
	}
	if _, exists := prop["x-mcp-header"]; exists {
		return errors.New("MCP query cannot be a header parameter")
	}
	if required, exists := schema["required"]; exists {
		list, ok := required.([]any)
		if !ok {
			return errors.New("invalid required input properties")
		}
		for _, name := range list {
			if name != parameter {
				return errors.New("MCP tool requires additional input parameters")
			}
		}
	}
	return nil
}

func connectResearch(ctx context.Context, cfg mcpResearchConfig) (researchQuery, func() error, error) {
	u, err := cfg.validate()
	if err != nil {
		return nil, nil, err
	}
	client := &http.Client{
		Timeout:       45 * time.Second,
		Transport:     researchTransport{endpoint: u, token: cfg.Token, base: http.DefaultTransport},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	transport := &mcp.StreamableClientTransport{Endpoint: u.String(), HTTPClient: client, MaxRetries: -1, DisableStandaloneSSE: true, MaxEventSize: maxResearchResult}
	session, err := mcp.NewClient(&mcp.Implementation{Name: "agentfactory-research", Version: "1"}, &mcp.ClientOptions{Capabilities: &mcp.ClientCapabilities{}}).Connect(ctx, transport, nil)
	if err != nil {
		return nil, nil, errors.New("MCP initialization failed")
	}
	var selected *mcp.Tool
	cursor := ""
	seen := map[string]bool{}
	for page := 0; page < 16; page++ {
		list, e := session.ListTools(ctx, &mcp.ListToolsParams{Cursor: cursor})
		if e != nil || list == nil {
			_ = session.Close()
			return nil, nil, errors.New("MCP tool discovery failed")
		}
		for _, tool := range list.Tools {
			if tool != nil && tool.Name == cfg.Tool {
				if selected != nil {
					_ = session.Close()
					return nil, nil, errors.New("duplicate configured MCP tool")
				}
				selected = tool
			}
		}
		cursor = list.NextCursor
		if cursor == "" {
			break
		}
		if seen[cursor] || page == 15 {
			_ = session.Close()
			return nil, nil, errors.New("MCP discovery pagination limit exceeded")
		}
		seen[cursor] = true
	}
	if err := validateResearchTool(selected, cfg.Parameter); err != nil {
		_ = session.Close()
		return nil, nil, err
	}
	query := func(ctx context.Context, question string) (json.RawMessage, error) {
		ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
		defer cancel()
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: cfg.Tool, Arguments: map[string]any{cfg.Parameter: question}})
		if err != nil || result == nil || result.IsError || len(result.InputRequests) != 0 || (len(result.Content) == 0 && result.StructuredContent == nil) {
			return nil, errors.New("MCP research tool did not return a complete result")
		}
		return json.Marshal(result)
	}
	return query, session.Close, nil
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
	if o.budget < 1 || o.budget > maxResearchCalls || len(plan.Items) == 0 {
		return fmt.Errorf("research needs nonempty questions and -research-max-calls 1..%d", maxResearchCalls)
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
