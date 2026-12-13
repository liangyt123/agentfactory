package productioncycle

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// ResearchBudgetSpec is fixed by the trusted caller before a run. Units are
// adapter-defined (e.g. a bounded experiment); a reservation is never refunded.
// The execution adapter must enforce per-operation limits and cancel at Deadline.
type ResearchBudgetSpec struct {
	RunSHA   string
	Deadline time.Time
	Units    uint64
}

type budgetRecord struct {
	Spec ResearchBudgetSpec
	Used uint64
}

// ResearchBudget uses a private local filesystem and one cooperating writer.
// A crashed writer leaves a lock requiring operator reconciliation. A failed
// write poisons the handle; a malformed state is never treated as a new budget.
type ResearchBudget struct {
	mu       sync.Mutex
	dir      string
	lock     *os.File
	record   budgetRecord
	poisoned bool
}

func OpenResearchBudget(dir string, spec ResearchBudgetSpec) (*ResearchBudget, error) {
	if dir == "" || !researchDigest(spec.RunSHA) || spec.Deadline.IsZero() || spec.Units == 0 {
		return nil, fmt.Errorf("invalid research budget")
	}
	spec.Deadline = spec.Deadline.UTC()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(filepath.Join(dir, "budget.lock"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, err
	}
	b := &ResearchBudget{dir: dir, lock: lock, record: budgetRecord{Spec: spec}}
	fail := func(err error) (*ResearchBudget, error) { _ = b.Close(); return nil, err }
	path := filepath.Join(dir, "budget.json")
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		// Reserve the identity first. An interrupted first write fails closed.
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return fail(err)
		}
		raw, _ := json.Marshal(b.record)
		_, err = f.Write(raw)
		if err == nil {
			err = f.Sync()
		}
		closeErr := f.Close()
		if err != nil {
			return fail(err)
		}
		if closeErr != nil {
			return fail(closeErr)
		}
	} else if err != nil {
		return fail(err)
	} else {
		if json.Unmarshal(raw, &b.record) != nil || b.record.Spec != spec || b.record.Used > spec.Units {
			return fail(fmt.Errorf("invalid or changed budget state"))
		}
		canonical, _ := json.Marshal(b.record)
		if !bytes.Equal(raw, canonical) {
			return fail(fmt.Errorf("noncanonical budget state"))
		}
	}
	return b, nil
}

// Reserve persists the debit before the caller issues any external effect.
// It does not execute, refund or replay an effect. The trusted caller owns
// the mapping from reservation to work, and must not dispatch twice.
func (b *ResearchBudget) Reserve(units uint64) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.lock == nil || b.poisoned || units == 0 || !time.Now().Before(b.record.Spec.Deadline) || units > b.record.Spec.Units-b.record.Used {
		return fmt.Errorf("research budget unavailable or exhausted")
	}
	next := b.record
	next.Used += units
	f, err := os.CreateTemp(b.dir, "budget-next-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	raw, _ := json.Marshal(next)
	_, err = f.Write(raw)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(f.Name(), filepath.Join(b.dir, "budget.json"))
	}
	if err != nil {
		b.poisoned = true
		return err
	}
	b.record = next
	return nil
}

func (b *ResearchBudget) Used() uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.record.Used
}

func (b *ResearchBudget) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.lock == nil {
		return nil
	}
	err := b.lock.Close()
	b.lock = nil
	if err != nil {
		return err
	}
	return os.Remove(filepath.Join(b.dir, "budget.lock"))
}
