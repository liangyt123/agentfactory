#!/usr/bin/env python3
"""Compare a compiled edit with an independent, source-bound editorial review case.

Run outside the production planner: never give it the expectations or results
for a holdout case. This checks plan coverage, not rendered pixels or taste.
"""
import argparse
import hashlib
import json
from pathlib import Path
import sys

KINDS = {"image", "infographic", "document"}
MAX_BYTES = 32 << 20
SCHEMA = "agentfactory.editorial-regression-case/v1"


def read(path):
    with Path(path).open("rb") as f:
        raw = f.read(MAX_BYTES + 1)
    if len(raw) > MAX_BYTES:
        raise ValueError("JSON exceeds size limit")
    return json.loads(raw)


def clock(plan):
    # Canonical tool-local clock, intentionally distinct from Go's CAS digest.
    cues = [[c["start_frame"], c["end_frame"], c["text"]] for c in plan["captions"]]
    return hashlib.sha256(json.dumps(cues, ensure_ascii=False, separators=(",", ":")).encode()).hexdigest()


def span(start, end, frames):
    if type(start) is not int or type(end) is not int or not 0 <= start < end <= frames:
        raise ValueError("invalid frame interval")
    return start, end


def metrics(intervals, lo, hi):
    """Return covered frames and longest uncovered run; never double-count layers."""
    cursor = lo
    uncovered = covered = entries = 0
    for begin, end in sorted(intervals):
        a, b = max(begin, lo), min(end, hi)
        if a >= b or b <= cursor:
            continue
        if a > cursor or entries == 0:
            entries += 1
        uncovered = max(uncovered, a - cursor)
        covered += b - max(a, cursor)
        cursor = b
    return covered, max(uncovered, hi - cursor), entries


def evaluate(plan, case):
    frames = plan["frames"]
    if plan["schema_version"] != "agentfactory.editing-plan/v1" or plan["fps"] != 30 or type(frames) is not int or frames < 1:
        raise ValueError("expected a 30 fps compiled editing plan")
    if (case["schema"] != SCHEMA or case["source_sha256"] != plan["source_sha256"]
            or case["caption_clock_sha256"] != clock(plan)):
        raise ValueError("review case does not match the source and caption clock")
    coverage, moving = [], []
    expected_start = 0
    for scene in plan["scene_program"]["scenes"]:
        start, end = span(scene["start_frame"], scene["end_frame"], frames)
        if start != expected_start:
            raise ValueError("scene program is not continuous")
        expected_start = end
        # A cut at the scene boundary or animated text is not a presenter transition.
        # Do not count flashes: a flash proves neither source continuity nor a useful handoff.
        motion = scene.get("presenter_continuity")
        if motion is not None:
            n = motion["frames"]
            if type(n) is not int or not 4 <= n <= 12 or n >= end - start:
                raise ValueError("invalid presenter continuity duration")
            moving.append((start, start + n))
        for layer in scene["layers"] or []:
            if layer["kind"] in KINDS:
                coverage.append(span(start + layer.get("delay_frames", 0),
                                     start + (layer.get("end_offset") or (end - start)), end))
    if expected_start != frames:
        raise ValueError("scene program does not cover the edit")
    results = []
    ids = set()
    if not case["expectations"]:
        raise ValueError("empty review case")
    for test in case["expectations"]:
        name, kind, reason = test["id"], test["kind"], test["reason"]
        if not name or name in ids or not reason.strip():
            raise ValueError("missing or duplicate review expectation")
        ids.add(name)
        lo, hi = span(test["start_frame"], test["end_frame"], frames)
        minimum = test["min_frames"]
        if type(minimum) is not int or not 0 <= minimum <= hi - lo:
            raise ValueError("invalid frame requirement")
        if kind == "supporting_visual":
            actual = metrics(coverage, lo, hi)[0]
            ok = actual >= minimum > 0
        elif kind == "eased_presenter_handoff":
            actual = metrics(moving, lo, hi)[0]
            ok = actual >= minimum > 0
        elif kind == "intentional_presenter_only" and minimum == 0:
            actual = metrics(coverage, lo, hi)[0]
            ok = actual == 0
        else:
            raise ValueError("unknown or empty review requirement")
        results.append(dict(id=name, kind=kind, reason=reason, start_frame=lo,
                            end_frame=hi, min_frames=minimum, actual_frames=actual, met=ok))
    covered, gap, runs = metrics(coverage, 0, frames)
    return dict(schema="agentfactory.editorial-regression-result/v1",
                scope="compiled_plan_only", source_sha256=plan["source_sha256"],
                caption_clock_sha256=case["caption_clock_sha256"],
                requirements_met=all(row["met"] for row in results),
                total_frames=frames, supporting_visual_frames=covered,
                longest_no_supporting_visual_frames=gap, supporting_visual_runs=runs,
                eased_presenter_handoffs=len(moving), expectations=results)


def main():
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("--plan", required=True)
    cli.add_argument("--case", required=True)
    args = cli.parse_args()
    try:
        result = evaluate(read(args.plan), read(args.case))
    except (KeyError, TypeError, ValueError, OSError) as exc:
        print(f"Invalid review input: {exc}", file=sys.stderr)
        return 2
    print(json.dumps(result, ensure_ascii=False, indent=2))
    return 0 if result["requirements_met"] else 1


if __name__ == "__main__":
    sys.exit(main())
