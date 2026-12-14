# Shared production lifecycle

AgentFactory keeps orchestration and production policy separate:

- StepHarbor owns DAG scheduling, concurrency, cancellation and execution.
- `productioncycle` owns the domain-independent development/repair/holdout
  acceptance loop and its bounded repair budget.
- `productioncycle.Journal` owns single-writer durable stage fences and
  committed JSON results.
- Domain adapters own stage inputs, immutable Artifact references, local
  files, typed validators, independent verifiers and rehydration.

## Generic stage checkpoint contract

Open a private local journal with a stable run identity:

```go
journal, err := productioncycle.OpenJournal(journalDir, runIdentity)
if err != nil {
    return err
}
defer journal.Close()

input := struct {
    Schema string
    Source artifact.Ref
    Tool   string
}{Schema: "video.asr/v1", Source: sourceRef, Tool: "faster-whisper@pinned"}

raw, cached, err := journal.BeginRetryableStage("video.original-asr", input)
if err != nil {
    return err
}
if cached {
    var output artifact.Ref
    if err := json.Unmarshal(raw, &output); err != nil {
        return err
    }
    // Re-read and revalidate the referenced immutable artifact.
} else {
    // Run only a deterministic operation whose repetition is safe.
    // Store large outputs in the Artifact store, not in the journal.
    if err := journal.CompleteStage("video.original-asr", input, outputRef); err != nil {
        return err
    }
}
```

Use `BeginStage` for model, MCP/ACP, network, browser, publication and
other potentially externally visible effects. If a process stops after the
start fence but before a committed result, the stage is ambiguous and fails
closed; the journal does not silently replay it. Use `BeginRetryableStage`
only when the domain adapter has proved that repeating the operation is safe.
The caller must include schema/implementation versions, immutable source and
dependency hashes, and all behavior-affecting configuration in the input.
Every cache hit must still reload and validate its Artifact references and
current domain invariants.

Stage names are bounded path-safe identifiers. Results are JSON and limited
to 2 MiB; store media, binaries and other large artifacts in the configured
Artifact store and checkpoint only their content-addressed references. The
journal is a checkpoint store, not a scheduler, retry engine, quality gate or
substitute for StepHarbor.

The journal is single-writer and intended for a private local filesystem.
A process crash can leave `writer.lock`; never delete it while the original
writer may still be alive. Stale-lock reconciliation remains explicit. A
committed stage result can be reused after a clean close; an incomplete
external effect remains blocked pending reconciliation. Cross-host leases,
object-store transactions and whole-graph recovery are not claimed.

The existing production-cycle `phase-XX` records retain their on-disk format
and now share the same bounded, synchronized journal implementation. This
lets game and video acceptance cycles use one durable lifecycle while domain
adapters remain responsible for artifact rehydration.
