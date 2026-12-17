# Remaining engineering work

## P0 — External agent decision automation

- [x] Add one versioned decision context to new requests across local, file, MCP
  and ACP routes: shared evidence/uncertainty principles, output type shape,
  and explicitly supplied domain contracts. Contracts are sourced from each
  task's validator; no cross-domain numeric rules are inferred.
- [x] Inject safe StepHarbor job identity, attempt, replay count and generation
  through its existing Worker Middleware for bound production DAGs. Opaque
  payloads and business subjects are deliberately excluded.
- [ ] Complete and accept one bounded validator-feedback repair for
  domain-contract failures across local, file, MCP and ACP decisions. The
  implementation is present, but the regression suite is not green yet.
  Repair must use a new request ID and fresh request hash, include the rejected
  typed result and validator feedback, and run only after the original response
  and evidence are fully verified. Transport, identity, decode, timeout,
  replayed-response validation and evidence-integrity failures are not retried;
  a second contract failure is terminal.
- [x] Define required-input metadata in domain specifications and reject
  missing/null required inputs before dispatch. Empty values remain
  domain-validator decisions.
- [x] Support domain-declared required input fields and reject missing/null
  values before dispatch. Empty values remain domain-validator decisions.

- [x] Reuse the existing external decision provider (decision_provider.go), request/response hashes, media manifests and typed validators across file, MCP and ACP routes; do not add a parallel scheduler.
- [ ] Verify the actual Agent Extend/Codex MCP tool contract and host authorization. Evaluate MCP sampling only if negotiated; otherwise use an explicitly configured agent tool through existing StepHarbor MCP integration. No invented endpoint, mandatory nested LLM, or new scheduler.
- [ ] Automatically dispatch pending decisions, transfer authorized media bytes or scoped references, and submit validated responses without manual file copying. Preserve external file mode as fallback.
- [ ] Reuse StepHarbor execution and existing stage checkpoints/journal for durable pause/resume; prevent replay of ambiguous external effects. Test cancellation, timeouts, duplicate/stale responses, crash recovery and bounded parallelism.
- [ ] Route audio review to a genuinely audio-capable reviewer. Unsupported modality must remain uncertain and block release; never infer listening from frames or ASR alone.
- [ ] Acceptance: start video-produce once with a real authorized agent and media; complete all decisions and resume through final acceptance without operator intervention. Record actual evidence; mock tests alone do not certify production.


### Current integration checkpoint (2026-12-14)

- ACP SDK v0.13.5 is integrated into the existing decision bridge. Branch head
  `8654c7283aa0b1f68d083d9b4000d03063f0933d` passed consolidated CI:
  production binary composition, `go vet ./...`, and `go test -race ./...`;
  the StepHarbor consumer quality workflow also passed.
- This verifies the SDK adapter and synthetic stdio fixtures only. It does
  not attach to the current Codex/Agent Extend session. ACP launches an
  explicitly configured executable; MCP invokes explicitly configured tools.
- Agent Extend host takeover remains P0: first obtain its actual MCP tool
  schema, media-transfer contract and authorization semantics. Then add the
  narrowest host-facing dispatcher and validated response handoff. Do not
  invent a tool name or endpoint, and keep file exchange as fallback.
- Real model identity, actual audio listening, unattended production and
  durable whole-job recovery remain unverified. See
  [external decisions](EXTERNAL-DECISIONS.md) for the current transport contract.

## P1 — Production performance

- [ ] Investigate observed ~100 ms small-DAG scheduling floor in pinned StepHarbor; profile before changing the framework. Test cancellation/panic in composition memoization and confirm handler concurrency safety.
- [ ] Measure real video workloads and paired end-to-end performance; synthetic parallel speedup is not production evidence.

## P1 — Harness examples and engineering portfolio

- [ ] Use OpenHands Software Agent SDK as an architecture/example reference and implement the corresponding boundaries through the existing Go and StepHarbor contracts; keep StepHarbor as the sole workflow scheduler.
- [ ] Add runnable examples for middleware-backed decisions, typed plugins/MCP, Skill evaluation/promotion/rollback, and an honestly measured long-running task.
- [ ] Build a public case index from real run records, artifacts, tests and CI receipts; map each case to agent-runtime, extension, reliability, evaluation and multimodal delivery skills.
- [ ] Keep pending host authorization, process-resume and media-review gaps visible. Do not present fixtures or incomplete runs as production acceptance.

See [Harness architecture and portfolio route](AGENT-HARNESS-PORTFOLIO.zh-CN.md).

## Delivery

Batch changes, format and run local tests first, then consolidated CI. Existing engineering branch code passed CI at 2b42fbd4f8dec7760b64b49c6e903244c8f5a7ae; this is not certification of the unfinished items above. Do not claim Agent Extend integration or audio acceptance until verified.

## Local evidence (2026-12-14)

- See [external decisions](EXTERNAL-DECISIONS.md) for optional stdio dispatch.
  The SDK fixture exercises the local transport only. Cross-process recovery,
  authorized agent review, actual audio inspection and unattended release remain open.
- Go 1.27.4 linux/amd64, Ryzen 7 5800H, CGO disabled, StepHarbor d03af54007cc.
  Four independent zero-work handlers in BenchmarkCompositionFloor took
  102.25 ms/op with one worker and 101.75 ms/op with four (5 iterations each).
  The block profile attributed 1.21 s cumulative to GraphHandle.Await across
  calibration and measured runs. The pinned Await checks the initial snapshot
  and polls every 100 ms while incomplete. This accounts for the observed
  completion latency without establishing 100 ms of handler work. No upstream
  change. Repeat with go test -run '^$' -bench '^BenchmarkCompositionFloor$'
  -benchtime=5x -blockprofile=/tmp/composition.block . and inspect with pprof.
  These synthetic measurements do not establish video throughput.
- Local preflight passed with Python 3.12 and FFmpeg on PATH (263 Go paths,
  go test ./..., go build ./...). The default Python 3.8 lacks int.bit_count
  for RSI. Tests cover memo waiter cancellation and retry after handler panic.
  No remote CI receipt or promotion authorization was produced.

### StepHarbor completion latency follow-up

The in-memory bound production DAG uses Submit, coalesced ObservePersistence
hints, Snapshot and terminal Await. The 100 ms fallback covers missing hints.
Worker Observe runs before persistence, so using that callback alone could
miss completion. Faster fixed polling would add reads during long handlers.
The framework remains pinned and owns all scheduling and result loading.

Local comparison used the same benchmarks in pre-change and updated test
binaries in baseline / updated / updated / baseline order, five operations per
case per run. Ranges show the two run means in milliseconds per operation.

| Four nodes | Workers | Baseline | Updated |
| --- | ---: | ---: | ---: |
| Empty | 1 | 101.36–101.57 | 2.46–2.72 |
| Empty | 4 | 101.60–102.09 | 1.99–2.44 |
| CPU | 1 | 201.64–261.71 | 169.23–190.06 |
| CPU | 4 | 101.32–101.90 | 52.60–52.83 |

Extra snapshots cost about 26–33 kB/op on empty graphs. Tests cover early
hints, absent notifications, snapshot errors and cancellation. This local
screen shared the machine with preflight and does not measure real video
throughput or constitute an authenticated engineering promotion receipt.

### Shared in-memory DAG completion

The same optimization now lives in internal/dagwait for single-graph apps.
Local wall times below include fixture work and are rounded by go test -v.
Each test ran three times before and after the change. All assertions passed.

| Test | Before (ms) | After (ms) |
| --- | ---: | ---: |
| TestLearningGraph | 190–200 | 130–170 |
| TestExecuteResearchUsesBoundedStepHarborDAG | 210 | 120–130 |
| TestAlgorithmUsesSharedProductionLifecycle | 120 | 40–50 |

The algorithm fixture checked repair, holdout, and immutable candidate history.
The service shares an app across runs and has no per-run hint routing here.
Decision batches have separate cancellation, ordering and external effect
constraints. Neither was changed. Large graphs may pay for additional snapshots.
No game, video or live external reviewer timing is inferred from these tests.

## ACP decision bridge checkpoint (2026-12-14)

- [x] Replace handwritten ACP transport with pinned SDK and wire optional ACP
  and hybrid MCP/ACP configuration into the existing external decision bridge.
- [x] Stage bounded JPEG/WAV evidence by hash, negotiate modality, deny client
  permissions, preserve typed response validation and ambiguous dispatch guard.
- [ ] Run actual SDK compile and stdio fixture tests, full repository preflight
  and consolidated CI. Verify chosen harness/model config and real media access.
- [ ] Validate authentic audio/video review and unattended end-to-end release.
- [ ] Implement and validate durable cross-process recovery.

Local checkpoint: Go 1.23.2 gofmt applied to all changed Go files;
`GO111MODULE=off go test -race media.go media_test.go` passed in the isolated
acpreview directory. Actual SDK test attempt failed before compilation because
the dependency was not cached and the local environment could not resolve the
Go module proxy. Repository Go version is unchanged. The v0.13.5 pin uses
published checksum entries; independent module download verification remains
pending. Tests for SDK stdio streaming, cancellation, unsupported modalities,
media hash/path safety, routing and the provider handoff are added but have not
run against the SDK. No actual model, video production or release is certified.

### Decision recovery checkpoint

- [x] Explicit prior-run decision replay for automatic external providers:
  exact request and evidence match, current typed validation, provenance,
  single-use replay, fail closed on an ambiguous matching response.
- [ ] Whole-job durable StepHarbor resume, stage-output checkpoint reuse,
  cross-process exclusivity and reconciliation remain open.

Local isolated harness: Go 1.23.2, gofmt clean on three changed Go files;
go test -race -count=1 -v passed the replay provider's ten cases and two
additional tests. The harness used the changed provider, journal and
media code, a copied dispatch function with a simulated reviewer, and
minimal stubs for unavailable StepHarbor dependencies. It does not prove
SDK, full module or video runtime compatibility. The Go module proxy
could not resolve; no full repository test/build or CI was run here.

### Automatic video-stage recovery checkpoint

- [x] Add -resume-from to automatic external video production; select the
  accepted roughcut or original ASR plan, verify source identity, and
  restore exact external decisions through the existing validators.
- [x] Persist measured, visual, motion and complete template-profile artifacts
  at stage boundaries; validate source identity, template hash and typed study
  evidence before reuse.
- [ ] Validate the integrated CLI with real media, persist render checkpoints,
  cover multi-generation journal ancestry and resume partially completed
  phases. No whole-graph persistent resume claim.

Earlier isolated tests covered video_resume identity and invalid-file checks.
For the current change, gofmt, `git diff --check` and full `go build ./...`
pass. The full repository test suite and live media recovery/acceptance remain
unverified; no full production recovery run has been performed here.

## Generic production checkpoint foundation

- [x] Generalize the existing productioncycle journal with bounded named-stage
  checkpoints, immutable input digests, typed JSON result retrieval, exclusive
  start/commit fences, single-writer synchronization and explicit replay-safe
  retry for deterministic operations.
- [x] Keep the existing StepHarbor production-cycle phase journal format
  compatible while routing it through the shared checkpoint implementation.
- [ ] Migrate video ASR, template study, render and other reusable stage
  adapters to the generic journal; rehydrate any run-directory media before
  reusing cached receipts.
- [ ] Add generic domain-adapter rehydration hooks for cached acceptance
  phases, then exercise the same contract in video and game production.
- [ ] Validate real crash recovery, stale-lock reconciliation, complete
  artifact-store identity and end-to-end independent acceptance.

Validation: Go 1.23.2 isolated standard-library journal harness passed
`go test -race -count=1` (6 tests including legacy phase recovery,
generic stage round-trip, input binding, ambiguous-effect fencing,
explicit replay-safe retry, path/size/corruption rejection and closed/nil
journal behavior). Changed source files were gofmt-clean. This is not a full
repository build or a real production run.

### Template candidate production attempt

On 2026-12-14 the producer reused source-bound roughcut and LLM caption
resolution evidence, including 27 uncertain cues, with audio caption review
explicitly skipped. The first attempt used the wrong roughcut root and was
rejected. Later attempts reused the correct private root and recovered
previous template evidence. No final candidate MP4 was produced.

The highest-priority failure was scene-plan geometry. An initial Luna result
contained an 8-pixel-high layer against the 20-pixel minimum. After adding the
actual geometry contract to the prompt, the first batch passed but the next
failed for 18-pixel-high layers. A separate response was malformed JSON. Two
rounds failed on geometry despite the clarified prompt, so stop repeating this
mechanism. JSON-only correction and permanent failure handling are implemented
and fixture-tested, not proven on a complete production. Preserve the failed
requests, responses and manifests under the private run directories. The next
research decision should compare a typed constrained layout selection compiled
from trusted primitives, structured-output enforcement if offered by the
negotiated ACP provider, and feedback-driven planning within the existing
production lifecycle. Compare actual short rendered samples and account for
semantic and visual ceilings before full production.


### Engineering repair contract status (2026-12-14)

- The repository-wide repair and validation rules are defined in
  [ENGINEERING-REPAIR-CONTRACT.md](ENGINEERING-REPAIR-CONTRACT.md) and are
  mandatory through `AGENTS.md`.
- The bounded decision-repair implementation is verified by the full CI
  run at `a1a41621c758d4330f60141047f8d85d20278c05`: formatting, production
  binary composition, `go vet ./...`, and `go test -race ./...` passed.
  StepHarbor consumer quality and autonomous video binary checks also passed.
- The CI failure was a test-only assertion defect: it compared serialized JSON
  bytes even though the previous typed result was re-marshaled with normalized
  whitespace. The assertion now decodes JSON and compares the semantic status.
  No production behavior was changed to satisfy a formatting assumption.
- This verifies the bounded repair code path and synthetic provider fixtures;
  it does not certify a live external agent, media review, or unattended
  production acceptance.

### Template-conditioned production recovery (2026-12-14)

Run r20 reused the previously validated roughcut evidence and remeasured the
reference template. It stopped at the first template visual request: the
command used external file handoff without `-decision-mcp`, so no automatic
agent was dispatched and no `response.json` arrived before the ten-minute
decision deadline. The template profile was not committed and no candidate
video was produced. The local Luna subagent quota error was separate from
this production process. The next run needs either the reviewed automatic
bridge or an active host that consumes each request and returns its
request-hash-bound response.

Run r23 used the automatic ACP bridge. Luna returned and passed the template
visual study. The next motion-study request stopped because ACP cannot accept
`video/mp4`; this is a media transport limitation, not a Luna quality result.
An older file-handoff run has a completed motion-study response, but it was
replayed in later runs and does not prove ACP video review works. The template
profile was not complete in r23, so no candidate was produced.

The motion study was added after the earlier JPEG-only template visual study
to cover motion, soundtrack and continuity. It now selects a bridge-aware
format: continuous MP4 only when video support is explicitly enabled;
otherwise it sends ordered JPEG frame sheets and matching WAV. The fallback
keeps sampled visual evidence distinct from unobserved motion between frames.
No live Luna audio/frame-sheet decision or production run has validated this
fallback yet.

`-resume-from` now checkpoints template measurements, visual study, motion
study, and completed profile as immutable artifacts with stage markers bound
to the template SHA-256. It validates the original source/language identity,
template hash, artifact digest and completed substage results, then continues
at the first incomplete template stage. Use the same `-artifacts` store and
the same `-template` file when resuming. Existing r20–r23 runs predate these
markers; their template work cannot be recovered from `-resume-from` alone.
The decision journal can replay an exact completed decision, while a request
with an ambiguous dispatch and no response remains blocked from redispatch.

The CLI also emits named video stages and per-node durations. External
decision waits report route, request identity, wait limit and a 15-second
heartbeat; they do not log prompt or media content. Formatting, diff checks
and `go build ./...` pass. No new production or semantic acceptance is
claimed.
