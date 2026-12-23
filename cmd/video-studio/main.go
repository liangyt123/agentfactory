// Command video-studio serves the private AgentFactory production workspace.
// It intentionally exposes no filesystem, operator, shell or approval APIs.
package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/liangyt123/agentfactory/internal/studioengine"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

//go:embed web/*
var assets embed.FS

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func problem(w http.ResponseWriter, status int, code string) {
	reply(w, status, map[string]string{"error": code})
}

func (s *studio) handler() http.Handler {
	mux := http.NewServeMux()
	for route, file := range map[string]string{"/{$}": "index.html", "/studio.css": "studio.css", "/studio.js": "studio.js", "/brand.svg": "brand.svg", "/sequence.svg": "sequence.svg"} {
		mux.HandleFunc("GET "+route, func(w http.ResponseWriter, r *http.Request) {
			b, e := assets.ReadFile("web/" + file)
			if e != nil {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", map[string]string{".html": "text/html; charset=utf-8", ".css": "text/css; charset=utf-8", ".js": "text/javascript; charset=utf-8", ".svg": "image/svg+xml"}[filepath.Ext(file)])
			w.Write(b)
		})
	}
	mux.HandleFunc("GET /api/jobs/{id}/preview", s.private(s.review))
	mux.HandleFunc("GET /api/jobs/{id}/review", s.private(s.review))
	mux.HandleFunc("POST /api/jobs/{id}/review", s.private(s.review))
	mux.HandleFunc("GET /api/state", s.private(s.state))
	mux.HandleFunc("POST /api/jobs", s.private(s.create))
	mux.HandleFunc("GET /api/jobs/{id}/film", s.private(s.download))
	mux.HandleFunc("GET /api/jobs/{id}/cover", s.private(s.thumb))
	mux.HandleFunc("GET /api/jobs/{id}/events", s.private(s.events))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; base-uri 'none'; connect-src 'self'; style-src 'self'; script-src 'self'; img-src 'self' blob:; media-src 'self' blob:; frame-ancestors 'none'; form-action 'self'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		if host != "localhost" && host != "127.0.0.1" && host != "::1" {
			problem(w, 403, "origin")
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
			problem(w, 403, "origin")
			return
		}
		if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
			problem(w, 403, "origin")
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// A 256-bit browser capability identifies an isolated local workspace. It is
// never accepted in a query, path, script-visible cookie or uploaded metadata.
func (s *studio) private(next func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" && r.Header.Get("X-Studio-Request") != "1" {
			problem(w, 403, "origin")
			return
		}
		c, e := r.Cookie("af_studio")
		if e != nil || !digestRE.MatchString(c.Value) {
			if r.URL.Path != "/api/state" {
				problem(w, 401, "session")
				return
			}
			c = &http.Cookie{Name: "af_studio", Value: randomHex(32), HttpOnly: true, SameSite: http.SameSiteStrictMode, Path: "/api/", MaxAge: 180 * 86400}
			http.SetCookie(w, c)
		}
		owner := fmt.Sprintf("%x", sha256.Sum256([]byte(c.Value)))
		next(w, r, owner)
	}
}

const maxTemplateSummary = 2048

type project struct {
	Review          string                        `json:"review,omitempty"`
	ID              string                        `json:"id"`
	Kind            string                        `json:"kind"`
	Name            string                        `json:"name"`
	Selection       string                        `json:"selection"`
	Status          string                        `json:"status"`
	Stage           string                        `json:"stage"`
	Reason          string                        `json:"reason,omitempty"`
	Created         int64                         `json:"created"`
	Width           int                           `json:"width"`
	Height          int                           `json:"height"`
	Duration        int64                         `json:"duration_ms"`
	Bytes           int64                         `json:"bytes,omitempty"`
	TemplateSummary *studioengine.TemplateSummary `json:"template_summary,omitempty"`
}

func (s *studio) state(w http.ResponseWriter, r *http.Request, owner string) {
	rows, err := s.db.QueryContext(r.Context(), `SELECT p.id,p.kind,p.title,p.selection,j.status,j.stage,j.reason,p.created,
 m.width,m.height,m.duration_ms,COALESCE(d.bytes,0), COALESCE(s.payload,''),coalesce(a.verdict,'')
 FROM studio_projects p JOIN studio_jobs j ON p.id=j.project_id
 JOIN studio_media m ON p.source_sha=m.sha AND p.owner=m.owner
 LEFT JOIN studio_reviews a ON a.project_id=p.id LEFT JOIN studio_deliveries d ON p.id=d.project_id
 LEFT JOIN studio_versions v ON p.kind='learn' AND j.status='ready' AND p.owner=v.owner AND p.id=v.project_id AND p.selection=v.selection
 LEFT JOIN studio_template_summaries s ON s.owner=v.owner AND s.selection=v.selection AND s.rule_sha=v.rule_sha AND s.skill_sha=v.skill_sha
 WHERE p.owner=? AND (p.kind='learn' OR p.id IN (SELECT id FROM studio_projects WHERE owner=? AND kind='render' ORDER BY created DESC LIMIT 100))
 ORDER BY p.created DESC,p.id`, owner, owner)
	if err != nil {
		problem(w, 500, "storage_unavailable")
		return
	}
	defer rows.Close()
	list := []project{}
	for rows.Next() {
		var p project
		var summary string
		if err = rows.Scan(&p.ID, &p.Kind, &p.Name, &p.Selection, &p.Status, &p.Stage, &p.Reason, &p.Created, &p.Width, &p.Height, &p.Duration, &p.Bytes, &summary, &p.Review); err != nil {
			problem(w, 500, "storage_unavailable")
			return
		}
		if len(summary) > 0 && len(summary) <= maxTemplateSummary {
			var d studioengine.TemplateSummary
			if err = json.Unmarshal([]byte(summary), &d); err == nil && d.Validate() == nil {
				p.TemplateSummary = &d
			}
		}
		list = append(list, p)
	}
	if rows.Err() != nil {
		problem(w, 500, "storage_unavailable")
		return
	}
	reply(w, 200, map[string]any{"projects": list, "max_upload_bytes": maxUpload})
}
func (s *studio) create(w http.ResponseWriter, r *http.Request, owner string) {
	select {
	case s.uploading <- struct{}{}:
		defer func() { <-s.uploading }()
	default:
		problem(w, 429, "busy")
		return
	}
	q := submission{owner: owner, id: randomHex(16), key: r.Header.Get("Idempotency-Key"), kind: r.Header.Get("X-Intent"), selection: r.Header.Get("X-Template")}
	name, e := url.PathUnescape(r.Header.Get("X-Project-Name"))
	q.title = strings.TrimSpace(name)
	if e != nil || q.title == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > 60 || strings.IndexFunc(name, unicode.IsControl) != -1 || !idRE.MatchString(q.key) {
		problem(w, 400, "invalid_name")
		return
	}
	switch q.kind {
	case "preview":
		q.kind = "render"
		q.selection = "manual"
	case "learn":
		q.selection = "tmpl_" + q.id + "@1"
	case "render":
		var ok bool
		if !selectionRE.MatchString(q.selection) || s.db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM studio_versions WHERE owner=? AND selection=?)", owner, q.selection).Scan(&ok) != nil || !ok {
			problem(w, 404, "template_unavailable")
			return
		}
	default:
		problem(w, 400, "invalid_job")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload)
	if r.ContentLength > maxUpload {
		problem(w, 413, "too_large")
		return
	}
	id, err := s.ingest(r.Context(), q, r.Body)
	var big *http.MaxBytesError
	switch {
	case err == nil:
		reply(w, http.StatusAccepted, map[string]string{"id": id})
	case errors.As(err, &big):
		problem(w, 413, "too_large")
	case errors.Is(err, errReference):
		problem(w, 422, "same_reference")
	case errors.Is(err, errVideo):
		problem(w, 422, "invalid_video")
	case errors.Is(err, errFull):
		problem(w, 429, "capacity")
	case errors.Is(err, errConflict):
		problem(w, 409, "conflict")
	case errors.Is(err, errSelector):
		problem(w, 404, "template_unavailable")
	default:
		log.Printf("admission %s: %v", q.id, err)
		problem(w, 500, "storage_unavailable")
	}
}
func (s *studio) download(w http.ResponseWriter, r *http.Request, owner string) {
	var sha, selector, ruleSHA string
	var size int64
	id := r.PathValue("id")
	if !idRE.MatchString(id) || s.db.QueryRowContext(r.Context(), `SELECT d.sha,d.bytes,p.selection,v.rule_sha FROM studio_deliveries d JOIN studio_projects p ON p.id=d.project_id JOIN studio_jobs j ON j.project_id=p.id JOIN studio_versions v ON v.owner=p.owner AND v.selection=p.selection WHERE p.id=? AND p.owner=? AND p.kind='render' AND j.status='completed'`, id, owner).Scan(&sha, &size, &selector, &ruleSHA) != nil {
		problem(w, 404, "not_found")
		return
	}
	if r.URL.Query().Get("download") == "1" {
		var ok bool
		if s.db.QueryRowContext(r.Context(), "SELECT NOT EXISTS(SELECT 1 FROM studio_reviews WHERE project_id=? AND (verdict!='accepted' OR digest!=?))", id, sha).Scan(&ok) != nil || !ok {
			problem(w, 409, "quality_not_accepted")
			return
		}
	}
	var proof artifact.Ref
	proof.MediaType = "application/json"
	if s.db.QueryRowContext(r.Context(), "SELECT receipt_sha,receipt_bytes FROM studio_playback_approvals WHERE project_id=?", id).Scan(&proof.SHA256, &proof.Size) != nil || !studioengine.VerifyPublishedPlayback(r.Context(), s.space(owner), proof, sha, selector, ruleSHA) {
		problem(w, 409, "quality_not_accepted")
		return
	}
	f, n, err := s.film(r.Context(), owner, id, sha)
	if err != nil {
		problem(w, 409, "quality_not_accepted")
		return
	}
	defer f.Close()
	if n != size {
		problem(w, 409, "quality_not_accepted")
		return
	}
	w.Header().Set("Content-Type", "video/mp4")
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Disposition", "attachment; filename=\"AgentFactory-"+id[:8]+".mp4\"")
	}
	http.ServeContent(w, r, "final.mp4", time.Time{}, f)
}
func (s *studio) thumb(w http.ResponseWriter, r *http.Request, owner string) {
	var sha string
	if s.db.QueryRowContext(r.Context(), "SELECT source_sha FROM studio_projects WHERE owner=? AND id=? AND kind='learn'", owner, r.PathValue("id")).Scan(&sha) != nil || !digestRE.MatchString(sha) {
		problem(w, 404, "not_found")
		return
	}
	root, err := os.OpenRoot(filepath.Join(s.space(owner), "covers"))
	if err != nil {
		problem(w, 404, "not_found")
		return
	}
	defer root.Close()
	f, err := root.Open(sha + ".jpg")
	if err != nil {
		problem(w, 404, "not_found")
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "image/jpeg")
	http.ServeContent(w, r, "cover.jpg", time.Time{}, f)
}
func (s *studio) events(w http.ResponseWriter, r *http.Request, owner string) {
	rows, err := s.db.QueryContext(r.Context(), "SELECT e.status,e.stage,e.created FROM studio_events e JOIN studio_projects p ON p.id=e.project_id WHERE p.owner=? AND p.id=? ORDER BY e.id", owner, r.PathValue("id"))
	if err != nil {
		problem(w, 500, "storage_unavailable")
		return
	}
	defer rows.Close()
	var items []map[string]any
	for rows.Next() {
		var status, stage string
		var at int64
		if e := rows.Scan(&status, &stage, &at); e != nil {
			problem(w, 500, "storage_unavailable")
			return
		}
		items = append(items, map[string]any{"status": status, "stage": stage, "at": at})
	}
	if rows.Err() != nil {
		problem(w, 500, "storage_unavailable")
		return
	}
	if len(items) == 0 {
		problem(w, 404, "not_found")
		return
	}
	reply(w, 200, items)
}

func main() {
	port := flag.Int("port", 8791, "loopback port")
	dir := flag.String("data", "", "private directory (default: user config/agentfactory/video-studio)")
	flag.Parse()
	if *dir == "" {
		home, e := os.UserConfigDir()
		if e != nil {
			log.Fatal(e)
		}
		*dir = filepath.Join(home, "agentfactory", "video-studio")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	s, err := openStudio(ctx, *dir, studioengine.New())
	if err != nil {
		log.Fatal(err)
	}
	defer s.close()
	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		log.Fatal(err)
	}
	srv := &http.Server{Handler: s.handler(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 20 * time.Minute, WriteTimeout: 30 * time.Minute, IdleTimeout: 45 * time.Second, MaxHeaderBytes: 16 << 10}
	go func() {
		<-ctx.Done()
		stop, done := context.WithTimeout(context.Background(), 15*time.Second)
		defer done()
		_ = srv.Shutdown(stop)
	}()
	log.Println("AgentFactory Studio  http://" + l.Addr().String())
	if err = srv.Serve(l); !errors.Is(err, http.ErrServerClosed) {
		log.Print(err)
	}
}
