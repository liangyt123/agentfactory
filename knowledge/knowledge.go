// Package knowledge stores versioned facts linked to immutable evidence.
// A candidate fact is not promoted by model confidence; promotion requires an
// independently recorded verification receipt.
package knowledge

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
	SchemaVersion  = "agentfactory.knowledge/v1"
	maxFactBytes   = 1 << 20
	maxCitations   = 128
	maxFactDetails = 64
)

var (
	factIDPattern     = regexp.MustCompile(`^kf-[a-f0-9]{64}$`)
	evidenceIDPattern = regexp.MustCompile(`^ev-[a-f0-9]{64}$`)
	unknownIDPattern  = regexp.MustCompile(`^unk-[a-f0-9]{64}$`)
	digestPattern     = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

type Origin string

const (
	OriginSourceCandidate   Origin = "source_candidate"
	OriginDerivedCandidate  Origin = "derived_candidate"
	OriginInferredCandidate Origin = "inferred_candidate"
	OriginExternalCandidate Origin = "external_candidate"
	OriginUnknown           Origin = "unknown"
)

type Status string

const (
	StatusCandidateOnly          Status = "candidate_only"
	StatusUnresolved             Status = "unresolved"
	StatusExperimentallyVerified Status = "experimentally_verified"
	StatusConflicted             Status = "conflicted"
	StatusRejected               Status = "rejected"
)

type Citation struct {
	EvidenceID string `json:"evidence_id"`
	ObjectID   string `json:"source_object_id,omitempty"`
	Quote      string `json:"quote"`
	Role       string `json:"role"`
}

type Detail struct {
	Kind      string     `json:"kind"`
	Text      string     `json:"text"`
	Citations []Citation `json:"citations"`
}

type Verification struct {
	Method       string       `json:"method"`
	Authority    string       `json:"authority"`
	Verifier     string       `json:"verifier"`
	Outcome      string       `json:"outcome"`
	Scope        string       `json:"scope"`
	Evaluation   string       `json:"evaluation_level,omitempty"`
	SourceSHA256 string       `json:"source_sha256,omitempty"`
	EvidenceIDs  []string     `json:"evidence_ids"`
	Receipt      artifact.Ref `json:"receipt"`
	VerifiedAt   time.Time    `json:"verified_at"`
}

// LawMetadata gives a fact's falsifiable claim an explicit, machine-checked
// applicability scope. Evidence citations remain authoritative.
type LawMetadata struct {
	Schema                string   `json:"schema"`
	Domain                string   `json:"domain"`
	SourceSHA256          string   `json:"source_sha256,omitempty"`
	Applicability         []string `json:"applicability"`
	ExcludedConditions    []string `json:"excluded_conditions,omitempty"`
	Predictions           []string `json:"predictions"`
	Falsifiers            []string `json:"falsifiers"`
	SupportingEvidenceIDs []string `json:"supporting_evidence_ids"`
	ContradictingIDs      []string `json:"contradicting_evidence_ids,omitempty"`
	OpenUnknownIDs        []string `json:"open_unknown_ids,omitempty"`
}

type Fact struct {
	SchemaVersion string         `json:"schema_version"`
	ID            string         `json:"fact_id"`
	ParentFactID  string         `json:"parent_fact_id,omitempty"`
	Version       int            `json:"version"`
	Statement     string         `json:"statement"`
	Origin        Origin         `json:"origin"`
	Status        Status         `json:"status"`
	Citations     []Citation     `json:"citations"`
	Details       []Detail       `json:"preserved_details,omitempty"`
	Limitations   []string       `json:"limitations,omitempty"`
	Receipts      []artifact.Ref `json:"receipts,omitempty"`
	Verification  *Verification  `json:"verification,omitempty"`
	Law           *LawMetadata   `json:"law,omitempty"`
	CreatedAt     time.Time      `json:"created_at"`
}

type factPayload struct {
	SchemaVersion string         `json:"schema_version"`
	ParentFactID  string         `json:"parent_fact_id,omitempty"`
	Version       int            `json:"version"`
	Statement     string         `json:"statement"`
	Origin        Origin         `json:"origin"`
	Status        Status         `json:"status"`
	Citations     []Citation     `json:"citations"`
	Details       []Detail       `json:"preserved_details,omitempty"`
	Limitations   []string       `json:"limitations,omitempty"`
	Receipts      []artifact.Ref `json:"receipts,omitempty"`
	Verification  *Verification  `json:"verification,omitempty"`
	Law           *LawMetadata   `json:"law,omitempty"`
}

func factID(p factPayload) string {
	raw, _ := json.Marshal(p)
	sum := sha256.Sum256(raw)
	return "kf-" + hex.EncodeToString(sum[:])
}

func payload(f Fact) factPayload {
	return factPayload{
		SchemaVersion: f.SchemaVersion, ParentFactID: f.ParentFactID, Version: f.Version,
		Statement: f.Statement, Origin: f.Origin, Status: f.Status,
		Citations: append([]Citation(nil), f.Citations...), Details: append([]Detail(nil), f.Details...),
		Limitations: append([]string(nil), f.Limitations...), Receipts: append([]artifact.Ref(nil), f.Receipts...),
		Verification: f.Verification, Law: cloneLaw(f.Law),
	}
}

func cloneLaw(in *LawMetadata) *LawMetadata {
	if in == nil {
		return nil
	}
	out := *in
	out.Applicability = append([]string(nil), in.Applicability...)
	out.ExcludedConditions = append([]string(nil), in.ExcludedConditions...)
	out.Predictions = append([]string(nil), in.Predictions...)
	out.Falsifiers = append([]string(nil), in.Falsifiers...)
	out.SupportingEvidenceIDs = append([]string(nil), in.SupportingEvidenceIDs...)
	out.ContradictingIDs = append([]string(nil), in.ContradictingIDs...)
	out.OpenUnknownIDs = append([]string(nil), in.OpenUnknownIDs...)
	return &out
}

// NewFact creates a candidate fact. The ID is stable for the same content and
// provenance; a later promotion creates a new immutable fact revision.
func NewFact(f Fact) (Fact, error) {
	if f.SchemaVersion == "" {
		f.SchemaVersion = SchemaVersion
	}
	if f.Version == 0 {
		f.Version = 1
	}
	if f.Status == "" {
		f.Status = StatusCandidateOnly
	}
	if f.CreatedAt.IsZero() {
		f.CreatedAt = time.Now().UTC()
	} else {
		f.CreatedAt = f.CreatedAt.UTC()
	}
	f.ID = factID(payload(f))
	if err := f.Validate(); err != nil {
		return Fact{}, err
	}
	return f, nil
}

func (f Fact) Validate() error {
	if f.SchemaVersion != SchemaVersion || !factIDPattern.MatchString(f.ID) || f.ID != factID(payload(f)) ||
		f.Version < 1 || f.Version > 100000 || strings.TrimSpace(f.Statement) == "" ||
		len(f.Statement) > 8192 || f.CreatedAt.IsZero() {
		return errors.New("knowledge: invalid fact identity, statement or version")
	}
	switch f.Origin {
	case OriginSourceCandidate, OriginDerivedCandidate, OriginInferredCandidate, OriginExternalCandidate, OriginUnknown:
	default:
		return errors.New("knowledge: invalid fact origin")
	}
	switch f.Status {
	case StatusCandidateOnly, StatusUnresolved, StatusExperimentallyVerified, StatusConflicted, StatusRejected:
	default:
		return errors.New("knowledge: invalid fact status")
	}
	if f.ParentFactID != "" && (!factIDPattern.MatchString(f.ParentFactID) || f.ParentFactID == f.ID) {
		return errors.New("knowledge: invalid parent fact identity")
	}
	if f.Origin == OriginUnknown && f.Status != StatusUnresolved {
		return errors.New("knowledge: unknown-origin facts must remain unresolved")
	}
	if len(f.Citations) == 0 || len(f.Citations) > maxCitations || len(f.Details) > maxFactDetails || len(f.Limitations) > 128 {
		return errors.New("knowledge: fact requires bounded evidence citations")
	}
	citations := map[string]bool{}
	for _, citation := range f.Citations {
		if !evidenceIDPattern.MatchString(citation.EvidenceID) || strings.TrimSpace(citation.Quote) == "" ||
			len(citation.Quote) > 8192 || len(citation.ObjectID) > 256 {
			return errors.New("knowledge: invalid evidence citation")
		}
		if citation.Role != "supports" && citation.Role != "contradicts" && citation.Role != "context" {
			return errors.New("knowledge: invalid evidence citation role")
		}
		key := citation.EvidenceID + "\x00" + citation.Role + "\x00" + citation.Quote
		if citations[key] {
			return errors.New("knowledge: duplicate evidence citation")
		}
		citations[key] = true
	}
	for _, detail := range f.Details {
		if strings.TrimSpace(detail.Kind) == "" || len(detail.Kind) > 64 || strings.TrimSpace(detail.Text) == "" || len(detail.Text) > 2048 || len(detail.Citations) == 0 {
			return errors.New("knowledge: invalid preserved detail")
		}
		for _, citation := range detail.Citations {
			if !evidenceIDPattern.MatchString(citation.EvidenceID) || strings.TrimSpace(citation.Quote) == "" ||
				!containsEvidence(f.Citations, citation.EvidenceID) || !strings.Contains(citation.Quote, detail.Text) {
				return errors.New("knowledge: preserved detail does not match cited source evidence")
			}
		}
	}
	if f.Law != nil {
		if err := validateLaw(*f.Law, f.Citations); err != nil {
			return err
		}
	}
	for _, limitation := range f.Limitations {
		if strings.TrimSpace(limitation) == "" || len(limitation) > 512 {
			return errors.New("knowledge: invalid limitation")
		}
	}
	receiptSeen := map[string]bool{}
	for _, receipt := range f.Receipts {
		if receipt.Validate() != nil || receiptSeen[receipt.SHA256] {
			return errors.New("knowledge: invalid or duplicate source receipt")
		}
		receiptSeen[receipt.SHA256] = true
	}
	if f.Status == StatusExperimentallyVerified {
		if f.Verification == nil || validateVerification(*f.Verification, f.Citations) != nil || f.Verification.Outcome != "passed" {
			return errors.New("knowledge: experimentally verified facts require a passed independent verification receipt")
		}
	} else if f.Verification != nil {
		return errors.New("knowledge: verification receipt is only valid on an experimentally verified fact")
	}
	return nil
}

func containsEvidence(citations []Citation, id string) bool {
	for _, citation := range citations {
		if citation.EvidenceID == id {
			return true
		}
	}
	return false
}

func validateVerification(v Verification, citations []Citation) error {
	if strings.TrimSpace(v.Method) == "" || len(v.Method) > 128 || strings.TrimSpace(v.Verifier) == "" ||
		len(v.Verifier) > 128 || strings.TrimSpace(v.Scope) == "" || len(v.Scope) > 1024 ||
		v.Outcome != "passed" || v.Receipt.Validate() != nil || v.VerifiedAt.IsZero() || len(v.EvidenceIDs) == 0 || len(v.EvidenceIDs) > maxCitations {
		return errors.New("knowledge: invalid verification receipt")
	}
	if v.Evaluation != "" && v.Evaluation != "in_scope" && v.Evaluation != "heldout_transfer" {
		return errors.New("knowledge: invalid verification evaluation level")
	}
	if v.SourceSHA256 != "" && !digestPattern.MatchString(v.SourceSHA256) {
		return errors.New("knowledge: invalid verification source digest")
	}
	switch v.Authority {
	case "runtime", "automated_test", "human", "differential_test":
	default:
		return errors.New("knowledge: model output cannot independently verify a fact")
	}
	seen := map[string]bool{}
	for _, id := range v.EvidenceIDs {
		if !evidenceIDPattern.MatchString(id) || seen[id] || !containsEvidence(citations, id) {
			return errors.New("knowledge: verification references unknown or duplicate evidence")
		}
		seen[id] = true
	}
	return nil
}

func validateLaw(law LawMetadata, citations []Citation) error {
	if law.Schema != "agentfactory.knowledge-law/v1" || strings.TrimSpace(law.Domain) == "" || len(law.Domain) > 128 ||
		(law.SourceSHA256 != "" && !digestPattern.MatchString(law.SourceSHA256)) || len(law.Applicability) == 0 || len(law.Applicability) > 32 ||
		len(law.ExcludedConditions) > 64 || len(law.Predictions) == 0 || len(law.Predictions) > 32 ||
		len(law.Falsifiers) == 0 || len(law.Falsifiers) > 32 || len(law.SupportingEvidenceIDs) == 0 ||
		len(law.SupportingEvidenceIDs) > maxCitations || len(law.ContradictingIDs) > maxCitations || len(law.OpenUnknownIDs) > 256 {
		return errors.New("knowledge: invalid law metadata")
	}
	for _, values := range [][]string{law.Applicability, law.ExcludedConditions, law.Predictions, law.Falsifiers} {
		for _, value := range values {
			if strings.TrimSpace(value) == "" || len(value) > 512 {
				return errors.New("knowledge: invalid law metadata text")
			}
		}
	}
	supports, contradicts := map[string]bool{}, map[string]bool{}
	for _, c := range citations {
		if c.Role == "supports" {
			supports[c.EvidenceID] = true
		}
		if c.Role == "contradicts" {
			contradicts[c.EvidenceID] = true
		}
	}
	if !uniqueIDs(law.SupportingEvidenceIDs, evidenceIDPattern) || !uniqueIDs(law.ContradictingIDs, evidenceIDPattern) ||
		!uniqueIDs(law.OpenUnknownIDs, unknownIDPattern) {
		return errors.New("knowledge: invalid or duplicate law links")
	}
	for _, id := range law.SupportingEvidenceIDs {
		if !supports[id] {
			return errors.New("knowledge: law support does not match fact citations")
		}
	}
	for _, id := range law.ContradictingIDs {
		if !contradicts[id] {
			return errors.New("knowledge: law contradiction does not match fact citations")
		}
	}
	for id := range supports {
		if !containsString(law.SupportingEvidenceIDs, id) {
			return errors.New("knowledge: unindexed law support citation")
		}
	}
	for id := range contradicts {
		if !containsString(law.ContradictingIDs, id) {
			return errors.New("knowledge: unindexed law contradiction citation")
		}
	}
	return nil
}

func uniqueIDs(values []string, pattern *regexp.Regexp) bool {
	seen := map[string]bool{}
	for _, value := range values {
		if !pattern.MatchString(value) || seen[value] {
			return false
		}
		seen[value] = true
	}
	return true
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

type PlannerAdmission struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
}

// AdmitForVideoPlanner is deny-by-default: only a verified law bound to the
// exact source and slot class can become a planning constraint.
func AdmitForVideoPlanner(f Fact, sourceSHA256, slotClass string) PlannerAdmission {
	deny := func(reason string) PlannerAdmission { return PlannerAdmission{Decision: "excluded", Reason: reason} }
	if f.Validate() != nil {
		return deny("invalid_fact")
	}
	if f.Status != StatusExperimentallyVerified || f.Verification == nil {
		return deny("not_independently_verified")
	}
	if f.Law == nil || f.Law.Domain != "video_editing" {
		return deny("missing_typed_law_scope")
	}
	if !digestPattern.MatchString(sourceSHA256) || slotClass == "" {
		return deny("missing_planner_scope")
	}
	if f.Law.SourceSHA256 != sourceSHA256 || f.Verification.SourceSHA256 != sourceSHA256 || f.Verification.Evaluation != "in_scope" {
		return deny("source_or_evaluation_scope_mismatch")
	}
	if !containsString(f.Law.Applicability, slotClass) {
		return deny("slot_scope_mismatch")
	}
	if len(f.Law.OpenUnknownIDs) != 0 || len(f.Law.ContradictingIDs) != 0 {
		return deny("unresolved_conflict_or_unknown")
	}
	return PlannerAdmission{Decision: "constraint", Reason: "verified_in_exact_source_and_slot_scope"}
}

// Promote creates a new immutable fact revision. A model assessment alone is
// deliberately insufficient: verification must name an independent authority,
// a durable receipt and evidence already linked to the candidate.
func Promote(candidate Fact, verification Verification) (Fact, error) {
	if err := candidate.Validate(); err != nil {
		return Fact{}, err
	}
	if candidate.Status != StatusCandidateOnly {
		return Fact{}, errors.New("knowledge: only candidate-only facts can be promoted")
	}
	if err := validateVerification(verification, candidate.Citations); err != nil {
		return Fact{}, err
	}
	out := candidate
	out.ParentFactID = candidate.ID
	out.Version = candidate.Version + 1
	out.Status = StatusExperimentallyVerified
	out.Verification = &verification
	out.CreatedAt = time.Now().UTC()
	out.ID = factID(payload(out))
	if err := out.Validate(); err != nil {
		return Fact{}, err
	}
	return out, nil
}

func Save(ctx context.Context, store artifact.Store, fact Fact) (artifact.Ref, error) {
	if ctx == nil || store == nil {
		return artifact.Ref{}, errors.New("knowledge: context and artifact store required")
	}
	if err := fact.Validate(); err != nil {
		return artifact.Ref{}, err
	}
	raw, err := json.Marshal(fact)
	if err != nil || len(raw) > maxFactBytes {
		return artifact.Ref{}, errors.New("knowledge: fact is invalid or oversized")
	}
	return store.Put(ctx, bytes.NewReader(raw), "application/vnd.agentfactory.knowledge+json")
}

func Load(ctx context.Context, store artifact.Store, ref artifact.Ref) (Fact, error) {
	var fact Fact
	if ctx == nil || store == nil || ref.Validate() != nil || ref.Size > maxFactBytes {
		return fact, errors.New("knowledge: invalid fact reference or store")
	}
	reader, err := store.Open(ctx, ref)
	if err != nil {
		return fact, err
	}
	defer reader.Close()
	raw, err := io.ReadAll(io.LimitReader(reader, maxFactBytes+1))
	if err != nil || len(raw) > maxFactBytes || int64(len(raw)) != ref.Size {
		return Fact{}, errors.New("knowledge: stored fact is oversized or incomplete")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&fact); err != nil {
		return Fact{}, errors.New("knowledge: invalid stored fact")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return Fact{}, errors.New("knowledge: trailing stored fact data")
	}
	if err := fact.Validate(); err != nil {
		return Fact{}, err
	}
	return fact, nil
}
