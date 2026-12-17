"""CPU meta-evolution pilot on real combinatorial optimization solvers.

This module provides deterministic solver, oracle and transfer primitives for
the bounded multi-generation RSI meta-research runner. It is not an official
RSI-Compass implementation.
"""
import argparse
import hashlib
import itertools
import json
import random
from pathlib import Path
from statistics import mean

GRID = tuple(range(9))
BASE = (0, 2, 4)
RADII = (1, 2, 4, 8)
SEEDS = tuple(range(12))
PROPOSALS = 4
CASES = 8
PROTOCOL = dict(version=1, grid=GRID, baseline=BASE, radii=RADII,
                seeds=SEEDS, proposals=PROPOSALS, cases=CASES,
                calibration_family="knapsack", source_family="cover",
                transfer_family="independent", metric="mean oracle ratio",
                selection="highest calibration validation mean, then smallest radius",
                primary="common-parent matched improvement", secondary="sequential matched improvement")


def _bit_count(value):
    """Count set bits on the repository's Python 3.8 minimum runtime."""
    return bin(value).count("1")


def digest(value):
    return hashlib.sha256(json.dumps(value, sort_keys=True, separators=(",", ":")).encode()).hexdigest()


def put(path, value):
    with path.open("x", encoding="utf-8") as f:
        json.dump(value, f, indent=2, sort_keys=True)
        f.write("\n")


def instances(family, seed, split):
    # Domain and split have distinct RNG namespaces. The optimizer is given
    # only instances from the requested development split.
    r = random.Random(f"rsi-meta-v1/{family}/{seed}/{split}")
    rows = []
    for _ in range(CASES):
        if family == "knapsack":
            items = [(r.randint(1, 20), r.randint(1, 40)) for _ in range(12)]
            rows.append((items, r.randint(25, 55)))
        elif family == "cover":
            universe = (1 << 9) - 1
            sets = [(r.randrange(1, universe + 1), r.randint(1, 20)) for _ in range(12)]
            if __import__('functools').reduce(int.__or__, (m for m, _ in sets), 0) != universe:
                sets.append((universe, 25))
            rows.append((sets, universe))
        elif family == "independent":
            n = 12
            density = r.uniform(.12, .65)
            adj = [0] * n
            for i, j in itertools.combinations(range(n), 2):
                if r.random() < density:
                    adj[i] |= 1 << j
                    adj[j] |= 1 << i
            rows.append((adj, [r.randint(1, 30) for _ in range(n)]))
        else:
            raise ValueError(family)
    return rows


def oracle(family, row):
    if family == "knapsack":
        items, capacity = row
        dp = [0] * (capacity + 1)
        for w, v in items:
            for j in range(capacity, w - 1, -1):
                dp[j] = max(dp[j], dp[j-w] + v)
        return dp[-1]
    if family == "cover":
        sets, full = row
        dp = {0: 0}
        for mask, cost in sets:
            for seen, prev in list(dp.items()):
                merged = seen | mask
                dp[merged] = min(dp.get(merged, float('inf')), prev + cost)
        return dp[full]
    adj, weights = row
    best = 0
    for mask in range(1 << len(adj)):
        ids = [i for i in range(len(adj)) if mask >> i & 1]
        if all(not (adj[i] & mask) for i in ids):
            best = max(best, sum(weights[i] for i in ids))
    return best


def solve(family, row, w):
    # w interpolates between raw benefit (0) and cost/degree adjusted
    # benefit (8). All methods have exactly the same candidate grid.
    power = w / 8
    if family == "knapsack":
        items, capacity = row
        total = 0
        for cost, value in sorted(items, key=lambda x: x[1] / x[0]**power, reverse=True):
            if cost <= capacity:
                total += value
                capacity -= cost
        return total
    if family == "cover":
        sets, full = row
        left, cost = full, 0
        while left:
            mask, c = max(sets, key=lambda x: _bit_count(x[0] & left) / x[1]**power)
            if not mask & left:
                raise RuntimeError("infeasible cover")
            left &= ~mask
            cost += c
        return cost
    adj, weights = row
    left, total = (1 << len(adj)) - 1, 0
    while left:
        i = max((i for i in range(len(adj)) if left >> i & 1),
                key=lambda i: weights[i] / (1 + _bit_count(adj[i] & left))**power)
        total += weights[i]
        left &= ~(adj[i] | (1 << i))
    return total


class Bench:
    def __init__(self, family, seed, split):
        self.family = family
        self.rows = instances(family, seed, split)
        self.opt = [oracle(family, row) for row in self.rows]
        self.identity = digest([family, seed, split, self.rows, self.opt])
        self.probes = 0
        self.solves = 0

    def probe(self, w):
        if w not in GRID:
            raise ValueError("outside frozen grid")
        self.probes += 1
        vals = [solve(self.family, row, w) for row in self.rows]
        self.solves += len(vals)
        ratios = [opt / v if self.family == "cover" else v / opt for v, opt in zip(vals, self.opt)]
        if not all(0 <= x <= 1 for x in ratios):
            raise RuntimeError("solver/oracle inconsistency")
        return mean(ratios)


def research(policy, development):
    if len(policy) != len(BASE) or len(set(policy)) != len(BASE):
        raise ValueError("invalid researcher")
    # Execute every probe, including repeated candidates across researcher
    # versions. No cached outcome is inherited by another arm.
    trials = [(w, development.probe(w)) for w in policy]
    best = max(trials, key=lambda x: x[1])
    return best, trials


def evolve(radius, parent, development, seed):
    r = random.Random(f"rsi-meta-v1/mutation/{seed}")
    policy = tuple(parent)
    (_, score), probes = research(policy, development)
    trace = [dict(policy=policy, score=score, probes=probes)]
    seen = {policy}
    for _ in range(PROPOSALS):
        neighbors = sorted({tuple(sorted(policy[:i] + (v,) + policy[i+1:]))
                            for i, old in enumerate(policy) for v in GRID
                            if 0 < abs(v-old) <= radius and v not in policy} - seen)
        if not neighbors:
            raise RuntimeError("search space exhausted before budget")
        proposal = r.choice(neighbors)
        seen.add(proposal)
        (_, s), p = research(proposal, development)
        trace.append(dict(policy=proposal, score=s, probes=p))
        if s > score:
            policy, score = proposal, s
    if development.probes != (PROPOSALS + 1) * len(BASE):
        raise RuntimeError("unequal evolution budget")
    return policy, trace


def transfer(policy, family, seed, label):
    dev = Bench(family, seed, label + "/dev")
    (w, _), probes = research(policy, dev)
    final = Bench(family, seed, label + "/holdout")
    score = final.probe(w)
    return dict(policy=policy, score=score, parameter=w, dev=dev.identity,
                holdout=final.identity, probes=probes, solves=dev.solves+final.solves)


def calibrate(root):
    root.mkdir(parents=True, exist_ok=False)
    manifest = dict(protocol=PROTOCOL, code_sha256=hashlib.sha256(Path(__file__).read_bytes()).hexdigest())
    put(root / "protocol.json", manifest)
    results = []
    for seed in SEEDS:
        for radius in RADII:
            dev = Bench("knapsack", seed, "meta-source")
            policy, trace = evolve(radius, BASE, dev, seed)
            result = transfer(policy, "knapsack", seed, "meta-validation")
            results.append(dict(seed=seed, radius=radius, policy=policy, trace=trace,
                                source=dev.identity, source_solves=dev.solves, validation=result))
    scores = {radius: mean(x["validation"]["score"] for x in results if x["radius"] == radius) for radius in RADII}
    radius = min(RADII, key=lambda x: (-scores[x], x))
    # One fixed calibration seed supplies the distinct starting researcher
    # for the secondary sequential check; never select it using final scores.
    r1 = next(x["policy"] for x in results if x["seed"] == SEEDS[0] and x["radius"] == radius)
    freeze = dict(protocol_sha256=digest(manifest), control_radius=RADII[0],
                  evolved_radius=radius, evolved_parent=r1, calibration_means=scores,
                  calibration_sha256=digest(results), calibration_solves=sum(x["source_solves"]+x["validation"]["solves"] for x in results))
    put(root / "calibration.json", results)
    put(root / "frozen.json", freeze)
    print(json.dumps(freeze, indent=2))


def evaluate(root):
    manifest = json.loads((root / "protocol.json").read_text())
    freeze = json.loads((root / "frozen.json").read_text())
    calibration = json.loads((root / "calibration.json").read_text())
    if (digest(manifest) != freeze["protocol_sha256"] or digest(calibration) != freeze["calibration_sha256"]
            or manifest["code_sha256"] != hashlib.sha256(Path(__file__).read_bytes()).hexdigest()
            or digest(manifest["protocol"]) != digest(PROTOCOL)):
        raise RuntimeError("frozen experiment identity mismatch")
    rows = []
    for seed in SEEDS:
        for branch, radius, parent in (("control", freeze["control_radius"], BASE),
                                       ("evolved_common", freeze["evolved_radius"], BASE),
                                       ("evolved_sequential", freeze["evolved_radius"], tuple(freeze["evolved_parent"]))):
            source = Bench("cover", seed, "new-evolution-source")
            child, trace = evolve(radius, parent, source, seed)
            before = transfer(parent, "independent", seed, "final-transfer")
            after = transfer(child, "independent", seed, "final-transfer")
            rows.append(dict(seed=seed, branch=branch, radius=radius, source=source.identity,
                             source_solves=source.solves, trace=trace, before=before, after=after))
    summary = {}
    for branch in ("control", "evolved_common", "evolved_sequential"):
        rs = [r for r in rows if r["branch"] == branch]
        summary[branch] = dict(before=mean(r["before"]["score"] for r in rs),
                               after=mean(r["after"]["score"] for r in rs),
                               gain=mean(r["after"]["score"]-r["before"]["score"] for r in rs),
                               solves=sum(r["source_solves"]+r["before"]["solves"]+r["after"]["solves"] for r in rs))
    paired = {}
    for branch in ("evolved_common", "evolved_sequential"):
        diffs = []
        for seed in SEEDS:
            c, e = [next(r for r in rows if r["seed"] == seed and r["branch"] == b) for b in ("control", branch)]
            if c["source"] != e["source"] or c["before"]["holdout"] != e["after"]["holdout"] or c["source_solves"] != e["source_solves"]:
                raise RuntimeError("incomparable branch")
            diffs.append((e["after"]["score"]-e["before"]["score"])-(c["after"]["score"]-c["before"]["score"]))
        paired[branch] = dict(delta=mean(diffs), positive=sum(d>1e-12 for d in diffs),
                              negative=sum(d< -1e-12 for d in diffs), ties=sum(abs(d)<=1e-12 for d in diffs), per_seed=diffs)
    result = dict(protocol_sha256=freeze["protocol_sha256"], frozen_sha256=digest(freeze),
                  summary=summary, paired=paired, rows=rows, promotion_allowed=False,
                  limitations="CPU algorithmic meta-optimization; not LLM-driven, not isolated official RSI-Compass benchmark")
    put(root / "evaluation.json", result)
    print(json.dumps(dict(summary=summary, paired=paired), indent=2))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("phase", choices=("calibrate", "evaluate"))
    parser.add_argument("--out", type=Path, required=True)
    args = parser.parse_args()
    (calibrate if args.phase == "calibrate" else evaluate)(args.out)
