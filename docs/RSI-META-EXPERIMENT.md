# CPU meta-evolution experiments — actual runs, not an RSI pass

Run date: 2026-12-14. Python 3.13.5, standard library, CPU, no LLM, no Docker.
This is an executable algorithmic experiment on the RSI development branch.
It is not the official RSI-Compass benchmark, does not exercise StepHarbor
campaign integration, and does not establish autonomous LLM-driven RSI.

## Research and meta-research

Three actual combinatorial optimization families use executable greedy solvers
with independently implemented exact oracles:

- 0/1 knapsack (dynamic programming oracle): meta calibration.
- Weighted set cover (subset-union dynamic programming oracle): new source
  tasks for evolving the researcher.
- Maximum-weight independent set (exhaustive oracle): final transfer tasks.

A researcher R is a set of three solver parameters drawn from 0..8. In each
research run it tries these parameters on development instances and selects the
best before evaluating fresh holdout instances. The parameter interpolates
between raw benefit and cost/degree-adjusted benefit.

An evolver E searches for better researchers through measured mutations of
the three-parameter policy, not by replacing the solver or evaluator. The
meta-optimization changes the evolver's mutation radius based on calibration
evidence. A broader mutation radius is not automatically considered better.
The radius candidates 1, 2, 4, 8 compete on knapsack calibration only. The
control radius is 1. Freeze the selected radius and parent before generating
final transfer tasks. The optimizer never consumes final transfer scores.

The runner binds code/protocol/evidence digests and records every proposal,
development measurement, selection, seed, dataset digest and final score.
The digest checks are local reproducibility controls, not cryptographic
attestation or a physical isolation boundary. Generated datasets are public
and deterministic. All search operators and solver families are authored;
the algorithm learns a meta-parameter, not arbitrary new code or skills.

## Pilot 1 (12 matched seeds)

Use rsi_meta_experiment.py. Selected radius 8 (calibration mean oracle ratio
0.9910109248984779 versus control 0.9871748815927829).

| Arm | Before | After | Gain, percentage points |
| --- | ---: | ---: | ---: |
| Control, R0 | 95.2079% | 95.0591% | -0.1488 |
| Evolved, same R0 | 95.2079% | 96.0592% | +0.8512 |

Matched difference +1.0001 percentage points, 3 positive seeds, 0 negative,
9 ties. The single-seed selected R1 was unchanged from R0, so the sequential
arm was a duplicate condition, not independent evidence or a valid distinct
parent Tier-2 result. Do not discard the no-change outcome.

Pilot protocol digest e559acb5853985dbcdc4653618384a659da26d5ce36024dbf7b68a5c6e6133b3.
7296 greedy solver calls in calibration; 2208 per branch in evaluation
(including the duplicate sequential arm). Exact oracle computations are
not included in these counts.

## Follow-up (32 new matched seeds; four branches)

Use rsi_meta_confirm.py. This follow-up was designed after the pilot; it is
not a previously independent benchmark. The protocol was frozen before its
final evaluation, with calibration seeds 100..111 and final seeds 200..231.

An initial setup failed on a Path attribute typo before producing data.
After fixing it, the initial follow-up calibration hit a depleted incumbent
neighborhood. No final transfer results were produced in either failed
attempt. The final protocol applies the same visited-frontier fallback to
both control and evolved methods. It also selects a parent from calibration
candidates by aggregate development score, retaining the baseline on ties.

Calibration selected E1 radius 8 (99.0647% vs E0 98.9913%) and a distinct
researcher R1 = [0,4,5] (R0 = [0,2,4]). The parent selection was frozen before
final evaluation.

Each branch and seed performs one initial researcher evaluation plus four
proposed researchers, each using three development probes: 15 probes on
the same eight set-cover instances. Before and after researchers each use
three independent-set development probes and one final holdout probe.
Total 184 greedy solver calls per branch/seed, 5888 per branch, 23552 across
the four evaluation branches; calibration used a separate 9600 calls.
The final transfer set has 256 holdout cases (eight per seed); the 256
development cases are separate. All four arms use the same matched data
and budgets. No task product or fitted parameter is inherited into transfer.

| Arm | Before | After | Gain, percentage points |
| --- | ---: | ---: | ---: |
| E0 on R0 | 97.2426% | 97.2137% | -0.0289 |
| E1 on R0 | 97.2426% | 97.2506% | +0.0080 |
| E0 on R1 | 97.4360% | 97.4327% | -0.0033 |
| E1 on R1 | 97.4360% | 97.5368% | +0.1008 |

The common-parent comparison is the primary test of changing E0 to E1.
The sequential comparison uses the distinct evolved parent and also checks
whether aggregate R0 < R1 < evolved R1. The comparison at common R1 helps
control for starting researcher and ceiling effects.

| Comparison | Delta, pp | Descriptive paired bootstrap 95% interval, pp | Positive/negative/tie seeds |
| --- | ---: | ---: | ---: |
| E1 vs E0 at R0 | +0.0369 | [-0.0798, +0.1591] | 2 / 1 / 29 |
| E1 at R1 vs E0 at R0 (sequential) | +0.1296 | [-0.0663, +0.3711] | 4 / 1 / 27 |
| E1 vs E0 at R1 | +0.1041 | [-0.0801, +0.3460] | 3 / 1 / 28 |

Aggregate sequential monotonicity is true. However every interval includes
zero and most paired seeds tie. The primary two-sided sign test p = 1.0.
The sequential sign test p = 0.375. The evidence does NOT establish a
repeatable positive meta-evolution effect. No promotion is authorized.
No-op child outcomes are retained; do not filter them to make the numbers
look better. The sequential analysis aggregates per-seed researcher policies,
not a single four-version production researcher lineage, and does not claim
conformance to the official Tier-2 protocol.

Follow-up protocol digest b2f71137acac5d7d0a977e3e12a5893085ca99a2a5c2b730b5a7585a03aa260d.
Frozen configuration digest 373dd414883b2e0c7a2bd149fbde2e9ebbfc35e0ee348a796dd070800868f97a.

## Reproduce

From tools/research, with fresh output directories:

    python3 rsi_meta_experiment.py calibrate --out /tmp/rsi-pilot
    python3 rsi_meta_experiment.py evaluate --out /tmp/rsi-pilot
    python3 rsi_meta_confirm.py calibrate --out /tmp/rsi-followup
    python3 rsi_meta_confirm.py evaluate --out /tmp/rsi-followup

Both scripts passed Python compilation and actual execution. Follow-up was
replayed in a new directory; all four JSON files were byte-identical.
Separate exhaustive enumeration verified the knapsack and set-cover oracles
on eight cases each; all 512 follow-up final development/holdout instance
digests were distinct. The isolated Go research standard-library subset
passed race tests again. Full Go 1.25/StepHarbor integration and CI were not
run: local Go is 1.23.2 and GitHub DNS resolution fails. No model service
was available. Scripts were submitted through the GitHub connector and
their blob hashes match the exact locally executed source.

## Next scientific gate

The next experiment must use actual independent tasks with more headroom
(the starting transfer ratio is already 97.24%), more materially different
evolver mechanisms, independent repeatability, and total cost accounting
including meta-calibration. Connect the real external-agent decision provider
and authenticated StepHarbor campaign receipts only after the full pinned
build passes. Neither these CPU runs nor the arithmetic-only meta contract
constitute a verified general RSI result. Never change final thresholds or
select a winner based on final transfer data.
