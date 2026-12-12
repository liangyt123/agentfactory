package productioncycle

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Journal stores committed phase results at the external-effect boundary.
// The directory must be private and on a local filesystem. A stale lock
// requires operator reconciliation; do not resume while a writer may exist.
type Journal struct {
	dir  string
	lock *os.File
}

type journalEntry struct {
	Input  string `json:"input_sha256"`
	Output Report `json:"output"`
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
	if err != nil {
		return err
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
	if j == nil || j.lock == nil {
		return nil
	}
	err := j.lock.Close()
	j.lock = nil
	return errors.Join(err, os.Remove(filepath.Join(j.dir, "writer.lock")))
}

// begin returns an already committed phase result, or persists a start fence.
// If an effect began without a committed result, fail closed: the model call
// or browser operation might already have run. Do not issue it twice.
func (j *Journal) begin(index int, input Report) (*Report, error) {
	if j == nil {
		return nil, nil
	}
	if j.lock == nil || index < 0 || index > 2*MaxRepairs+1 {
		return nil, errors.New("invalid journal phase")
	}
	key, err := journalDigest(input)
	if err != nil {
		return nil, err
	}
	base := filepath.Join(j.dir, fmt.Sprintf("phase-%02d", index))
	raw, err := os.ReadFile(base + ".result.json")
	if err == nil {
		var entry journalEntry
		if len(raw) > 2<<20 || json.Unmarshal(raw, &entry) != nil || entry.Input != key {
			return nil, errors.New("journal phase result is corrupt or belongs to a different input")
		}
		start, err := os.ReadFile(base + ".started.json")
		want, _ := json.Marshal(key)
		if err != nil || !bytes.Equal(start, want) {
			return nil, errors.New("journal result has no matching start fence")
		}
		return &entry.Output, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err := writeExclusive(base+".started.json", key); err != nil {
		return nil, fmt.Errorf("phase has an unresolved prior attempt; reconcile without replay: %w", err)
	}
	return nil, nil
}

func (j *Journal) complete(index int, input, output Report) error {
	if j == nil {
		return nil
	}
	key, err := journalDigest(input)
	if err != nil {
		return err
	}
	path := filepath.Join(j.dir, fmt.Sprintf("phase-%02d.result.json", index))
	return writeExclusive(path, journalEntry{Input: key, Output: output})
}
