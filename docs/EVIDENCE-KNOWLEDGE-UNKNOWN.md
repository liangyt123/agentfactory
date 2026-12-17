# Evidence, Knowledge and Unknown contracts

AgentFactory now has three separate domain contracts. They are application
packages; StepHarbor remains the execution engine and owns no game or research
semantics.

## Evidence

Package: `evidence`

An Evidence record is immutable and content-addressed. Its stable ID is derived
from the schema version, evidence kind, subject, claim, source identity,
location, artifact references, parent evidence IDs, coverage and limitations.
The creation timestamp is retained but does not change the identity.

Evidence kinds distinguish:

- `source_excerpt`: a literal source fragment such as a subtitle cue or
  document line;
- `observation`: a directly observed frame or runtime behavior;
- `derivation`: a reproducible result derived from named inputs;
- `inference`: a hypothesis or model-derived interpretation;
- `unknown`: an explicitly unresolved observation or question.

A source identity carries its kind, logical URI, SHA-256, optional version and
location. Video locations can carry millisecond ranges; documents can carry
line/page locations; code can carry a symbol or locator. A source excerpt is
not proof that the described behavior is true in a running application.

`Save` and `Load` use StepHarbor's immutable artifact store. `ExportBundle`
copies the records and their referenced raw/normalized artifacts into a bounded
portable bundle. `ImportBundle` verifies every attachment's size and digest
before saving records in another artifact store. When exporting a derived
record, include its parent Evidence records in the export set; bundles reject
missing parent records. The original source itself is represented by URI and
SHA-256; large private media is not silently embedded. A bundle therefore
preserves the selected Evidence lineage and its included artifacts, not an
unprovided original video or binary. It does not yet package the Knowledge and
Unknown ledgers as one cross-store domain archive.

## Knowledge

Package: `knowledge`

A Fact is a versioned statement linked to one or more Evidence IDs and exact
quotes. It can also retain preserved tuning details, source receipts and
limitations.

The initial statuses are:

- `candidate_only`: structurally valid and evidence-linked, not certified;
- `unresolved`: insufficient or disputed support;
- `experimentally_verified`: promoted by a separate verifier with a durable
  receipt and evidence references;
- `conflicted` / `rejected`: explicit negative outcomes.

`Promote` creates a new fact revision; it does not mutate the candidate. A
model-only assessment cannot promote a fact. The verification authority must
be runtime, automated test, human review or differential test, and the receipt
must identify its scope and supporting Evidence IDs. This is a gate, not a
claim that the verifier itself is infallible.

## Unknown

Package: `unknown`

Unknowns are durable research gaps, not strings in a prompt. Their identity is
scoped to the source inventory hash as well as the question, so identical
questions from different clips/projects do not collide. Their lifecycle is:

`open -> researching -> partially_resolved -> resolved`

They can also become `blocked`, with explicit transitions back to open or
researching. A resolved gap is terminal; a changed question becomes a new gap.
Every transition records its reason, time and linked evidence. A resolved gap
requires a resolution summary, evidence IDs, a method and a verifier. An
experimental resolution additionally requires a durable verification receipt;
a model cannot act as the independent verifier.

## Existing learning integration

The tutorial-learning DAG now writes a `domain_snapshot` artifact containing:

- one Evidence record per immutable source inventory object;
- Knowledge facts derived from reconciliation claims, linked to those Evidence
  IDs and the original reconciliation receipts. Model-inferred claims also
  create explicit `inference` Evidence records linked to their source parents;
- Unknown records derived from explicit reconciliation gaps, unresolved
  coverage and unresolved receipts.

The gap-driven research planner reads the Unknown ledger when a domain snapshot
is present. Recipe compilation reads candidate Knowledge facts and the Unknown
ledger; the previous receipt traversal remains a fallback for older learning
reports without a domain snapshot.

The `videoingest` package now hashes local video sources, records ffprobe
metadata and tool versions, extracts bounded periodic JPEG samples, and saves
metadata/frame Evidence records with exact sample timestamps. Audio streams and
an unsampled tail caused by the frame cap create explicit open Unknowns. The
original video is not copied into the portable Evidence Bundle. Supplying the
video report with `-video-report` during `-learn` validates and attaches the
metadata/frame records and pending Unknowns to the same domain snapshot as the
text-derived Knowledge. The report reference is retained in `SourceArtifacts`
and `VideoReports`.

This is evidence integration, not semantic video understanding: it does not
transcribe audio, interpret image content, prove motion between samples, or
align transcript cues with frames. The learning model still receives only the
subtitle/document text inventory; it does not receive image bytes. If a
subtitle/word-level transcript pair is supplied, the audio-transcription gap
becomes partially resolved with exact cue Evidence links, but remains open to
independent audio-alignment verification. Audio and unsampled-tail Unknowns are
preserved in `local_unknowns` for local review rather than sent to an unrelated
MCP search tool. Visual semantic analysis, temporal alignment and
real game-runtime verification remain future capabilities.

## Security and trust

Source text, model output and MCP responses are untrusted data. A tool
annotation or successful MCP call does not authenticate a source or prove a
claim. Do not execute returned commands, URLs or code. Keep raw sources and
artifact stores private. Never silently replace a missing modality with model
inference. Unknown is not pass.
