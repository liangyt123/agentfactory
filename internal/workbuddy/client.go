// Package workbuddy implements the opt-in, text-only WorkBuddy Open API route.
package workbuddy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const api = "https://www.workbuddy.cn/openapi/v2/tasks"

var (
	ErrAccessToken = errors.New("WorkBuddy user access token missing, expired or invalid; provide a fresh OAuth token with task scopes")
	ErrTaskTicket  = errors.New("WorkBuddy task ticket missing, expired or invalid; inspect the existing task, do not recreate it")
	ErrScope       = errors.New("WorkBuddy task permission denied; check user.task.invokable and user.task.readable")
	ErrResult      = errors.New("WorkBuddy did not publish one readable JSON overview; live result retrieval is not established for this task")
	taskID         = regexp.MustCompile("^[0-9]{1,32}$")
	sandboxHost    = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?[.]ap-guangzhou[.]agentos-run[.]net$")
)

type Client struct {
	token   string
	http    *http.Client
	timeout time.Duration
	poll    time.Duration
}

type Result struct {
	TaskID string
	JSON   json.RawMessage
}

// New does not authenticate or create a task. The caller supplies the short-lived user token.
func New(accessToken string, timeout time.Duration) (*Client, error) {
	if !validBearer(accessToken) {
		return nil, ErrAccessToken
	}
	if timeout <= 0 || timeout > 5*time.Minute {
		return nil, errors.New("WorkBuddy timeout must be positive and at most five minutes")
	}
	transport := &http.Transport{
		ForceAttemptHTTP2:      true,
		TLSHandshakeTimeout:    10 * time.Second,
		ResponseHeaderTimeout:  15 * time.Second,
		MaxResponseHeaderBytes: 64 << 10,
	}
	return &Client{
		token:   accessToken,
		timeout: timeout,
		poll:    time.Second,
		http: &http.Client{
			Transport:     transport,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

type task struct {
	ID       string `json:"task_id"`
	Status   string `json:"status"`
	Link     string `json:"link"`
	Token    string `json:"token"`
	ExpireAt int64  `json:"expire_at"`
}

// Run submits the actual instruction exactly once and only observes it afterward.
// An ambiguous POST error must not be retried; the remote task may already exist.
func (c *Client) Run(ctx context.Context, prompt string) (Result, error) {
	if len(strings.TrimSpace(prompt)) == 0 || len(prompt) > 512<<10 {
		return Result{}, errors.New("WorkBuddy prompt bytes outside allowed bounds")
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	var t task
	if err := c.do(ctx, http.MethodPost, api, c.token, http.StatusCreated, map[string]string{"prompt": prompt}, &t); err != nil {
		return Result{}, fmt.Errorf("WorkBuddy create not confirmed; do not repeat submission: %w", err)
	}
	if !taskID.MatchString(t.ID) {
		return Result{}, errors.New("WorkBuddy create returned invalid task identity; do not repeat submission")
	}
	id := t.ID
	result := Result{TaskID: id}
	for {
		switch t.Status {
		case "CREATING", "idle", "planning", "working", "completed":
		case "pending", "failed", "archived", "deleted":
			return result, fmt.Errorf("WorkBuddy task %s stopped with status %s", id, t.Status)
		default:
			return result, fmt.Errorf("WorkBuddy task %s returned an unknown status", id)
		}
		// Always fetch detail at least once to bind the task identity and ticket to
		// the requested ID; even create can return completed according to the enum.
		t = task{}
		if err := c.do(ctx, http.MethodGet, api+"/"+id, c.token, http.StatusOK, nil, &t); err != nil {
			return result, fmt.Errorf("WorkBuddy task %s status: %w", id, err)
		}
		if t.ID != id {
			return result, fmt.Errorf("WorkBuddy task %s status identity mismatch", id)
		}
		if t.Status == "completed" {
			raw, err := c.readOverview(ctx, t)
			if err != nil {
				return result, fmt.Errorf("WorkBuddy task %s result: %w", id, err)
			}
			result.JSON = raw
			return result, nil
		}
		switch t.Status {
		case "CREATING", "idle", "planning", "working":
		default:
			continue
		}
		select {
		case <-ctx.Done():
			return result, fmt.Errorf("WorkBuddy task %s completion unknown: %w", id, ctx.Err())
		case <-time.After(c.poll):
		}
	}
}

type overviewResponse struct {
	Code *int `json:"code"`
	Data struct {
		SessionID  string `json:"sessionId"`
		Pagination struct {
			HasMore bool `json:"hasMore"`
		} `json:"pagination"`
		Artifacts []struct {
			SessionID string `json:"sessionId"`
			Event     string `json:"event"`
			Artifact  struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"artifact"`
		} `json:"artifacts"`
	} `json:"data"`
}

func overviewURL(link, id string) (string, error) {
	u, err := url.Parse(link)
	// Only the exact sandbox-link shape shown for the official artifact REST
	// route is accepted. Gateway /sessions links are not interchangeable.
	if err != nil || u.Scheme != "https" || !sandboxHost.MatchString(u.Host) || u.User != nil ||
		u.EscapedPath() != "/acp" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", fmt.Errorf("%w: unsupported sandbox link", ErrResult)
	}
	u.Path, u.RawPath = "/api/session/artifacts", ""
	u.RawQuery = url.Values{"sessionId": {id}, "type": {"overview"}, "limit": {"2"}}.Encode()
	return u.String(), nil
}

func (c *Client) readOverview(ctx context.Context, t task) (json.RawMessage, error) {
	target, err := overviewURL(t.Link, t.ID)
	if err != nil {
		return nil, err
	}
	if !validBearer(t.Token) || t.ExpireAt <= time.Now().Unix() {
		return nil, ErrTaskTicket
	}
	var out overviewResponse
	if err := c.do(ctx, http.MethodGet, target, t.Token, http.StatusOK, nil, &out); err != nil {
		return nil, err
	}
	if out.Code == nil || *out.Code != 0 || out.Data.SessionID != t.ID ||
		out.Data.Pagination.HasMore || len(out.Data.Artifacts) != 1 {
		return nil, ErrResult
	}
	entry := out.Data.Artifacts[0]
	raw := []byte(strings.TrimSpace(entry.Artifact.Text))
	if entry.SessionID != t.ID || (entry.Event != "created" && entry.Event != "updated") ||
		entry.Artifact.Type != "overview" || len(raw) == 0 || raw[0] != '{' || !json.Valid(raw) {
		return nil, ErrResult
	}
	return json.RawMessage(raw), nil
}

func validBearer(value string) bool {
	return len(value) > 0 && len(value) <= 8192 && strings.IndexFunc(value, func(r rune) bool {
		return r < 33 || r > 126
	}) == -1
}

func (c *Client) do(ctx context.Context, method, target, token string, want int, data, out any) error {
	var body io.Reader
	if data != nil {
		raw, err := json.Marshal(data)
		if err != nil {
			return errors.New("WorkBuddy invalid request body")
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return errors.New("WorkBuddy invalid request")
	}
	if body != nil {
		req.GetBody = nil
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("WorkBuddy transport failed")
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		if req.URL.Host == "www.workbuddy.cn" {
			return ErrAccessToken
		}
		return ErrTaskTicket
	case http.StatusForbidden:
		return ErrScope
	}
	if resp.StatusCode != want {
		return fmt.Errorf("WorkBuddy unexpected HTTP status %d", resp.StatusCode)
	}
	mediaType, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return errors.New("WorkBuddy expected application/json")
	}
	const maxBytes = 1 << 20
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil || len(raw) > maxBytes || json.Unmarshal(raw, out) != nil {
		return errors.New("WorkBuddy invalid or oversized JSON response")
	}
	return nil
}
