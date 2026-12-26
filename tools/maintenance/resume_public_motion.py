"""Opt one blocked portrait job into public motion search using the existing MCP runtime."""
import argparse
import json
import os
from pathlib import Path
import re
import sys


def read(path):
    return json.loads(path.read_bytes())


def migrate(host, root, api, apply):
    path = root / "config.json"
    state = read(root / "state.json")
    result = state.get("result") or {}
    print(json.dumps(dict(job_id=root.name, status=state.get("status"), stage=state.get("stage"),
                          purpose=(state.get("task") or {}).get("purpose"),
                          requires_assets=result.get("requires_assets")), ensure_ascii=False))
    if not apply or state.get("status") != "blocked":
        return
    if not (result.get("requires_assets") or state.get("stage") in ("assets", "p08-assets")
            or result.get("waiting_for") in ("portrait_replan", "motion_next")):
        raise ValueError("Not an asset blocker. Inspect video_result first.")
    with api.transaction(root) as locked, (root / "worker.lock").open("a+b") as lock:
        api.exclusive(lock)
        if locked != state:
            raise ValueError("State changed. Recheck status.")
        old = read(path)
        if (old.get("private") != str(root) or old.get("worker_interpreter") != host.python
                or api.job_key(old, host.python) != old.get("_job_key")):
            raise ValueError("Original runtime, inputs or code changed. No migration.")
        if (root / "resume.json").exists():
            raise ValueError("A movie checkpoint exists. Inspect it before replanning.")
        if old.get("allow_public_search") is True:
            raise ValueError("Public search already enabled. Inspect the latest asset gaps instead of retrying.")
        preferences = dict(old.get("preferences") or {})
        preferences["public_motion_search"] = {
            "enabled": True,
            "instruction": ("Replan real footage for the template budget. Set topic and query on each "
                            "relevant cue. Use only generic public keywords for the visible action. "
                            "Never send narration, brand names, figures or paths as queries. "
                            "Generic footage illustrates a process and cannot verify company claims. "
                            "Do not lower footage targets or approve candidates without viewing them."),
            "examples": ["sewing machine", "garment factory", "textile cutting", "winter jacket",
                         "garment overhead conveyor", "automated guided vehicle",
                         "warehouse conveyor", "clothing store", "fabric inspection"]
        }
        new = dict(old, allow_public_search=True, preferences=preferences)
        new["_job_key"] = api.job_key(new, host.python)
        if new != old:
            backup = root / ("before-public-search-" + old["_job_key"] + ".json")
            if not backup.exists():
                api.save(backup, old)
            if backup.is_symlink() or read(backup) != old:
                raise ValueError("Snapshot backup mismatch")
            api.save(path, new)
    reply = host.call("video_resume", {"job_id": root.name})
    print(json.dumps(reply, ensure_ascii=False))
    if reply.get("status") not in ("starting", "running", "awaiting_decision"):
        raise RuntimeError("Restart not confirmed. Inspect video_status before retrying.")


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("job")
    parser.add_argument("--host", type=Path)
    parser.add_argument("--enable-public-search-and-resume", action="store_true")
    args = parser.parse_args()
    if not re.fullmatch("[a-f0-9]{32}", args.job):
        parser.error("Invalid job ID")
    home = Path(os.environ.get("AF_PORTRAIT_HOME") or Path.home()/".local/share/agentfactory/video-mcp").resolve()
    runtime = read(home / "runtime.json")
    config = args.host.resolve(strict=True) if args.host else None
    workspace = Path(read(config)["root"]).resolve() if config else home / "workspace"
    root = workspace / "portrait-jobs" / args.job
    if root.is_symlink() or not root.is_dir() or root.resolve().parent != workspace.resolve() / "portrait-jobs":
        parser.error("Job not found in the expected private workspace. Specify --host if needed.")
    if not args.enable_public_search_and_resume:
        migrate(None, root, None, False)
        return
    os.chdir(runtime["root"])
    os.environ.update(runtime["settings"])
    os.environ["PATH"] = os.pathsep.join(dict.fromkeys(
        (runtime["prefix"] + os.pathsep + os.environ["PATH"]).split(os.pathsep)))
    sys.path.insert(0, str(Path.cwd() / "tools/video"))
    import portrait_mcp as api
    # Resolve the original host rather than inferring its authority from the job file.
    from video_mcp import load_host
    if config is None:
        candidates = []
        for f in home.glob("*/host.json"):
            if f.is_symlink() or f.parent.is_symlink():
                continue
            data = read(f)
            if (data.get("workflow", "portrait") == "portrait" and data.get("root") == str(workspace)
                    and data.get("worker_python") == str(Path(runtime["settings"]["AF_PORTRAIT_RUNTIME"])/"venv/bin/python")
                    and data.get("input_roots") and data.get("portrait", {}).get("independent_template_review")
                    == read(root/"config.json").get("independent_template_review")):
                candidates.append(f)
        if len(candidates) != 1:
            parser.error("Specify --host /absolute/path/to/original/host.json")
        config = candidates[0]
    host = load_host(config)
    original = read(root / "config.json")
    if host.input_roots:
        for key in ("reference", "narration"):
            if original.get(key) and not any(Path(original[key]).resolve().is_relative_to(r)
                                              for r in host.input_roots):
                parser.error("Original media outside the selected host roots")
    if host.root != root.parent:
        parser.error("Unexpected workspace")
    try:
        migrate(host, root, api, args.enable_public_search_and_resume)
    except BlockingIOError:
        print("Worker busy. No restart.")


if __name__ == "__main__":
    os.umask(0o077)
    main()
