// Package evidence defines immutable, provenance-carrying evidence records.
// It stores records and transferable bundles through StepHarbor's artifact store.
package evidence

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const (
	SchemaVersion    = "agentfactory.evidence/v1"
	maxRecordBytes   = 1 << 20
	maxBundleBytes   = 16 << 20
	maxBlobBytes     = 8 << 20
	maxBundleRecords = 512
)

type Kind string

const (
	KindSourceExcerpt Kind = "source_excerpt"
	KindObservation   Kind = "observation"
	KindDerivation    Kind = "derivation"
	KindInference     Kind = "inference"
	KindUnknown       Kind = "unknown"
)

type SourceKind string

const (
	SourceVideo      SourceKind = "video"
	SourceVideoFrame SourceKind = "video_frame"
	SourceSubtitle   SourceKind = "subtitle"
	SourceTranscript SourceKind = "transcript"
	SourceDocument   SourceKind = "document"
	SourceSourceCode SourceKind = "source_code"
	SourceBinary     SourceKind = "binary"
	SourceRuntime    SourceKind = "runtime"
	SourceBrowser    SourceKind = "browser"
	SourceTestResult SourceKind = "test_result"
	SourceMCP        SourceKind = "mcp"
	SourceModel      SourceKind = "model_output"
	SourceOther      SourceKind = "other"
)

var (
	digestPattern   = regexp.MustCompile(`^[a-f0-9]{64}// Package evidence defines immutable, provenance-carrying evidence records.
// It stores records and transferable bundles through StepHarbor's artifact store.
package evidence

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const (
	SchemaVersion    = "agentfactory.evidence/v1"
	maxRecordBytes   = 1 << 20
	maxBundleBytes   = 16 << 20
	maxBlobBytes     = 8 << 20
	maxBundleRecords = 512
)

type Kind string

const (
	KindSourceExcerpt Kind = "source_excerpt"
	KindObservation   Kind = "observation"
	KindDerivation    Kind = "derivation"
	KindInference     Kind = "inference"
	KindUnknown       Kind = "unknown"
)

type SourceKind string

const (
	SourceVideo      SourceKind = "video"
	SourceVideoFrame SourceKind = "video_frame"
	SourceSubtitle   SourceKind = "subtitle"
	SourceTranscript SourceKind = "transcript"
	SourceDocument   SourceKind = "document"
	SourceSourceCode SourceKind = "source_code"
	SourceBinary     SourceKind = "binary"
	SourceRuntime    SourceKind = "runtime"
	SourceBrowser    SourceKind = "browser"
	SourceTestResult SourceKind = "test_result"
	SourceMCP        SourceKind = "mcp"
	SourceModel      SourceKind = "model_output"
	SourceOther      SourceKind = "other"
)

var (
)
	recordIDPattern = regexp.MustCompile(`^ev-[a-f0-9]{64}$`)
)

type Location struct {
	Locator   string `json:"locator,omitempty"`
	StartMS   int64  `json:"start_ms,omitempty"`
	EndMS     int64  `json:"end_ms,omitempty"`
	LineStart int    `json:"line_start,omitempty"`
	LineEnd   int    `json:"line_end,omitempty"`
	Page      int    `json:"page,omitempty"`
	Symbol    string `json:"symbol,omitempty"`
}

type Source struct {
	Kind     SourceKind `json:"kind"`
	URI      string     `json:"uri"`
	SHA256   string     `json:"sha256"`
	Version  string     `json:"version,omitempty"`
	Location Location  `json:"location"`
}

type Record struct {
	SchemaVersion      string        `json:"schema_version"`
	ID                 string        `json:"evidence_id"`
	Kind               Kind          `json:"kind"`
	Subject            string        `json:"subject"`
	Claim              string        `json:"claim"`
	Source             Source        `json:"source"`
	RawArtifact        *artifact.Ref `json:"raw_artifact,omitempty"`
	NormalizedArtifact *artifact.Ref `json:"normalized_artifact,omitempty"`
	ParentEvidenceIDs  []string      `json:"parent_evidence_ids,omitempty"`
	Coverage           []string      `json:"coverage,omitempty"`
	Limitations        []string      `json:"limitations,omitempty"`
	CreatedAt          time.Time     `json:"created_at"`
}

type Blob struct {
	Ref  artifact.Ref `json:"ref"`
	Data []byte       `json:"data"`
}

type Bundle struct {
	SchemaVersion string   `json:"schema_version"`
	ID            string   `json:"bundle_id"`
	Records       []Record `json:"records"`
	Blobs         []Blob   `json:"blobs"`
}

type recordPayload struct {
	SchemaVersion      string        `json:"schema_version"`
	Kind               Kind          `json:"kind"`
	Subject            string        `json:"subject"`
	Claim              string        `json:"claim"`
	Source             Source        `json:"source"`
	RawArtifact        *artifact.Ref `json:"raw_artifact,omitempty"`
	NormalizedArtifact *artifact.Ref `json:"normalized_artifact,omitempty"`
	ParentEvidenceIDs  []string      `json:"parent_evidence_ids,omitempty"`
	Coverage           []string      `json:"coverage,omitempty"`
	Limitations        []string      `json:"limitations,omitempty"`
}

type bundlePayload struct {
	SchemaVersion string   `json:"schema_version"`
	Records       []Record `json:"records"`
	Blobs         []Blob   `json:"blobs"`
}

func validKind(kind Kind) bool {
	switch kind {
	case KindSourceExcerpt, KindObservation, KindDerivation, KindInference, KindUnknown:
		return true
	default:
		return false
	}
}

func validSourceKind(kind SourceKind) bool {
	switch kind {
	case SourceVideo, SourceVideoFrame, SourceSubtitle, SourceTranscript, SourceDocument,
		SourceSourceCode, SourceBinary, SourceRuntime, SourceBrowser, SourceTestResult, SourceMCP, SourceModel, SourceOther:
		return true
	default:
		return false
	}
}

func recordID(p recordPayload) string {
	raw, _ := json.Marshal(p)
	sum := sha256.Sum256(raw)
	return "ev-" + hex.EncodeToString(sum[:])
}

// NewRecord creates a stable identity from the evidence content and provenance.
// CreatedAt is deliberately excluded from the identity.
func NewRecord(record Record) (Record, error) {
	if record.SchemaVersion == "" {
		record.SchemaVersion = SchemaVersion
	}
	if record.CreatedAt.IsZero() {
		record.CreatedAt = time.Now().UTC()
	} else {
		record.CreatedAt = record.CreatedAt.UTC()
	}
	record.ID = recordID(payload(record))
	if err := record.Validate(); err != nil {
		return Record{}, err
	}
	return record, nil
}

func payload(record Record) recordPayload {
	return recordPayload{
		SchemaVersion: record.SchemaVersion, Kind: record.Kind, Subject: record.Subject,
		Claim: record.Claim, Source: record.Source, RawArtifact: record.RawArtifact,
		NormalizedArtifact: record.NormalizedArtifact,
		ParentEvidenceIDs:  append([]string(nil), record.ParentEvidenceIDs...),
		Coverage:           append([]string(nil), record.Coverage...),
		Limitations:        append([]string(nil), record.Limitations...),
	}
}

func (r Record) Validate() error {
	if r.SchemaVersion != SchemaVersion || !recordIDPattern.MatchString(r.ID) || r.ID != recordID(payload(r)) {
		return errors.New("evidence: invalid schema version or evidence identity")
	}
	if !validKind(r.Kind) || strings.TrimSpace(r.Subject) == "" || len(r.Subject) > 256 ||
		strings.TrimSpace(r.Claim) == "" || len(r.Claim) > 8192 || r.CreatedAt.IsZero() {
		return errors.New("evidence: invalid kind, subject, claim or timestamp")
	}
	if !validSourceKind(r.Source.Kind) || strings.TrimSpace(r.Source.URI) == "" ||
		len(r.Source.URI) > 2048 || !digestPattern.MatchString(r.Source.SHA256) || len(r.Source.Version) > 128 {
		return errors.New("evidence: invalid source identity")
	}
	u, err := url.Parse(r.Source.URI)
	if err != nil || u.Scheme == "" || u.Host == "" || u.User != nil || u.RawQuery != "" ||
		u.Fragment != "" || strings.ContainsAny(r.Source.URI, "\r\n\x00") {
		return errors.New("evidence: invalid or unsanitized source URI")
	}
	loc := r.Source.Location
	if loc.StartMS < 0 || loc.EndMS < 0 || (loc.EndMS != 0 && loc.EndMS <= loc.StartMS) ||
		loc.LineStart < 0 || loc.LineEnd < 0 || (loc.LineEnd != 0 && loc.LineStart > loc.LineEnd) || loc.Page < 0 ||
		len(loc.Locator) > 2048 || len(loc.Symbol) > 512 {
		return errors.New("evidence: invalid source location")
	}
	if r.RawArtifact != nil && r.RawArtifact.Validate() != nil {
		return errors.New("evidence: invalid raw artifact reference")
	}
	if r.NormalizedArtifact != nil && r.NormalizedArtifact.Validate() != nil {
		return errors.New("evidence: invalid normalized artifact reference")
	}
	if len(r.ParentEvidenceIDs) > 64 || len(r.Coverage) > 128 || len(r.Limitations) > 128 {
		return errors.New("evidence: record exceeds collection limits")
	}
	parents := map[string]bool{}
	for _, id := range r.ParentEvidenceIDs {
		if !recordIDPattern.MatchString(id) || id == r.ID || parents[id] {
			return errors.New("evidence: invalid, self-referencing or duplicate parent evidence")
		}
		parents[id] = true
	}
	for _, values := range [][]string{r.Coverage, r.Limitations} {
		for _, value := range values {
			if strings.TrimSpace(value) == "" || len(value) > 512 {
				return errors.New("evidence: invalid coverage or limitation entry")
			}
		}
	}
	return nil
}

func Save(ctx context.Context, store artifact.Store, record Record) (artifact.Ref, error) {
	if ctx == nil || store == nil {
		return artifact.Ref{}, errors.New("evidence: context and artifact store required")
	}
	if err := record.Validate(); err != nil {
		return artifact.Ref{}, err
	}
	raw, err := json.Marshal(record)
	if err != nil || len(raw) > maxRecordBytes {
		return artifact.Ref{}, errors.New("evidence: record is invalid or oversized")
	}
	return store.Put(ctx, bytes.NewReader(raw), "application/vnd.agentfactory.evidence+json")
}

func Load(ctx context.Context, store artifact.Store, ref artifact.Ref) (Record, error) {
	var record Record
	if ctx == nil || store == nil || ref.Validate() != nil || ref.Size > maxRecordBytes {
		return record, errors.New("evidence: invalid record reference or store")
	}
	raw, err := readBlob(ctx, store, ref, maxRecordBytes)
	if err != nil {
		return record, err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&record); err != nil {
		return Record{}, errors.New("evidence: invalid stored record")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return Record{}, errors.New("evidence: trailing stored record data")
	}
	if err := record.Validate(); err != nil {
		return Record{}, err
	}
	return record, nil
}

// ExportBundle copies records and their referenced raw/normalized artifacts into
// a bounded, portable bundle. The original source itself is represented by its
// URI and SHA-256; large private media is not silently embedded.
func ExportBundle(ctx context.Context, store artifact.Store, refs []artifact.Ref) (Bundle, error) {
	out := Bundle{SchemaVersion: SchemaVersion, Records: []Record{}, Blobs: []Blob{}}
	if ctx == nil || store == nil || len(refs) == 0 || len(refs) > maxBundleRecords {
		return out, errors.New("evidence: bundle requires 1..512 record references")
	}
	recordSeen, blobSeen := map[string]bool{}, map[string]bool{}
	for _, ref := range refs {
		if ref.Validate() != nil || recordSeen[ref.SHA256] {
			return out, errors.New("evidence: invalid or duplicate bundle record reference")
		}
		recordSeen[ref.SHA256] = true
		record, err := Load(ctx, store, ref)
		if err != nil {
			return out, err
		}
		out.Records = append(out.Records, record)
		for _, attachment := range []*artifact.Ref{record.RawArtifact, record.NormalizedArtifact} {
			if attachment == nil || blobSeen[attachment.SHA256] {
				continue
			}
			data, err := readBlob(ctx, store, *attachment, maxBlobBytes)
			if err != nil {
				return out, err
			}
			blobSeen[attachment.SHA256] = true
			out.Blobs = append(out.Blobs, Blob{Ref: *attachment, Data: data})
		}
	}
	sort.Slice(out.Records, func(i, j int) bool { return out.Records[i].ID < out.Records[j].ID })
	sort.Slice(out.Blobs, func(i, j int) bool { return out.Blobs[i].Ref.SHA256 < out.Blobs[j].Ref.SHA256 })
	out.ID = bundleID(out)
	if err := out.Validate(); err != nil {
		return Bundle{}, err
	}
	raw, err := json.Marshal(out)
	if err != nil || len(raw) > maxBundleBytes {
		return Bundle{}, errors.New("evidence: exported bundle exceeds size limit")
	}
	return out, nil
}

func (b Bundle) Validate() error {
	if b.SchemaVersion != SchemaVersion || len(b.Records) == 0 || len(b.Records) > maxBundleRecords ||
		len(b.Blobs) > maxBundleRecords*2 || !digestPattern.MatchString(strings.TrimPrefix(b.ID, "bundle-")) ||
		b.ID != bundleID(b) {
		return errors.New("evidence: invalid bundle identity or limits")
	}
	records, blobs := map[string]bool{}, map[string]bool{}
	for _, record := range b.Records {
		if err := record.Validate(); err != nil || records[record.ID] {
			return errors.New("evidence: invalid or duplicate bundle record")
		}
		records[record.ID] = true
	}
	for _, record := range b.Records {
		for _, parentID := range record.ParentEvidenceIDs {
			if !records[parentID] {
				return errors.New("evidence: bundle omits a parent evidence record")
			}
		}
	}
	for _, blob := range b.Blobs {
		if blob.Ref.Validate() != nil || blob.Ref.Size != int64(len(blob.Data)) ||
			len(blob.Data) > maxBlobBytes || digestBytes(blob.Data) != blob.Ref.SHA256 || blobs[blob.Ref.SHA256] {
			return errors.New("evidence: invalid or duplicate bundle artifact")
		}
		blobs[blob.Ref.SHA256] = true
	}
	for _, record := range b.Records {
		for _, ref := range []*artifact.Ref{record.RawArtifact, record.NormalizedArtifact} {
			if ref != nil && !blobs[ref.SHA256] {
				return fmt.Errorf("evidence: bundle omits referenced artifact %s", ref.SHA256)
			}
		}
	}
	raw, err := json.Marshal(bundlePayload{SchemaVersion: b.SchemaVersion, Records: b.Records, Blobs: b.Blobs})
	if err != nil || len(raw) > maxBundleBytes {
		return errors.New("evidence: invalid or oversized bundle payload")
	}
	return nil
}

// ImportBundle verifies every attachment before writing any record. Content
// addressed references retain their SHA-256 identity across artifact stores.
func ImportBundle(ctx context.Context, store artifact.Store, bundle Bundle) ([]artifact.Ref, error) {
	if ctx == nil || store == nil {
		return nil, errors.New("evidence: context and artifact store required")
	}
	if err := bundle.Validate(); err != nil {
		return nil, err
	}
	for _, blob := range bundle.Blobs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		ref, err := store.Put(ctx, bytes.NewReader(blob.Data), blob.Ref.MediaType)
		if err != nil || ref.SHA256 != blob.Ref.SHA256 || ref.Size != blob.Ref.Size {
			return nil, errors.New("evidence: imported artifact failed content integrity check")
		}
	}
	refs := make([]artifact.Ref, 0, len(bundle.Records))
	for _, record := range bundle.Records {
		ref, err := Save(ctx, store, record)
		if err != nil {
			return nil, err
		}
		refs = append(refs, ref)
	}
	return refs, nil
}

func bundleID(bundle Bundle) string {
	raw, _ := json.Marshal(bundlePayload{SchemaVersion: bundle.SchemaVersion, Records: bundle.Records, Blobs: bundle.Blobs})
	return "bundle-" + digestBytes(raw)
}

func digestBytes(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func readBlob(ctx context.Context, store artifact.Store, ref artifact.Ref, limit int64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if ref.Validate() != nil || ref.Size > limit {
		return nil, errors.New("evidence: invalid or oversized artifact reference")
	}
	reader, err := store.Open(ctx, ref)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	raw, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil || int64(len(raw)) > limit || int64(len(raw)) != ref.Size || digestBytes(raw) != ref.SHA256 {
		return nil, errors.New("evidence: artifact failed size or integrity check")
	}
	return raw, nil
}
