"""Validate the same evidence at promotion and at Function Call retrieval."""

import hashlib
import json


def validate_delivery(root, verdict, movie_sha):
    def digest(name):
        path = root / name
        if path.is_symlink() or not path.is_file():
            raise ValueError("missing evidence: " + name)
        with path.open("rb") as stream:
            return hashlib.file_digest(stream, "sha256").hexdigest()

    def load(name):
        return json.loads((root / name).read_bytes())

    if (
        digest("visual.json") != verdict.get("manifest")
        or load("verdict.json") != verdict
    ):
        raise ValueError("review not bound to manifest")
    manifest = load("visual.json")
    identity = manifest["identity"]
    if identity["pending-review.mp4"] != movie_sha:
        raise ValueError("different movie")
    for name in (
        "project.json",
        "rule.json",
        "decoded.json",
        "result.json",
        "director.yaml",
    ):
        if digest(name) != identity[name]:
            raise ValueError("changed evidence: " + name)
    if (root / "narrative.yaml").exists() and "narrative.yaml" not in identity:
        raise ValueError("missing bound policy")
    if "narrative.yaml" in identity:
        if (
            load("narrative.yaml").get("version") != 2
            or manifest.get("quality", {}).get("status") != "verified"
        ):
            raise ValueError("missing quality review")
        r = load("result.json")
        if (
            r["soundcheck"]["failed"]
            or r["soundcheck"].get("continuity") != digest("speech-continuity.json")
            or load("speech-continuity.json")["missing_ms"]
            or r["soundcheck"]["digest"] != digest("audio-seconds.json")
            or r["verification"] != load("verification.json")
            or r["verification"]["frames"] != load("decoded.json")["decoded"]
            or r["sha"] != movie_sha
        ):
            raise ValueError("incomplete master evidence")
        for item in manifest["quality"]["media"]:
            if "/" in item["file"] or digest(item["file"]) != item["sha"]:
                raise ValueError("asset changed after review")
        for name in ("narrative.yaml", "audio-seconds.json", "verification.json", "speech-continuity.json"):
            if digest(name) != identity[name]:
                raise ValueError("changed production evidence")
        if not manifest.get("shot_comparison") or len(
            manifest["shot_comparison"]
        ) != len(manifest["scenes"]):
            raise ValueError("missing per-shot evidence")
    decoded = load("decoded.json")
    if decoded["failures"] or decoded["decoded"] <= 0 or decoded["sampled"] <= 0:
        raise ValueError("decoded checks failed")
    sheets = manifest["sheets"]
    count = 1 + max(0, len(sheets) - 16 + 14) // 15
    reviews, receipts = verdict.get("batches", []), verdict.get("receipts", [])
    if (
        not sheets
        or (len(manifest["sampled"]) + 11) // 12 != len(sheets)
        or len(reviews) != count
        or len(receipts) != count
        or verdict["result"]["status"] != "accept"
        or any(v["status"] != "accept" or not v["summary"].strip() for v in reviews)
        or len({r["request_sha256"] for r in receipts}) != count
        or any(r.get("replayed") or not r.get("response_sha256") for r in receipts)
    ):
        raise ValueError("incomplete or rejected visual review")
    for i, expected in enumerate(sheets):
        if digest(f"sheet-{i:02d}.jpg") != expected:
            raise ValueError("changed visual evidence")
