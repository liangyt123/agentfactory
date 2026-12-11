package evidence

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
	"time"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func testDigest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func TestRecordAndPortableBundleRoundTrip(t *testing.T) {
	ctx := context.Background()
	source := []byte("frame bytes")
	store, err := artifact.NewFilesystem(t.TempDir(), 2<<20)
	if err != nil {
		t.Fatal(err)
	}
	normalized, err := store.Put(ctx, bytes.NewReader([]byte(`{"frame":12}`)), "application/json")
	if err != nil {
		t.Fatal(err)
	}
	record, err := NewRecord(Record{
		Kind: KindSourceExcerpt, Subject: "video_frame", Claim: "A character stands beside a stone.",
		Source: Source{
			Kind: SourceVideoFrame, URI: "source://tutorial-clip", SHA256: testDigest(source),
			Location: Location{Locator: "00:00:12.400", StartMS: 12400, EndMS: 12401},
		},
		NormalizedArtifact: &normalized,
		Coverage:           []string{"frame at 12.4 seconds"},
		Limitations:        []string{"one frame does not prove movement behavior"},
		CreatedAt:          time.Unix(100, 0).UTC(),
	})
	if err != nil {
		t.Fatal(err)
	}
	ref, err := Save(ctx, store, record)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(ctx, store, ref)
	if err != nil || loaded.ID != record.ID {
		t.Fatalf("record round trip failed: %+v %v", loaded, err)
	}

	bundle, err := ExportBundle(ctx, store, []artifact.Ref{ref})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(bundle)
	if err != nil || len(raw) == 0 || bundle.Validate() != nil {
		t.Fatalf("bundle validation failed: %v", err)
	}
	target, err := artifact.NewFilesystem(t.TempDir(), 2<<20)
	if err != nil {
		t.Fatal(err)
	}
	imported, err := ImportBundle(ctx, target, bundle)
	if err != nil || len(imported) != 1 {
		t.Fatalf("bundle import failed: %v", err)
	}
	restored, err := Load(ctx, target, imported[0])
	if err != nil || restored.ID != record.ID {
		t.Fatalf("restored evidence differs: %+v %v", restored, err)
	}
	if len(bundle.Blobs) != 1 || bundle.Blobs[0].Ref.SHA256 != normalized.SHA256 {
		t.Fatalf("bundle omitted normalized evidence payload: %+v", bundle.Blobs)
	}
	bundle.Blobs[0].Data[0] ^= 0xff
	if bundle.Validate() == nil {
		t.Fatal("tampered bundle payload was accepted")
	}
}

func TestRecordRejectsInvalidSourceAndIdentity(t *testing.T) {
	_, err := NewRecord(Record{
		Kind: KindObservation, Subject: "runtime", Claim: "Observed collision.",
		Source: Source{Kind: SourceRuntime, URI: "https://user:pass@example.org/run", SHA256: testDigest([]byte("run"))},
	})
	if err == nil {
		t.Fatal("source URI with embedded credentials was accepted")
	}
}
