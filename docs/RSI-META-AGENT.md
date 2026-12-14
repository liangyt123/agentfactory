# Recursive LLM-assisted Tier-2 meta-research

This is a bounded multi-generation meta-research workflow built on the
existing AgentFactory decision-provider architecture and StepHarbor DAG.
Each generation receives fresh source calibration evidence and the prior
generations' source-only reports, proposes a revised research method, and
executes a matched source comparison. The independent final transfer suite is
opened only after every generation proposal has been frozen.

## Run

Run inside the WSL2 Ubuntu environment from the repository root. The
command uses POSIX private-directory permissions, so WSL/Linux is the
supported execution environment. Go 1.25+ and Python 3.8+ are sufficient:

```bash
go run . rsi-meta-evolve --output ./outputs/rsi-meta-run-001 --python python3 --decision-provider local --generations 3
```

The default is three generations; the supported range is 1..5. Each generation
makes one decision-provider call. The overall run has a 45-minute default
deadline and can be bounded with `--minutes`.

Use `--decision-provider external` to create one durable external decision
request per generation. A host must submit the matching response envelope for
each request under `decisions/000001-rsi_meta_evolution`,
`decisions/000002-rsi_meta_evolution`, and so on. The protocol binds each
request, response, reviewer label and accepted receipt. A reviewer label is
not cryptographic model identity.

The output directory must be new and is created with private permissions.
The command never writes to the production Skill catalog and never promotes
a method automatically.

## What each generation may change

The model may compose the registered research-method operators:

- `local_mutation`: mutate one researcher coordinate near the incumbent.
- `frontier_expansion`: explore neighbors of the retained beam frontier.
- `adaptive_radius`: expand the mutation radius after measured stagnation.
- `coordinate_crossover`: combine a coordinate from retained frontier members.

It may choose greedy or beam selection, radius 1..8, beam width 1..4, and a
failure-aware objective weight 0..50. Every candidate and incumbent uses the
same fixed 15-probe research budget. Unknown operators, code, shell commands,
budget changes, evaluator changes and promotion requests are rejected. A no-op
is a valid research outcome.

## Recursive feedback and holdout isolation

Generation 1 receives fresh knapsack calibration traces. Generation 2 receives
new calibration traces plus generation 1's source-only set-cover comparison.
Each later generation receives its own fresh calibration traces and the
previous generations' source-only reports, including per-seed paired deltas,
confidence intervals, wins, losses and ties. A generation compares its proposal
with the previous generation's method on the same source task identities,
seeds and budgets. These source reports are the only feedback that later
generations can observe.

After all proposals are frozen, the evaluator runs the baseline and every
generation method on matched set-cover source tasks and separate
maximum-weight-independent-set development and holdout tasks. The final
transfer family, seeds and scores are not placed in any model request and are
never fed back into a later proposal. This prevents the model from tuning
against the final holdout.

The final report includes per-generation source gains, final transfer gains,
paired difference-in-differences against the baseline, bootstrap intervals,
sign-test diagnostics, per-seed traces, task identities, solver-call counts
and the exact request/proposal/source-report digests. `promotion_allowed` is
always false. A positive result requires independent replication.

## Output artifacts

For a three-generation run:

```text
rsi-meta-run-001/
├── request-001.json
├── proposal-001.json
├── history-001.json
├── source-report-001.json
├── request-002.json
├── proposal-002.json
├── history-002.json
├── source-report-002.json
├── request-003.json
├── proposal-003.json
├── history-003.json
├── source-report-003.json
├── history-final.json
├── evaluation.json
├── receipt.json
└── decisions/
    ├── 000001-rsi_meta_evolution/
    ├── 000002-rsi_meta_evolution/
    └── 000003-rsi_meta_evolution/
```

`source-report-NNN.json` is safe to expose to the next generation because it
contains only the source-family comparison. `evaluation.json` contains the
final independent transfer results and must not be used as input to another
generation in the same experiment.

## Limits

This is recursive LLM-assisted refinement over a constrained declarative
method DSL. It is not arbitrary code self-modification, model-weight
evolution, official RSI-Compass conformance, or proof of general RSI. The task
instances are deterministically generated and public. The decision provider
identity is recorded but a reviewer string does not attest the underlying
model.

CI uses a deterministic external-decision test host and no-op proposals. It
verifies the multi-generation execution, source-only feedback boundary,
artifact lineage and final holdout gate; it does not count as a live
model-driven improvement result.
