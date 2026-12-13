"""Bounded LLM-assisted meta-research over executable solver strategies.

The model may compose registered search operators, but cannot supply code,
change the evaluator, alter budgets, or inspect final transfer observations.
"""
import argparse
import hashlib
import itertools
import json
import math
import random
import sys
from pathlib import Path
from statistics import mean

sys.path.insert(0, str(Path(__file__).resolve().parent))
import rsi_meta_experiment as core

CALIBRATION_SEEDS = tuple(range(400, 408))
FINAL_SEEDS = tuple(range(500, 532))
PROPOSALS = 4
CORE_SHA256 = hashlib.sha256(Path(core.__file__).read_bytes()).hexdigest()
OPERATORS = ("local_mutation", "frontier_expansion", "adaptive_radius", "coordinate_crossover")
BASE_METHOD = dict(operators=["local_mutation"], selection="greedy", radius=1,
                   beam_width=1, failure_weight=0)
PROFILES = {
    "local": BASE_METHOD,
    "frontier": dict(operators=["local_mutation", "frontier_expansion"], selection="beam",
                     radius=2, beam_width=3, failure_weight=0),
    "adaptive": dict(operators=["local_mutation", "adaptive_radius"], selection="greedy",
                     radius=2, beam_width=1, failure_weight=0),
    "failure": dict(operators=["local_mutation", "frontier_expansion", "coordinate_crossover"],
                    selection="beam", radius=2, beam_width=3, failure_weight=35),
}
PROTOCOL = dict(
    schema="agentfactory.rsi-meta-agent-protocol/v1",
    solver_sha256=CORE_SHA256,
    calibration_family="knapsack",
    source_family="cover",
    final_transfer_family="independent",
    calibration_seeds=CALIBRATION_SEEDS,
    final_seeds=FINAL_SEEDS,
    researcher_parent=core.BASE,
    proposals_per_evolution=PROPOSALS,
    researcher_probes_per_evolution=(PROPOSALS + 1) * len(core.BASE),
    cases_per_probe=core.CASES,
    fixed_candidate_budget=15,
    allowed_operators=OPERATORS,
    allowed_selection=("greedy", "beam"),
    primary="paired difference in researcher transfer gain",
    no_op_allowed=True,
    final_transfer_visible_to_model=False,
    common_random_numbers=True,
    automatic_promotion=False,
)


def digest(value):
    return hashlib.sha256(json.dumps(value, sort_keys=True, separators=(",", ":")).encode()).hexdigest()


def put(path, value):
    with path.open("x", encoding="utf-8") as f:
        json.dump(value, f, indent=2, sort_keys=True, allow_nan=False)
        f.write("\n")


def validate_method(method):
    if type(method) is not dict or set(method) != {
        "operators", "selection", "radius", "beam_width", "failure_weight"
    }:
        raise ValueError("invalid method fields")
    ops = method["operators"]
    if (type(ops) is not list or not 1 <= len(ops) <= len(OPERATORS)
            or len(set(ops)) != len(ops) or any(x not in OPERATORS for x in ops)):
        raise ValueError("invalid operator composition")
    if method["selection"] not in ("greedy", "beam"):
        raise ValueError("invalid selection policy")
    if type(method["radius"]) is not int or not 1 <= method["radius"] <= 8:
        raise ValueError("radius outside frozen range")
    if type(method["beam_width"]) is not int or not 1 <= method["beam_width"] <= 4:
        raise ValueError("beam width outside frozen range")
    if type(method["failure_weight"]) is not int or not 0 <= method["failure_weight"] <= 50:
        raise ValueError("failure weight outside frozen range")
    if method["selection"] == "greedy" and method["beam_width"] != 1:
        raise ValueError("greedy selection requires beam_width=1")
    return method


def _ratios(bench, parameter):
    if parameter not in core.GRID:
        raise ValueError("parameter outside frozen grid")
    values = [core.solve(bench.family, row, parameter) for row in bench.rows]
    bench.probes += 1
    bench.solves += len(values)
    ratios = [opt / got if bench.family == "cover" else got / opt
              for got, opt in zip(values, bench.opt)]
    if not all(math.isfinite(x) and 0 <= x <= 1 for x in ratios):
        raise RuntimeError("solver/oracle inconsistency")
    return ratios


def _policy_score(policy, bench, failure_weight):
    rows = [_ratios(bench, p) for p in policy]
    per_parameter = [mean(x) for x in rows]
    best_index = max(range(len(rows)), key=lambda j: (per_parameter[j], -j))
    overall = per_parameter[best_index]
    per_case = rows[best_index]
    worst = mean(sorted(per_case)[:max(1, len(per_case) // 4)])
    score = (1 - failure_weight / 100) * overall + (failure_weight / 100) * worst
    return score, dict(mean=overall, worst_quartile=worst, objective=score,
                       parameter_means=per_parameter)


def _neighbors(policy, sources, radius, operators):
    candidates = set()
    for source in sources:
        if "local_mutation" in operators:
            radii = [radius]
        else:
            radii = []
        if "frontier_expansion" in operators:
            radii.append(radius)
        if "adaptive_radius" in operators:
            radii.append(min(8, radius * 2))
        for r in set(radii):
            for i, old in enumerate(source):
                for v in core.GRID:
                    if 0 < abs(v - old) <= r and v not in source:
                        candidate = tuple(sorted(source[:i] + (v,) + source[i + 1:]))
                        if len(set(candidate)) == len(core.BASE):
                            candidates.add(candidate)
        if "coordinate_crossover" in operators:
            for other in sources:
                for i in range(len(policy)):
                    for j in range(len(policy)):
                        if source[i] != other[j]:
                            candidate = tuple(sorted(source[:i] + (other[j],) + source[i + 1:]))
                            if len(set(candidate)) == len(core.BASE):
                                candidates.add(candidate)
    return candidates


def evolve(method, parent, bench, seed):
    validate_method(method)
    rng = random.Random(f"rsi-meta-agent/v1/common/{seed}/{parent}")
    parent = tuple(parent)
    if len(parent) != len(core.BASE) or len(set(parent)) != len(parent) or any(x not in core.GRID for x in parent):
        raise ValueError("invalid parent researcher")
    initial, initial_parts = _policy_score(parent, bench, method["failure_weight"])
    frontier = [(initial, parent)]
    seen = {parent}
    trace = [dict(policy=parent, score=initial, components=initial_parts, role="incumbent", radius=method["radius"])]
    incumbent, best = parent, initial
    stale = 0
    for round_index in range(PROPOSALS):
        sources = [p for _, p in frontier[:method["beam_width"]]] if method["selection"] == "beam" else [incumbent]
        options = _neighbors(incumbent, sources, method["radius"], method["operators"]) - seen
        if not options:
            # Symmetric frontier fallback. Both the baseline and candidate use
            # the same fixed proposal count and fallback rule.
            options = set().union(*[_neighbors(p, [p], method["radius"], method["operators"])
                                    for _, p in frontier]) - seen
        if not options:
            options = {p for p in itertools.combinations(core.GRID, len(core.BASE)) if p not in seen}
        if not options:
            raise RuntimeError("frozen candidate space exhausted")
        candidate = rng.choice(sorted(options))
        seen.add(candidate)
        score, parts = _policy_score(candidate, bench, method["failure_weight"])
        trace.append(dict(policy=candidate, score=score, components=parts, role="proposal", radius=method["radius"], frontier_size=len(sources)))
        frontier.append((score, candidate))
        frontier.sort(key=lambda x: (-x[0], x[1]))
        frontier = frontier[:method["beam_width"]]
        if score > best:
            incumbent, best, stale = candidate, score, 0
        else:
            stale += 1
        if "adaptive_radius" in method["operators"] and stale >= 2:
            # The adaptive operator broadens the search only after measured
            # stagnation; the declared budget and number of probes do not move.
            previous_radius = method["radius"]
            method = dict(method, radius=min(8, method["radius"] * 2))
            validate_method(method)
            trace.append(dict(role="adaptive_radius", round=round_index + 1,
                              previous=previous_radius, current=method["radius"],
                              trigger="two_non_improving_proposals"))
            stale = 0
    if bench.probes != (PROPOSALS + 1) * len(core.BASE):
        raise RuntimeError("unequal evolution probe budget")
    if method["selection"] == "beam":
        incumbent = frontier[0][1]
    return incumbent, trace


def transfer(policy, seed):
    return core.transfer(policy, "independent", seed, "rsi-meta-agent-final")


def stats(values):
    rng = random.Random(20261214)
    boot = sorted(mean(rng.choices(values, k=len(values))) for _ in range(10000))
    positive = sum(x > 1e-12 for x in values)
    negative = sum(x < -1e-12 for x in values)
    n = positive + negative
    sign_p = 1.0 if n == 0 else min(
        1.0, 2 * sum(math.comb(n, k) for k in range(min(positive, negative) + 1)) / 2 ** n
    )
    return dict(mean=mean(values), ci95=[boot[250], boot[9749]], positive=positive,
                negative=negative, ties=len(values) - n, sign_p=sign_p, per_seed=values)


def prepare(root):
    root.mkdir(mode=0o700, exist_ok=False)
    rows = []
    for seed in CALIBRATION_SEEDS:
        for name, method in PROFILES.items():
            dev = core.Bench("knapsack", seed, "rsi-meta-agent-calibration")
            child, trace = evolve(method, core.BASE, dev, seed)
            validation = core.transfer(child, "knapsack", seed, "rsi-meta-agent-validation")
            rows.append(dict(seed=seed, profile=name, method=method, child=child,
                             source=dev.identity, source_probes=dev.probes,
                             source_solves=dev.solves, trace=trace, validation=validation))
    summaries = {
        name: dict(mean_validation=mean(x["validation"]["score"] for x in rows if x["profile"] == name),
                   mean_source=mean(max(t["score"] for t in x["trace"] if "score" in t) for x in rows if x["profile"] == name),
                   distinct_children=len({tuple(x["child"]) for x in rows if x["profile"] == name}))
        for name in PROFILES
    }
    public_protocol = dict(schema=PROTOCOL["schema"], calibration_family=PROTOCOL["calibration_family"],
                           researcher_parent=PROTOCOL["researcher_parent"], fixed_candidate_budget=PROTOCOL["fixed_candidate_budget"],
                           allowed_operators=list(OPERATORS), allowed_selection=["greedy", "beam"])
    packet = dict(schema="agentfactory.rsi-meta-agent-request/v1", protocol=public_protocol,
                  protocol_sha256=digest(PROTOCOL), source_evidence=rows,
                  source_summary=summaries, allowed_method_schema=dict(
                      operators=list(OPERATORS), selection=["greedy", "beam"], radius=[1, 8],
                      beam_width=[1, 4], failure_weight=[0, 50], fixed_budget=15),
                  instruction="Propose a falsifiable research-method improvement from source evidence. Compose only registered operators. Do not claim final transfer knowledge. No code, evaluator, task, budget or gate changes.")
    put(root / "request.json", packet)
    print(json.dumps(dict(status="awaiting_meta_research_decision", request_sha256=digest(packet),
                          source_summary=summaries), indent=2))


def evaluate(root):
    request_raw = (root / "request.json").read_bytes()
    proposal_raw = (root / "proposal.json").read_bytes()
    request = json.loads(request_raw)
    proposal = json.loads(proposal_raw)
    request_sha = hashlib.sha256(request_raw).hexdigest()
    proposal_sha = hashlib.sha256(proposal_raw).hexdigest()
    if request.get("schema") != "agentfactory.rsi-meta-agent-request/v1" or request.get("protocol_sha256") != digest(PROTOCOL):
        raise RuntimeError("invalid or changed meta-research request")
    if proposal.get("schema") != "agentfactory.rsi-meta-agent-proposal/v1":
        raise RuntimeError("invalid meta-research proposal schema")
    if proposal.get("request_sha256") != request_sha:
        raise RuntimeError("proposal does not bind the source evidence")
    method = validate_method(proposal.get("method"))
    hypothesis = proposal.get("hypothesis")
    if type(hypothesis) is not str or not hypothesis.strip() or len(hypothesis) > 1200:
        raise RuntimeError("invalid falsifiable hypothesis")
    rows = []
    for seed in FINAL_SEEDS:
        for branch, candidate_method in (("control", BASE_METHOD), ("ai_proposed", method)):
            source = core.Bench("cover", seed, "rsi-meta-agent-source")
            child, trace = evolve(candidate_method, core.BASE, source, seed)
            before = transfer(core.BASE, seed)
            after = transfer(child, seed)
            rows.append(dict(seed=seed, branch=branch, method=candidate_method,
                             source=source.identity, source_probes=source.probes,
                             source_solves=source.solves, trace=trace, child=child,
                             before=before, after=after,
                             gain=after["score"] - before["score"]))
    indexed = {(x["seed"], x["branch"]): x for x in rows}
    for seed in FINAL_SEEDS:
        a, b = indexed[seed, "control"], indexed[seed, "ai_proposed"]
        identity = lambda x: (x["source"], x["source_probes"], x["source_solves"],
                              x["before"]["dev"], x["before"]["holdout"],
                              x["after"]["dev"], x["after"]["holdout"],
                              x["before"]["solves"], x["after"]["solves"])
        if identity(a) != identity(b):
            raise RuntimeError("unmatched source, transfer data or budget")
    summary = {}
    for branch in ("control", "ai_proposed"):
        arm = [indexed[s, branch] for s in FINAL_SEEDS]
        summary[branch] = dict(before=mean(x["before"]["score"] for x in arm),
                               after=mean(x["after"]["score"] for x in arm),
                               gain=mean(x["gain"] for x in arm),
                               distinct_children=len({tuple(x["child"]) for x in arm}),
                               solves=sum(x["source_solves"] + x["before"]["solves"] + x["after"]["solves"] for x in arm))
    paired = stats([indexed[s, "ai_proposed"]["gain"] - indexed[s, "control"]["gain"] for s in FINAL_SEEDS])
    result = dict(schema="agentfactory.rsi-meta-agent-evaluation/v1",
                  protocol_sha256=digest(PROTOCOL), request_sha256=request_sha,
                  proposal_sha256=proposal_sha, method=method, hypothesis=hypothesis,
                  method_changed=method != BASE_METHOD, summary=summary, paired=paired,
                  rows=rows, promotion_allowed=False,
                  conclusion="not_established" if paired["ci95"][0] <= 0 <= paired["ci95"][1] else "requires_independent_replication",
                  limitations="LLM-selected bounded method DSL; generated public tasks; not official RSI-Compass, not open-ended code self-modification")
    put(root / "evaluation.json", result)
    print(json.dumps({k: v for k, v in result.items() if k != "rows"}, indent=2))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("phase", choices=("prepare", "evaluate"))
    parser.add_argument("--out", required=True, type=Path)
    args = parser.parse_args()
    (prepare if args.phase == "prepare" else evaluate)(args.out)
