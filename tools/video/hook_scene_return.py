#!/usr/bin/env python3
"""Research-only plan: make a topical opening visual, then return its live speaker.

This standalone contract uses only target transcript timestamps and a pre-reviewed
illustration manifest. It does not read template media, draw video, or write SQLite.
The one observed opening establishes feasibility, not support for promotion.
"""
from __future__ import annotations

import argparse
from dataclasses import dataclass
import hashlib
import json
from pathlib import Path
import re
from urllib.parse import urlsplit

FPS = 30
OP = "hook_context_then_live_reentry"
OUTPUT_SCHEMA = "agentfactory.hook-scene-return-candidate/v1"
ASSET_SCHEMA = "agentfactory.reviewed-hook-illustrations/v1"
TOPIC = "sovereign_debt_risk"
DIGEST = re.compile(r"[0-9a-f]{64}\Z")
ASSET_ID = re.compile(r"[a-z0-9][a-z0-9_-]{0,62}\Z")
DEBT = re.compile(r"美债|国债|公债|主权债|政府债")
RISK = re.compile(r"金融危机|债务危机|崩盘|违约|爆雷")
QUESTION = re.compile(r"是不是|意味着|等于|难道|真会|真的|吗[？?。]?$")
FRAMING = re.compile(r"只盯|只看|只关注|只关心|只讨论|网上.{0,9}(?:在传|都说)|到处.{0,5}在传|只被.{0,8}吸引")
PIVOT = re.compile(r"但|其实|真正|更要紧|关键|并不是|不是|两回事|与其")
HOLDERS = re.compile(r"谁.{0,5}持有|债主|债权人|持有人|持有者|谁.{0,5}借钱给")
NEXT = re.compile(r"^(?:接下来|然后来看|先看|先说|按这张|这是.{0,9}的数据|这件事|那这件事)|(?:翻开|对照).{0,10}(?:账本|数据|统计|报告|原文)")
NO_DISCUSSION = re.compile(r"(?:不|不作|不做|不予|没有|并未)(?:讨论|分析|展开|回答|判断)|"
                           r"只(?:读|念|列|报)[^，。！？；]{0,12}(?:清单|标题|目录|提纲|资料|数字)")
LICENSES = frozenset(("CC0-1.0", "CC-BY-4.0", "Public-Domain", "owned-original"))
INSET_BOX = (0.26, 0.25, 0.48, 0.27)  # circular on portrait canvas, not source frame data


def require(condition, message):
    if not condition:
        raise ValueError(message)


def unique_pairs(pairs):
    result = {}
    for key, value in pairs:
        require(key not in result, f"duplicate key: {key}")
        result[key] = value
    return result


def strict_json(path):
    raw = path.read_bytes()
    require(len(raw) <= 2**20, "oversized JSON receipt")
    return json.loads(raw, object_pairs_hook=unique_pairs,
                      parse_constant=lambda _: require(False, "non-finite number"))


def sha(path):
    with path.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def matching_image_header(path):
    with path.open("rb") as f:
        head = f.read(16)
    kind = path.suffix.lower()
    if kind == ".png":
        return head.startswith(b"\x89PNG\r\n\x1a\n")
    if kind in (".jpg", ".jpeg"):
        return head.startswith(b"\xff\xd8\xff")
    return head[:4] == b"RIFF" and head[8:12] == b"WEBP"


@dataclass(frozen=True)
class Cue:
    start: int
    end: int
    text: str


@dataclass(frozen=True)
class Illustration:
    id: str
    sha256: str
    filename: str
    source_url: str
    license: str
    attribution: str


def cues_from_receipt(value, source_digest, duration_frames):
    require(isinstance(value, dict) and value.get("source_sha256") == source_digest,
            "narration receipt does not bind to this bare source")
    entries, rate = value.get("utterances"), value.get("sample_rate")
    require(isinstance(entries, list) and 1 <= len(entries) <= 2000
            and type(rate) is int and 8000 <= rate <= 192000,
            "expected numbered narration timing in samples")
    cues = []
    last_start = -1
    for item in entries:
        require(isinstance(item, dict), "invalid narration entry")
        a, b, text = (item.get(k) for k in ("voice_start_sample", "voice_end_sample", "text"))
        require(type(a) is int and type(b) is int and 0 <= a < b, "bad narration sample interval")
        start, end = (round(v * FPS / rate) for v in (a, b))
        require(last_start < start < end <= duration_frames, "bad cue frame interval or order")
        require(type(text) is str and 1 <= len(text.strip()) <= 512 and text.isprintable(),
                "invalid narration text")
        cues.append(Cue(start, end, text.strip()))
        last_start = start
    return cues


def verified_illustrations(value, root, denied):
    require(isinstance(value, dict) and value.get("schema") == ASSET_SCHEMA, "bad illustration schema")
    rows = value.get("illustrations")
    require(isinstance(rows, list) and len(rows) <= 32, "invalid illustration list")
    root = root.resolve(strict=True)
    result, ids, digests = [], set(), set()
    expected = {"id", "sha256", "filename", "source_url", "license", "attribution", "topic", "review", "role"}
    for row in rows:
        require(isinstance(row, dict) and row.keys() == expected
                and all(type(v) is str for v in row.values()), "bad illustration entry")
        key, digest, name = (row[k] for k in ("id", "sha256", "filename"))
        require(ASSET_ID.fullmatch(key) and DIGEST.fullmatch(digest), "invalid illustration id/hash")
        require(key not in ids and digest not in digests, "duplicate illustration id/content")
        ids.add(key)
        digests.add(digest)
        require(re.fullmatch(r"[a-zA-Z0-9_-]+\.(?:png|jpg|jpeg|webp)", name), "illustration must be a flat image")
        require(digest not in denied, "asset digest is the bare source or explicitly denied")
        asset = root / name
        # A containing directory alone is not permission to follow a replacement symlink.
        require(not asset.is_symlink() and asset.is_file() and asset.resolve().parent == root,
                "unsafe or missing illustration")
        require(asset.stat().st_size <= 20 * 1024 * 1024 and sha(asset) == digest,
                "illustration digest did not verify")
        require(matching_image_header(asset), "illustration bytes do not match the declared file type")
        locator = row["source_url"]
        if locator.startswith("local-procedural:sha256:"):
            origin_digest = locator.removeprefix("local-procedural:sha256:")
            origin = root / "illustration-origin.py"
            require(row["license"] == "owned-original" and DIGEST.fullmatch(origin_digest)
                    and not origin.is_symlink() and origin.is_file()
                    and origin.stat().st_size < 256 * 1024 and sha(origin) == origin_digest,
                    "local illustration needs its matching procedural source")
        else:
            parsed = urlsplit(locator)
            require(parsed.scheme == "https" and parsed.hostname and not parsed.username and not parsed.password,
                    "illustration needs an attribution URL")
        require(row["license"] in LICENSES and 3 <= len(row["attribution"].strip()) <= 200
                and row["attribution"].isprintable(), "illustration rights/credit receipt missing")
        # Receipts represent incoming independently curated approvals; this tool does
        # not authorize pictures or claim that any string is a valid grant of rights.
        if (row["topic"], row["review"], row["role"]) != (TOPIC, "approved", "non_evidentiary_illustration"):
            continue
        result.append(Illustration(key, digest, name, row["source_url"], row["license"], row["attribution"]))
    return result


def make_plan(cues, source_digest, duration_frames, assets):
    require(DIGEST.fullmatch(source_digest) and type(duration_frames) is int
            and 1 <= duration_frames <= FPS * 60 * 60, "invalid source identity or duration")
    require(cues and all(0 <= c.start < c.end <= duration_frames for c in cues)
            and all(a.start < b.start for a, b in zip(cues, cues[1:])), "invalid cue timeline")
    def keep(reason):
        return {"schema": OUTPUT_SCHEMA, "source_sha256": source_digest,
                "duration_frames": duration_frames, "fps": FPS, "status": "research_only",
                "promotion_allowed": False, "decision": "keep_host", "reason": reason,
                "shots": [{"start": 0, "end": duration_frames, "op": "keep_host"}]}
    if cues[0].start > 3 * FPS:
        return keep("no_opening_unit")
    # Clip positions are inferred from the target sentence boundaries. In
    # particular, a long opening line is never internally cut at a guessed word.
    if len(cues) < 4:
        return keep("incomplete_opening_unit")
    question, framing, pivot, end = cues[:4]
    if not (DEBT.search(question.text) and RISK.search(question.text) and QUESTION.search(question.text)):
        return keep("no_supported_opening_question")
    if any(NO_DISCUSSION.search(c.text) for c in (question, framing, pivot)):
        return keep("declared_reading_list_or_no_analysis")
    if not FRAMING.search(framing.text) or not (PIVOT.search(pivot.text) and HOLDERS.search(pivot.text)):
        return keep("missing_framing_or_holder_reframe")
    if not NEXT.search(end.text):
        return keep("no_supported_exit_clause")
    if (question.end > framing.start + 6 or framing.end > pivot.start + 6 or pivot.end > end.start + 6
            or any(b.start - a.end > FPS for a, b in zip(cues[:3], cues[1:4]))):
        return keep("discontinuous_opening_unit")
    if framing.start - question.start < 18 or pivot.start - framing.start < 24 or end.start - pivot.start < 60:
        return keep("insufficient_independent_state_dwell")
    if len(assets) != 1:
        return keep("missing_or_ambiguous_verified_topic_asset")
    asset = assets[0]
    reference = dict(id=asset.id, sha256=asset.sha256)
    return {
        "schema": OUTPUT_SCHEMA, "source_sha256": source_digest, "duration_frames": duration_frames,
        "fps": FPS, "status": "research_only", "promotion_allowed": False,
        "decision": OP,
        "anchors": {"question": 0, "framing": 1, "reframe": 2, "next_topic": 3},
        "asset": {**reference, "filename": asset.filename, "source_url": asset.source_url,
                  "license": asset.license, "attribution": asset.attribution,
                  "role": "non_evidentiary_illustration"},
        "shots": [
            {"start": 0, "end": framing.start, "op": "keep_host"},
            {"start": framing.start, "end": pivot.start, "op": "illustrative_backdrop", "asset": reference},
            {"start": pivot.start, "end": end.start, "op": "live_host_over_same_backdrop", "asset": reference,
             "overlay": {"media_sha256": source_digest, "sample": "same_source_frame",
                         "shape": "circle", "xywh": list(INSET_BOX)}},
            {"start": end.start, "end": duration_frames, "op": "keep_host"},
        ],
    }


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--source", required=True, type=Path)
    p.add_argument("--duration-frames", required=True, type=int)
    p.add_argument("--narration", required=True, type=Path)
    p.add_argument("--assets", required=True, type=Path)
    p.add_argument("--asset-dir", required=True, type=Path)
    p.add_argument("--deny-sha", action="append", default=[])
    p.add_argument("--out", required=True, type=Path)
    a = p.parse_args()
    try:
        source = sha(a.source)
        require(all(DIGEST.fullmatch(x) for x in a.deny_sha), "invalid denied digest")
        require(source not in a.deny_sha, "bare source digest is explicitly denied")
        cues = cues_from_receipt(strict_json(a.narration), source, a.duration_frames)
        assets = verified_illustrations(strict_json(a.assets), a.asset_dir, {source, *a.deny_sha})
        result = make_plan(cues, source, a.duration_frames, assets)
        with a.out.open("x", encoding="utf-8") as out:
            json.dump(result, out, ensure_ascii=False, indent=2)
            out.write("\n")
    except (ValueError, OSError) as e:
        p.exit(1, f"hook research plan not written: {e}\n")


if __name__ == "__main__":
    main()
