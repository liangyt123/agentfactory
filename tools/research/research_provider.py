"""Trusted local research handoff. No autonomous agent subprocess or model API."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import sys

def require(ok, message):
    if not ok:
        raise ValueError(message)


def read_json(path, limit=128 << 10):
    with Path(path).open("rb") as f:
        raw = f.read(limit + 1)
    require(len(raw) <= limit, "JSON exceeds limit")
    return json.loads(raw)


def hash_file(path):
    h = hashlib.sha256()
    with Path(path).open("rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def canonical_hash(value):
    return hashlib.sha256(json.dumps(value, sort_keys=True, separators=(",", ":"),
                                    ensure_ascii=False, allow_nan=False).encode()).hexdigest()


def disjoint(a, b):
    return a != b and a not in b.parents and b not in a.parents


def input_manifest(root):
    records = []
    total = 0
    for base, dirs, files in os.walk(root, followlinks=False):
        dirs.sort()
        files.sort()
        for name in dirs + files:
            p = Path(base) / name
            require(not p.is_symlink(), "input symlinks are not allowed")
            if p.is_dir():
                continue
            require(p.is_file() and len(records) < 4096, "unsupported input inventory")
            total += p.stat().st_size
            require(total <= 4 << 30, "input inventory exceeds 4 GiB")
            records.append([str(p.relative_to(root)), p.stat().st_size, hash_file(p)])
    return canonical_hash(records)


def validate_request(r, existing_output=False):
    from research_backend import validate_backend
    validate_backend(r)
    required = {"input", "work", "home", "task", "output", "timeout_seconds", "allow_network"}
    require(required <= r.keys(), "missing operator request fields")
    paths = {}
    for key in ("input", "work", "home", "task", "output"):
        require(type(r[key]) is str and Path(r[key]).is_absolute() and "," not in r[key] and "\n" not in r[key],
                "absolute unambiguous paths required")
        p = Path(r[key])
        if key == "output":
            require(not p.is_symlink() and (p.is_dir() if existing_output else not p.exists()),
                    "existing host output directory required" if existing_output else "new output directory required")
            paths[key] = p.parent.resolve(strict=True) / p.name
        else:
            require(not p.is_symlink(), "symlink root is not allowed")
            paths[key] = p.resolve(strict=True)
    mounts = [paths[k] for k in ("input", "work", "home")]
    for i, p in enumerate(mounts):
        require(p.is_dir() and p not in (Path("/"), Path.home().resolve()), "explicit dedicated directory required")
        require(all(disjoint(p, q) for q in mounts[i+1:]), "mounts must be separate")
        require(disjoint(p, paths["output"]) and disjoint(p, paths["task"]), "host evidence must be outside agent mounts")
    require(disjoint(paths["output"], paths["task"]) and paths["task"].is_file()
            and 0 < paths["task"].stat().st_size <= 128 << 10, "invalid task")
    require(type(r["timeout_seconds"]) is int and 10 <= r["timeout_seconds"] <= 3600, "invalid wall-clock budget")
    require(type(r["allow_network"]) is bool, "explicit network decision required")
    if "media_verification" in r:
        from media_research_gate import validate_spec
        validate_spec(r["media_verification"], paths["input"])
    return paths


def run(request):
    from research_backend import run_external
    r = read_json(request)
    return run_external(r, validate_request(r))


def verify_run(request, receipt):
    r = read_json(request)
    p = validate_request(r, existing_output=True)
    require("media_verification" in r, "operator media gate required")
    require(receipt == read_json(p["output"] / "receipt.json"), "host receipt differs from DAG output")
    from research_backend import identity_for, verify_external
    require(receipt["identity"] == identity_for(r, p), "research identity changed")
    require(receipt.get("task_sha256") == hash_file(p["task"]), "task changed")
    verify_external(receipt, p["output"])
    from media_research_gate import replay
    return replay(receipt, r["media_verification"], p["input"], p["output"])


def main():
    # -I excludes the script directory. Only the explicitly trusted sibling
    # modules are added; never put agent workspace on the import path.
    sys.path.insert(0, str(Path(__file__).resolve().parent))
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--request", required=True, type=Path)
    modes = ap.add_mutually_exclusive_group()
    modes.add_argument("--verify-media", action="store_true", help="replay the host-frozen evidence from a completed DAG receipt")
    modes.add_argument("--prepare-external", action="store_true", help="measure local source for a file-based external agent handoff")
    args = ap.parse_args()
    if args.prepare_external:
        from research_backend import prepare_external
        r = read_json(args.request)
        print(json.dumps(prepare_external(r, validate_request(r)), ensure_ascii=False, allow_nan=False))
        return 0
    if args.verify_media:
        raw = sys.stdin.buffer.read((32 << 10) + 1)
        require(0 < len(raw) <= 32 << 10, "invalid DAG receipt size")
        print(json.dumps(verify_run(args.request, json.loads(raw)), ensure_ascii=False, allow_nan=False))
        return 0
    receipt = run(args.request)
    # Never stream model-generated shell output into the host DAG.
    print(json.dumps(receipt, ensure_ascii=False, allow_nan=False))
    return 0 if receipt["status"] == "completed_candidate" else 2


if __name__ == "__main__":
    raise SystemExit(main())
