"""Predeclared follow-up of the meta pilot with aggregate parent selection.

The first pilot's single-seed parent was unchanged. This run uses new seeds,
selects the parent only from calibration candidates, and does not force a change.
"""
import argparse
import hashlib
import json
import math
import random
from pathlib import Path
from statistics import mean

import rsi_meta_experiment as pilot

CAL = tuple(range(100, 112))
FINAL = tuple(range(200, 232))
BRANCHES = ("control", "evolved_common", "control_r1", "evolved_r1")
PROTOCOL = dict(version=2, calibration_seeds=CAL, final_seeds=FINAL,
                parent_selection="best mean development score on parent-selection split; lexicographic ties; retain baseline on ties",
                radius_selection=pilot.PROTOCOL["selection"], base=pilot.PROTOCOL,
                mutation="local radius, then visited-frontier fallback if incumbent neighbors exhausted",
                branches=BRANCHES, primary="evolved_common minus control gain",
                secondary="evolved_r1 minus control gain; check R1/R0 and monotonicity separately",
                additional="evolved_r1 minus control_r1 gain",
                uncertainty="paired percentile bootstrap 10000 resamples, fixed seed 20261214; descriptive only")


def manifest():
    return dict(protocol=PROTOCOL, files={Path(p).name: hashlib.sha256(Path(p).read_bytes()).hexdigest()
                                          for p in (__file__, pilot.__file__)})


def evolve(radius, parent, dev, seed):
    # Both arms use the same frontier fallback and exact probe budget. A
    # local neighborhood may be exhausted even when the global space is not.
    r = random.Random(f"rsi-meta-v2/mutation/{seed}")
    policy = tuple(parent)
    (_, score), probes = pilot.research(policy, dev)
    trace = [dict(policy=policy, score=score, probes=probes)]
    seen = {policy}

    def neighbors(p):
        return {tuple(sorted(p[:i] + (v,) + p[i+1:]))
                for i, old in enumerate(p) for v in pilot.GRID
                if 0 < abs(v-old) <= radius and v not in p}

    for _ in range(pilot.PROPOSALS):
        options = neighbors(policy) - seen
        if not options:
            options = set().union(*(neighbors(p) for p in seen)) - seen
        if not options:
            raise RuntimeError("frontier exhausted")
        proposal = r.choice(sorted(options))
        seen.add(proposal)
        (_, s), probes = pilot.research(proposal, dev)
        trace.append(dict(policy=proposal, score=s, probes=probes))
        if s > score:
            policy, score = proposal, s
    if dev.probes != (pilot.PROPOSALS+1)*len(pilot.BASE):
        raise RuntimeError("unequal evolution budget")
    return policy, trace


def calibrate(root):
    root.mkdir(parents=True, exist_ok=False)
    m = manifest()
    pilot.put(root / "protocol.json", m)
    rows = []
    for seed in CAL:
        for radius in pilot.RADII:
            dev = pilot.Bench("knapsack", seed, "meta-source-v2")
            child, trace = evolve(radius, pilot.BASE, dev, seed)
            val = pilot.transfer(child, "knapsack", seed, "meta-validation-v2")
            rows.append(dict(seed=seed, radius=radius, child=child, trace=trace, source=dev.identity,
                             validation=val, solves=dev.solves+val["solves"]))
    scores = {r: mean(x["validation"]["score"] for x in rows if x["radius"] == r) for r in pilot.RADII}
    radius = min(scores, key=lambda r: (-scores[r], r))
    candidates = sorted({pilot.BASE} | {x["child"] for x in rows if x["radius"] == radius})
    parent_rows = []
    for p in candidates:
        for seed in CAL:
            dev = pilot.Bench("knapsack", seed, "parent-selection-v2")
            (_, score), trace = pilot.research(p, dev)
            parent_rows.append(dict(policy=p, seed=seed, score=score, trace=trace,
                                    dataset=dev.identity, solves=dev.solves))
    parent_scores = {p: mean(x["score"] for x in parent_rows if x["policy"] == p) for p in candidates}
    parent = min(candidates, key=lambda p: (-parent_scores[p], p != pilot.BASE, p))
    evidence = dict(radius_trials=rows, parent_trials=parent_rows)
    freeze = dict(protocol_sha256=pilot.digest(m), evidence_sha256=pilot.digest(evidence),
                  control_radius=pilot.RADII[0], evolved_radius=radius, evolved_parent=parent,
                  radius_scores=scores, parent_scores=[dict(policy=p, score=parent_scores[p]) for p in candidates],
                  calibration_solves=sum(x["solves"] for x in rows+parent_rows))
    pilot.put(root / "calibration.json", evidence)
    pilot.put(root / "frozen.json", freeze)
    print(json.dumps(freeze, indent=2))


def stats(values):
    r = random.Random(20261214)
    boot = sorted(mean(r.choices(values, k=len(values))) for _ in range(10000))
    npos = sum(v > 1e-12 for v in values)
    nneg = sum(v < -1e-12 for v in values)
    n = npos + nneg
    sign_p = min(1., 2*sum(math.comb(n, k) for k in range(min(npos, nneg)+1))/2**n)
    return dict(mean=mean(values), ci95=[boot[250], boot[9749]], positive=npos, negative=nneg,
                ties=len(values)-n, sign_p=sign_p, per_seed=values)


def evaluate(root):
    m = json.loads((root / "protocol.json").read_text())
    f = json.loads((root / "frozen.json").read_text())
    evidence = json.loads((root / "calibration.json").read_text())
    if pilot.digest(m) != pilot.digest(manifest()) or pilot.digest(m) != f["protocol_sha256"] or pilot.digest(evidence) != f["evidence_sha256"]:
        raise RuntimeError("frozen identity changed")
    if (root / "evaluation.json").exists():
        raise RuntimeError("experiment already evaluated")
    parent = tuple(f["evolved_parent"])
    rows = []
    for seed in FINAL:
        for name, radius, start in (("control", f["control_radius"], pilot.BASE),
                                    ("evolved_common", f["evolved_radius"], pilot.BASE),
                                    ("control_r1", f["control_radius"], parent),
                                    ("evolved_r1", f["evolved_radius"], parent)):
            dev = pilot.Bench("cover", seed, "new-evolution-source-v2")
            child, trace = evolve(radius, start, dev, seed)
            before = pilot.transfer(start, "independent", seed, "final-transfer-v2")
            after = pilot.transfer(child, "independent", seed, "final-transfer-v2")
            rows.append(dict(seed=seed, branch=name, radius=radius, source=dev.identity,
                             source_probes=dev.probes, source_solves=dev.solves, trace=trace,
                             before=before, after=after, gain=after["score"]-before["score"]))
    indexed = {(x["seed"], x["branch"]): x for x in rows}
    for seed in FINAL:
        group = [indexed[seed, b] for b in BRANCHES]
        if len({(x["source"], x["source_probes"], x["source_solves"], x["before"]["dev"], x["before"]["holdout"], x["after"]["dev"], x["after"]["holdout"], x["before"]["solves"], x["after"]["solves"]) for x in group}) != 1:
            raise RuntimeError("unequal experiment conditions")
    summary = {b: dict(before=mean(indexed[s,b]["before"]["score"] for s in FINAL),
                       after=mean(indexed[s,b]["after"]["score"] for s in FINAL),
                       gain=mean(indexed[s,b]["gain"] for s in FINAL),
                       changed=sum(indexed[s,b]["before"]["policy"] != indexed[s,b]["after"]["policy"] for s in FINAL),
                       solves=sum(indexed[s,b]["source_solves"]+indexed[s,b]["before"]["solves"]+indexed[s,b]["after"]["solves"] for s in FINAL)) for b in BRANCHES}
    paired = {name: stats([indexed[s,e]["gain"]-indexed[s,c]["gain"] for s in FINAL])
              for name,c,e in (("common_parent", "control", "evolved_common"),
                               ("sequential", "control", "evolved_r1"),
                               ("common_evolved_parent", "control_r1", "evolved_r1"))}
    monotonic = parent != pilot.BASE and summary["evolved_r1"]["after"] > summary["evolved_r1"]["before"] > summary["control"]["before"]
    out = dict(protocol_sha256=f["protocol_sha256"], freeze_sha256=pilot.digest(f), rows=rows,
               summary=summary, paired=paired, distinct_parent=parent != pilot.BASE, monotonic=monotonic,
               promotion_allowed=False, limitations="algorithmic meta-optimization; public generated fixtures; follow-up, not independent official or LLM RSI")
    pilot.put(root / "evaluation.json", out)
    print(json.dumps({k:v for k,v in out.items() if k != "rows"}, indent=2))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("phase", choices=("calibrate", "evaluate"))
    parser.add_argument("--out", required=True, type=Path)
    args = parser.parse_args()
    (calibrate if args.phase == "calibrate" else evaluate)(args.out)
