// Package unknown tracks research gaps as explicit, auditable state machines.
// A gap cannot be marked resolved without linked evidence and a recorded review.
package unknown

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const (
	SchemaVersion = "agentfactory.unknown/v1"
	maxGapBytes   = 1 << 20
	maxLinks      = 256
)

var (
	gapIDPattern      = regexp.MustCompile(`^unk-[a-f0-9]{64}$`)
	evidenceIDPattern = regexp.MustCompile(`^ev-[a-f0-9]{64}$`)
	factIDPattern     = regexp.MustCompile(`^kf-[a-f0-9]{64}// Package unknown tracks research gaps as explicit, auditable state machines.
// A gap cannot be marked resolved without linked evidence and a recorded review.
package unknown

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const (
	SchemaVersion = "agentfactory.unknown/v1"
	maxGapBytes   = 1 << 20
	maxLinks      = 256
)

var (
	gapIDPattern      = regexp.MustCompile(`^unk-[a-f0-9]{64}$`)
	evidenceIDPattern = regexp.MustCompile(`^ev-[a-f0-9]{64}$`)
)
	scopeIDPattern    = regexp.MustCompile(`^[a-f0-9]{64}// Package unknown tracks research gaps as explicit, auditable state machines.
// A gap cannot be marked resolved without linked evidence and a recorded review.
package unknown

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const (
	SchemaVersion = "agentfactory.unknown/v1"
	maxGapBytes   = 1 << 20
	maxLinks      = 256
)

var (
	gapIDPattern      = regexp.MustCompile(`^unk-[a-f0-9]{64}$`)
	evidenceIDPattern = regexp.MustCompile(`^ev-[a-f0-9]{64}$`)
)
)

type Status string

const (
	StatusOpen             Status = "open"
	StatusResearching      Status = "researching"
	StatusPartiallyResolved Status = "partially_resolved"
	StatusResolved         Status = "resolved"
	StatusBlocked          Status = "blocked"
)

type Resolution struct {
	Summary     string        `json:"summary"`
	Level       string        `json:"level"`
	Method      string        `json:"method"`
	Verifier    string        `json:"verifier"`
	EvidenceIDs []string      `json:"evidence_ids"`
	Receipt     *artifact.Ref `json:"receipt,omitempty"`
	ResolvedAt  time.Time     `json:"resolved_at"`
}

type Event struct {
	To          Status      `json:"to"`
	Reason      string      `json:"reason"`
	EvidenceIDs []string    `json:"evidence_ids,omitempty"`
	Resolution  *Resolution `json:"resolution,omitempty"`
	At          time.Time   `json:"at"`
}

type Gap struct {
	SchemaVersion   string         `json:"schema_version"`
	ID              string         `json:"unknown_id"`
	ScopeID         string         `json:"scope_id,omitempty"`
	Kind            string         `json:"kind"`
	Question        string         `json:"question"`
	Status          Status         `json:"status"`
	SourceObjectIDs []string       `json:"source_object_ids,omitempty"`
	EvidenceIDs     []string       `json:"evidence_ids,omitempty"`
	FactIDs         []string       `json:"fact_ids,omitempty"`
	Receipts        []artifact.Ref `json:"receipts,omitempty"`
	History         []Event        `json:"history,omitempty"`
	Resolution      *Resolution   `json:"resolution,omitempty"`
	Reason          string         `json:"reason,omitempty"`
	CreatedAt       time.Time      `json:"created_at"`
	UpdatedAt       time.Time      `json:"updated_at"`
}

type gapIdentity struct {
	SchemaVersion string `json:"schema_version"`
	ScopeID       string `json:"scope_id,omitempty"`
	Kind          string `json:"kind"`
	Question      string `json:"question"`
}

func gapID(scopeID, kind, question string) string {
	raw, _ := json.Marshal(gapIdentity{SchemaVersion: SchemaVersion, ScopeID: scopeID, Kind: kind, Question: question})
	sum := sha256.Sum256(raw)
	return "unk-" + hex.EncodeToString(sum[:])
}

func NewGap(gap Gap) (Gap, error) {
	if gap.SchemaVersion == "" {
		gap.SchemaVersion = SchemaVersion
	}
	if gap.Status == "" {
		gap.Status = StatusOpen
	}
	if gap.CreatedAt.IsZero() {
		gap.CreatedAt = time.Now().UTC()
	} else {
		gap.CreatedAt = gap.CreatedAt.UTC()
	}
	if gap.UpdatedAt.IsZero() {
		gap.UpdatedAt = gap.CreatedAt
	} else {
		gap.UpdatedAt = gap.UpdatedAt.UTC()
	}
	gap.ID = gapID(gap.ScopeID, gap.Kind, gap.Question)
	if err := gap.Validate(); err != nil {
		return Gap{}, err
	}
	return gap, nil
}

func allowed(from, to Status) bool {
	switch from {
	case StatusOpen:
		return to == StatusResearching || to == StatusPartiallyResolved || to == StatusBlocked
	case StatusResearching:
		return to == StatusOpen || to == StatusPartiallyResolved || to == StatusResolved || to == StatusBlocked
	case StatusPartiallyResolved:
		return to == StatusResearching || to == StatusResolved || to == StatusBlocked
	case StatusBlocked:
		return to == StatusOpen || to == StatusResearching
	default:
		return false
	}
}

func validEvidenceIDs(ids []string) bool {
	if len(ids) > maxLinks {
		return false
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if !evidenceIDPattern.MatchString(id) || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

func validResolution(r Resolution) error {
	if strings.TrimSpace(r.Summary) == "" || len(r.Summary) > 2048 || strings.TrimSpace(r.Method) == "" ||
		len(r.Method) > 128 || strings.TrimSpace(r.Verifier) == "" || len(r.Verifier) > 128 ||
		r.ResolvedAt.IsZero() || len(r.EvidenceIDs) == 0 || !validEvidenceIDs(r.EvidenceIDs) {
		return errors.New("unknown: resolved gap requires a bounded, evidence-backed resolution")
	}
	switch r.Level {
	case "source_supported", "human_reviewed", "experimentally_verified":
	default:
		return errors.New("unknown: invalid resolution level")
	}
	if r.Level == "experimentally_verified" {
		if r.Receipt == nil || r.Receipt.Validate() != nil {
			return errors.New("unknown: experimental resolution requires a durable verification receipt")
		}
	}
	if strings.EqualFold(r.Verifier, "model") || strings.EqualFold(r.Verifier, "llm") {
		return errors.New("unknown: model output cannot independently resolve a gap")
	}
	if r.Receipt != nil && r.Receipt.Validate() != nil {
		return errors.New("unknown: invalid resolution receipt")
	}
	return nil
}

func (g Gap) Validate() error {
	if g.SchemaVersion != SchemaVersion || !gapIDPattern.MatchString(g.ID) || g.ID != gapID(g.ScopeID, g.Kind, g.Question) || (g.ScopeID != "" && !scopeIDPattern.MatchString(g.ScopeID)) ||
		strings.TrimSpace(g.Kind) == "" || len(g.Kind) > 64 || strings.TrimSpace(g.Question) == "" ||
		len(g.Question) > 2048 || len(g.Reason) > 1024 || g.CreatedAt.IsZero() || g.UpdatedAt.Before(g.CreatedAt) {
		return errors.New("unknown: invalid gap identity, question or timestamps")
	}
	if len(g.SourceObjectIDs) > maxLinks || len(g.EvidenceIDs) > maxLinks || len(g.FactIDs) > maxLinks ||
		len(g.Receipts) > maxLinks || len(g.History) > 128 || !validEvidenceIDs(g.EvidenceIDs) {
		return errors.New("unknown: gap exceeds collection limits")
	}
	if !uniqueStrings(g.SourceObjectIDs) || !uniqueStrings(g.FactIDs) {
		return errors.New("unknown: duplicate source object or fact links")
	}
	for _, id := range g.FactIDs {
		if !factIDPattern.MatchString(id) {
			return errors.New("unknown: invalid fact link")
		}
	}
	receiptSeen := map[string]bool{}
	for _, ref := range g.Receipts {
		if ref.Validate() != nil || receiptSeen[ref.SHA256] {
			return errors.New("unknown: invalid or duplicate research receipt")
		}
		receiptSeen[ref.SHA256] = true
	}

	status := StatusOpen
	lastAt := g.CreatedAt
	var lastResolution *Resolution
	for _, event := range g.History {
		if !allowed(status, event.To) || strings.TrimSpace(event.Reason) == "" || len(event.Reason) > 1024 ||
			event.At.IsZero() || event.At.Before(lastAt) || !validEvidenceIDs(event.EvidenceIDs) {
			return errors.New("unknown: invalid gap transition history")
		}
		for _, id := range event.EvidenceIDs {
			if !contains(g.EvidenceIDs, id) {
				return errors.New("unknown: transition evidence is missing from the gap ledger")
			}
		}
		if event.To == StatusResolved {
			if event.Resolution == nil || validResolution(*event.Resolution) != nil || !event.Resolution.ResolvedAt.Equal(event.At) {
				return errors.New("unknown: resolved transition lacks a valid resolution")
			}
			lastResolution = event.Resolution
		} else if event.Resolution != nil {
			return errors.New("unknown: nonterminal transition cannot carry a resolution")
		}
		status, lastAt = event.To, event.At
	}
	if g.Status != status || !g.UpdatedAt.Equal(lastAt) {
		return errors.New("unknown: gap status does not match its transition history")
	}
	if g.Status == StatusResolved {
		if g.Resolution == nil || lastResolution == nil || validResolution(*g.Resolution) != nil {
			return errors.New("unknown: resolved gap has no validated resolution")
		}
		for _, id := range g.Resolution.EvidenceIDs {
			if !contains(g.EvidenceIDs, id) {
				return errors.New("unknown: resolution evidence is missing from the gap ledger")
			}
		}
		a, _ := json.Marshal(g.Resolution)
		b, _ := json.Marshal(lastResolution)
		if !bytes.Equal(a, b) {
			return errors.New("unknown: final resolution differs from its transition receipt")
		}
	} else if g.Resolution != nil {
		return errors.New("unknown: unresolved gap cannot carry a final resolution")
	}
	return nil
}

func uniqueStrings(values []string) bool {
	seen := map[string]bool{}
	for _, value := range values {
		if strings.TrimSpace(value) == "" || len(value) > 256 || seen[value] {
			return false
		}
		seen[value] = true
	}
	return true
}

// Apply appends an immutable lifecycle event. Resolved is terminal; reopen a
// changed question as a new gap rather than rewriting its resolution history.
func Apply(gap Gap, event Event) (Gap, error) {
	if err := gap.Validate(); err != nil {
		return Gap{}, err
	}
	if !allowed(gap.Status, event.To) || strings.TrimSpace(event.Reason) == "" || len(event.Reason) > 1024 {
		return Gap{}, errors.New("unknown: invalid status transition")
	}
	if event.To == StatusPartiallyResolved && len(event.EvidenceIDs) == 0 {
		return Gap{}, errors.New("unknown: partially resolved state requires new evidence")
	}
	if event.At.IsZero() {
		event.At = time.Now().UTC()
	} else {
		event.At = event.At.UTC()
	}
	if event.At.Before(gap.UpdatedAt) || !validEvidenceIDs(event.EvidenceIDs) {
		return Gap{}, errors.New("unknown: invalid transition timestamp or evidence links")
	}
	if event.To == StatusResolved {
		if event.Resolution == nil || validResolution(*event.Resolution) != nil || !event.Resolution.ResolvedAt.Equal(event.At) {
			return Gap{}, errors.New("unknown: cannot resolve a gap without evidence and a review receipt")
		}
		for _, id := range event.Resolution.EvidenceIDs {
			if !contains(gap.EvidenceIDs, id) && !contains(event.EvidenceIDs, id) {
				return Gap{}, errors.New("unknown: resolution cites evidence not linked to the gap")
			}
		}
	} else if event.Resolution != nil {
		return Gap{}, errors.New("unknown: only resolved transition can carry a resolution")
	}
	out := gap
	out.SourceObjectIDs = append([]string(nil), gap.SourceObjectIDs...)
	out.EvidenceIDs = append([]string(nil), gap.EvidenceIDs...)
	out.FactIDs = append([]string(nil), gap.FactIDs...)
	out.Receipts = append([]artifact.Ref(nil), gap.Receipts...)
	out.History = append([]Event(nil), gap.History...)
	event.EvidenceIDs = append([]string(nil), event.EvidenceIDs...)
	if event.Resolution != nil {
		resolution := *event.Resolution
		resolution.EvidenceIDs = append([]string(nil), event.Resolution.EvidenceIDs...)
		if event.Resolution.Receipt != nil {
			receipt := *event.Resolution.Receipt
			resolution.Receipt = &receipt
		}
		event.Resolution = &resolution
	}
	out.History = append(out.History, event)
	for _, id := range event.EvidenceIDs {
		if !contains(out.EvidenceIDs, id) {
			out.EvidenceIDs = append(out.EvidenceIDs, id)
		}
	}
	out.Status = event.To
	out.UpdatedAt = event.At
	if event.To == StatusResolved {
		resolution := *event.Resolution
		resolution.EvidenceIDs = append([]string(nil), event.Resolution.EvidenceIDs...)
		out.Resolution = &resolution
	}
	if err := out.Validate(); err != nil {
		return Gap{}, err
	}
	return out, nil
}

func contains(values []string, value string) bool {
	for _, current := range values {
		if current == value {
			return true
		}
	}
	return false
}

func Save(ctx context.Context, store artifact.Store, gap Gap) (artifact.Ref, error) {
	if ctx == nil || store == nil {
		return artifact.Ref{}, errors.New("unknown: context and artifact store required")
	}
	if err := gap.Validate(); err != nil {
		return artifact.Ref{}, err
	}
	raw, err := json.Marshal(gap)
	if err != nil || len(raw) > maxGapBytes {
		return artifact.Ref{}, errors.New("unknown: gap is invalid or oversized")
	}
	return store.Put(ctx, bytes.NewReader(raw), "application/vnd.agentfactory.unknown+json")
}

func Load(ctx context.Context, store artifact.Store, ref artifact.Ref) (Gap, error) {
	var gap Gap
	if ctx == nil || store == nil || ref.Validate() != nil || ref.Size > maxGapBytes {
		return gap, errors.New("unknown: invalid gap reference or store")
	}
	reader, err := store.Open(ctx, ref)
	if err != nil {
		return gap, err
	}
	defer reader.Close()
	raw, err := io.ReadAll(io.LimitReader(reader, maxGapBytes+1))
	if err != nil || len(raw) > maxGapBytes || int64(len(raw)) != ref.Size {
		return Gap{}, errors.New("unknown: stored gap is oversized or incomplete")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&gap); err != nil {
		return Gap{}, errors.New("unknown: invalid stored gap")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return Gap{}, errors.New("unknown: trailing stored gap data")
	}
	if err := gap.Validate(); err != nil {
		return Gap{}, err
	}
	return gap, nil
}
