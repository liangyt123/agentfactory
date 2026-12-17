#!/usr/bin/env python3
"""Inventory source-bound template discovery evidence. No readiness or transfer score."""
import argparse
import hashlib
import json
import math
from pathlib import Path
import re


SCHEMAS = {
    "discovery": "agentfactory.template-discovery/v1",
    "middle": "agentfactory.rabbit-reference-middle-neighbor-evidence/v1",
    "late": "agentfactory.rabbit-reference-later-body-card-evidence/v1",
    "audio": "agentfactory.private-template-audio-anchor-study/v1",
    "style": "agentfactory.template-style-observations/v1",
}
MAX_INPUT = 16 << 20


def _sha(value):
    return isinstance(value, str) and re.fullmatch(r"[a-f0-9]{64}", value) is not None


def _count(value, minimum=0):
    if type(value) is not int or value < minimum:
        raise ValueError("invalid observation count")
    return value


def _number(value):
    if type(value) not in (int, float) or not math.isfinite(value):
        raise ValueError("invalid observation number")
    return value


def _read(role, path):
    with path.open("rb") as stream:
        raw = stream.read(MAX_INPUT + 1)
    if len(raw) > MAX_INPUT:
        raise ValueError(f"{role}: JSON exceeds byte limit")
    doc = json.loads(raw)
    if not isinstance(doc, dict) or doc.get("schema") != SCHEMAS[role]:
        raise ValueError(f"{role}: unsupported observation schema")
    if role == "middle":
        source = doc["source"]["reference_sha256"]
    elif role == "late":
        source = doc["source"]["sha256"]
    else:
        source = doc["source_sha256"]
    if not _sha(source):
        raise ValueError(f"{role}: invalid source digest")
    return doc, {"schema": SCHEMAS[role], "source_sha256": source,
                 "json_sha256": hashlib.sha256(raw).hexdigest()}


def _witness(role, pointer):
    return {"input": role, "pointer": pointer}


def _item(evidence, scope, gap, *, measured=False):
    return {"status": "measured" if measured else "partial" if evidence else "unknown",
            "evidence": evidence, "scope": scope if evidence else None, "next_evidence": gap}


def _axis(**items):
    states = {entry["status"] for entry in items.values()}
    status = next(iter(states)) if len(states) == 1 else "partial"
    return {"status": status, "items": items}


def _style_inventory(doc, rate, samples, cue_hash):
    style_cues = doc["asr_sha256"]
    if style_cues is not None and (not _sha(style_cues) or (cue_hash and cue_hash != style_cues)):
        raise ValueError("style: ASR input digest mismatch")
    if doc["visual_sample_hz"] != rate or abs(_number(doc["sample_seconds"]) - samples / rate) > 1e-6:
        raise ValueError("style: sample clock differs from discovery")
    rows = doc["windows"]
    if not isinstance(rows, list) or not rows:
        raise ValueError("style: missing observation windows")
    pointers, position = {}, 0
    counts = {"windows": len(rows), "audio_windows": 0, "asr_windows": 0}

    def remember(kind, idx, field):
        pointers.setdefault(kind, [_witness("style", f"/windows/{idx}/{field}")])

    def quant(values):
        if not isinstance(values, list) or len(values) != 3:
            raise ValueError("style: expected p10/p50/p90 observation")
        lo, middle, hi = map(_number, values)
        if not lo <= middle <= hi:
            raise ValueError("style: unordered percentiles")

    for idx, row in enumerate(rows):
        end = position + _count(row["samples"], 1)
        if (abs(_number(row["start_s"]) - position / rate) > 1e-6 or
                abs(_number(row["end_s"]) - end / rate) > 1e-6):
            raise ValueError("style: discontinuous observation windows")
        position = end
        visual = row["visual"]
        for key in ("luma_percentiles", "saturation_range_percentiles", "red_minus_blue_percentiles",
                    "sampled_luma_span_percentiles"):
            quant(visual[key])
        remember("palette", idx, "visual")
        remember("contrast", idx, "visual/sampled_luma_span_percentiles")
        bands = visual["adjacent_rgb_delta_each_height_quartile"]
        if not isinstance(bands, list) or len(bands) != 4:
            raise ValueError("style: expected four motion bands")
        for band in bands:
            if band is not None:
                quant(band)
                remember("motion", idx, "visual/adjacent_rgb_delta_each_height_quartile")
        if row["audio"] is not None:
            quant(row["audio"]["rms_dbfs_percentiles"])
            _number(row["audio"]["peak_dbfs"])
            remember("mix", idx, "audio")
            counts["audio_windows"] += 1
        if row["asr"] is not None:
            _count(row["asr"]["overlapping_asr_cues"])
            if not style_cues or not 0 <= _number(row["asr"]["cue_fraction"]) <= 1:
                raise ValueError("style: unattributed or invalid ASR timing")
            remember("cue", idx, "asr")
            counts["asr_windows"] += 1
    if position != samples:
        raise ValueError("style: observation windows do not cover sample span")
    return pointers, counts


def build_report(discovery, *, middle=None, late=None, audio=None, style=None):
    """Read supported, same-source observation JSONs and report what each actually covers."""
    docs, refs = {}, {}
    for role, path in (("discovery", discovery), ("middle", middle), ("late", late), ("audio", audio), ("style", style)):
        if path is not None:
            docs[role], refs[role] = _read(role, Path(path))
            if refs[role]["source_sha256"] != refs["discovery"]["source_sha256"]:
                raise ValueError(f"{role}: template source digest mismatch")
    d = docs["discovery"]
    rate = _count(d["analysis_rate"], 1)
    samples = _count(d["analyzed_samples"], 7)
    events = _count(d["changed_events"])
    controls = _count(d["quiet_controls"])
    block_seconds = _count(d["discovery_seconds"], 1)
    if events + controls > samples:
        raise ValueError("discovery: events and quiet controls exceed sample count")
    duration = samples / rate  # sampled coverage, not a container duration
    candidates = d["candidates"]
    if not isinstance(candidates, list) or any(
        not isinstance(row, dict) or row.get("trigger") != "unknown" or row.get("recipe_status") != "not_executable"
        for row in candidates
    ):
        raise ValueError("discovery: expected research-only pattern candidates")
    cue_hash = d["asr_sha256"]
    if cue_hash is not None and not _sha(cue_hash):
        raise ValueError("discovery: invalid ASR input digest")
    change = [_witness("discovery", "/changed_events")]
    clock = [_witness("discovery", "/analyzed_samples"), _witness("discovery", "/analysis_rate")]
    style_evidence, style_counts = (_style_inventory(docs["style"], rate, samples, cue_hash)
                                    if "style" in docs else ({}, None))
    cue = [_witness("discovery", "/asr_sha256")] if cue_hash else []
    if cue:
        for idx, candidate in enumerate(candidates):
            for category in ("train_examples", "holdout_examples", "quiet_controls_at_same_cue_relation"):
                rows = candidate.get(category, [])
                if not isinstance(rows, list) or any(not isinstance(row, dict) for row in rows):
                    raise ValueError("discovery: invalid cue witness examples")
                match = next((i for i, row in enumerate(rows)
                              if row.get("cue_relation") in ("inside_cue", "near_cue_boundary")), None)
                if match is not None:
                    cue.append(_witness("discovery", f"/candidates/{idx}/{category}/{match}/cue_relation"))
    windows, layout, motion, transition, notions = [], [], [], [], []
    for role, key in (("middle", "target_seconds"), ("late", "target")):
        if role not in docs:
            continue
        study = docs[role]
        span = study["coverage"][key]
        rows = study["observations"]
        if (not isinstance(span, list) or len(span) != 2 or
                not 0 <= _number(span[0]) < _number(span[1]) <= duration + 1 / rate or
                not isinstance(rows, list) or any(not isinstance(row, dict) for row in rows)):
            raise ValueError(f"{role}: invalid observation window or entries")
        windows.append({"input": role, "target_seconds": span, "observations": len(rows)})
        for idx, row in enumerate(rows):
            base = f"/observations/{idx}/"
            for group, fields in ((layout, ("visual_identity", "speaker")), (notions, ("semantic_before",)),
                                  (motion, ("motion", "phases")), (transition, ("entry", "exit", "phases"))):
                field = next((name for name in fields if row.get(name)), None)
                if field:
                    group.append(_witness(role, base + field))

    audio_carrier, audio_levels = [], []
    audio_metrics = None
    if "audio" in docs:
        study = docs["audio"]
        mix = study["audio"]
        anchors = study["anchors"]
        gaps = mix["codec_presentation_discontinuities"]
        if (not isinstance(anchors, list) or any(not isinstance(row, dict) for row in anchors) or
                not isinstance(gaps, list) or not _sha(mix["decoded_stereo_s16le_sha256"])):
            raise ValueError("audio: invalid source-bound measurement")
        seconds = _number(mix["decoded_duration_seconds"])
        if not 0 < seconds <= duration + 1 / rate:
            raise ValueError("audio: decoded duration exceeds source coverage")
        audio_metrics = {"decoded_seconds": seconds,
                         "packets": _count(mix["codec_packet_count"], 1),
                         "presentation_discontinuities": len(gaps), "anchors": len(anchors),
                         "decoded_pcm_sha256": mix["decoded_stereo_s16le_sha256"]}
        audio_carrier = [_witness("audio", "/audio/codec_presentation_discontinuities")]
        for idx, row in enumerate(anchors):
            levels = row.get("levels", [])
            if not isinstance(levels, list) or any(not isinstance(level, dict) for level in levels):
                raise ValueError("audio: invalid anchor levels")
            for level in levels:
                _number(level["before_rms_dbfs"])
                _number(level["after_rms_dbfs"])
            if levels:
                audio_levels.append(_witness("audio", f"/anchors/{idx}/levels"))

    axes = {
        "semantic": _axis(
            triggers=_item(notions, "Selected semantic notes; not causal triggers.",
                           "Bind prior speech, observed effect, matched quiet controls and a new-source test."),
            object_roles=_item(layout, "Selected visual identities/roles; not complete or objectively tracked roles.",
                               "Annotate and verify who/what, editorial role, and appearance/exit per shot."),
            source_rights=_item([], None, "Record per-asset original source, permission/license, and intended use."),
        ),
        "spatial": _axis(
            regional_rgb_change=_item(change + clock, "Sampled upper/middle/lower RGB deltas; excludes bottom caption lane.",
                                      "Compare against full-sized, source-bound region masks.", measured=True),
            layout=_item(layout, "Selected visual roles or presenter windows, not a complete layout map.",
                         "Measure normalized boxes, depth, occlusion, safe zones, and reflow."),
            motion=_item(motion + change + style_evidence.get("motion", []),
                         "Observed sample changes and any supplied scoped motion notes.",
                         "Track trajectories, easing, pauses, and camera/layer motion at source cadence."),
            transitions=_item(transition + change, "Candidate change boundaries and any inspected entry/exit windows.",
                              "Frame-review cut, dissolve, wipe and object-motion alternatives with negatives."),
        ),
        "color": _axis(
            palette=_item(style_evidence.get("palette", []), "Sampled luma, saturation and red/blue distributions; no asset palette.",
                          "Extract source-bound RGB palettes from role/region masks; RGB deltas are not palettes."),
            contrast=_item(style_evidence.get("contrast", []), "Sampled luma spans, not foreground/background readability.",
                           "Measure text/graphic foreground against actual animated backgrounds."),
        ),
        "captions": _axis(
            cue_context=_item(cue + style_evidence.get("cue", []),
                              "ASR timing/provenance and any witnessed cue relation; not on-screen or audio alignment.",
                              "Verify cue boundaries against actual speech and on-screen captions."),
            on_screen=_item([], None, "OCR and frame-review caption line breaks, typography, position, and visibility."),
        ),
        "audio": _axis(
            carrier=_item(audio_carrier, "Measured packet continuity of the encoded source mix.",
                          "Verify audible perception and sync separately from packet continuity.", measured=bool(audio_carrier)),
            mix=_item(audio_levels + style_evidence.get("mix", []),
                      "Composite-audio levels at supplied anchors/windows, not a stem or mix design.",
                      "Measure voice/background balance and time-varying gain with source-bound labels."),
            music=_item([], None, "Identify verified music segments, beat grid, relative gain and permissions."),
            sound_effects=_item([], None, "Confirm audible SFX with onset, role, counterexample and permitted source."),
        ),
        "rhythm": _axis(
            change_cadence=_item(change + clock, "Sampled event count and observation clock; not an editorial rhythm model.",
                                 "Measure frame-accurate shot/beat durations and their distribution.", measured=True),
            structure=_item(notions, "Only selected narrative windows; no validated chapter structure.",
                            "Annotate opening/body/turn/close and cross-check pauses, cadence and role changes."),
        ),
    }
    return {"schema": "agentfactory.template-coverage-inventory/v1", "scope": "research_only",
            "source_sha256": refs["discovery"]["source_sha256"], "inputs": refs, "axes": axes,
            "observations": {"samples": samples, "analysis_rate": rate, "sample_span_seconds": duration,
                             "changed_events": events, "quiet_controls": controls, "block_seconds": block_seconds,
                             "candidate_patterns": len(candidates), "scoped_windows": windows, "audio": audio_metrics,
                             "style": style_counts},
            "limitations": ["Measured applies only to the stated observation, never production readiness.",
                            "Reserved same-video blocks are not an independent-source holdout.",
                            "No rule was certified, released or written to SQLite by this report."]}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--discovery", required=True, type=Path)
    for role in ("middle", "late", "audio", "style"):
        parser.add_argument(f"--{role}", type=Path)
    try:
        report = build_report(**vars(parser.parse_args()))
        print(json.dumps(report, ensure_ascii=False, allow_nan=False, indent=2))
    except (KeyError, TypeError, ValueError, OSError, OverflowError) as exc:
        parser.exit(1, f"coverage rejected: {exc}\n")


if __name__ == "__main__":
    main()
