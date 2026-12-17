#!/usr/bin/env python3
"""Run the planning Skill's declared regression hooks, outside live production."""
import argparse
import json
import re
from pathlib import Path
import sys

from editorial_regression import evaluate, metrics, read

DEFAULT = (Path(__file__).resolve().parents[2] / ".agents/skills"
           / "agentfactory-video-planning/regression-hooks.json")
HOOKS = [
    {"phase": "paragraph_plan", "check": "required_evidence_slots"},
    {"phase": "compiled_plan", "check": "editorial_regression"},
]


def check_paragraph(recipe, plan, expectations):
    if (recipe["schema"] != "agentfactory.paragraph-visual-plan/v2"
            or recipe["source_sha256"] != plan["source_sha256"]):
        raise ValueError("recipe source or schema differs from the edit")
    cues, slots, next_cue = plan["captions"], {}, 0
    for beat in recipe["beats"]:
        first, last = beat["first_cue"], beat["last_cue"]
        if first != next_cue or not first <= last < len(cues):
            raise ValueError("recipe must cover the cue clock in order")
        next_cue = last + 1
        visual = beat["visual"]
        if visual == "presenter":
            if beat.get("image_slots") or beat.get("reveal_cues"):
                raise ValueError("presenter cannot contain evidence slots")
            continue
        if visual == "required_images":
            selected = [(s["cue"], s["min_hold_frames"]) for s in beat["image_slots"]]
        elif visual == "required_progression":
            selected = [(i, beat["min_hold_frames"]) for i in beat["reveal_cues"]]
        else:
            raise ValueError("unknown visual choice")
        if not selected:
            raise ValueError("required visuals need explicit slots")
        for i, hold in selected:
            if type(i) is not int or not first <= i <= last or i in slots or type(hold) is not int or hold <= 0:
                raise ValueError("invalid/duplicate evidence cue")
            slots[i] = (cues[i]["start_frame"], cues[i]["end_frame"])
    if next_cue != len(cues):
        raise ValueError("recipe does not cover the caption clock")

    results = {}
    for x in expectations:
        if x["kind"] == "supporting_visual":
            # The planner reserves cue windows; it cannot prove an asset's
            # onscreen frames. The compiled hook measures actual planned layers.
            lo, hi = x["start_frame"], x["end_frame"]
            available = metrics(slots.values(), lo, hi)[0]
            results[x["id"]] = available >= x["min_frames"]
    return results


def run(config, recipe, plan, case):
    # Only fixed trusted checks; config cannot execute shell or model-provided code.
    if config != {"schema": "agentfactory.planning-regression-hooks/v1", "hooks": HOOKS}:
        raise ValueError("missing or unsupported planning hook pipeline")
    compiled = evaluate(plan, case)
    bound = case["paragraph_caption_sha256"]
    if not re.fullmatch("[0-9a-f]{64}", bound) or recipe["caption_clock_sha256"] != bound:
        raise ValueError("paragraph receipt differs from the case's approved caption clock")
    planned = check_paragraph(recipe, plan, case["expectations"])
    # Require a real visual case; motion-only coverage is a compiled-stage case.
    if not planned:
        raise ValueError("the planning regression needs a visual obligation")
    for row in compiled["expectations"]:
        intended = planned.get(row["id"])
        if intended is not None:
            row["required_slot_present"] = intended
        if intended is False:
            row["failed_stage"] = "planning_skill"
        elif not row["met"]:
            row["failed_stage"] = "storyboard_or_compilation"
    return dict(schema="agentfactory.planning-skill-regression/v1", hooks=config["hooks"],
                requirements_met=compiled["requirements_met"] and all(planned.values()),
                result=compiled)


def main():
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("--config", type=Path, default=DEFAULT)
    cli.add_argument("--paragraph", required=True)
    cli.add_argument("--plan", required=True)
    cli.add_argument("--case", required=True)
    args = cli.parse_args()
    try:
        out = run(read(args.config), read(args.paragraph), read(args.plan), read(args.case))
    except (KeyError, TypeError, ValueError, OSError) as exc:
        print(f"Invalid Skill regression input: {exc}", file=sys.stderr)
        return 2
    print(json.dumps(out, ensure_ascii=False, indent=2))
    return 0 if out["requirements_met"] else 1


if __name__ == "__main__":
    sys.exit(main())
