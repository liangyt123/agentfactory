"""Operator-selected research backends; external mode executes no agent."""
import contextlib
import fcntl
import hashlib
import json
import os
from pathlib import Path
import re
import signal
import time
import uuid

from freehand_provider import disjoint, hash_file, input_manifest, require

COMMON = {"input", "work", "home", "task", "output", "timeout_seconds", "allow_network", "backend", "media_verification"}
EXTERNAL_SCHEMA = "agentfactory.research-run/v1"
REQUEST = "external-request.json"
CANDIDATE = "candidate.json"


def backend(r):
    return r.get("backend", "docker")


def validate_backend(r):
    require(type(r) is dict, "invalid operator request")
    mode = backend(r)
    if mode == "docker":
        require(r.keys() <= COMMON | {"image", "prior_receipt"}, "invalid Docker request fields")
        require(isinstance(r.get("image"), str) and re.fullmatch(r"sha256:[0-9a-f]{64}", r["image"]), "immutable local Docker image required")
    elif mode == "native":
        require(r.keys() <= COMMON | {"native_executable", "native_sha256", "allow_native_host_execution", "prior_receipt"}, "invalid native request fields")
        require(r.get("allow_native_host_execution") is True and r.get("allow_network") is True,
                "native requires explicit host execution and network-risk consent; no sandbox")
        exe = r.get("native_executable")
        require(type(exe) is str and Path(exe).is_absolute(), "absolute trusted FreeHand executable required")
        exe = Path(exe)
        require(exe.is_file() and exe == exe.resolve(strict=True) and os.access(exe, os.X_OK), "regular executable without symlinks required")
        require(r.get("native_sha256") == hash_file(exe), "native executable hash mismatch")
        for name in ("input", "work", "home"):
            if name in r and type(r[name]) is str:
                require(disjoint(exe, Path(r[name]).resolve()), "executable must be outside agent directories")
    elif mode == "external":
        require(r.keys() <= COMMON, "invalid external request fields")
        require(r.get("allow_network") is False and "media_verification" in r, "external mode requires local-only capture and a media gate")
    else:
        raise ValueError("unsupported research backend")


def identity_for(r, p):
    mode = backend(r)
    identity = dict(input=str(p["input"]), work=str(p["work"]), home=str(p["home"]),
                    input_sha256=input_manifest(p["input"]))
    # Keep the existing Docker receipt identity compatible with old sessions.
    if mode == "docker":
        identity["image"] = r["image"]
    elif mode == "native":
        identity.update(backend=mode, native_executable=r["native_executable"], native_sha256=r["native_sha256"])
    else:
        identity["backend"] = mode
    return identity


def native_command(r, resume):
    require(backend(r) == "native", "wrong backend")
    validate_backend(r)
    command = [r["native_executable"]]
    if resume:
        command += ["--resume", resume]
    return command + ["--json", "-p", "-"]


def native_cleanup(proc):
    """Best effort only: escaped sessions are outside this process-group check."""
    if proc is None:
        return True
    try:
        os.killpg(proc.pid, signal.SIGKILL)
    except ProcessLookupError:
        pass
    except OSError:
        return False
    try:
        proc.wait(timeout=5)
    except (OSError, TimeoutError):
        return False
    except Exception:
        return False
    for _ in range(20):
        try:
            os.killpg(proc.pid, 0)
        except ProcessLookupError:
            return True
        except OSError:
            return False
        time.sleep(.1)
    return False


@contextlib.contextmanager
def work_lock(work):
    fd = os.open(work, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
    try:
        fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
        yield
    finally:
        os.close(fd)


def read_packet(root, name):
    from media_research_gate import read_regular
    raw = read_regular(root, name)
    return raw, json.loads(raw)


def write_new(path, value):
    with path.open("x", encoding="utf-8") as f:
        json.dump(value, f, indent=2, ensure_ascii=False, allow_nan=False)
        f.write("\n")


def prepare_external(r, p):
    """Trusted host observation. No FreeHand, model, credentials or Docker."""
    from media_observation import observe
    from media_research_gate import NAME, prepare
    require(backend(r) == "external", "external backend required")
    with work_lock(p["work"]):
        require(not any(os.path.lexists(p["work"]/name) for name in (REQUEST, CANDIDATE, NAME)), "use a fresh external work directory")
        identity = identity_for(r, p)
        task_hash = hash_file(p["task"])
        spec = r["media_verification"]
        pending = prepare(spec, p["input"], p["work"])
        report = observe(str(p["input"]/spec["source"]), spec["start"], spec["end"], spec["step"],
                         input_root=p["input"], work_root=p["work"])
        require(identity == identity_for(r, p) and hash_file(p["task"]) == task_hash, "study changed during observation")
        evidence = Path(report["evidence"]).read_bytes()
        require(hashlib.sha256(evidence).hexdigest() == report["evidence_sha256"], "observation changed")
        with (p["work"]/NAME).open("xb") as f:
            f.write(evidence)
        packet = dict(schema="agentfactory.external-research-request/v1", identity=identity,
                      task_sha256=task_hash, media_verification=pending,
                      evidence_sha256=hashlib.sha256(evidence).hexdigest(), promotion_allowed=False)
        write_new(p["work"]/REQUEST, packet)
        return dict(request=str(p["work"]/REQUEST), request_sha256=hash_file(p["work"]/REQUEST),
                    task=str(p["task"]), evidence=str(p["work"]/NAME), candidate=str(p["work"]/CANDIDATE),
                    status="awaiting_external_agent", promotion_allowed=False)


def run_external(r, p):
    """Import declarative findings only; never execute supplied code."""
    from media_research_gate import NAME, capture, read_regular, sha, validate_spec
    with work_lock(p["work"]):
        raw, packet = read_packet(p["work"], REQUEST)
        identity = identity_for(r, p)
        task_hash = hash_file(p["task"])
        spec = r["media_verification"]
        prepared = dict(spec=spec, source_sha256=sha(validate_spec(spec, p["input"])))
        evidence_hash = hashlib.sha256(read_regular(p["work"], NAME)).hexdigest()
        require(packet == dict(schema="agentfactory.external-research-request/v1", identity=identity,
                               task_sha256=task_hash, media_verification=prepared,
                               evidence_sha256=evidence_hash, promotion_allowed=False), "external request or source changed")
        candidate_raw, candidate = read_packet(p["work"], CANDIDATE)
        require(type(candidate) is dict and set(candidate) == {"schema", "request_sha256", "findings", "unknowns", "promotion_allowed"} and
                candidate["schema"] == "agentfactory.external-research-candidate/v1" and
                candidate["request_sha256"] == hashlib.sha256(raw).hexdigest() and candidate["promotion_allowed"] is False,
                "invalid external candidate")
        for key in ("findings", "unknowns"):
            items = candidate[key]
            require(type(items) is list and len(items) <= 100 and all(type(x) is str and 0 < len(x) <= 4000 for x in items), "invalid candidate notes")
        require(bool(candidate["findings"] or candidate["unknowns"]), "empty candidate")
        out = p["output"]
        out.mkdir(mode=0o700)
        frozen = capture(prepared, p["input"], p["work"], out)
        require(frozen["evidence_sha256"] == evidence_hash and identity == identity_for(r, p) and hash_file(p["task"]) == task_hash, "study changed during capture")
        for name, data in ((REQUEST, raw), (CANDIDATE, candidate_raw)):
            with (out/name).open("xb") as f:
                f.write(data)
        receipt = dict(schema=EXTERNAL_SCHEMA, backend="external", identity=identity, task_sha256=task_hash,
                       session_id="external-"+uuid.uuid4().hex, status="completed_candidate",
                       cleanup_confirmed=True, agent_process_started=False, promotion_allowed=False,
                       external_request_sha256=hashlib.sha256(raw).hexdigest(),
                       candidate_sha256=hashlib.sha256(candidate_raw).hexdigest(), media_verification=frozen)
        write_new(out/"receipt.json", receipt)
        return receipt


def verify_external(receipt, out):
    from media_research_gate import read_regular
    require(receipt.get("schema") == EXTERNAL_SCHEMA and receipt.get("backend") == "external" and receipt.get("agent_process_started") is False, "wrong external receipt")
    for name, key in ((REQUEST, "external_request_sha256"), (CANDIDATE, "candidate_sha256")):
        require(hashlib.sha256(read_regular(out, name)).hexdigest() == receipt.get(key), "frozen external handoff changed")
