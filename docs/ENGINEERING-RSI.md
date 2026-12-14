# Engineering Recursive Self-Improvement (Engineering RSI)

## Purpose

The current RSI objective is to improve the engineering system itself: AgentFactory,
StepHarbor integration, repository architecture, correctness, reliability,
performance, test quality and the engineering workflow.

The reasoning and code-authoring side is an external LLM agent such as the
ChatGPT/Codex agent operating in the already-authenticated engineering
environment. It does not require a local model, Ollama, a model download, an
LLM API key or a separately configured model endpoint. The agent can inspect
the repository, identify bottlenecks, formulate hypotheses, edit code and
request builds/tests through the available repository and execution tools.

Do not add an API-key-based LLM client to AgentFactory just to make this loop
work. The active external agent session supplies the intelligence; AgentFactory
and StepHarbor supply the engineering workflow, bounded execution, evidence
collection and acceptance contracts. The external agent is the change author,
not the authority that certifies its own change.

The object being improved is the real software repository and its delivery
system. The evidence must come from executable checks and measured behavior,
not from an agent claiming that a change is better.

## The recursive engineering loop

Every improvement cycle follows the same evidence-bound sequence:

1. **Observe** — inspect architecture, defects, test failures, benchmark data,
   CI history, resource use and user-visible failures.
2. **Choose one bottleneck** — state the concrete engineering problem and why
   it matters. Prefer measured bottlenecks over speculative refactors.
3. **Freeze the baseline** — record the base commit, toolchain, dependencies,
   validation commands, benchmark definitions, environment and acceptance
   thresholds before changing code.
4. **Form a falsifiable hypothesis** — name the expected effect and the
   counter-evidence that would reject the change.
5. **Implement** — make one coherent, reviewable change. Keep evaluator,
   acceptance policy and protected test fixtures outside the candidate's
   write boundary.
6. **Verify** — run targeted tests first, then the complete correctness,
   integration, race, static-analysis and security checks required by the
   affected subsystem.
7. **Measure** — compare baseline and candidate under the same environment,
   inputs, seeds, concurrency and resource limits. Repeat noisy benchmarks.
8. **Decide** — accept only when all hard gates pass and the declared primary
   metric improves beyond measurement noise without unacceptable regressions.
   Otherwise reject or revise the change.
9. **Record** — persist the exact source revisions, commands, environment,
   receipts, measurements, decision and rationale.
10. **Recurse** — make the accepted candidate the next baseline, select the
    next bottleneck from accumulated engineering evidence and repeat.

The loop is recursive because each accepted engineering improvement changes
the system that is inspected in the next cycle. A rejected experiment is also
useful evidence and must not be reported as an improvement.

## What is and is not required

- Use the active external LLM coding agent (for example, ChatGPT/Codex); no
  local model, Ollama service, model download, API key or model endpoint is
  needed.
- The LLM agent performs engineering reasoning and authors repository changes.
  It must not certify its own changes or weaken the evaluator.
- The agent invokes builds, tests and benchmarks through the available
  execution environment; GitHub Actions runners and pinned toolchains provide
  reproducible repository-side validation.
- AgentFactory does not pretend it can call an interactive ChatGPT session as
  an unattended HTTP service. Any later unattended agent handoff must use an
  explicitly supported host-agent/tool integration, not an invented API key.
- Docker is optional and may be used only where the target integration
  genuinely requires it; it is not a prerequisite for the core loop.
- StepHarbor remains the scheduler. Do not add a second workflow engine.
- Existing production-cycle, journal, evidence and governance contracts
  should be reused where they fit; do not create a parallel Skill registry.
- A Git merge remains an explicit reviewed promotion boundary. A successful
  experiment does not silently rewrite main or production policy.

## Frozen engineering evidence

Every run must bind at least:

- repository identity, base commit and candidate commit/tree;
- exact changed-file manifest and patch digest;
- Go, Python, Node and other relevant toolchain versions;
- dependency lockfiles and relevant build/runtime image digests;
- operating system, architecture and benchmark hardware class;
- test, lint, race, fuzz and integration suite identities;
- benchmark source, parameters, workload, seeds and warm-up policy;
- exact commands, timeouts, concurrency and resource limits;
- CI workflow/run/job identifiers and artifact digests;
- per-check outcome, benchmark distribution and final decision.

A run with missing, mismatched or unverifiable evidence is **incomplete**, not
a pass. Baseline and candidate measurements must not be compared across
materially different environments without an explicit normalization plan.

## Acceptance policy

Correctness and safety are hard gates, not weighted metrics:

- formatting, static analysis and build checks pass;
- all required unit and integration tests pass;
- race/fuzz/security checks required by the changed subsystem pass;
- public API and compatibility changes are intentional and documented;
- no protected evaluator, acceptance threshold or holdout fixture was weakened;
- candidate behavior has no unacceptable regression against the baseline.

After hard gates pass, compare declared engineering objectives such as:

- throughput and latency distributions (including p50/p95/p99 where relevant);
- CPU, memory, allocations, I/O and storage growth;
- recovery, cancellation, retry and idempotency behavior;
- CI duration and flakiness;
- public API surface, dependency direction and architectural complexity.

Do not collapse these into one opaque score. Declare one primary objective for
each experiment, preserve all secondary measurements, and explain trade-offs.
Performance improvements must exceed observed run-to-run noise and be
reproduced before being treated as durable.

## Repository and evaluator isolation

The candidate may modify production code and add tests. It must not silently
weaken the independent evaluator, remove failing cases, change benchmark
workloads after seeing candidate results, lower acceptance thresholds, or
rewrite its own promotion permissions.

Changes to tests, benchmark definitions, workflow policy or acceptance logic
must be reviewed as a separate control-plane change. Preserve protected
regression cases and keep independent validation suites outside the candidate
patch where practical.

A failed or interrupted run must retain its receipts and consumed budget.
Ambiguous external effects must not be replayed automatically. Rollback means
returning to a known accepted commit or reverting a reviewed change, not
rewriting evidence to make a run appear successful.

## Reuse of current AgentFactory architecture

| Existing component | Engineering RSI role | Boundary |
| --- | --- | --- |
| StepHarbor DAG/workflow | schedules observe, verify, measure and report phases | remains the only scheduler |
| `productioncycle.Run` | bounded candidate → development verification → repair → holdout lifecycle | domain adapter still authenticates artifacts and evidence |
| `productioncycle.Journal` | immutable phase receipts and fail-closed recovery | ambiguous effects are not replayed |
| `productioncycle.ResearchBudget` | bounded run reservations and deadlines | current units are reservations, not actual CPU/GPU metering |
| `productioncycle.ResearchComparison` | matched baseline/candidate observations | does not itself execute CI or authenticate remote receipts |
| `productioncycle.DecideRuntimePairs` | scoped no-regression/promotion decision | must not be expanded into an unreviewed global auto-merge rule |
| GitHub Actions | reproducible build, test, race, integration and benchmark execution | CI evidence must be tied to exact commit and workflow |
| AgentFactory coding workflow | inspect, hypothesize, patch and record the next engineering change | authoring agent is not the acceptance authority |

The existing `rsi-meta-evolve` / `rsi_meta_agent.py` experiment is a separate,
optional algorithmic meta-research prototype. It is not the engineering RSI
runtime, is not required for this objective, and must not be used as evidence
that AgentFactory can improve its own engineering implementation.

## Current implementation status

The first P0 contract now exists in `engineeringcycle/evidence.go`:

- binds base and candidate commits, merge-base, tree digests, patch digest and
  changed-file manifest digest;
- binds CI receipts to the exact revision, check command, workflow and
  environment;
- requires complete baseline and candidate check receipts;
- compares matched per-seed benchmark samples for the same workload and
  environment;
- returns `accepted`, `rejected` or `incomplete` with a digest of the frozen
  run and its evidence;
- never authorizes a Git merge.

Unit tests cover successful matched improvement, candidate CI failure,
unusable baseline, insufficient primary gain, secondary regression, missing
or duplicate evidence, changed workload identity and deterministic evidence
hashing.

This is only the pure evidence/acceptance layer. It does not yet fetch or
authenticate GitHub Actions receipts, run benchmarks, create isolated
worktrees, or orchestrate the complete cycle through StepHarbor. Those are
the remaining P0 integration tasks. The external LLM agent can already drive
repository edits and CI from its authenticated session; the missing work is
to make the engineering workflow and evidence collection repeatable, not to
build or configure another model service.

### Skill hot reload boundary

The Artifact-backed Recipe/Skill catalog now has a long-lived
`skill-runtime` JSONL host:

- polls the catalog head and synchronously refreshes before creating a new plan;
- validates every active Recipe and its ancestry before publishing a snapshot;
- atomically swaps the active immutable snapshot only after full validation;
- pins the exact catalog, Recipe refs, DAG and capability versions into each
  composition plan;
- keeps in-flight runs on their original pinned graph while later plans use
  the newly promoted or rolled-back Skill version;
- retains the last known-good snapshot if a new catalog head is malformed, and
  rejects new planning until the head is repaired;
- exposes status, reload, plan and pure-run operations without an LLM API key.

This makes Artifact-backed Skill/Recipe data and DAG composition hot-updatable
without recompiling AgentFactory. It does not hot-reload Go capability implementations,
the StepHarbor runtime, or host-agent instruction files. Those have separate
deployment boundaries: Go/runtime changes require a rebuilt binary and
controlled restart; `.agents/skills/` changes are loaded by the external host
agent on its next invocation. The JSONL runtime does not authorize effectful
capabilities; those still require the existing explicit resource and approval
path.

The runtime tests cover catalog polling, atomic snapshot replacement,
last-known-good retention, new-plan version selection, and execution of an
older pinned composition after a newer Skill revision is activated.

### Composition runtime performance change

The composition executor now uses the existing StepHarbor DAG scheduler with
a fixed maximum of four concurrent nodes instead of calling the serial
production executor. The bound is deliberately conservative and remains
subject to workload-specific tuning. Parallelism requires every bound
capability to be explicitly both replay-safe and reusable (the existing
deterministic/pure reuse contract). Replay-safe but non-reusable verifiers,
effectful capabilities and any unclassified handler keep the composition
serial; authorizing an external effect does not implicitly authorize parallel
side effects.

The per-run memo table no longer holds one global mutex while a capability
executes. It now uses per-key in-flight entries: identical version/input
requests share one execution, while distinct keys can execute concurrently.
Only explicitly replay-safe and reusable capabilities enter this cache;
verifiers and effectful capabilities remain excluded. Inputs and cached
outputs are copied at the boundary, failures are not retained, and a panic
is converted to a failed capability result so waiters cannot be stranded.

Regression tests cover concurrent same-key coalescing, different-key
concurrency, failure retry, output-copy isolation, actual independent DAG
node overlap, and serial fallback for non-replayable capabilities. The
compiled-binary fixture uses distinct inputs for its two branches so it
exercises the parallel scheduler rather than only the memo cache. CI also
records a CPU-bound four-node DAG microbenchmark at one and four workers.
These measurements are diagnostic until repeated on representative production
workloads: serial dependencies, storage, process startup and external
capabilities can dominate.

### Compiled binary regression gate

CI builds the production AgentFactory executable and runs
`TestEngineeringBinaryComposition` against that executable rather than
against the test process. The test creates one immutable two-Skill
fixture, copies it into isolated per-arm/per-case artifact stores, and
invokes the existing `skill-runtime` plan and run operations. Five
lower-bound cases are verified using an independent linear oracle, including
duplicate values and targets outside the range. Both logical DAG outputs must
match. This is a functional binary regression gate, not a performance
certification.

On engineering RSI branch pushes, CI compares against the pinned
pre-optimization baseline commit
`d76f7c1f01286207f0a1f7414d2221aac232846e`, rather than moving the baseline
forward on every push. This preserves cumulative comparison until a reviewed
promotion deliberately advances the baseline. A controlled campaign can
override it through the workflow-dispatch `baseline_commit` input; both
revisions must support the Skill runtime protocol and have identical
go.mod/go.sum files for this initial comparison path. The same runner and Go
toolchain compile both binaries.

The evidence artifact includes revision IDs, binary SHA256 hashes, toolchain
information, per-case output and process elapsed times. A test failure blocks
CI. Equal outputs are not evidence of an improvement; timings include
process startup and are diagnostic only. The harness currently lives in the
tested checkout and the CI comparison is not a hostile-code sandbox.
A separately frozen evaluator, authenticated receipts, calibrated benchmark
thresholds and wiring to the existing engineering evidence evaluator remain
necessary before using these observations for promotion. No automatic merge
or binary activation occurs.

### First measured concurrency result

On CI run `49207695250`, the four-node CPU-bound DAG microbenchmark reported:

| Execution limit | Time (3 benchmark iterations) | Allocations |
| --- | ---: | ---: |
| 1 worker | 200.973 ms/op | 5,147 allocs/op |
| 4 workers | 100.778 ms/op | 4,997 allocs/op |

This is approximately 1.99x faster for that synthetic workload. It
demonstrates that independent eligible DAG nodes benefit from bounded
parallel scheduling; it is not a claim of 1.99x end-to-end video or game
production throughput.

The same run compiled the pinned baseline and candidate production binaries,
executed five paired lower-bound cases with distinct branch inputs, and
matched every output to the independent oracle. Process-level timings were
dominated by binary startup and did not establish an end-to-end speedup. The
candidate is therefore not auto-promoted: this is a verified functional
change with a promising microbenchmark, pending representative production
workload measurements.

## Implementation sequence

### P0 — make one engineering cycle reproducible

1. Define an immutable engineering-run manifest and evidence report.
2. Bind base/candidate commit and patch digests to the exact CI runs.
3. Collect required check results and benchmark artifacts from GitHub Actions.
4. Compare baseline and candidate with the same pinned workload and environment.
5. Produce an explicit accept/reject/incomplete result with reasons.
6. Retain all receipts and make a failed run non-promotable.

### P1 — make the loop recursive and useful

1. Select the next engineering bottleneck from defects, regressions,
   benchmark profiles and architecture checks.
2. Keep a ranked backlog of falsifiable engineering hypotheses.
3. Re-run the complete evidence cycle for each accepted change.
4. Track cumulative effects across accepted commits, not just the last patch.
5. Detect regressions introduced by interactions between previously accepted
   changes and roll back to a known-good revision when necessary.

### P2 — demonstrate repeatable self-improvement

Run multiple consecutive cycles against real AgentFactory/StepHarbor
engineering problems. At least one cycle should improve correctness or
reliability, and another should improve a measured performance or delivery
metric. Re-run the sequence from a clean checkout and independent CI runs.

Only then claim that the repository has demonstrated a repeatable
engineering self-improvement loop. Do not claim general RSI, autonomous
software engineering or guaranteed compounding gains from a single successful
change.

## First engineering target

Start with an evidence audit of the existing AgentFactory and StepHarbor
engineering path:

- map the production DAG and package dependency boundaries;
- identify flaky, slow or missing validation gates;
- inventory benchmark coverage and reproducibility;
- find places where the system can claim success without complete evidence;
- select the highest-impact verified bottleneck.

Do not start with an arbitrary large refactor. The first patch must be chosen
from the audit and must include a baseline and a measurable acceptance test.
