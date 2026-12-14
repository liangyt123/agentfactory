package productioncycle

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
)

const maxJournalRecord = 2 << 20

// Journal stores committed phase results at the external-effect boundary.
// The directory must be private and on a local filesystem. A stale lock
// requires operator reconciliation; do not resume while a writer may exist.
type Journal struct {
	mu   sync.Mutex
	dir  string
	lock *os.File
}

type journalEntry struct {
	Input  string          `json:"input_sha256"`
	Output json.RawMessage `json:"output"`
}

func journalDigest(value any) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func writeExclusive(path string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil || len(raw) > maxJournalRecord {
		return errors.New("journal record is invalid or exceeds its size limit")
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = file.Write(raw)
	if err == nil {
		err = file.Sync()
	}
	return errors.Join(err, file.Close())
}

func readJournalFile(path string, limit int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > limit {
		return nil, errors.New("journal entry is not a bounded regular file")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	raw, readErr := io.ReadAll(io.LimitReader(file, limit+1))
	if err := errors.Join(readErr, file.Close()); err != nil {
		return nil, err
	}
	if int64(len(raw)) != info.Size() {
		return nil, errors.New("journal entry changed during read")
	}
	return raw, nil
}

func validStageName(name string) bool {
	if len(name) == 0 || len(name) > 96 {
		return false
	}
	for i, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || (i > 0 && (r == '-' || r == '_' || r == '.')) {
			continue
		}
		return false
	}
	return true
}

func OpenJournal(dir string, identity any) (*Journal, error) {
	if dir == "" {
		return nil, errors.New("journal directory required")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(filepath.Join(dir, "writer.lock"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, fmt.Errorf("production journal writer lock: %w", err)
	}
	j := &Journal{dir: dir, lock: lock}
	fail := func(err error) (*Journal, error) {
		_ = j.Close()
		return nil, err
	}
	digest, err := journalDigest(identity)
	if err != nil {
		return fail(err)
	}
	path := filepath.Join(dir, "identity.json")
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		if err := writeExclusive(path, digest); err != nil {
			return fail(err)
		}
	} else if err != nil {
		return fail(err)
	} else {
		expected, _ := json.Marshal(digest)
		if !bytes.Equal(raw, expected) {
			return fail(errors.New("journal identity differs from the original run"))
		}
	}
	return j, nil
}

func (j *Journal) Close() error {
	if j == nil {
		return nil
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.lock == nil {
		return nil
	}
	err := j.lock.Close()
	j.lock = nil
	return errors.Join(err, os.Remove(filepath.Join(j.dir, "writer.lock")))
}

// BeginStage returns a committed JSON result when the exact input was already
// completed. Otherwise it writes a start fence. An unresolved start fence is
// ambiguous and fails closed: an external effect may already have happened.
// Include implementation/version and immutable dependency identities in input.
func (j *Journal) BeginStage(name string, input any) (json.RawMessage, bool, error) {
	return j.beginNamedStage(name, input, false)
}

// BeginRetryableStage is for operations the caller has explicitly established
// as replay-safe (for example deterministic local analysis). It may rerun an
// input with a start fence but no committed result. Never use it for model,
// network, browser, publication or other externally visible effects.
func (j *Journal) BeginRetryableStage(name string, input any) (json.RawMessage, bool, error) {
	return j.beginNamedStage(name, input, true)
}

func (j *Journal) beginNamedStage(name string, input any, retrySafe bool) (json.RawMessage, bool, error) {
	if j == nil {
		return nil, false, nil
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.lock == nil || !validStageName(name) {
		return nil, false, errors.New("invalid or closed production journal stage")
	}
	return j.beginBase("stage-"+name, input, retrySafe)
}

// CompleteStage durably publishes the result for a previously started stage.
// The input must be byte-for-byte JSON-equivalent to the BeginStage input.
func (j *Journal) CompleteStage(name string, input, output any) error {
	if j == nil {
		return nil
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.lock == nil || !validStageName(name) {
		return errors.New("invalid or closed production journal stage")
	}
	return j.completeBase("stage-"+name, input, output)
}

func (j *Journal) beginBase(base string, input any, retrySafe bool) (json.RawMessage, bool, error) {
	key, err := journalDigest(input)
	if err != nil {
		return nil, false, err
	}
	resultPath, startPath := filepath.Join(j.dir, base+".result.json"), filepath.Join(j.dir, base+".started.json")
	raw, err := readJournalFile(resultPath, maxJournalRecord)
	if err == nil {
		var entry journalEntry
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&entry) != nil || decoder.Decode(new(any)) != io.EOF ||
			entry.Input != key || len(entry.Output) == 0 || !json.Valid(entry.Output) {
			return nil, false, errors.New("journal stage result is corrupt or belongs to different input")
		}
		start, err := readJournalFile(startPath, 256)
		want, _ := json.Marshal(key)
		if err != nil || !bytes.Equal(start, want) {
			return nil, false, errors.New("journal stage result has no matching start fence")
		}
		return append(json.RawMessage(nil), entry.Output...), true, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, false, err
	}
	start, err := readJournalFile(startPath, 256)
	if err == nil {
		want, _ := json.Marshal(key)
		if !bytes.Equal(start, want) {
			return nil, false, errors.New("journal stage input differs from unresolved attempt")
		}
		if retrySafe {
			return nil, false, nil
		}
		return nil, false, errors.New("journal stage has an unresolved prior attempt; reconcile without replay")
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, false, err
	}
	if err := writeExclusive(startPath, key); err != nil {
		return nil, false, fmt.Errorf("journal stage start fence: %w", err)
	}
	return nil, false, nil
}

func (j *Journal) completeBase(base string, input, output any) error {
	key, err := journalDigest(input)
	if err != nil {
		return err
	}
	startPath := filepath.Join(j.dir, base+".started.json")
	start, err := readJournalFile(startPath, 256)
	want, _ := json.Marshal(key)
	if err != nil || !bytes.Equal(start, want) {
		return errors.New("journal stage completion has no matching start fence")
	}
	if _, err := os.Lstat(filepath.Join(j.dir, base+".result.json")); !errors.Is(err, os.ErrNotExist) {
		return errors.New("journal stage result already exists or is inaccessible")
	}
	encoded, err := json.Marshal(output)
	if err != nil || len(encoded) == 0 || len(encoded) > maxJournalRecord || !json.Valid(encoded) {
		return errors.New("journal stage output is invalid or exceeds its size limit")
	}
	return writeExclusive(filepath.Join(j.dir, base+".result.json"), journalEntry{Input: key, Output: encoded})
}

// begin and complete preserve the original production-cycle phase journal
// format while sharing the same durable fence and validation implementation.
func (j *Journal) begin(index int, input Report) (*Report, error) {
	if j == nil {
		return nil, nil
	}
	if index < 0 || index > 2*MaxRepairs+1 {
		return nil, errors.New("invalid journal phase")
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.lock == nil {
		return nil, errors.New("closed production journal")
	}
	raw, cached, err := j.beginBase(fmt.Sprintf("phase-%02d", index), input, false)
	if err != nil || !cached {
		return nil, err
	}
	var out Report
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, errors.New("journal phase output is invalid")
	}
	return &out, nil
}

func (j *Journal) complete(index int, input, output Report) error {
	if j == nil {
		return nil
	}
	if index < 0 || index > 2*MaxRepairs+1 {
		return errors.New("invalid journal phase")
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.lock == nil {
		return errors.New("closed production journal")
	}
	return j.completeBase(fmt.Sprintf("phase-%02d", index), input, output)
}
