package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/liangyt123/agentfactory/videoingest"
)

const maxUpload int64 = 512 << 20

var errVideo = errors.New("unusable video")

func validStudioDuration(seconds float64) bool {
	return !math.IsNaN(seconds) && seconds >= 0.1 && math.Ceil(seconds*1000) <= float64(videoingest.RoughCutMaxDurationMS)
}

type media struct {
	sha           string
	size          int64
	width, height int
	duration      int64
}

// Restrict probing and cover extraction to a local ISO BMFF container.
// Never let a URL, playlist, device or data-reference stream choose an input.
func probe(ctx context.Context, path string) (media, error) {
	var m media
	f, err := os.Open(path)
	if err != nil {
		return m, err
	}
	var header [12]byte
	_, err = io.ReadFull(f, header[:])
	f.Close()
	if err != nil || string(header[4:8]) != "ftyp" {
		return m, errVideo
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-protocol_whitelist", "file", "-f", "mov", "-enable_drefs", "0", "-use_absolute_path", "0", "-max_streams", "8", "-show_entries", "format=duration:stream=codec_type,width,height", "-of", "json", path)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return m, err
		}
		return m, errVideo
	}
	var meta struct {
		Format  struct{ Duration string }
		Streams []struct {
			Kind          string `json:"codec_type"`
			Width, Height int
		}
	}
	if json.Unmarshal(out.Bytes(), &meta) != nil {
		return m, errVideo
	}
	d, err := strconv.ParseFloat(meta.Format.Duration, 64)
	if err != nil || !validStudioDuration(d) {
		return m, errVideo
	}
	m.duration = int64(math.Ceil(1000 * d))
	var audio bool
	for _, stream := range meta.Streams {
		switch stream.Kind {
		case "audio":
			audio = true
		case "video":
			if m.width != 0 || stream.Width < 64 || stream.Height < 64 || stream.Width > 4096 || stream.Height > 4096 || stream.Width*stream.Height > 9000000 {
				return m, errVideo
			}
			m.width, m.height = stream.Width, stream.Height
		}
	}
	if !audio || m.width == 0 {
		return m, errVideo
	}
	return m, nil
}

// A cover is a UI-only derivative in the owner's workspace. It is neither
// production evidence nor an input to the target director.
func cover(ctx context.Context, src, dst string) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-loglevel", "error", "-protocol_whitelist", "file", "-f", "mov", "-enable_drefs", "0", "-use_absolute_path", "0", "-max_streams", "8", "-threads", "1", "-i", src, "-frames:v", "1", "-an", "-vf", "scale=480:480:force_original_aspect_ratio=decrease", "-c:v", "mjpeg", "-threads", "1", "-f", "image2", "-n", dst)
	return cmd.Run()
}

func (s *studio) ingest(ctx context.Context, q submission, in io.Reader) (string, error) {
	dir := s.space(q.owner)
	for _, name := range []string{"sources", "jobs", "covers"} {
		if e := os.MkdirAll(filepath.Join(dir, name), 0700); e != nil {
			return "", e
		}
	}
	f, e := os.CreateTemp(dir, ".upload-*")
	if e != nil {
		return "", e
	}
	defer os.Remove(f.Name())
	h := sha256.New()
	n, e := io.Copy(io.MultiWriter(f, h), in)
	if e == nil {
		e = f.Sync()
	}
	if closeErr := f.Close(); e == nil {
		e = closeErr
	}
	if e != nil {
		return "", e
	}
	q.media, e = probe(ctx, f.Name())
	if e != nil {
		return "", e
	}
	q.size = n
	q.sha = hex.EncodeToString(h.Sum(nil))
	// Serialize publishing a content address with admission, not uploading bytes.
	// An ambiguous commit must retain the bytes for restart reconciliation.
	s.publish.Lock()
	defer s.publish.Unlock()
	if id, e := s.existing(ctx, q); e == nil || errors.Is(e, errConflict) {
		return id, e
	}
	dst := s.source(q.owner, q.sha)
	introduced := false
	if e = os.Link(f.Name(), dst); e == nil {
		introduced = true
	} else if !errors.Is(e, os.ErrExist) {
		return "", e
	}
	jpg := filepath.Join(dir, "covers", q.sha+".jpg")
	if q.kind == "learn" {
		if _, e = os.Stat(jpg); errors.Is(e, os.ErrNotExist) {
			if e = cover(ctx, dst, jpg); e != nil {
				os.Remove(jpg)
				if introduced {
					os.Remove(dst)
				}
				return "", errVideo
			}
		}
	}
	id, e := s.submit(ctx, q)
	if e != nil {
		var count int
		if err := s.db.QueryRow("SELECT count(*) FROM studio_media WHERE owner=? AND sha=?", q.owner, q.sha).Scan(&count); err == nil && count == 0 {
			if introduced {
				os.Remove(dst)
			}
			os.Remove(jpg)
		}
	}
	return id, e
}

// Return the same verified descriptor for ServeContent, including Range reads.
// Neither the client nor a workflow report can supply a download path.
func (s *studio) film(ctx context.Context, owner, id, digest string) (*os.File, int64, error) {
	if !digestRE.MatchString(digest) || !idRE.MatchString(id) || !digestRE.MatchString(owner) {
		return nil, 0, errVideo
	}
	path := filepath.Join(s.output(owner, id), "final.mp4")
	return verifiedVideo(ctx, path, digest)
}
func verifiedVideo(ctx context.Context, path, digest string) (*os.File, int64, error) {
	real, err := filepath.EvalSymlinks(path)
	if err != nil || real != path {
		return nil, 0, errVideo
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, 0, e
	}
	ok := false
	defer func() {
		if !ok {
			f.Close()
		}
	}()
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > 4<<30 {
		return nil, 0, errVideo
	}
	hash := sha256.New()
	buf := make([]byte, 128<<10)
	for {
		if e = ctx.Err(); e != nil {
			return nil, 0, e
		}
		n, err := f.Read(buf)
		hash.Write(buf[:n])
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, 0, err
		}
	}
	if fmt.Sprintf("%x", hash.Sum(nil)) != digest {
		return nil, 0, errVideo
	}
	if _, e = f.Seek(0, io.SeekStart); e != nil {
		return nil, 0, e
	}
	ok = true
	return f, st.Size(), nil
}

// At startup only, reclaim files abandoned by a crash between streaming and
// admission. Never touch acknowledged inputs, job evidence, or CAS objects.
func (s *studio) cleanStaging(ctx context.Context) error {
	owners, err := os.ReadDir(s.root)
	if err != nil {
		return err
	}
	cutoff := time.Now().Add(-24 * time.Hour)
	for _, owner := range owners {
		if !owner.IsDir() || !digestRE.MatchString(owner.Name()) {
			continue
		}
		for _, sub := range []string{"", "sources", "covers"} {
			dir := filepath.Join(s.space(owner.Name()), sub)
			if real, e := filepath.EvalSymlinks(dir); e != nil || real != dir {
				continue
			}
			items, e := os.ReadDir(dir)
			if e != nil {
				return e
			}
			for _, entry := range items {
				if !entry.Type().IsRegular() {
					continue
				}
				inf, e := entry.Info()
				if e != nil || !inf.ModTime().Before(cutoff) {
					continue
				}
				name := entry.Name()
				if sub == "" {
					if !strings.HasPrefix(name, ".upload-") {
						continue
					}
				} else {
					ext := ".mp4"
					if sub == "covers" {
						ext = ".jpg"
					}
					sha, ok := strings.CutSuffix(name, ext)
					if !ok || !digestRE.MatchString(sha) {
						continue
					}
					var known bool
					if e := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM studio_media WHERE owner=? AND sha=?)", owner.Name(), sha).Scan(&known); e != nil {
						return e
					}
					if known {
						continue
					}
				}
				if e := os.Remove(filepath.Join(dir, name)); e != nil && !errors.Is(e, os.ErrNotExist) {
					return e
				}
			}
		}
	}
	return nil
}
