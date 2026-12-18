package workbuddy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type fixtureTransport struct {
	t         *testing.T
	serverURL *url.URL
	base      http.RoundTripper
}

func (f fixtureTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != "https" || (req.URL.Host != "www.workbuddy.cn" && !sandboxHost.MatchString(req.URL.Host)) {
		f.t.Error("request attempted an untrusted endpoint")
		return nil, errors.New("untrusted fixture endpoint")
	}
	if req.Method == http.MethodPost && req.GetBody != nil {
		f.t.Error("mutating body is replayable")
	}
	cloned := req.Clone(req.Context())
	cloned.Header.Set("Test-Original-Host", req.URL.Host)
	cloned.URL.Host = f.serverURL.Host
	cloned.Host = f.serverURL.Host
	return f.base.RoundTrip(cloned)
}

func fixtureClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewTLSServer(handler)
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	client, err := New("fixture-access", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	client.http.Transport = fixtureTransport{t, u, srv.Client().Transport}
	client.poll = time.Millisecond
	return client
}

func TestWorkBuddyCreateObserveReadOverview(t *testing.T) {
	var posts, polls, reads atomic.Int32
	const prompt = "只输出这段真实任务的 JSON。"
	client := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		switch r.URL.Path {
		case "/openapi/v2/tasks":
			posts.Add(1)
			var input map[string]string
			if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer fixture-access" ||
				json.NewDecoder(r.Body).Decode(&input) != nil || len(input) != 1 || input["prompt"] != prompt {
				t.Error("expected one official create with the actual task prompt and access token")
			}
			w.WriteHeader(http.StatusCreated)
			fmt.Fprint(w, `{"task_id":"123","status":"working"}`)
		case "/openapi/v2/tasks/123":
			if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer fixture-access" {
				t.Error("unexpected task-status request")
			}
			if polls.Add(1) == 1 {
				fmt.Fprint(w, `{"task_id":"123","status":"planning"}`)
			} else {
				fmt.Fprintf(w, `{"task_id":"123","status":"completed","link":"https://123-fixture.ap-guangzhou.agentos-run.net/acp","token":"fixture-ticket","expire_at":%d}`, time.Now().Unix()+60)
			}
		case "/api/session/artifacts":
			reads.Add(1)
			if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer fixture-ticket" ||
				r.Header.Get("Test-Original-Host") != "123-fixture.ap-guangzhou.agentos-run.net" ||
				r.URL.Query().Get("sessionId") != "123" || r.URL.Query().Get("type") != "overview" {
				t.Error("artifact lookup is not bound to the documented origin, session and ticket")
			}
			fmt.Fprint(w, `{"code":0,"data":{"sessionId":"123","artifacts":[{"sessionId":"123","event":"created","artifact":{"type":"overview","text":"{\"ok\":true}"}}],"pagination":{"hasMore":false}}}`)
		default:
			t.Error("unexpected endpoint or ACP re-submission")
			http.NotFound(w, r)
		}
	})
	result, err := client.Run(context.Background(), prompt)
	if err != nil || result.TaskID != "123" || string(result.JSON) != `{"ok":true}` || posts.Load() != 1 ||
		polls.Load() != 2 || reads.Load() != 1 {
		t.Fatalf("result=%+v posts=%d polls=%d reads=%d err=%v", result, posts.Load(), polls.Load(), reads.Load(), err)
	}
}

func TestWorkBuddyFailsClosedWithoutResubmission(t *testing.T) {
	const safe = "https://123-fixture.ap-guangzhou.agentos-run.net/acp"
	cases := []struct {
		name, link, state                                  string
		createCode, assetCode                              int
		expired, wrongTask, wrongArtifact, missingArtifact bool
		want                                               error
	}{
		{name: "access expired", createCode: 401, want: ErrAccessToken},
		{name: "scope denied", createCode: 403, want: ErrScope},
		{name: "redirect on mutation", createCode: 307},
		{name: "ambiguous gateway failure", createCode: 503},
		{name: "unsupported gateway shape", link: "https://acp.workbuddy.cn/sessions/123", want: ErrResult},
		{name: "untrusted sandbox", link: "https://other.invalid/acp", want: ErrResult},
		{name: "wrong task", wrongTask: true},
		{name: "unknown task status", state: "finished"},
		{name: "pending never retriggers", state: "pending"},
		{name: "known expired ticket", expired: true, want: ErrTaskTicket},
		{name: "ticket rejected", assetCode: 401, want: ErrTaskTicket},
		{name: "redirect on artifact", assetCode: 302},
		{name: "wrong artifact session", wrongArtifact: true, want: ErrResult},
		{name: "missing document", missingArtifact: true, want: ErrResult},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var posts, leaks atomic.Int32
			c := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/openapi/v2/tasks":
					posts.Add(1)
					if tc.createCode != 0 {
						w.Header().Set("Location", "https://www.workbuddy.cn/should-not-follow")
						w.WriteHeader(tc.createCode)
						fmt.Fprint(w, `{"error":"credential-like text that must not appear"}`)
						return
					}
					w.WriteHeader(http.StatusCreated)
					fmt.Fprint(w, `{"task_id":"123","status":"working"}`)
				case "/openapi/v2/tasks/123":
					id, state, link, expiry := "123", "completed", safe, time.Now().Unix()+60
					if tc.wrongTask {
						id = "999"
					}
					if tc.state != "" {
						state = tc.state
					}
					if tc.link != "" {
						link = tc.link
					}
					if tc.expired {
						expiry = 1
					}
					fmt.Fprintf(w, `{"task_id":%q,"status":%q,"link":%q,"token":"fixture-ticket","expire_at":%d}`, id, state, link, expiry)
				case "/api/session/artifacts":
					if tc.assetCode != 0 {
						w.Header().Set("Location", "https://www.workbuddy.cn/should-not-follow")
						w.WriteHeader(tc.assetCode)
						return
					}
					if tc.wrongArtifact {
						fmt.Fprint(w, `{"code":0,"data":{"sessionId":"123","artifacts":[{"sessionId":"987","event":"created","artifact":{"type":"overview","text":"{}"}}]}}`)
						return
					}
					if tc.missingArtifact {
						fmt.Fprint(w, `{"code":0,"data":{"sessionId":"123","artifacts":[]}}`)
						return
					}
					t.Error("artifact request should not have been sent")
				default:
					leaks.Add(1)
				}
			})
			out, err := c.Run(context.Background(), "actual task")
			if err == nil || len(out.JSON) != 0 || (tc.want != nil && !errors.Is(err, tc.want)) ||
				strings.Contains(err.Error(), "credential-like text") || posts.Load() != 1 || leaks.Load() != 0 {
				t.Fatalf("out=%+v err=%v posts=%d unexpected=%d", out, err, posts.Load(), leaks.Load())
			}
		})
	}
}

func TestWorkBuddyReadDeadlineKeepsKnownTaskID(t *testing.T) {
	var postings atomic.Int32
	client := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodPost:
			postings.Add(1)
			w.WriteHeader(http.StatusCreated)
			fmt.Fprint(w, `{"task_id":"123","status":"working"}`)
		case http.MethodGet:
			<-r.Context().Done()
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	out, err := client.Run(ctx, "actual task")
	if !errors.Is(err, context.DeadlineExceeded) || out.TaskID != "123" || postings.Load() != 1 {
		t.Fatalf("out=%+v err=%v posts=%d", out, err, postings.Load())
	}
}
