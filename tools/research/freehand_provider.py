"""Run FreeHand in Docker or explicitly trusted native mode, or accept external research.

Operator-owned request only. Native mode executes model-selected commands on the
host; it is not a sandbox. External mode launches no agent. All results are
research candidates, not verified skills.
"""
import argparse
import contextlib
import fcntl
import hashlib
import json
import os
from pathlib import Path
import re
import signal
import sys
import subprocess
import time
import uuid

UPSTREAM = "67a968330f376e5b3791e2778caf27cd908c5781"
VERSION = "0.1.5"
SID = re.compile(r"[0-9]{8}-[0-9]{6}-[0-9a-f]{6}")
IMAGE = re.compile(r"sha256:[0-9a-f]{64}")
DOCKER = ["/usr/bin/docker", "--host", "unix:///var/run/docker.sock"]
LOG_LIMIT = 32 << 20


class Interrupted(Exception):
    pass


def interrupt(_signum, _frame):
    raise Interrupted("operator_cancelled")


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


def parse_events(path, resume=None):
    session = result = None
    counts = {"model_call": 0, "tool_start": 0, "tool_end": 0}
    with Path(path).open("rb") as f:
        for line in f:
            require(len(line) <= 4 << 20, "oversized event")
            e = json.loads(line)
            require(type(e) is dict and type(e.get("type")) is str and result is None, "invalid event stream")
            kind = e["type"]
            if session is None:
                require(kind == "session" and e.get("schema") == 1 and e.get("version") == VERSION
                        and isinstance(e.get("id"), str) and SID.fullmatch(e["id"])
                        and e.get("resumed") is (resume is not None), "unexpected FreeHand session event")
                session = e["id"]
                require(resume is None or session == resume, "wrong resumed session")
            elif kind == "session":
                raise ValueError("duplicate session event")
            elif kind == "result":
                require(Path(e.get("session", "")).name == session and isinstance(e.get("status"), str),
                        "result session mismatch")
                result = e
            elif kind in counts:
                counts[kind] += 1
    require(session is not None and result is not None, "incomplete event stream")
    # A result with status stopped_max_turns or stopped_max_cost may exit 0.
    # Only completed replies are eligible to be considered research candidates.
    return {"session_id": session, "upstream_status": result["status"], "model": result.get("model"),
            "event_counts": counts, "completed": result["status"] in ("done", "replied")}


def docker_command(r, p, name, resume, uid, gid):
    require(uid > 0, "run as an ordinary non-root operator")
    cmd = DOCKER + ["run", "--rm", "--interactive", "--pull=never", "--name", name,
        "--network", "bridge" if r["allow_network"] else "none", "--read-only",
        "--cap-drop", "ALL", "--security-opt", "no-new-privileges=true",
        "--pids-limit", "256", "--memory", "4g", "--cpus", "2",
        "--user", f"{uid}:{gid}", "--tmpfs", "/tmp:rw,nosuid,nodev,size=512m",
        "--env", "HOME=/tmp", "--env", "FREEHAND_HOME=/freehand-home",
        "--workdir", "/work"]
    for key, target in (("input", "/input"), ("work", "/work"), ("home", "/freehand-home")):
        cmd += ["--mount", f"type=bind,src={p[key]},dst={target}" + (",readonly" if key == "input" else "")]
    cmd += [r["image"]]
    if resume:
        cmd += ["--resume", resume]
    return cmd + ["--json", "-p", "-"]


def run(request):
    r = read_json(request)
    p = validate_request(r)
    from research_backend import backend, identity_for, native_command, native_cleanup, run_external
    mode = backend(r)
    if mode == "external":
        return run_external(r, p)
    uid, gid = os.getuid(), os.getgid()
    require(uid > 0, "run as an ordinary non-root operator")
    if mode == "docker":
        require(Path(DOCKER[0]).is_file(), "local Docker CLI not installed")
    identity = identity_for(r, p)
    resume = None
    if r.get("prior_receipt"):
        prior = Path(r["prior_receipt"]).resolve(strict=True)
        require(all(disjoint(prior, p[k]) for k in ("input", "work", "home", "output")),
                "prior receipt must be host-owned")
        old = read_json(prior)
        require(old.get("schema") == "agentfactory.freehand-run/v1" and old.get("identity") == identity
                and old.get("cleanup_confirmed") is True and isinstance(old.get("session_id"), str)
                and SID.fullmatch(old["session_id"]), "resume evidence mismatch")
        resume = old["session_id"]
    with contextlib.ExitStack() as stack:
        # Separate FreeHand homes/workspaces per study; no concurrent writers.
        for path in sorted((p["home"], p["work"])):
            fd = os.open(path, os.O_RDONLY | os.O_DIRECTORY)
            stack.callback(os.close, fd)
            fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
        prepared = None
        if "media_verification" in r:
            from media_research_gate import prepare
            prepared = prepare(r["media_verification"], p["input"], p["work"])
        p["output"].mkdir(mode=0o700)
        out = p["output"]
        name = "af-freehand-" + uuid.uuid4().hex
        started = time.monotonic()
        # No ambient API keys, proxies, Docker context or SSH agent.
        env = {"PATH": "/usr/local/bin:/usr/bin:/bin", "HOME": str(Path.home()), "LANG": "C.UTF-8"}
        if mode == "native":
            env.update(HOME=str(p["home"]), FREEHAND_HOME=str(p["home"]))
        receipt = {"schema": "agentfactory.freehand-run/v1", "upstream_commit": UPSTREAM,
                   "backend": mode, "isolation": "docker" if mode == "docker" else "trusted_host_not_sandboxed",
                   "identity": identity, "task_sha256": hash_file(p["task"]),
                   "resumed_from": resume, "network_enabled": r["allow_network"],
                   "status": "failed", "promotion_allowed": False, "cleanup_confirmed": False}
        reason = ""
        rc = None
        with p["task"].open("rb") as task, (out/"events.jsonl").open("xb") as events, (out/"stderr.log").open("xb") as stderr:
            proc = None
            try:
                command = docker_command(r, p, name, resume, uid, gid) if mode == "docker" else native_command(r, resume)
                proc = subprocess.Popen(command, stdin=task, stdout=events,
                                        stderr=stderr, env=env,
                                        cwd=p["work"] if mode == "native" else None,
                                        start_new_session=mode == "native")
                while proc.poll() is None:
                    if time.monotonic() - started >= r["timeout_seconds"]:
                        reason = "wall_clock_budget_exceeded"
                        break
                    if max(os.fstat(events.fileno()).st_size, os.fstat(stderr.fileno()).st_size) > LOG_LIMIT:
                        reason = "log_budget_exceeded"
                        break
                    time.sleep(0.1)
                rc = proc.poll()
            except Interrupted:
                reason = "operator_cancelled"
            except OSError:
                reason = mode + "_start_failed"
            finally:
                if mode == "native":
                    receipt["cleanup_confirmed"] = native_cleanup(proc)
                else:
                    if proc is not None:
                        if proc.poll() is None:
                            proc.kill()
                        proc.wait()
                    # A killed Docker client does not imply that its container stopped.
                    try:
                        clean = subprocess.run(DOCKER + ["rm", "-f", name], env=env, capture_output=True, timeout=20)
                        receipt["cleanup_confirmed"] = (clean.returncode == 0 or b"No such container" in clean.stderr)
                    except (OSError, subprocess.SubprocessError):
                        pass
        if max((out/"events.jsonl").stat().st_size, (out/"stderr.log").stat().st_size) > LOG_LIMIT:
            reason = "log_budget_exceeded"
        if not reason:
            try:
                receipt.update(parse_events(out/"events.jsonl", resume))
            except (ValueError, TypeError, OSError):
                reason = "invalid_or_incomplete_upstream_events"
        if not reason and rc == 0 and receipt.get("completed") and receipt["cleanup_confirmed"] and input_manifest(p["input"]) == identity["input_sha256"] and hash_file(p["task"]) == receipt["task_sha256"]:
            receipt["status"] = "completed_candidate"
        else:
            receipt["reason"] = reason or "upstream_stopped_or_failed_or_input_changed"
        if receipt["status"] == "completed_candidate" and prepared is not None:
            try:
                from media_research_gate import capture
                receipt["media_verification"] = capture(prepared, p["input"], p["work"], out)
            except (ValueError, TypeError, OSError):
                receipt["status"] = "failed"
                receipt["reason"] = "media_evidence_capture_failed"
        receipt.update(exit_code=rc, elapsed_seconds=round(time.monotonic()-started, 3),
                       events_sha256=hash_file(out/"events.jsonl"), stderr_sha256=hash_file(out/"stderr.log"))
        with (out/"receipt.json").open("x", encoding="utf-8") as f:
            json.dump(receipt, f, indent=2, ensure_ascii=False, allow_nan=False)
        return receipt


def verify_run(request, receipt):
    r = read_json(request)
    p = validate_request(r, existing_output=True)
    require("media_verification" in r, "operator media gate required")
    require(receipt == read_json(p["output"] / "receipt.json"), "host receipt differs from DAG output")
    from research_backend import backend, identity_for, verify_external
    require(receipt["identity"] == identity_for(r, p), "research identity changed")
    require(receipt.get("task_sha256") == hash_file(p["task"]), "task changed")
    if backend(r) == "external":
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
    signal.signal(signal.SIGTERM, interrupt)
    signal.signal(signal.SIGINT, interrupt)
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
