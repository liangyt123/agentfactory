# RSI protocol implementation status

This development branch adds contracts to the existing productioncycle package;
it does not replace the existing StepHarbor scheduler, Recipe catalog, evidence
store or promotion policy. No existing production path is changed.

## Implementation

- research_comparison.go: paired scores bound to frozen task/seed, initial
  target, evaluator and budget profile. Missing, duplicate or incomplete trials
  are invalid, not zero scores.
- research_protocol.go: immutable researcher manifest digest and method-only
  revision validation, disjoint source/transfer identity checks, multiple
  candidate comparisons and four-arm meta comparison. The latter reports
  (evolved-after - evolved-before) - (control-after - control-before) on a
  common trial set, with a separate monotonicity flag. No automatic winner or
  promotion. It currently requires four distinct versions and therefore does
  not score an unchanged-version branch; record such an outcome separately
  until the no-op branch protocol is defined.
- research_budget.go: private local reservation ledger with a fixed run identity,
  absolute deadline, single cooperating writer and no refunds. It preserves
  used units on clean process reopen, rejects changed specifications, and
  refuses expired or over-budget reservations. This is not OS-level CPU/GPU
  or token metering, tamper resistance, power-loss durability or distributed
  accounting. Dispatch must use the existing journal's effect fences; a
  reservation alone is not an execution receipt. Do not remove a stale lock
  unless the writer and all external effects have been reconciled.
- research_reward.go: read-only decoder for the numeric Harbor reward.json
  mapping, with a caller-frozen metric/range/direction. Rejects invalid,
  duplicate and nonnumeric fields. Official RSI-Compass reports must retain
  native rewards; local normalization is not leaderboard compatibility.
  The adapter does not yet launch Harbor tasks, import reward.txt, authenticate
  receipts, verify task provenance, audit eligibility or enforce sandboxing.

Reference: upstream task contract
https://github.com/hypervolve-ai/rsi-compass/blob/main/docs/task-format.md
and upstream README https://github.com/hypervolve-ai/rsi-compass .
The public contract uses Harbor-native task definitions and separate verifier
rewards; a separate verifier alone does not establish a hidden dataset.

## Actual local tests

Go 1.23.2, isolated standard-library file set, not a full checkout build.
The repository requires Go 1.25.0. Run from productioncycle:

    go test -race -v research*.go
    go vet research*.go
    gofmt -l research*.go

Tests passed on the local source files, including the deterministic CPU-only
algorithm fixture. The fixture freezes two task suites (lower bound and upper
bound), runs three search policies with three probes per arm and three seeds,
selects a policy using source development outcomes only, and verifies fresh
transfer inputs with a linear oracle. Results on this deliberately small
fixture: single-first 72/96, combined-first 96/96, failure-guided 96/96.
The chosen policy is combined-first by a deterministic tie-break. These are
actual algorithm executions, but the search space, bug types, policies and
oracle are hand-authored. This is a contract exercise, not autonomous
research, an independent hidden benchmark, a statistically generalizable
gain, or an RSI result. The Tier 2 test uses synthetic scores solely to check
the comparison math, including negative results.

## Status against the proposed P0/P1 plan

| Stage | Status |
| --- | --- |
| P0.1 audit | first source audit recorded |
| P0.2 matched trial protocol | implemented and locally tested |
| P0.3 researcher snapshot | digest/lineage contract implemented; actual asset resolution and integration remain |
| P0.4 method versioning | method-only revision contract; existing director policies not yet migrated |
| P0.5 persistent budget | local reservation ledger tested; dispatch and metering integration remain |
| P0.6 loop separation | suite identity contract; independent runtime and source-evidence handoff remain |
| P0.7 Tier 0 | CPU-only deterministic test; real agent research not run |
| P0.8 Tier 1 | CPU-only transfer fixture; real independent migration experiment not run |
| P1.1 RSI-Compass adapter | numeric reward decoder only |
| P1.2 method competition | pure comparison plus deterministic policy competition fixture |
| P1.3 Tier 2 | four-arm comparison math and tests only; no controlled meta-evolution execution |

## Remaining execution work

Reuse the existing StepHarbor workflow registry and DAG bindings for campaign
execution. Bind actual ResearcherSnapshot asset references to the external
decision provider and existing director methods, use trusted source-only
evidence, independent verifier and budget reservations at each execution
boundary, and validate source/transfer task identities before dispatch.
Use fresh target workspaces, independent final suites, repeated trials and
uncertainty analysis. Keep method selection on development evidence; no
promotion based on transfer test results alone. For Tier 2 additionally
freeze and compare the evolution methods themselves, their inputs and
independent budgets, and establish actual branch lineage.

No real model credentials, private media or official task assets were used.
No full Go 1.25 build, Docker/Harbor experiment, independent Tier 2 experiment
or CI result is claimed. The branch uses skip-ci commits for the local
contract slice; run the full preflight and a consolidated CI before merging.
