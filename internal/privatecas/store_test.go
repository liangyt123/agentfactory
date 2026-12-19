//go:build android || linux

package privatecas

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func newTestStore(t *testing.T, limit int64) (artifact.Store, string) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "cas")
	s, err := New(root, limit)
	if err != nil {
		t.Fatal(err)
	}
	return s, root
}

func artifactPath(root string, data []byte) string {
	sum := sha256.Sum256(data)
	return filepath.Join(root, hex.EncodeToString(sum[:]))
}

func TestConcurrentIdenticalWriters(t *testing.T) {
	_, root := newTestStore(t, 1024)
	const count = 8
	data := []byte("sealed template evidence")
	wantPath := artifactPath(root, data)
	results := make(chan error, count)
	var workers sync.WaitGroup
	for i := 0; i < count; i++ {
		s, err := New(root, 1024)
		if err != nil {
			t.Fatal(err)
		}
		workers.Add(1)
		go func() {
			defer workers.Done()
			ctx := context.Background()
			ref, err := s.Put(ctx, bytes.NewReader(data), "text/plain")
			if err == nil {
				r, openErr := s.Open(ctx, ref)
				err = openErr
				if err == nil {
					got, readErr := io.ReadAll(r)
					err = errors.Join(readErr, r.Close())
					if err == nil && (!bytes.Equal(got, data) || ref.SHA256 != filepath.Base(wantPath) || ref.Size != int64(len(data))) {
						err = errors.New("different bytes or reference published")
					}
				}
			}
			results <- err
		}()
	}
	workers.Wait()
	close(results)
	for err := range results {
		if err != nil {
			t.Fatal(err)
		}
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 1 || entries[0].Name() != filepath.Base(wantPath) {
		t.Fatalf("unexpected directory entries: %v, %v", entries, err)
	}
}

func TestPreservesCorruptExistingBlob(t *testing.T) {
	s, root := newTestStore(t, 1024)
	data := []byte("expected evidence")
	bad := bytes.Repeat([]byte{'x'}, len(data))
	path := artifactPath(root, data)
	if err := os.WriteFile(path, bad, 0600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := s.Put(ctx, bytes.NewReader(data), "text/plain"); !errors.Is(err, artifact.ErrCorrupt) {
		t.Fatalf("overwriting corrupt existing artifact: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, bad) {
		t.Fatalf("corrupt artifact changed: %s, %v", got, err)
	}
}

func TestRejectsEvenMatchingSymlink(t *testing.T) {
	s, root := newTestStore(t, 1024)
	data := []byte("expected evidence")
	outside := filepath.Join(filepath.Dir(root), "outside")
	if err := os.WriteFile(outside, data, 0600); err != nil {
		t.Fatal(err)
	}
	path := artifactPath(root, data)
	if err := os.Symlink(outside, path); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := s.Put(ctx, bytes.NewReader(data), "text/plain"); !errors.Is(err, artifact.ErrCorrupt) {
		t.Fatalf("existing symlink accepted: %v", err)
	}
	ref := artifact.Ref{SHA256: filepath.Base(path), Size: int64(len(data))}
	if _, err := s.Open(ctx, ref); !errors.Is(err, artifact.ErrCorrupt) {
		t.Fatalf("existing symlink read: %v", err)
	}
	if got, err := os.Readlink(path); err != nil || got != outside {
		t.Fatalf("symlink changed: %q, %v", got, err)
	}
}

type failedReader struct{ err error }

func (r failedReader) Read([]byte) (int, error) { return 0, r.err }

func TestInterruptedOrOversizeNeverPublishes(t *testing.T) {
	s, root := newTestStore(t, 32)
	ctx := context.Background()
	failure := errors.New("input interrupted")
	partial := io.MultiReader(strings.NewReader("partial"), failedReader{failure})
	if _, err := s.Put(ctx, partial, "text/plain"); !errors.Is(err, failure) {
		t.Fatalf("interrupted input: %v", err)
	}
	if _, err := s.Put(ctx, strings.NewReader(strings.Repeat("x", 33)), "text/plain"); !errors.Is(err, artifact.ErrTooLarge) {
		t.Fatalf("oversize input: %v", err)
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 {
		t.Fatalf("artifact or temp exposed: %v, %v", entries, err)
	}
}

func TestCancelledWhileWaitingForPublisher(t *testing.T) {
	s, root := newTestStore(t, 1024)
	dir, err := os.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 75*time.Millisecond)
	defer cancel()
	if _, err := s.Put(ctx, strings.NewReader("pending"), "text/plain"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("blocked writer ignored cancellation: %v", err)
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 {
		t.Fatalf("blocked writer left a partial file: %v, %v", entries, err)
	}
}
