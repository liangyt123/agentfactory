package main

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os/exec"
	"path/filepath"
	"time"
)

type speechPoint struct {
	MS     int64  `json:"ms"`
	Reason string `json:"reason"`
	Clear  bool   `json:"clear"`
}

// Only the final mix is available on imported previews. Never treat a music
// transient as proof that a syllable is missing.
func transitions(level []float64) []speechPoint {
	points := []speechPoint{}
	for i := 5; i+5 < len(level); i++ {
		var before, after float64
		for j := 0; j < 4; j++ {
			before = math.Max(before, level[i-1-j])
			after = math.Max(after, level[i+j])
		}
		kind := ""
		if before < .009 && level[i] > .043 && level[i+1] > .025 {
			kind = "声音突然增强"
		}
		if after < .009 && level[i-1] > .043 && level[i-2] > .025 {
			kind = "声音突然减弱"
		}
		if kind != "" {
			points = append(points, speechPoint{int64(i * 5), kind, false})
		}
	}
	return points
}

func scanMix(ctx context.Context, path string, duration int64) ([]speechPoint, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-xerror", "-protocol_whitelist", "file", "-f", "mov", "-enable_drefs", "0", "-use_absolute_path", "0", "-max_streams", "8", "-threads", "1", "-i", path, "-map", "0:a:0", "-ar", "12000", "-ac", "1", "-f", "s16le", "-")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	var raw [120]byte
	levels := []float64{}
	for {
		_, err = io.ReadFull(out, raw[:])
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			break
		}
		if err != nil || int64(len(levels))*5 > duration+250 {
			cancel()
			cmd.Wait()
			return nil, errors.New("invalid audio clock")
		}
		var power float64
		for i := 0; i < len(raw); i += 2 {
			x := float64(int16(binary.LittleEndian.Uint16(raw[i:]))) / 32768
			power += x * x
		}
		levels = append(levels, math.Sqrt(power/60))
	}
	if err = cmd.Wait(); err != nil {
		return nil, err
	}
	if len(levels) == 0 || int64(len(levels))*5 < duration-250 {
		return nil, errors.New("incomplete audio")
	}
	return transitions(levels), nil
}

func (s *studio) speechPoints(ctx context.Context, owner, id, selection, source, digest string, duration int64) ([]speechPoint, error) {
	var exists bool
	if err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM studio_speech_scans WHERE project_id=? AND digest=?)", id, digest).Scan(&exists); err != nil {
		return nil, err
	}
	if !exists {
		path := filepath.Join(s.output(owner, id), "final.mp4")
		if selection == "manual" {
			path = s.source(owner, source)
		}
		f, _, err := verifiedVideo(ctx, path, digest)
		if err != nil {
			return nil, err
		}
		f.Close()
		points, err := scanMix(ctx, path, duration)
		if err != nil {
			return nil, err
		}
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		res, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO studio_speech_scans VALUES(?,?,?)", id, digest, time.Now().UnixMilli())
		if err != nil {
			return nil, err
		}
		if n, _ := res.RowsAffected(); n == 1 {
			for _, p := range points {
				if p.MS < duration {
					if _, err = tx.ExecContext(ctx, "INSERT INTO studio_speech_points(project_id,ms,reason) VALUES(?,?,?)", id, p.MS, p.Reason); err != nil {
						return nil, err
					}
				}
			}
			_, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO studio_speech_points(project_id,ms,reason)
    SELECT ?,min(n.ms,?-1),'上版声音批注，按旧时码复听' FROM studio_notes n JOIN studio_reviews r USING(project_id)
    WHERE r.revision=? AND n.category='声音'`, id, duration, id)
			if err != nil {
				return nil, err
			}
		}
		if err = tx.Commit(); err != nil {
			return nil, err
		}
	}
	rows, err := s.db.QueryContext(ctx, "SELECT ms,reason,cleared IS NOT NULL FROM studio_speech_points WHERE project_id=? ORDER BY ms", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []speechPoint{}
	for rows.Next() {
		var p speechPoint
		if err = rows.Scan(&p.MS, &p.Reason, &p.Clear); err != nil {
			return nil, err
		}
		list = append(list, p)
	}
	return list, rows.Err()
}
