# Earlier research-method RSI integration audit

This document records an earlier research-method RSI audit, not the current
engineering RSI implementation. The current objective is repository-level
engineering improvement and is defined in [ENGINEERING-RSI.md](ENGINEERING-RSI.md).
It does not require a local model or a mandatory model runtime.

Scope of this historical audit: development branch at
270f9f5252dc5c1e1d27cf6c56bcb104ead8363c, not main and not a reproduced RSI experiment.

| Existing component | Reuse | Current limitation |
| --- | --- | --- |
| evidence/ and knowledge/ | immutable evidence and candidate facts | not an attested researcher snapshot |
| skill_experience.go | development-only experience and Recipe parent lineage | optimizer changes Recipe, not research methods generally |
| skill_evaluate.go | paired held-out planning coverage | not actual research outcome or runtime quality |
| productioncycle/cycle.go and journal.go | bounded repair, final holdout, StepHarbor orchestration and committed phase resume | repair-call counter is not a persistent global token/time/compute ledger |
| productioncycle/governance.go | existing scoped no-regression promotion/rollback | keep trusted; not mutable research policy |
| director_evolution_decision.go | typed external experiment proposals and source-bound replay | domain-specific decision contract |
| director_search_strategy.go, director_quality_evolution.go, director_route_evolve.go | experiment selection, screening and search policies | mostly video-specific, currently code-defined |
| director_research_experiments.go | independent experiment branches on StepHarbor | adapter-specific probes |
| tools/research/experiment_protocol.py | fit/holdout comparison and transfer gates | observations must come from trusted tools |
| director_skill.go, director_skill_monitor.go | technical skill qualification and rollback | scoped technical fixtures, not general researcher promotion |
| Resource2Skill and REA integration | resource-based learning and external agent research | neither supplies an end-to-end RSI evaluation engine |

## Boundary

Reuse Recipe, evidence artifacts, productioncycle and StepHarbor; do not add a scheduler, parallel skill registry or mandatory nested model runtime. Keep independent evaluator identity, test data, resource caps and promotion policy outside the candidate's write boundary. A candidate may change how it selects hypotheses, experiments and evidence within that boundary.

For a research-method comparison, a trusted campaign must freeze both researcher revisions and the expected task/seed set, initial target, evaluator and budget profile before executing either arm. Neither arm may inherit the other's target changes; the optimizer only receives source-task development evidence. A separate transfer suite must not feed optimizer or selection. Multiple independent repeats and uncertainty analysis are required before a positive result is treated as generalization.

## First implementation

productioncycle/research_comparison.go implements a small pure comparison contract, not another lifecycle. CompareResearchTrials checks complete matched observations against a frozen spec and returns signed normalized score totals. Both arms omitting the same trial is rejected; incomplete, duplicate, mismatched or failed receipts are not converted to zero scores. Input scores are evaluator-defined integers in [0,1000000], higher is better. Equal weighting is a provisional choice for this contract, not RSI-Compass scoring compatibility. It does not authenticate digests, enforce isolation, measure actual budgets, distinguish source vs transfer suites, infer significance, or promote a researcher. The trusted caller must supply those properties.

## Next integration gates

1. Freeze a researcher manifest binding existing Recipe, model/decision provider, workflow, tool/runtime versions and research policy, with immutable lineage. Do not duplicate the Recipe registry.
2. Extract the existing domain-specific search decisions into a versioned method contract, retaining trusted acceptance and regression gates separately.
3. Bind a shared persistent deadline and resource ledger to execution/resume; do not reset budget on failure.
4. Run a real Tier 0 experiment and a Tier 1 source-to-transfer experiment using the same existing lifecycle and fresh target workspaces, then compare authenticated receipts against the frozen spec. Keep failed trials visible; no promotion until independent repeatability and regression checks.
5. Only after these gates, add RSI-Compass task adapters and Tier 2 controlled meta-evolution experiments.

Initial pilot recommendation: software/algorithm research with an independent oracle and unseen task family, rather than relying solely on video proxy metrics. The existing algorithm-cycle example is a deterministic lifecycle test and must not be relabeled as autonomous RSI evidence.
