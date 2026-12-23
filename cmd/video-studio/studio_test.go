package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/liangyt123/agentfactory/internal/storyplayback"
	"github.com/liangyt123/agentfactory/internal/studioengine"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

// The fake never enters the production build. Exercise the actual HTTP,
// media probes, SQLite catalog, StepHarbor admission/worker and download.
type signedTestEngine struct {
	calls  atomic.Int32
	mode   string
	output []byte
	styles map[string]*studioengine.TemplateSummary
}

func (f *signedTestEngine) Run(ctx context.Context, q studioengine.Request, stage func(string) error) (studioengine.Result, error) {
	f.calls.Add(1)
	out := studioengine.Result{RuleSHA256: strings.Repeat("a", 64), SkillSHA256: strings.Repeat("b", 64)}
	if q.Kind == "learn" {
		out.TemplateSummary = &studioengine.TemplateSummary{VisualModes: []string{"presenter", "presenter-with-graphic"}, MedianShotFrames: 42, Palette: "dark-high-contrast", Handoff: "cut", HandoffOrigin: "safe-default", Unknown: []string{"transition", "audio-style"}}
		if supplied, ok := f.styles[q.SourceSHA256]; ok {
			out.TemplateSummary = supplied
		}
		if e := stage("analyze"); e != nil {
			return out, e
		}
		return out, stage("verify_template")
	}
	if q.RuleSHA256 != out.RuleSHA256 || q.SkillSHA256 != out.SkillSHA256 || !strings.HasPrefix(q.SourcePath, q.Workspace+string(filepath.Separator)) {
		return out, fmt.Errorf("incorrect pin")
	}
	if e := stage("render"); e != nil {
		return out, e
	}
	if e := os.Mkdir(q.OutputDir, 0700); e != nil {
		return out, e
	}
	// A deliberately synthetic byte receipt exercises publication integrity,
	// not semantic output. Production uses only studioengine.New().
	b := []byte("signed video bytes")
	if len(f.output) > 0 {
		b = f.output
	}
	if e := os.WriteFile(filepath.Join(q.OutputDir, "final.mp4"), b, 0600); e != nil {
		return out, e
	}
	out.FinalSHA256 = fmt.Sprintf("%x", sha256.Sum256(b))
	// Test-only local CAS fixture. The real engine produces this from actual media.
	clip := strings.Repeat("d", 64)
	v := storyplayback.Receipt{Schema: storyplayback.Schema, Video: out.FinalSHA256, Frames: 30, Holdout: true, Beats: []storyplayback.Beat{{Cue: 0, Start: 0, End: 30}}, Clips: []storyplayback.Clip{{Start: 0, End: 30, SHA: clip}}, Verdict: storyplayback.Verdict{Access: "continuous_av", Status: "pass", Reason: "Simulated test observation.", Media: []string{clip}, Observations: []storyplayback.Observation{{Frame: 5, Reason: "Synthetic timed result."}}}}
	reference := strings.Repeat("f", 64)
	v.Reference = &storyplayback.Reference{Schema: "agentfactory.reference-playback/v1", Selector: q.Selection, Rule: q.RuleSHA256, Profile: strings.Repeat("2", 64), Source: strings.Repeat("3", 64), Frames: 30, Clips: []storyplayback.Clip{{Start: 0, End: 30, SHA: reference}}}
	if f.mode == "other-template" {
		v.Reference.Selector = "different@1"
	}
	v.Verdict.Reference = v.Reference.Digest()
	refFrame := int64(4)
	v.Verdict.Observations[0].ReferenceClip = reference
	v.Verdict.Observations[0].ReferenceFrame = &refFrame
	v.Verdict.Observations[0].Role = "introduce"
	for _, dimension := range storyplayback.Dimensions() {
		v.Verdict.Aspects = append(v.Verdict.Aspects, storyplayback.Aspect{Dimension: dimension, Role: "introduce", Witness: reference, FilmFrame: 5, ReferenceFrame: 4, FilmEnd: 25, ReferenceEnd: 21, Result: "matches", ReferenceFact: dimension + ": synthetic reference composition.", CandidateFact: "Synthetic candidate composition.", Rationale: "Fixture for exercising the Studio download contract."})
	}
	if f.mode == "stale" {
		v.Video = strings.Repeat("c", 64)
	}
	if f.mode == "uncertain" {
		v.Verdict.Status = "uncertain"
	}
	if f.mode != "missing" {
		store, e := artifact.NewFilesystem(filepath.Join(q.Workspace, "rule-cas"), 64<<20)
		if e != nil {
			return out, e
		}
		raw, _ := json.Marshal(v)
		out.Playback, e = store.Put(ctx, bytes.NewReader(raw), "application/json")
		if e != nil {
			return out, e
		}
	}
	switch f.mode {
	case "negative":
		return out, &studioengine.Blocked{Code: "quality_not_accepted"}
	case "changed":
		out.SkillSHA256 = strings.Repeat("e", 64)
	case "digest":
		out.FinalSHA256 = strings.Repeat("e", 64)
	}
	return out, stage("verify")
}
func movie(t *testing.T) []byte { return coloredMovie(t, "blue") }
func coloredMovie(t *testing.T, color string) []byte {
	t.Helper()
	for _, name := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skip("requires ffmpeg and ffprobe")
		}
	}
	out := filepath.Join(t.TempDir(), "sample.mp4")
	if b, e := exec.Command("ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "color=size=96x160:rate=10:color="+color, "-f", "lavfi", "-i", "sine=frequency=268", "-t", "0.4", "-threads", "1", "-c:v", "mpeg4", "-c:a", "aac", out).CombinedOutput(); e != nil {
		t.Fatal(e, string(b))
	}
	b, e := os.ReadFile(out)
	if e != nil {
		t.Fatal(e)
	}
	return b
}

type apiClient struct {
	t    *testing.T
	c    *http.Client
	base string
}

func setup(t *testing.T, dir string, engine studioengine.Engine) (*studio, apiClient, func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	s, e := openStudio(ctx, dir, engine)
	if e != nil {
		cancel()
		t.Fatal(e)
	}
	srv := httptest.NewServer(s.handler())
	jar, _ := cookiejar.New(nil)
	c := apiClient{t, &http.Client{Jar: jar, Timeout: 20 * time.Second}, srv.URL}
	return s, c, func() {
		srv.Close()
		cancel()
		if e := s.close(); e != nil {
			t.Error(e)
		}
	}
}
func (c apiClient) do(req *http.Request, expect int) []byte {
	c.t.Helper()
	r, e := c.c.Do(req)
	if e != nil {
		c.t.Fatal(e)
	}
	defer r.Body.Close()
	b, e := io.ReadAll(r.Body)
	if e != nil {
		c.t.Fatal(e)
	}
	if r.StatusCode != expect {
		c.t.Fatalf("%s HTTP %d want %d: %.350s", req.URL, r.StatusCode, expect, b)
	}
	return b
}
func (c apiClient) get(path string, expect int) []byte {
	c.t.Helper()
	req, _ := http.NewRequest("GET", c.base+path, nil)
	return c.do(req, expect)
}
func (c apiClient) post(data []byte, key, sel string, status int) string {
	c.t.Helper()
	req, _ := http.NewRequest("POST", c.base+"/api/jobs", bytes.NewReader(data))
	req.Header.Set("X-Studio-Request", "1")
	req.Header.Set("Idempotency-Key", key)
	req.Header.Set("X-Project-Name", url.PathEscape("春日访谈 / 片段"))
	req.Header.Set("X-Intent", "learn")
	if sel != "" {
		req.Header.Set("X-Intent", "render")
		req.Header.Set("X-Template", sel)
	}
	var result struct{ ID string }
	if e := json.Unmarshal(c.do(req, status), &result); e != nil {
		c.t.Fatal(e)
	}
	if status == 202 && !idRE.MatchString(result.ID) {
		c.t.Fatal("missing project")
	}
	return result.ID
}
func (c apiClient) wait(id, status string) project {
	c.t.Helper()
	var state struct{ Projects []project }
	for until := time.Now().Add(10 * time.Second); time.Now().Before(until); {
		if e := json.Unmarshal(c.get("/api/state", 200), &state); e != nil {
			c.t.Fatal(e)
		}
		for _, p := range state.Projects {
			if p.ID == id && p.Status != "queued" && p.Status != "running" {
				if p.Status != status {
					c.t.Fatalf("wanted %s: %+v", status, p)
				}
				return p
			}
		}
		time.Sleep(30 * time.Millisecond)
	}
	c.t.Fatalf("timeout %+v", state)
	return project{}
}
func TestStudioLearnRenderIsolatedPersistent(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "private")
	// Two real, different MP4s, padded with legal "free" atoms to equal byte
	// size, so content and receipt identity, not a length check, must reject the swap.
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Fatal(err)
		}
	}
	good, bad := coloredMovie(t, "green"), coloredMovie(t, "yellow")
	length := max(len(good), len(bad)) + 8
	pad := func(b []byte) []byte {
		extra := make([]byte, length-len(b))
		binary.BigEndian.PutUint32(extra, uint32(len(extra)))
		copy(extra[4:8], "free")
		return append(b, extra...)
	}
	good, bad = pad(good), pad(bad)
	f := &signedTestEngine{output: good}
	s, c, close1 := setup(t, dir, f)
	closed := false
	defer func() {
		if !closed {
			close1()
		}
	}()
	b := movie(t)
	c.get("/api/state", 200)
	key := randomHex(16)
	id := c.post(b, key, "", 202)
	p := c.wait(id, "ready")
	if c.post(b, key, "", 202) != id || f.calls.Load() != 1 {
		t.Fatal("duplicate learning")
	}
	c.post(b, key, p.Selection, 409)
	cover := c.get("/api/jobs/"+id+"/cover", 200)
	if !bytes.HasPrefix(cover, []byte{255, 216}) {
		t.Fatal("not a JPEG")
	}
	other := c
	other.c = &http.Client{}
	other.c.Jar, _ = cookiejar.New(nil)
	if bytes.Contains(other.get("/api/state", 200), []byte(id)) {
		t.Fatal("private query leak")
	}
	other.get("/api/jobs/"+id+"/cover", 404)
	other.get("/api/jobs/"+id+"/events", 404)
	other.post(b, randomHex(16), p.Selection, 404)
	c.get("/api/jobs/"+id+"/film", 404)
	c.post(b, randomHex(16), p.Selection, 422)
	rid := c.post(coloredMovie(t, "red"), randomHex(16), p.Selection, 202)
	rendered := c.wait(rid, "completed")
	if rendered.Selection != p.Selection || rendered.Bytes == 0 {
		t.Fatal(rendered)
	}
	if !bytes.Contains(c.get("/api/jobs/"+rid+"/events", 200), []byte("verify")) {
		t.Fatal("missing log")
	}
	other.get("/api/jobs/"+rid+"/film", 404)
	other.get("/api/jobs/"+rid+"/review", 404)
	if _, err := s.db.Exec("UPDATE studio_versions SET skill_sha=rule_sha"); err == nil {
		t.Fatal("mutable version")
	}
	closed = true
	close1()
	s2, c2, close2 := setup(t, dir, f)
	defer close2()
	c2.c = c.c
	c2.wait(rid, "completed")
	path := "/api/jobs/" + rid + "/film"
	c2.get(path+"?download=1", 409)
	c2.get("/api/jobs/"+rid+"/review", 200)
	c2.annotate(rid, map[string]any{"action": "accept", "viewer": true}, 409)
	c2.annotate(rid, map[string]any{"action": "accept", "viewer": true, "template": true}, 409)
	c2.annotate(rid, map[string]any{"action": "accept", "viewer": true, "template": true, "speech": true}, 200)
	if b := c2.get(path+"?download=1", 200); !bytes.Equal(b, good) {
		t.Fatal("bad bytes")
	}
	req, _ := http.NewRequest("GET", c2.base+path, nil)
	req.Header.Set("Range", "bytes=0-5")
	if !bytes.Equal(c2.do(req, 206), good[:6]) {
		t.Fatal("range")
	}
	var owner string
	if e := s2.db.QueryRow("SELECT owner FROM studio_projects WHERE id=?", rid).Scan(&owner); e != nil {
		t.Fatal(e)
	}
	var oldRef string
	if e := s2.db.QueryRow("SELECT receipt_sha FROM studio_playback_approvals WHERE project_id=?", rid).Scan(&oldRef); e != nil {
		t.Fatal(e)
	}
	if _, e := s2.db.Exec("UPDATE studio_playback_approvals SET receipt_sha=? WHERE project_id=?", strings.Repeat("f", 64), rid); e != nil {
		t.Fatal(e)
	}
	c2.get(path, 409)
	if _, e := s2.db.Exec("UPDATE studio_playback_approvals SET receipt_sha=? WHERE project_id=?", oldRef, rid); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(s2.output(owner, rid), "final.mp4"), bad, 0600); e != nil {
		t.Fatal(e)
	}
	c2.get(path, 409) // unchanged authentic receipt + substituted movie, same length
	req, _ = http.NewRequest("GET", c2.base+path, nil)
	req.Header.Set("Range", "bytes=0-5")
	c2.do(req, 409)
	// Even a new download row with the correct new file SHA cannot reuse the good film's approval.
	if _, e := s2.db.Exec("UPDATE studio_deliveries SET sha=? WHERE project_id=?", fmt.Sprintf("%x", sha256.Sum256(bad)), rid); e != nil {
		t.Fatal(e)
	}
	c2.get(path+"?download=1", 409)
	if f.calls.Load() != 2 {
		t.Fatal("replayed committed jobs")
	}
}
func TestStudioRejectsUnacceptedFilm(t *testing.T) {
	b := movie(t)
	for _, mode := range []string{"negative", "changed", "digest", "missing", "uncertain", "stale", "other-template"} {
		t.Run(mode, func(t *testing.T) {
			_, c, close1 := setup(t, filepath.Join(t.TempDir(), "store"), &signedTestEngine{mode: mode})
			defer close1()
			c.get("/api/state", 200)
			p := c.wait(c.post(b, randomHex(16), "", 202), "ready")
			id := c.post(coloredMovie(t, "red"), randomHex(16), p.Selection, 202)
			c.wait(id, "blocked")
			c.get("/api/jobs/"+id+"/film", 404)
		})
	}
}

// The version is seeded by the existing test fixture; the render job goes
// through real Studio HTTP, SQLite, StepHarbor and the real engine guard.
type privateSerialStudioTestEngine struct {
	learn, render studioengine.Engine
}

func (e privateSerialStudioTestEngine) Run(ctx context.Context, request studioengine.Request, stage func(string) error) (studioengine.Result, error) {
	if request.Kind == "learn" {
		return e.learn.Run(ctx, request, stage)
	}
	return e.render.Run(ctx, request, stage)
}

func TestStudioPrivateSerialMissingReviewerCannotOpenFilm(t *testing.T) {
	t.Setenv("AF_STUDIO_PRIVATE_SERIAL", "1")
	t.Setenv("AF_STUDIO_INDEPENDENT_REVIEW_MCP", filepath.Join(t.TempDir(), "missing-reviewer.json"))
	learn := &signedTestEngine{}
	s, c, closeServer := setup(t, filepath.Join(t.TempDir(), "store"),
		privateSerialStudioTestEngine{learn: learn, render: studioengine.New()})
	defer closeServer()
	c.get("/api/state", 200)
	template := c.wait(c.post(movie(t), randomHex(16), "", 202), "ready")
	key, source := randomHex(16), coloredMovie(t, "red")
	id := c.post(source, key, template.Selection, 202)
	q := c.wait(id, "blocked")
	if q.Reason != "blocked_review" || q.Bytes != 0 {
		t.Fatalf("missing reviewer state = %#v", q)
	}
	if c.post(source, key, template.Selection, 202) != id {
		t.Fatal("repeated submission forked the blocked order")
	}
	var owner string
	if err := s.db.QueryRow("SELECT owner FROM studio_projects WHERE id=?", id).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.output(owner, id)); !os.IsNotExist(err) {
		t.Fatalf("review prerequisite should stop before any output, got %v", err)
	}
	c.get("/api/jobs/"+id+"/film", 404)
}

type studioAssetWaitFixture struct {
	signedTestEngine
	callsToRender atomic.Int32
	supplied      chan struct{}
}

func (e *studioAssetWaitFixture) PrivateSerial() bool { return true }

func (e *studioAssetWaitFixture) Run(ctx context.Context, request studioengine.Request, stage func(string) error) (studioengine.Result, error) {
	if request.Kind == "render" {
		if e.callsToRender.Add(1) == 1 {
			if err := stage("assets"); err != nil {
				return studioengine.Result{}, err
			}
			return studioengine.Result{}, &studioengine.Blocked{Code: "waiting_assets"}
		}
		select {
		case <-e.supplied:
		case <-ctx.Done():
			return studioengine.Result{}, ctx.Err()
		}
	}
	return e.signedTestEngine.Run(ctx, request, stage)
}

func TestStudioAssetWaitRetriesSameOrderAndDoesNotOpenEarly(t *testing.T) {
	fixture := &studioAssetWaitFixture{supplied: make(chan struct{})}
	_, c, closeServer := setup(t, filepath.Join(t.TempDir(), "store"), fixture)
	fixture.signedTestEngine.output = movie(t)
	released := false
	defer func() {
		if !released {
			close(fixture.supplied)
		}
		closeServer()
	}()
	c.get("/api/state", 200)
	template := c.wait(c.post(movie(t), randomHex(16), "", 202), "ready")
	key, source := randomHex(16), coloredMovie(t, "red")
	id := c.post(source, key, template.Selection, 202)
	until := time.Now().Add(3 * time.Second)
	for {
		var events []struct{ Status, Stage string }
		if err := json.Unmarshal(c.get("/api/jobs/"+id+"/events", 200), &events); err != nil {
			t.Fatal(err)
		}
		sawWait := false
		for _, event := range events {
			sawWait = sawWait || (event.Status == "queued" && event.Stage == "assets")
		}
		if sawWait {
			break
		}
		if time.Now().After(until) {
			t.Fatal("no durable asset wait event")
		}
		time.Sleep(40 * time.Millisecond)
	}
	c.get("/api/jobs/"+id+"/film", 404)
	close(fixture.supplied)
	released = true
	c.wait(id, "completed")
	if fixture.callsToRender.Load() != 2 || c.post(source, key, template.Selection, 202) != id {
		t.Fatal("resume did not use one existing order")
	}
	c.get("/api/jobs/"+id+"/film", 200) // fixture acceptance, not an actual AV verdict
}

func TestStudioRealEngineUnavailableAndBadInput(t *testing.T) {
	t.Setenv("AF_STUDIO_CLI", "")
	s, c, close1 := setup(t, filepath.Join(t.TempDir(), "store"), studioengine.New())
	defer close1()
	c.post([]byte("x"), randomHex(16), "", 401)
	c.get("/api/state", 200)
	c.post([]byte("#EXTM3U\nfile:///tmp/private"), randomHex(16), "", 422)
	c.post([]byte("garbage"), randomHex(16), "latest", 404)
	req, _ := http.NewRequest("POST", c.base+"/api/jobs", nil)
	req.Header.Set("Origin", "https://other.invalid")
	req.Header.Set("X-Studio-Request", "1")
	c.do(req, 403)
	req, _ = http.NewRequest("GET", c.base+"/api/state", nil)
	req.Host = "evil.invalid"
	c.do(req, 403)
	p := c.wait(c.post(movie(t), randomHex(16), "", 202), "blocked")
	if p.Reason != "engine_unavailable" {
		t.Fatal(p)
	}
	var n int
	if e := s.db.QueryRow("SELECT count(*) FROM studio_versions").Scan(&n); e != nil || n != 0 {
		t.Fatal("phantom ready template")
	}
	c.get("/api/jobs/"+p.ID+"/film", 404)
}

// TestBrowser exercises a real browser and a real HTTP server, never a
// frontend mock, and cannot activate the fixture engine in a release build.
func TestBrowser(t *testing.T) {
	if os.Getenv("AF_STUDIO_BROWSER") == "" {
		t.Skip("set AF_STUDIO_BROWSER and install Playwright for Node")
	}
	dir := t.TempDir()
	source := filepath.Join(dir, "studio-test.mp4")
	if b, e := exec.Command("ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=360x640:rate=15", "-f", "lavfi", "-i", "sine=frequency=268", "-t", "1", "-threads", "1", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", source).CombinedOutput(); e != nil {
		t.Fatal(e, string(b))
	}
	data, e := os.ReadFile(source)
	if e != nil {
		t.Fatal(e)
	}
	f := &signedTestEngine{output: data}
	_, client, closeServer := setup(t, filepath.Join(dir, "private"), f)
	defer closeServer()
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Second)
	defer cancel()
	reference := filepath.Join(dir, "reference.mp4")
	if err := os.WriteFile(reference, movie(t), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, "node", "testdata/browser.cjs", client.base, source, reference)
	if b, e := cmd.CombinedOutput(); e != nil {
		t.Fatal(e, string(b))
	} else {
		t.Log(string(b))
	}
	if f.calls.Load() != 4 {
		t.Fatalf("two independent learn+produce browser flows: got %d runs", f.calls.Load())
	}
}

func TestStagingCleanupScope(t *testing.T) {
	s, c, done := setup(t, filepath.Join(t.TempDir(), "private"), new(signedTestEngine))
	defer done()
	c.get("/api/state", 200)
	proj := c.wait(c.post(movie(t), randomHex(16), "", 202), "ready")
	var owner, source string
	if err := s.db.QueryRow("SELECT owner,source_sha FROM studio_projects WHERE id=?", proj.ID).Scan(&owner, &source); err != nil {
		t.Fatal(err)
	}
	acknowledged := s.source(owner, source)
	temp := filepath.Join(s.space(owner), ".upload-aborted")
	fresh := filepath.Join(s.space(owner), ".upload-recent")
	orphan := s.source(owner, strings.Repeat("e", 64))
	for _, path := range []string{temp, fresh, orphan} {
		if err := os.WriteFile(path, []byte("temporary"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-26 * time.Hour)
	for _, path := range []string{temp, acknowledged, orphan} {
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.cleanStaging(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{acknowledged, fresh} {
		if _, err := os.Stat(path); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{temp, orphan} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("orphan not removed")
		}
	}
}

// Separate uploads deliberately share a display name. The API must bind to
// the exact learned revision, never to a name, its media or the latest job.
func TestStudioTemplateSummariesAreOwnedAndVersionBound(t *testing.T) {
	one, two, zero := movie(t), coloredMovie(t, "red"), coloredMovie(t, "black")
	sum := func(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
	a := &studioengine.TemplateSummary{VisualModes: []string{"presenter"}, MedianShotFrames: 102, Unknown: []string{"audio-style", "visual-palette"}}
	b := &studioengine.TemplateSummary{VisualModes: []string{"full-graphic"}, MedianShotFrames: 39, Palette: "light-high-contrast", Handoff: "eased", HandoffOrigin: "editorial-override", Unknown: []string{"continuity"}}
	f := &signedTestEngine{styles: map[string]*studioengine.TemplateSummary{sum(one): a, sum(two): b, sum(zero): nil}}
	dir := filepath.Join(t.TempDir(), "private")
	s, c, close1 := setup(t, dir, f)
	closed := false
	defer func() {
		if !closed {
			close1()
		}
	}()
	c.get("/api/state", 200)
	got1 := c.wait(c.post(one, randomHex(16), "", 202), "ready")
	got2 := c.wait(c.post(two, randomHex(16), "", 202), "ready")
	if got1.Selection == got2.Selection || got1.Name != got2.Name || got1.TemplateSummary == nil || got2.TemplateSummary == nil {
		t.Fatal("invalid styled template association")
	}
	same := func(p project, want *studioengine.TemplateSummary) {
		t.Helper()
		av, _ := json.Marshal(p.TemplateSummary)
		bv, _ := json.Marshal(want)
		if !bytes.Equal(av, bv) {
			t.Fatalf("summary mismatch: %s != %s", av, bv)
		}
	}
	same(got1, a)
	same(got2, b)
	denied := c.wait(c.post(zero, randomHex(16), "", 202), "blocked")
	if denied.Reason != "template_summary_unavailable" || denied.TemplateSummary != nil {
		t.Fatal(denied)
	}
	c.post(one, randomHex(16), denied.Selection, 404)
	other := c
	other.c = &http.Client{}
	other.c.Jar, _ = cookiejar.New(nil)
	raw := other.get("/api/state", 200)
	if bytes.Contains(raw, []byte(got1.ID)) || bytes.Contains(raw, []byte(got2.ID)) || bytes.Contains(raw, []byte(got2.TemplateSummary.Palette)) {
		t.Fatal("style leaked across workspaces")
	}
	other.post(one, randomHex(16), got2.Selection, 404)
	if _, e := s.db.Exec("UPDATE studio_template_summaries SET payload='{}' WHERE selection=?", got2.Selection); e == nil {
		t.Fatal("mutable template summary")
	}
	// Simulate opening a database created before the additive table existed.
	if _, e := s.db.Exec("DELETE FROM studio_template_summaries WHERE selection=?", got2.Selection); e != nil {
		t.Fatal(e)
	}
	if _, e := s.db.Exec(`INSERT INTO studio_template_summaries(owner,selection,rule_sha,skill_sha,payload)
	  SELECT owner,selection,rule_sha,?, '{}' FROM studio_versions WHERE selection=?`, strings.Repeat("d", 64), got2.Selection); e == nil {
		t.Fatal("wrong digest became attached to a legacy version")
	}
	close1()
	closed = true
	_, c2, close2 := setup(t, dir, f)
	defer close2()
	c2.c = c.c
	same(c2.wait(got1.ID, "ready"), a)
	if legacy := c2.wait(got2.ID, "ready"); legacy.TemplateSummary != nil {
		t.Fatal("legacy template acquired unverified defaults")
	}
}

func TestMediaAdmissionMatchesProductionLengthLimit(t *testing.T) {
	if !validStudioDuration(1800) || validStudioDuration(1800.001) || validStudioDuration(0.099) {
		t.Fatal("browser media admission differs from roughcut duration limit")
	}
}

func (c apiClient) annotate(id string, payload map[string]any, status int) []byte {
	path := "/api/jobs/" + id + "/review"
	var x struct{ Digest string }
	if err := json.Unmarshal(c.get(path, 200), &x); err != nil {
		c.t.Fatal(err)
	}
	payload["digest"] = x.Digest
	data, _ := json.Marshal(payload)
	req, _ := http.NewRequest("POST", c.base+path, bytes.NewReader(data))
	req.Header.Set("X-Studio-Request", "1")
	return c.do(req, status)
}

func TestTimedRework(t *testing.T) {
	f := &signedTestEngine{output: movie(t)}
	s, c, closeServer := setup(t, filepath.Join(t.TempDir(), "store"), f)
	defer closeServer()
	c.get("/api/state", 200)
	tmpl := c.wait(c.post(movie(t), randomHex(16), "", 202), "ready")
	id := c.post(coloredMovie(t, "red"), randomHex(16), tmpl.Selection, 202)
	c.wait(id, "completed")
	c.annotate(id, map[string]any{"action": "note", "ms": 300, "end_ms": 100, "category": "节奏", "note": "调整过渡"}, 400)
	c.annotate(id, map[string]any{"action": "note", "ms": 100, "end_ms": 300, "category": "声音", "note": "句首断音"}, 200)
	c.annotate(id, map[string]any{"action": "accept", "viewer": true, "template": true, "speech": true, "count": 1}, 409)
	var x struct{ Revision string }
	json.Unmarshal(c.annotate(id, map[string]any{"action": "return", "count": 1}, 200), &x)
	c.annotate(id, map[string]any{"action": "return", "count": 1}, 409)
	if p := c.wait(x.Revision, "blocked"); p.Reason != "unchanged_revision" {
		t.Fatal(p)
	}
	var n int
	if e := s.db.QueryRow("SELECT count(*) FROM studio_skill_cases WHERE revision=? AND end_ms=300 AND verdict='returned'", x.Revision).Scan(&n); e != nil || n != 1 {
		t.Fatal(n, e)
	}
}
