# AgentFactory

P1: StepHarbor-backed tutorial learning and evidence coverage. Outputs are
**unverified candidates**, not a production-ready knowledge base.

## Run

Go 1.25.0 or newer. StepHarbor supplies DAG execution, immutable artifacts,
and structured model calls. No database, GPU or external services are needed
for the offline tests.

### Development setup

From the repository root, with Go and Git installed:

```sh
export GOWORK=off
export CGO_ENABLED=0
go mod download github.com/liangyt123/stepharbor
VERSION=$(go list -mod=readonly -m -f '{{.Version}}' github.com/liangyt123/stepharbor)
go install github.com/liangyt123/stepharbor/cmd/stepharbor@$VERSION
export PATH="$(go env GOPATH)/bin:$PATH"
stepharbor init --json
stepharbor check --skill
stepharbor hooks install
stepharbor check
```

The checked-in Skill matches the pinned dependency. The official consumer CI
and the business race-test CI are committed; do not regenerate or overwrite
existing workflow files. Preserve custom Git hooks and team instructions.

### Evidence inventory

    go test ./...
    go run . -srt 'output(1).srt' -json 'output(1).json' -doc companion.md > inventory.json

Use either the matching subtitle pair or a nonempty Markdown document, or both.
Keep source files and inventory private and outside the repository. Each source
is hashed, each cue has a stable ID and time range, every nonblank document line
has an ID, and literal HTTP(S) URLs on those lines get separate entries.
The JSON transcript is checked at segment level, not word level. The document
inventory is lexical, not a complete Markdown AST; images are not inspected,
and escaped/relative references and figure associations remain future work.

Optional candidate validation:

    go run . -doc companion.md -candidate candidate.json > inventory.json

Candidate JSON contains claims (id, statement, origin, evidence array of
object_id and exact quote) and coverage (object_id, status, reason).
Origins: source, inferred, unknown. Status: extracted, irrelevant, conflict,
unknown. Extracted entries require evidence; other dispositions require reasons.
The check rejects missing/duplicate entries and fabricated quotations.
A matching quote does not prove that a claim is semantically supported.
Unknown/conflict and irrelevant dispositions are not acceptance certificates.
There is no promotion to a certified knowledge base.

### Video source ingestion

The first video-ingestion stage uses local FFmpeg tools; install `ffmpeg` and `ffprobe` and keep the original clip private. Extract a bounded set of timestamped JPEG samples and immutable Evidence records:

    go run . -ingest-video tutorial.mp4 -video-interval-ms 2500 -video-max-frames 120 -artifacts data/artifacts > data/video-ref.json

The command hashes the original file, records container/stream metadata and tool versions, verifies that the source did not change during extraction, and writes frame artifacts plus Evidence IDs to the private artifact store. Audio presence creates an open transcription Unknown. Reaching the frame cap creates an open Unknown for the unsampled tail. The original video is not modified or embedded in Evidence Bundles; the report retains only its logical source URI and SHA-256. Override tool locations with `-ffmpeg` and `-ffprobe` when they are not on `PATH`.

This stage does **not** transcribe speech or interpret the visual content of frames. A sampled frame proves only that a frame was decoded at that timestamp; it does not prove movement or the intervening sequence. Attach the resulting report to a text-learning run with `-video-report`:

    go run . -srt tutorial.srt -json tutorial.json -doc companion.md -learn -max-calls 100 -video-report data/video-ref.json -artifacts data/artifacts > data/learning-ref.json

Replace the illustrative call budget with the bound reported by `-learn-plan`. The video metadata, frame Evidence and pending Unknowns are merged into the learning run's `domain_snapshot`; the text model still receives text sources only. Audio-transcription and unsampled-tail Unknowns are retained in `local_unknowns` during research planning and are not sent to an unrelated external MCP search tool. `-learn-plan` deliberately rejects `-video-report` because it does not inspect visual evidence. See [the video validation plan](docs/VIDEO-VALIDATION.md).

## Framework boundary

StepHarbor is pinned in go.mod to v0.0.0-20261209135039-d03af54007cc
(commit d03af54007cc8809ce0c22abe1924f322ee511e3). The reusable consumer CI
is pinned to the same commit. Development guidance is installed through the
official CLI. The learning workflow uses the registered capability DAG, native memory
storage, artifact and llm plugins. Follow the installed consumer Skill.
Next: persistent learning-run recovery, multimodal visual interpretation and
transcript/frame temporal alignment, independent external source authentication, Recipe-to-request generalization,
project execution and independent experimental validation.

### MCP-connected StepHarbor execution

AgentFactory includes a reusable MCP client for stdio and Streamable HTTP,
plus an optional service that registers explicitly allowlisted tools as typed
StepHarbor capabilities through `workflow.BindDAG` and
`service.RegisterGraph`. Non-read-only tools require explicit approval,
`idempotentHint`, and a non-destructive effect annotation; open-world access
requires a separate approval. Destructive and non-idempotent tools remain
rejected. Use the StepHarbor MCP bridge for interactive workflow discovery,
validation, submission and progress inspection. See the
[full integration guide](docs/MCP-INTEGRATION.md) and
[example service configuration](examples/agentfactory-mcp.config.example.json).
REA can connect as a stdio provider, but its session lifecycle and Evidence
Bundle import/export are the next specialized integration layer.

### Candidate learning

First calculate the request budget without sending data to any provider:

    go run . -doc companion.md -learn-plan

For a small approved document, configure an OpenAI-compatible JSON-object
chat-completions endpoint and model. `AF_ENDPOINT` must be the full endpoint,
not just the API base URL. Set `AF_API_KEY` securely in your shell for remote
services (do not commit it); `AF_MODEL` is the actual configured model ID.
Use `-learn` only if authorized to transmit this tutorial to that endpoint.

    go run . -doc companion.md -learn -max-calls 20 -artifacts data/artifacts

`-learn-plan` reports a deterministic lower bound and a conservative upper bound
for calls without replay, not the final count. Local semantic planning uses
windows of up to 48 original objects / 24 KiB of encoded object data, then one
bounded global topic-catalog call. Both use the configured model. The topic
plan is validated for full, nonoverlapping coverage and valid candidate links;
raw objects are regrouped by topic before the learning DAG starts. Planning
calls count against the same budget. If the budget is insufficient after
planning, extraction does not start. No fallback silently drops material.
Use the reported bounds, not the example budget blindly.
Provider fees and quotas are separate from the invocation limit. The model
is called twice per chunk (extraction and blind review), plus a base call
per primary topic and per deduplicated proposed related-topic pair. Spare
calls within the same global budget are distributed across reconciliation
groups, capped at fifteen calls per group including its root. At most
two DAG nodes run concurrently, with no provider-level correction retries. The
process-local invocation limit also covers repeated handler invocations.
Each proposed topic is partitioned again to respect the analysis input limit.
The immutable `semantic_plan` artifact records original object IDs, candidate
topics and related-topic links. These are proposals, not proven dependencies.
The analysis DAG validates that every original object appears exactly once
and remains unchanged. Both analysis branches receive original objects, not
planner summaries. Planning is currently a synchronous preflight, not a
recoverable DAG stage. Reconciliation nodes depend on all relevant chunk
comparisons and read both candidates and the original evidence. Every prior
claim must have a retained, merged, rejected or unresolved decision. Retained
and merged decisions must reference an existing output claim; all output
quotes and object coverage are checked. Groups over 48 KiB of serialized input are split recursively by original
chunk boundaries when spare call budget permits. Every child receipt is
stored immutably. A parent may consolidate child claims only if all original
objects and reduced claims fit the same limit. Otherwise it remains unresolved
with child and original comparison references intact. No truncated group is
sent to the provider. Every reconciliation must explicitly return a knowledge
gap list, even if empty: missing requirement, missing method, conflict,
missing asset, verification or dependency. Questions and referenced object
IDs are validated; gaps are research questions, not facts. Any child unresolved
state propagates to the parent. Empty gap lists do not prove completeness. This is bounded topic and proposed
related-pair reconciliation, not exhaustive conflict discovery or a single
canonical knowledge base. Invalid or incomplete coverage rejects the affected
analysis. A completed run emits an artifact reference to a `candidate_only`
or `unresolved` report, stored in the private filesystem
artifact directory under its SHA-256 name. Follow `chunk_reviews` to inspect
both candidates and the differences; follow `reconciliations` for adjudication
receipts and explicit unresolved reasons. Exact textual agreement is not proof
of correctness, and paraphrases can be flagged. Failed runs may leave local
artifacts but do not produce a success report. Native memory execution cannot
resume across a process restart. The optional MCP research stage below collects unverified external results;
it does not certify or automatically merge knowledge.
The offline fixture model tests execution, not AI understanding.

### Evidence, Knowledge and Unknown domain snapshot

Each completed learning run now writes a `domain_snapshot` artifact:

- **Evidence** records preserve source hashes, logical source identity, exact
  locations, normalized source objects and limitations.
- **Knowledge** facts reference Evidence IDs and exact quotes. They remain
  `candidate_only` or `unresolved`; promotion requires a separate runtime,
  automated-test, human or differential verification receipt.
- **Unknown** records track research gaps through explicit lifecycle events.
  A gap cannot be resolved by model confidence or an MCP call alone.

The research planner consumes this Unknown ledger, and Recipe compilation
consumes the candidate Knowledge facts and their source links. Video reports
can be attached to a text-learning run with `-video-report`; their metadata and
frame Evidence are included in the same domain snapshot. If subtitles are also
supplied, the audio-transcription gap becomes `partially_resolved`, never
`resolved`, until an independent audio-to-transcript alignment check exists. The portable
Evidence Bundle API exports/imports records and their referenced artifacts
with digest verification:

~~~go
bundle, err := evidence.ExportBundle(ctx, store, recordRefs)
if err != nil { return err }
restoredRefs, err := evidence.ImportBundle(ctx, anotherStore, bundle)
~~~

The bundle includes referenced raw/normalized artifacts and requires parent
Evidence records for derived records, but does not silently embed a large
original video or binary; the source URI and SHA-256 remain in the record. It
does not yet package Knowledge and Unknown ledgers as one cross-store archive.
See [the domain contracts](docs/EVIDENCE-KNOWLEDGE-UNKNOWN.md).

The next architecture acceptance input will be a short edited video supplied
separately. Bounded metadata/frame ingestion and Evidence attachment to a text
learning snapshot are implemented; speech recognition, visual semantic analysis,
transcript/frame temporal alignment and real game-runtime verification are not
yet claimed as implemented. The acceptance procedure is
defined in [the video validation plan](docs/VIDEO-VALIDATION.md).

### Optional gap-driven MCP research

Save the learning command's JSON artifact reference in a private file under
data/ (the directory is ignored by Git). Preview the research plan offline:

    go run . -research-from data/learning-ref.json -artifacts data/artifacts

This traverses the root and child reconciliation receipts and merges exact
duplicate gap questions of the same kind, retaining every referenced original
object and receipt. Unresolved receipts remain in local_review_required even
if they contain no explicit question. Modality-specific gaps such as audio
transcription and unsampled video tails are preserved in `local_unknowns`; they
are not sent to an unrelated external search tool. Running `-research` when
only local Unknowns remain writes a `local_review_required` report without
opening an MCP session; mixed runs are marked `external_unverified_with_local_review`.
The original learning report is never modified.

To execute, configure a trusted, separately permission-restricted MCP server:
AF_MCP_ENDPOINT is the exact HTTPS Streamable HTTP endpoint (HTTP is allowed
only for literal loopback IPs). AF_MCP_TOKEN is a separate bearer credential
(required for non-loopback endpoints); keep it in protected environment
configuration. AF_MCP_TOOL is one explicitly permitted tool name.
AF_MCP_QUERY_PARAMETER defaults to query. The tool must advertise readOnlyHint
and accept the configured string parameter without other required inputs.
The hint is advisory, not an enforceable server permission boundary. Use a
dedicated server/tool that cannot perform writes or arbitrary code execution.

Review the plan before enabling external calls: gap questions are generated
from private tutorial data and can themselves contain sensitive material.
Only the question string is passed as the tool argument, not the inventory
or receipt references. No tool or endpoint is chosen by a model.

    go run . -research-from data/learning-ref.json -research -research-max-calls 10 -artifacts data/artifacts > data/research-ref.json

The explicit call budget is 1..100; selected questions execute as independent
StepHarbor DAG nodes (maximum parallelism 4), separate from the learning DAG
and its model budget. Results are immutable artifacts
marked external_unverified, with failures and the count of unattempted items
recorded separately. Responses are capped at 1 MiB, redirects are disabled,
and no returned commands or links are executed. The report is not a verified
source citation or proof that a gap was resolved. Independent source authentication, incremental resume and Recipe compilation
remain future work. Running the same research command again may
repeat calls. Keep all artifacts private. No real external provider is needed
for the local mock MCP integration test.

### External evidence review

Explicitly authorize model review of the research report, using the same
AF_ENDPOINT, AF_MODEL and AF_API_KEY settings as learning:

    go run . -review-research-from data/research-ref.json -review-max-calls 20 -artifacts data/artifacts > data/review-ref.json

The review reconstructs the original gap plan, validates result identity
and coverage, and pairs each retrieved text result with its original
referenced tutorial objects. It sends these texts to the configured model;
review them for sensitivity before authorizing this command. Two separate
model calls assess support and challenge the evidence without seeing each
other's output. Exact quote membership is checked for both original and
external evidence. Only matching supported answers become candidate_only;
conflict takes precedence. Other results remain unresolved, failed, or
pending. Missing research items remain visible. Each pair needs two
available calls, with a maximum of 200 total invocations and 48 KiB of
serialized input per assessment; oversized or non-text responses remain
unresolved. No automatic external fetch, source authentication, original
claim modification, or certification occurs. Both assessments may use the
same model and the same source, so agreement is not independent evidence.
The review artifact retains links to the research report and both opinions.


### Versioned Recipe compilation

Compile a reusable production Recipe from a completed learning report:

    go run . -compile-recipe-from data/learning-ref.json -artifacts data/artifacts > data/recipe-v1-ref.json

Optionally include the external research review artifact. Only review items
that passed both support and challenge assessments become external candidate
facts; failed, conflicting, pending and unresolved items remain in the gap
ledger:

    go run . -compile-recipe-from data/learning-ref.json -recipe-review-from data/review-ref.json -artifacts data/artifacts > data/recipe-v1-ref.json

A Recipe records the product goal, platform, source-based and inferred
requirements, capability dependencies, workflow steps, a top-level
product-request contract, and explicit typed bindings from request fields or
direct dependency outputs into each node's inputs. Required inputs cannot be
left unbound, reference unknown outputs, or silently receive values of a
different type. It also records acceptance criteria, automated and manual
verification, and provenance links back to immutable learning, research and
reconciliation artifacts. Every generated requirement and step must cite
known candidate fact or gap IDs. Before accepting a Recipe or using it as a version parent,
the compiler reconstructs its facts, gaps and provenance from immutable source
artifacts and rejects detached or injected claims. Inferred engineering steps are labelled as inference and
must state their rationale. The compiler rejects missing or fabricated
provenance, unknown dependencies, cycles, invalid contract types, orphan
capabilities, unregistered plugin claims, and recipes without both automated
and human verification gates.

StepHarbor owns DAG scheduling, dependency ordering, workflow state
transitions, workflow run lifecycle and server/runtime orchestration through
its registered framework capabilities. Concrete server operations still need
capability-level verification. AgentFactory AI owns product interpretation,
software design and code generation. Specialized tools belong behind
explicitly registered plugins. The Recipe model cannot assign orchestration
ownership or claim that a plugin is already registered. The framework
dependency is recorded separately from product-specific capabilities.

Every compiled Recipe is an immutable artifact with schema version,
recipe ID, version number and optional parent reference. To create a new
version, explicitly supply the prior Recipe reference:

    go run . -compile-recipe-from data/learning-v2-ref.json -recipe-previous data/recipe-v1-ref.json -artifacts data/artifacts > data/recipe-v2-ref.json

The previous artifact is not overwritten. Every parent link must resolve to an
immutable Recipe with the same Recipe ID and exactly the preceding version;
the compiler validates the complete chain before accepting a new version.
A consumer can select an earlier artifact as its rollback target. Automated
deployment rollback is not implemented.

Recipe status is candidate_only, validation is structural_only and
execution_status is not_executable. Compilation does not generate or run
application code, certify external sources, register plugins, execute tests,
or prove that the workflow will produce a correct product. A separate
generalization and execution stage must map a new user request to this Recipe,
bind verified capabilities, generate the project and run its acceptance
suite. The compiler currently rejects input ledgers larger than 48 KiB rather
than silently truncating evidence.

### New-request production planning

Use a learned Recipe to plan a different product request. First preview the
inputs and one-call budget without contacting a model:

    go run . -production-from-recipe data/recipe-v1-ref.json -production-request data/new-product-request.md -production-plan -artifacts data/artifacts

After inspecting the request and confirming that sending it to the configured
model is authorized, explicitly generate a candidate plan:

    go run . -production-from-recipe data/recipe-v1-ref.json -production-request data/new-product-request.md -produce -max-calls 1 -artifacts data/artifacts > data/production-plan-ref.json

The planner accounts for every non-empty request line and extracted URL as a
requirement, context or unclear item. Source requirements must quote the new
request exactly. Each requirement is classified as covered by a learned
Recipe requirement, partially covered, or uncovered. Partial and uncovered
requirements must create explicit unresolved knowledge gaps; a missing
capability cannot be invented or silently treated as registered. Workflow
steps have typed inputs, outputs, explicit request/direct-parent bindings,
dependency edges, acceptance criteria and verification targets. StepHarbor
continues to own orchestration and state transitions.

The resulting immutable ProductionPlan is only a structurally validated
candidate. A must requirement without full learned coverage, or one that
depends on an unregistered plugin or human approval, blocks the plan.
Even an unblocked plan remains execution_status not_executable: this stage
does not generate source code, run tools, deploy a server, register plugins,
or prove semantic completeness. Review source coverage, requirement mapping,
knowledge gaps, capability status and acceptance criteria before any later
code-generation stage. The model-call budget is exactly one; the preview
mode makes no model call. Keep request and artifact files private.

## Acceptance

Local tests cover missing idle heading, invalid citation ID/quote and
subtitle timestamp mismatch. A real supplied subtitle pair was checked
locally: 3108 matching segments ending at 5905.000 s. Full companion-document
integration, semantic review, held-out generalization, StepHarbor recovery
and real model evaluation remain pending. No third-party tutorial text is
committed to this repository.


## Game authoring contract and Studio

AgentFactory now defines a reusable, data-first contract for top-down 2D browser games. The contract is product-neutral; the cultivation game is one consumer, not a hardcoded special case.

Open the local authoring workspace:

```sh
python3 -m http.server 8080
# open http://localhost:8080/studio/
```

The Studio supports scene/tilemap painting and structured records for assets, per-asset collision profiles, entities, NPC dialogue graphs, quests, items, equipment, skills, and executable acceptance scenarios. It imports and exports local JSON only; it does not upload project data.

The authoritative Go contract is `GameProject` in `gameproject.go`. `DecodeGameProject` rejects unknown fields and trailing JSON; `ValidateGameProject` checks safe asset paths, dimensions, SHA-256 formatting, explicit collision modes/anchors, map grids and tile references, entity bounds, NPC dialogue links, quest targets/rewards/prerequisites and cycles, equipment/skill references, and acceptance actions/assertions. The browser-side validator provides immediate editing feedback; the Go validator is authoritative.

**Editor provenance:** no editor walkthrough video was supplied. The Studio UI and authoring workflow are an explicit AgentFactory design decision based on the required game output. They are not presented as tutorial-derived facts. Unknown game behavior remains an evidence gap; the editor is a tool to author and validate the chosen implementation, not a substitute for reference evidence.

**Important current boundary:** this is the authoring/data-contract layer. It does not yet generate game source code, import and hash real assets automatically, run the generated game, or perform browser acceptance/repair loops. Those are the next AgentFactory production-execution capabilities. Schema validation alone is not a playable-game acceptance result.

### Candidate game production and acceptance

- [Recipe skill comparison](docs/SKILL-EVALUATION.md)
- [Game candidate generation and export](docs/GAME-GENERATION.md)
- [Independent runtime verification and bounded repair](docs/RUNTIME-VERIFICATION.md)
- [Short-video end-to-end acceptance](docs/VIDEO-VALIDATION.md)

Generation, structural validation, runtime scenario results and final
video fidelity are distinct acceptance scopes.

The shared [production lifecycle](docs/PRODUCTION-CYCLE.md) supports both the browser game adapter and an executable algorithm example.

[Registered production execution](docs/PRODUCTION-EXECUTION.md) binds trusted typed capabilities to a validated production plan.

[Experience-driven skill optimization](docs/SKILL-EXPERIENCE.md) derives scoped development evidence and proposes immutable Recipe revisions.

[Skill catalog and planning promotion](docs/SKILL-CATALOG.md) support durable local search, validated admission and rollback.

[Skill composition](docs/SKILL-COMPOSITION.md) supports registered cross-domain capabilities, semantic discovery, pinned DAG execution and scoped replay-based reuse.

[Video speech and shot timeline](docs/VIDEO-TIMELINE.md) supports offline ASR and source-bound timestamp joins.

[RoughCut](docs/ROUGH-CUT.md) produces source-bound reviewable oral-presentation cut plans and structurally checked video exports.

[HyperFrames local provider](docs/HYPERFRAMES.md) adds experimental source-bound fine-editing and rendering capabilities.

[Local raw-video production](docs/HYPERFRAMES.md#local-raw-video-production) accepts an original oral presentation and runs the typed production graph.

### External research and Resource2Skill

Use [the Resource2Skill integration guide](docs/RESOURCE2SKILL.md) for the pinned
original skill wiki audit/inspection adapter and offline external media research.
No nested agent harness, Docker or separate model API is required for external
research; upstream model-driven distillation is a separate optional capability.


#### Supplying late editorial assets

With the fixed-rule local pull launcher (`tools/video/start-local-pull.sh`), a
run may exit with `status: waiting_for_editorial_assets`. This is neither an
error nor a completed video. Its output directory contains
`editorial-asset-wait.json` (immutable plan/source identities and missing cues)
and `editorial-asset-needs.json` (planned visuals and required sources). No
storyboard or render starts until every required asset is verified.

As approved sources become available, run the same launcher with the same
source, template and CAS; add `-resume-from <absolute initial waiting directory>`
and a fresh `-output`. Submit the cumulative approved material using
`-asset-scene-cues -asset-library <library-ref.json> -asset-reveal-approval <review.json>
-asset-reveal-sha256 <review JSON SHA-256>`, plus the existing pinned continuity
approval flags when applicable. The library and approvals identify immutable
CAS objects; a partial submission remains waiting. A complete submission is
locked once at the original workflow checkpoint. Resume does not need a
resident process, repeated polling, or a second caption/director plan.
