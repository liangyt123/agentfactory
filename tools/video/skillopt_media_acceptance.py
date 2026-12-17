"""Run the existing video producer on fresh holdout media; no alternate renderer."""
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess

from editorial_regression import read


def file_sha(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def _file(path, directory=False, runtime_executable=False):
    p = Path(path)
    if (not p.is_absolute() or p != Path(os.path.abspath(p)) or (p.is_symlink() and not runtime_executable)
            or not (p.is_dir() if directory else p.is_file())):
        raise ValueError("configure canonical absolute paths for trusted local inputs")
    # Resolving a Python venv launcher changes how it finds pyvenv.cfg.
    return p if runtime_executable else p.resolve(strict=True)


def _run(args, log, timeout):
    with log.open("xb") as stream:
        return subprocess.run(args, stdout=stream, stderr=subprocess.STDOUT,
                              timeout=timeout, check=False).returncode


def read_media_manifest(path):
    manifest = read(path)
    if set(manifest) != {"schema", "tools", "holdout"} or manifest["schema"] != "agentfactory.skillopt-media-holdout/v1":
        raise ValueError("invalid media holdout manifest")
    rows = manifest["holdout"]
    if not isinstance(rows, list) or not 1 <= len(rows) <= 6:
        raise ValueError("one to six newly held-out media inputs are required")
    for row in rows:
        if (set(row) != {"id", "source", "source_sha256", "rule", "rule_sha256", "rules_db", "cas", "language"}
                or not re.fullmatch("[0-9a-f]{64}", row["rule_sha256"])):
            raise ValueError("each holdout case requires a pinned template rule digest")
    return manifest


def verify_media(executable, candidate, manifest_path, manifest_sha, root, run=_run):
    """Accept only if every frozen media case runs and passes the real Studio gate."""
    manifest_path = _file(manifest_path)
    if file_sha(manifest_path) != manifest_sha:
        raise ValueError("media holdout manifest changed after it was frozen")
    manifest = read_media_manifest(manifest_path)
    executable, candidate = _file(executable), _file(candidate)
    skill = file_sha(candidate)
    if not 20 <= candidate.stat().st_size <= (16 << 10):
        raise ValueError("media holdout does not pin this candidate Skill")
    tools = manifest["tools"]
    if set(tools) != {"model_dir", "python", "hf_executable", "hf_entry", "decision_mcp"}:
        raise ValueError("configure the existing ASR, HyperFrames and authorized decision bridge")
    paths = {k: _file(v, directory=k == "model_dir", runtime_executable=k in {"python", "hf_executable"}) for k, v in tools.items()}
    cases, seen, seen_id = [], set(), set()
    for row in manifest["holdout"]:
        name = row["id"]
        src = _file(row["source"])
        if (not re.fullmatch("[a-z0-9-]{1,45}", name) or name in seen_id
                or not re.fullmatch("[a-zA-Z0-9_-]+@[a-zA-Z0-9_.-]+", row["rule"])
                or not re.fullmatch("[a-z]{2,3}", row["language"])
                or file_sha(src) != row["source_sha256"] or row["source_sha256"] in seen):
            raise ValueError("holdout sources must be distinct and hash-pinned before production")
        seen.add(row["source_sha256"])
        seen_id.add(name)
        cases.append((row, src, _file(row["rules_db"]), _file(row["cas"], directory=True)))
    root = Path(root).resolve()
    root.mkdir(mode=0o700)
    results = []
    for row, src, db, cas in cases:
        name = row["id"]
        out = root / name
        if file_sha(src) != row["source_sha256"] or file_sha(candidate) != skill:
            raise ValueError("a frozen input changed after review")
        common = ["-output", str(out), "-artifacts", str(cas),
                  "-template-rule-db", str(db), "-template-rule", row["rule"]]
        args = [str(executable), "video-produce", *common, "-expected-template-rule-sha256", row["rule_sha256"], "-execute", "-cuts", "autonomous",
                "-layout", "explain-semantic", "-director-skill", "-source", str(src), "-language", row["language"],
                "-candidate-paragraph-skill", str(candidate), "-candidate-paragraph-skill-sha256", skill,
                "-model-dir", str(paths["model_dir"]), "-python", str(paths["python"]),
                "-hf-executable", str(paths["hf_executable"]), "-hf-entry", str(paths["hf_entry"]),
                "-decision-provider", "external", "-decision-mcp", str(paths["decision_mcp"])]
        log = root / (name+".production.log")
        try:
            result = run(args, log, 7200)
        except subprocess.TimeoutExpired:
            results.append(dict(id=name, status="production_timeout"))
            break
        if result:
            results.append(dict(id=name, status="production_rejected"))
            break
        verdict_path = root / (name+".verdict.json")
        args = [str(executable), "video-skill-verify", *common,
                "-source-sha256", row["source_sha256"], "-skill-sha256", skill]
        try:
            result = run(args, verdict_path, 120)
            verdict = read(verdict_path) if not result else {}
            film = _file(str(out/"final.mp4"))
            passed = (verdict.get("status") == "fresh_candidate_video_accepted"
                      and verdict.get("source_sha256") == row["source_sha256"]
                      and verdict.get("skill_sha256") == skill
                      and verdict.get("rule_sha256") == row["rule_sha256"]
                      and verdict.get("video_sha256") == file_sha(film)
                      and file_sha(src) == row["source_sha256"] and file_sha(candidate) == skill)
        except (OSError, ValueError, subprocess.TimeoutExpired):
            passed = False
            verdict = {}
        results.append(dict(id=name, status="accepted" if passed else "delivery_verification_rejected",
                            **({"video_sha256": verdict["video_sha256"]} if passed else {})))
        if not passed:
            break
    accepted = len(results) == len(cases) and all(r["status"] == "accepted" for r in results)
    result = dict(schema="agentfactory.skillopt-media-acceptance/v1", skill_sha256=skill, holdout_sha256=manifest_sha,
                  accepted=accepted, automatically_published_to_production=False, cases=results)
    if accepted:
        data = candidate.read_bytes()
        if hashlib.sha256(data).hexdigest() != skill:
            raise ValueError("candidate changed after acceptance")
        with (root/"accepted-skill.md").open("xb") as stream:
            stream.write(data)
    with (root/"acceptance.json").open("x", encoding="utf-8") as stream:
        json.dump(result, stream, ensure_ascii=False, indent=2)
    return result
