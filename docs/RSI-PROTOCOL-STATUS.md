# RSI protocol implementation status

This development branch adds evaluation and execution contracts to the
existing AgentFactory productioncycle and director systems. It reuses the
existing StepHarbor scheduler, Recipe registry, decision provider and
promotion boundary. It does not replace the production workflow or claim
official RSI-Compass conformance.

## Implemented protocol components

- `research_comparison.go`: paired scores bound to frozen task/seed, target,
  evaluator and budget profile. Missing, duplicate or incomplete trials are
  invalid, not zero scores.
- `research_protocol.go`: immutable researcher manifest digest and
  method-only revision validation, disjoint source/transfer identity checks,
  multiple candidate comparisons and four-arm meta comparison. No automatic
  winner or promotion.
- `research_budget.go`: private local reservation ledger with a fixed run
  identity, absolute deadline, single cooperating writer and no refunds.
  This is reservation accounting, not OS-level CPU/GPU/token metering,
  tamper resistance, power-loss durability or distributed accounting.
- `research_reward.go`: read-only decoder for numeric Harbor `reward.json`
  mappings. It is not a complete Harbor task launcher or verifier adapter.
- `tools/research/rsi_meta_agent.py`: executable algorithm research method
  DSL. It uses registered local mutation, frontier expansion, adaptive
  radius and coordinate crossover operators with fixed probe budgets.
- `rsi_meta_evolution.go`: `rsi-meta-evolve` CLI. Source preparation,
  decision-provider call and independent evaluation are sequential bound
  nodes in the existing StepHarbor DAG. It accepts local or external decision
  providers, binds the exact request/proposal/script/solver/evaluation digests,
  and never promotes automatically.
- `rsi_meta_evolution_integration_test.go`: full StepHarbor execution with a
  deterministic external-decision test host, including acceptance receipt,
  private output directory and no-op proposal handling.

## LLM-assisted Tier-2 experiment contract

The model sees only source calibration evidence from the knapsack family.
It may propose a bounded composition of registered research-method operators.
The proposal is frozen before new set-cover source tasks and maximum-weight
independent-set transfer tasks are executed. Final transfer family, seeds and
scores are not included in the model request. Control and candidate arms use
the same task identities, random seeds and fixed 15-probe research budget.
The report includes matched before/after gains, paired difference-in-
differences, bootstrap intervals, sign-test diagnostics, per-seed traces,
task identities and solver-call counts.

The model cannot provide code, shell commands, change the evaluator, task
split, budget or promotion gate. A no-op is a valid outcome. The decision
receipt records the provider and reviewer label, but does not cryptographically
attest the underlying model identity.

This is a constrained LLM-assisted meta-research experiment, not arbitrary
self-modifying code, model-weight evolution or proof of general RSI.

## Verification

Latest consolidated GitHub Actions run on this branch used Go 1.25.0 and
completed successfully:

- Formatting: PASS
- Python media/research dependencies installed from pinned
  `tools/research/requirements-ci.txt`
- Existing Python research and external backend tests: PASS
- RSI meta-agent tests: PASS, including all registered strategy budgets,
  source-only request redaction and no-op evaluation
- `go vet ./...`: PASS
- `go test -race ./...`: PASS, including the end-to-end StepHarbor external
  decision test
- StepHarbor consumer workflow: PASS

The CI test host submits a deliberate no-op proposal. It verifies the execution
and evidence protocol; it does not count as a live model-driven meta-evolution
result. No local Ollama or other live model was invoked by CI.

## Status against P0/P1

| Stage | Status |
| --- | --- |
| P0.1 audit | first source audit recorded |
| P0.2 matched trial protocol | implemented and tested |
| P0.3 researcher snapshot | digest/lineage contract implemented; full asset resolution remains |
| P0.4 method versioning | method-only revision contract; production director migration remains |
| P0.5 persistent budget | local reservation ledger tested; actual GPU/token metering remains |
| P0.6 loop separation | suite identity and source-only handoff implemented |
| P0.7 Tier 0 | deterministic executable algorithm fixtures |
| P0.8 Tier 1 | deterministic cross-family transfer fixtures; live model run remains |
| P1.1 RSI-Compass adapter | numeric reward decoder only; official Harbor adapter remains |
| P1.2 method competition | deterministic competition fixture and paired comparisons |
| P1.3 Tier 2 | LLM-assisted method proposal and StepHarbor execution path implemented; live model result and independent replication remain |

## Next scientific gate

Run `rsi-meta-evolve` with an explicitly configured local or external model.
Inspect the generated proposal, hypothesis, source evidence and final transfer
report. Repeat with fresh seeds and a second independent transfer suite. A
positive result requires repeatability and must account for calibration and
meta-research costs. Do not promote based on one run.

After that, connect real production ResearcherSnapshot assets and domain
adapters, and compare multiple meta-evolution generations. Official
RSI-Compass claims require its native task definitions, verifier rewards,
isolation and audit protocol; this prototype does not substitute for them.
