package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

type annotation struct {
	End      int64  `json:"end_ms"`
	MS       int64  `json:"ms"`
	Category string `json:"category"`
	Note     string `json:"note"`
}

func (s *studio) review(w http.ResponseWriter, r *http.Request, owner string) {
	id := r.PathValue("id")
	q := submission{owner: owner, kind: "render", id: randomHex(16), key: randomHex(16)}
	var digest, verdict, revision string
	var duration int64
	ctx := r.Context()
	if !idRE.MatchString(id) || s.db.QueryRowContext(ctx, `SELECT a.digest,a.verdict,a.duration,coalesce(a.revision,''),p.title,p.selection,m.sha,m.bytes,m.width,m.height,m.duration_ms
 FROM studio_reviews a JOIN studio_projects p ON p.id=a.project_id JOIN studio_media m ON p.owner=m.owner AND p.source_sha=m.sha WHERE p.owner=? AND p.id=?`, owner, id).Scan(&digest, &verdict, &duration, &revision, &q.title, &q.selection, &q.sha, &q.size, &q.width, &q.height, &q.duration) != nil {
		problem(w, 404, "not_found")
		return
	}
	if r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/preview") {
		if q.selection != "manual" {
			s.download(w, r, owner)
			return
		}
		f, _, err := verifiedVideo(ctx, s.source(owner, q.sha), digest)
		if err != nil {
			problem(w, 409, "quality_not_accepted")
			return
		}
		defer f.Close()
		w.Header().Set("Content-Type", "video/mp4")
		http.ServeContent(w, r, "preview.mp4", time.Time{}, f)
		return
	}
	fail := func() { problem(w, 409, "review_conflict") }
	if r.Method == "GET" {
		points, err := s.speechPoints(ctx, owner, id, q.selection, q.sha, digest, duration)
		if err != nil {
			fail()
			return
		}
		rows, e := s.db.QueryContext(ctx, "SELECT ms,end_ms,category,note FROM studio_notes WHERE project_id=? ORDER BY ms,id", id)
		if e != nil {
			fail()
			return
		}
		defer rows.Close()
		notes := []annotation{}
		for rows.Next() {
			var n annotation
			if rows.Scan(&n.MS, &n.End, &n.Category, &n.Note) != nil {
				fail()
				return
			}
			notes = append(notes, n)
		}
		if rows.Err() != nil {
			fail()
			return
		}
		reply(w, 200, map[string]any{"digest": digest, "notes": notes, "points": points, "verdict": verdict, "revision": revision})
		return
	}
	var a struct {
		annotation
		Action, Digest           string
		Template, Viewer, Speech bool
		Count                    int
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	dec.DisallowUnknownFields()
	if dec.Decode(&a) != nil || dec.Decode(new(any)) != io.EOF || a.Digest != digest || verdict != "pending" {
		fail()
		return
	}
	now := time.Now().UnixMilli()
	switch a.Action {
	case "clear_speech":
		res, e := s.db.ExecContext(ctx, `UPDATE studio_speech_points SET cleared=? WHERE project_id=? AND ms=? AND cleared IS NULL AND EXISTS(
    SELECT 1 FROM studio_reviews r JOIN studio_speech_scans a USING(project_id) WHERE r.project_id=? AND r.verdict='pending' AND r.digest=a.digest AND r.digest=?)`, now, id, a.MS, id, digest)
		if e != nil {
			fail()
			return
		}
		if n, _ := res.RowsAffected(); n != 1 {
			fail()
			return
		}
	case "note":
		a.Note = strings.TrimSpace(a.Note)
		if (a.End != 0 && (a.End <= a.MS || a.End > duration)) || a.MS < 0 || a.MS >= duration || a.Note == "" || utf8.RuneCountInString(a.Note) > 500 || !strings.Contains("|画面|字幕|节奏|声音|母版|其他|", "|"+a.Category+"|") || strings.Contains(a.Category, "|") {
			problem(w, 400, "invalid_note")
			return
		}
		res, e := s.db.ExecContext(ctx, `INSERT INTO studio_notes(project_id,ms,end_ms,category,note) SELECT project_id,?,?,?,? FROM studio_reviews WHERE project_id=? AND verdict='pending' AND (SELECT count(*) FROM studio_notes WHERE project_id=?)<50`, a.MS, a.End, a.Category, a.Note, id, id)
		if e != nil {
			fail()
			return
		}
		if n, _ := res.RowsAffected(); n != 1 {
			fail()
			return
		}
	case "accept", "return":
		if a.Action == "accept" && (!a.Template || !a.Viewer || !a.Speech) || a.Action == "return" && a.Count < 1 {
			fail()
			return
		}
		if a.Action == "return" && q.selection != "manual" {
			q.parent = id
			q.notes = a.Count
			child, e := s.submit(ctx, q)
			if e != nil {
				fail()
				return
			}
			reply(w, 200, map[string]string{"revision": child})
			return
		}
		state := "accepted"
		if a.Action == "return" {
			state = "returned"
		}
		res, e := s.db.ExecContext(ctx, `UPDATE studio_reviews SET verdict=?,decided=? WHERE project_id=? AND verdict='pending' AND (SELECT count(*) FROM studio_notes WHERE project_id=?)=? AND (? <> 'accepted' OR (NOT EXISTS (SELECT 1 FROM studio_notes WHERE project_id=? AND category='声音')
 AND EXISTS(SELECT 1 FROM studio_speech_scans WHERE project_id=? AND digest=?)
 AND NOT EXISTS(SELECT 1 FROM studio_speech_points WHERE project_id=? AND cleared IS NULL)))`, state, now, id, id, a.Count, state, id, id, digest, id)
		if e != nil {
			fail()
			return
		}
		if n, _ := res.RowsAffected(); n != 1 {
			fail()
			return
		}
	default:
		fail()
		return
	}
	reply(w, 200, map[string]bool{"ok": true})
}
