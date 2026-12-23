package main

import (
	"path/filepath"
	"testing"
)

func TestSpeechPointGate(t *testing.T) {
	f := &signedTestEngine{output: movie(t)}
	s, c, closeServer := setup(t, filepath.Join(t.TempDir(), "store"), f)
	defer closeServer()
	c.get("/api/state", 200)
	tmpl := c.wait(c.post(movie(t), randomHex(16), "", 202), "ready")
	id := c.post(coloredMovie(t, "red"), randomHex(16), tmpl.Selection, 202)
	c.wait(id, "completed")
	c.get("/api/jobs/"+id+"/review", 200)
	if _, err := s.db.Exec("INSERT INTO studio_speech_points(project_id,ms,reason) VALUES(?,123,'sound')", id); err != nil {
		t.Fatal(err)
	}
	pass := map[string]any{"action": "accept", "viewer": true, "template": true, "speech": true}
	c.annotate(id, pass, 409)
	c.annotate(id, map[string]any{"action": "clear_speech", "ms": 122}, 409)
	c.annotate(id, map[string]any{"action": "clear_speech", "ms": 123}, 200)
	c.annotate(id, map[string]any{"action": "clear_speech", "ms": 123}, 409)
	c.annotate(id, pass, 200)
}
func TestMixTransitions(t *testing.T) {
	levels := make([]float64, 50)
	for i := 10; i < 30; i++ {
		levels[i] = .08
	}
	points := transitions(levels)
	if len(points) != 2 || points[0].MS != 50 || points[1].MS != 150 {
		t.Fatal(points)
	}
}
