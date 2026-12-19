//go:build android || linux

// Package privatecas publishes immutable artifacts in a trusted, local,
// App-private directory on Android. It never asks Android for extra privileges.
package privatecas

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

type store struct {
	root     string
	maxBytes int64
	backing  *artifact.Filesystem
}

var _ artifact.Store = (*store)(nil)

// New uses a dedicated, trusted private directory. All writers for this
// directory must use this adapter; untrusted callers must not write into it.
func New(root string, maxBytes int64) (artifact.Store, error) {
	if root == "" {
		return nil, artifact.ErrInvalid
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	backing, err := artifact.NewFilesystem(abs, maxBytes)
	if err != nil {
		return nil, err
	}
	info, err := os.Lstat(abs)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, artifact.ErrInvalid
	}
	return &store{root: abs, maxBytes: maxBytes, backing: backing}, nil
}

func (s *store) Open(ctx context.Context, ref artifact.Ref) (io.ReadCloser, error) {
	if err := ref.Validate(); err != nil {
		return nil, err
	}
	info, err := os.Lstat(filepath.Join(s.root, ref.SHA256))
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, artifact.ErrCorrupt
	}
	return s.backing.Open(ctx, ref)
}

type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

func (s *store) Put(ctx context.Context, input io.Reader, mediaType string) (artifact.Ref, error) {
	if input == nil || len(mediaType) > 255 {
		return artifact.Ref{}, artifact.ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return artifact.Ref{}, err
	}

	tmp, err := os.CreateTemp(s.root, ".upload-*")
	if err != nil {
		return artifact.Ref{}, err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(contextReader{ctx, input}, s.maxBytes+1))
	if err != nil {
		return artifact.Ref{}, err
	}
	if n > s.maxBytes {
		return artifact.Ref{}, artifact.ErrTooLarge
	}
	if err := ctx.Err(); err != nil {
		return artifact.Ref{}, err
	}
	if err := tmp.Sync(); err != nil {
		return artifact.Ref{}, err
	}
	if err := tmp.Close(); err != nil {
		return artifact.Ref{}, err
	}

	ref := artifact.Ref{SHA256: hex.EncodeToString(h.Sum(nil)), Size: n, MediaType: mediaType}
	if err := s.publish(ctx, tmp.Name(), ref); err != nil {
		return artifact.Ref{}, err
	}
	return ref, nil
}

func (s *store) publish(ctx context.Context, pending string, ref artifact.Ref) error {
	dir, err := os.Open(s.root)
	if err != nil {
		return err
	}
	// Closing the directory FD releases the cross-process lock even on errors.
	defer dir.Close()
	if err := lock(ctx, int(dir.Fd())); err != nil {
		return err
	}
	dst := filepath.Join(s.root, ref.SHA256)
	switch _, err := os.Lstat(dst); {
	case errors.Is(err, os.ErrNotExist):
		if err := ctx.Err(); err != nil {
			return err
		}
		// All private-store writers hold the same lock. Rename exposes only
		// the complete fsynced object and does not need prohibited hard links.
		if err := os.Rename(pending, dst); err != nil {
			return err
		}
	case err != nil:
		return err
	default:
		existing, err := s.Open(ctx, ref)
		if err != nil {
			return err
		}
		if err := existing.Close(); err != nil {
			return err
		}
	}
	return dir.Sync()
}

func lock(ctx context.Context, fd int) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB)
		switch {
		case err == nil:
			return nil
		case errors.Is(err, syscall.EINTR):
			continue
		case !errors.Is(err, syscall.EWOULDBLOCK):
			return err
		}
		timer := time.NewTimer(10 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}
