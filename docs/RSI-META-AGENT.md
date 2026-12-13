# LLM-assisted Tier-2 meta-research

This adds an executable, bounded meta-research handoff to the existing
AgentFactory decision-provider architecture. The source preparation, model
decision and independent evaluation phases run as sequential bound nodes in
the existing StepHarbor DAG. It does not introduce a new model runtime,
scheduler, or approval mechanism.

## Run

From the repository root, with the Go 1.25 toolchain and Python 3 available:

```powershell
go run . rsi-meta-evolve --output .\outputs\rsi-meta-run-001 --python python --decision-provider local
```

Use `--decision-provider external` to create a durable external decision
request and wait for the response file. The existing decision protocol checks
the exact request digest, response envelope, reviewer label and proposal
schema. An external reviewer label is not cryptographic model identity.

The output directory must be new. The command runs the source-only calibration,
asks the configured decision provider to design a bounded research method,
freezes the proposal, then runs the matched experiment. It never writes to
the production Skill catalog and never promotes a method automatically.

## What the model may change

The model receives knapsack calibration traces and scores only. It may compose
the registered method operators:

- `local_mutation`: mutate one researcher coordinate near the incumbent.
- `frontier_expansion`: explore neighbors of the retained beam frontier.
- `adaptive_radius`: expand the mutation radius after measured stagnation.
- `coordinate_crossover`: combine a coordinate from retained frontier members.

It may choose greedy or beam selection, radius 1..8, beam width 1..4, and a
failure-aware objective weight 0..50. Every branch has the same fixed
15-probe research-method budget. A no-op is accepted as a legitimate result.
Unknown operators, code, shell commands, budget changes, evaluator changes and
promotion requests are rejected.

## Isolation and comparison

The model request contains calibration evidence from the knapsack task family.
It does not contain the final transfer family name, final seeds, or final
transfer results. The evaluation script runs the control and proposed methods
on the same fresh set-cover source instances, then evaluates the resulting
researcher policies on separate maximum-weight-independent-set development
and holdout instances. The holdout is only opened by the evaluator after the
method proposal is frozen.

The report includes matched before/after gains, paired difference-in-differences,
bootstrap intervals, sign-test diagnostics, per-seed traces, source/transfer
identities, solver-call counts and the exact proposal/request digests.
`promotion_allowed` is always false. A positive result requires independent
replication before any promotion decision.

## Limits

This is LLM-assisted meta-research over a constrained declarative method DSL.
It is not arbitrary code self-modification, model-weight evolution, official
RSI-Compass conformance, or proof of general RSI. The task instances are
deterministically generated and public. The decision provider identity is
recorded but a reviewer string does not attest the underlying model.

CI tests the protocol and deterministic solver execution without calling a
model. The real LLM call runs only when the command is invoked with an
explicitly configured local or external decision provider.
