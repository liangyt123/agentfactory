#!/usr/bin/env python3
"""Offline validator for a proposed storyboard and the v6 research rulebook.

No provider calls, renderer, or production registration. The proposal supplies
editorial judgment; this tool checks its structure, provenance and continuity.
"""
import argparse
import hashlib
import json
import re
import sqlite3
from pathlib import Path

RULES = {
    "show-visual-only-with-an-explanatory-job": (
        "show_or_keep_host", {"show", "keep_host", "source_missing"}),
    "preserve-story-object-and-update-only-relevant-layer": (
        "keep_update_or_release", {"keep", "update", "release"}),
}
PURPOSES = {"compare", "explain_process", "show_source"}
ASSET_KINDS = {"source_evidence", "illustration"}
ID = re.compile(r"[a-zA-Z0-9][a-zA-Z0-9_.-]{0,95}")
SHA = re.compile(r"[0-9a-f]{64}")


def require(ok, msg):
    if not ok:
        raise ValueError(msg)


def fields(obj, expected, what):
    require(type(obj) is dict and set(obj) == set(expected.split()), f"{what}: wrong fields")


def identifier(value):
    return type(value) is str and ID.fullmatch(value) is not None


def digest(value):
    return type(value) is str and SHA.fullmatch(value) is not None


def hash_text(value):
    return hashlib.sha256(value.encode("utf-8")).hexdigest()


def strict_json(data):
    def pairs(items):
        out = {}
        for k, v in items:
            require(k not in out, f"duplicate JSON field: {k}")
            out[k] = v
        return out

    def bad_number(value):
        raise ValueError(f"non-JSON number: {value}")

    return json.loads(data, object_pairs_hook=pairs, parse_constant=bad_number)


def load_rulebook(conn, source):
    require(digest(source), "invalid template source SHA")
    rows = conn.execute(
        "SELECT name, payload, payload_sha256, status FROM research_policy "
        "WHERE version=? AND source_sha256=? ORDER BY name", ("v6", source)).fetchall()
    require(len(rows) == len(RULES) and {r[0] for r in rows} == set(RULES),
            "missing or unknown v6 rules")
    for rule_id, raw, checksum, status in rows:
        rule = strict_json(raw)
        require(type(rule) is dict, f"{rule_id}: malformed payload")
        decision, actions = RULES[rule_id]
        require(checksum == hash_text(raw) and status == "research_only" and
                rule.get("schema") == "agentfactory.directing-decision/v6" and
                rule.get("source_sha256") == source and rule.get("id") == rule_id and
                rule.get("decision") == decision and rule.get("production_eligible") is False,
                f"{rule_id}: rule identity, status or digest mismatch")
        allowed = rule.get("actions")
        require(type(allowed) is dict and set(allowed) == actions and
                all(type(t) is str and t.strip() for t in allowed.values()),
                f"{rule_id}: unknown or missing actions")
        refs = rule.get("evidence_refs")
        require(type(refs) is list and refs and all(digest(ref) for ref in refs) and
                len(set(refs)) == len(refs), f"{rule_id}: invalid evidence list")
        for ref in refs:
            observations = conn.execute(
                "SELECT payload FROM observation WHERE source_sha256=? AND evidence_sha256=?",
                (source, ref)).fetchall()
            require(len(observations) == 1 and hash_text(observations[0][0]) == ref,
                    f"{rule_id}: missing, ambiguous or modified evidence {ref}")
    return {name: checksum for name, _, checksum, _ in rows}


def simple_ids(items, what):
    require(type(items) is list and all(identifier(x) for x in items) and
            len(set(items)) == len(items), f"{what}: expected unique IDs")
    return set(items)


def check_plan(plan, rules):
    fields(plan, "schema template_sha256 rule_digests input_sha256 duration_frames cues assets shots", "plan")
    require(plan["schema"] == "agentfactory.directing-plan/v1" and digest(plan["input_sha256"]) and
            plan["rule_digests"] == rules, "plan schema, input or pinned rule digests invalid")
    total = plan["duration_frames"]
    require(type(total) is int and total > 0, "invalid frame duration")
    require(type(plan["cues"]) is list and plan["cues"], "no source cues")
    require(type(plan["assets"]) is list and type(plan["shots"]) is list and plan["shots"],
            "assets or shots shape invalid")
    cues, assets = {}, {}
    for row in plan["cues"]:
        fields(row, "id start end", "cue")
        key, begin, end = row["id"], row["start"], row["end"]
        require(identifier(key) and key not in cues and type(begin) is int and
                type(end) is int and 0 <= begin < end <= total, "invalid source cue")
        cues[key] = (begin, end)
    for a in plan["assets"]:
        fields(a, "id kind sha256", "asset")
        key = a["id"]
        require(identifier(key) and key not in assets and type(a["kind"]) is str and
                a["kind"] in ASSET_KINDS and digest(a["sha256"]), "invalid asset receipt")
        assets[key] = a["kind"]

    next_frame = 0
    prev_object, prev_layers = "", {}
    blocked = []
    for shot in plan["shots"]:
        fields(shot, "start end cue mode purpose explains object keep update asset_id", "shot")
        start, end, cue = shot["start"], shot["end"], shot["cue"]
        require(type(start) is int and type(end) is int and start == next_frame and
                start < end <= total, "shots must cover the input in order without gaps or overlap")
        next_frame = end
        require(identifier(cue) and cue in cues and cues[cue][0] <= start < cues[cue][1],
                "shot start is not bound to a source cue")
        mode, purpose, obj, asset = (shot[k] for k in ("mode", "purpose", "object", "asset_id"))
        keep = simple_ids(shot["keep"], "keep")
        require(type(shot["update"]) is dict and all(
            identifier(k) and identifier(v) for k, v in shot["update"].items()), "invalid layer update")
        update = shot["update"]
        require(type(shot["explains"]) is str, "explanation must be text")
        if mode == "keep_host":
            require((purpose, obj, asset, shot["explains"]) == ("", "", "", "") and
                    not keep and not update, "host shot cannot hide an evidence asset")
            prev_object, prev_layers = "", {}
            continue
        require(mode in ("show", "source_missing") and type(purpose) is str and purpose in PURPOSES and
                identifier(obj) and shot["explains"].strip(), "unknown shot action or no explanatory purpose")
        if mode == "source_missing":
            require(asset == "" and not keep and not update, "blocked shot cannot claim an asset or layers")
            blocked.append({"start": start, "cue": cue, "purpose": purpose, "object": obj})
            prev_object, prev_layers = "", {}
            continue
        require(identifier(asset) and asset in assets, "evidence shot has no declared asset")
        require(purpose != "show_source" or assets[asset] == "source_evidence",
                "illustration cannot stand in for a cited source")
        require(not (keep & update.keys()), "the same layer cannot be kept and updated")
        if obj == prev_object:
            require("identity" in keep and keep <= prev_layers.keys(),
                    "same object must keep its existing identity layer")
        else:
            require(not keep and "identity" in update, "new object must establish its identity layer")
        prev_layers = {k: prev_layers[k] for k in keep} | update
        require(set(prev_layers.values()) <= assets.keys(), "layer points to an undeclared asset")
        require(asset in prev_layers.values(), "evidence asset is not present on a layer")
        prev_object = obj
    require(next_frame == total, "shots do not cover end of input")
    return {"status": "blocked_missing_asset" if blocked else "plan_valid",
            "scope": "structural_dry_run_only", "shots": len(plan["shots"]), "blocked": blocked}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--db", required=True, type=Path)
    parser.add_argument("--plan", required=True, type=Path)
    args = parser.parse_args()
    try:
        plan = strict_json(args.plan.read_text(encoding="utf-8"))
        require(type(plan) is dict, "plan must be an object")
        with sqlite3.connect(args.db.resolve().as_uri() + "?mode=ro", uri=True) as conn:
            rules = load_rulebook(conn, plan.get("template_sha256"))
        result = check_plan(plan, rules)
    except (ValueError, OSError, sqlite3.Error) as exc:
        parser.exit(1, f"rejected: {exc}\n")
    print(json.dumps(result, ensure_ascii=False, sort_keys=True))
    return 2 if result["blocked"] else 0


if __name__ == "__main__":
    raise SystemExit(main())
