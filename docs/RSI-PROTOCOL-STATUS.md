# Optional research-method RSI protocol status

This document describes the standalone algorithmic meta-research CLI. It
does not replace the video production or SkillOpt workflow and does not
claim official RSI-Compass conformance.

## Implemented protocol components

- `tools/research/rsi_meta_agent.py`: bounded research-method DSL with local
  mutation, frontier expansion, adaptive radius and coordinate crossover.
  Each generation receives fresh knapsack calibration evidence and prior
  source-only set-cover reports, including per-seed paired deltas and
  uncertainty diagnostics. It cannot access final transfer results.
- `rsi_meta_evolution.go`: `rsi-meta-evolve` CLI. One to five generations
  (default three) execute as sequential bound nodes in the existing StepHarbor
  DAG: prepare, decide, matched source evaluation, repeated per generation,
  then one final independent transfer evaluation. Local and external decision
  providers are supported. Each generation binds its request, proposal,
  reviewer acceptance, source report and history digests. Output directories
  remain private and production promotion is disabled.
- `rsi_meta_evolution_integration_test.go`: full two-generation StepHarbor
  execution with a deterministic external-decision test host, including
  per-generation acceptance receipts, source-only history handoff, final
  transfer isolation and no-op proposals.

## Recursive Tier-2 experiment contract

Generation 1 receives source calibration evidence only. Each subsequent
generation receives fresh calibration evidence plus the prior generations'
source-only reports, including per-seed deltas, confidence intervals and
win/loss/tie counts. It proposes a bounded research-method change and compares
it with the previous generation's method on the same fresh source task
identities, seeds and fixed 15-probe budgets.

After all proposals are frozen, the evaluator runs the baseline and every
generation method on matched set-cover source tasks and separate
maximum-weight-independent-set development and holdout tasks. Final transfer
family, seeds and scores are not placed in any model request and are never
fed back to a later proposal. The final report includes source and transfer
results, paired difference-in-differences, bootstrap intervals, sign-test
diagnostics, per-seed traces, task identities, solver-call counts and frozen
artifact digests.

The model cannot provide code or shell commands, change the evaluator, task
split, budget or promotion gate. A no-op is valid. The reviewer label is not
cryptographic attestation of the underlying model identity. This is recursive
LLM-assisted refinement over a constrained declarative DSL, not arbitrary
self-modifying code, model-weight evolution or proof of general RSI.

## Verification

The latest consolidated GitHub Actions run on the current branch completed
successfully with Go 1.25.0:

- Formatting: PASS
- Pinned Python research dependencies: PASS
- Existing Python research and external backend tests: PASS
- RSI meta-agent tests: PASS, including two recursive source-only generations,
  per-seed feedback, final holdout isolation and tamper rejection
- `go vet ./...`: PASS
- `go test -race ./...`: PASS, including the two-generation StepHarbor
  external-decision integration test
- StepHarbor consumer workflow: PASS

The CI host submits deterministic no-op proposals. CI verifies the execution
and evidence protocol; it does not count as a live model-driven improvement
result. No local Ollama or other live model was invoked by CI.

## Next scientific gate

Run the default three-generation workflow with an explicitly configured local
or external model. Inspect every proposal and hypothesis, verify that later
generations respond to prior source-only per-seed evidence, and review the
final independent transfer report only after all proposals are frozen. Repeat
with fresh source and transfer seeds and a second independent task suite.
Account for calibration and meta-research costs. Do not promote based on one
run.

Official RSI-Compass claims require its native task definitions, verifier
rewards, isolation and audit protocol; this experiment does not substitute
for them.
