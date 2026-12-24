"""Trusted host entry for external renderer trials. Never promotes a production master."""
import argparse
import json
from pathlib import Path
import shutil
import tempfile

from audience import assess
from release_verified import checksum, copy_verified


def stage(movie, cfg, private):
    movie = Path(movie)
    digest = checksum(movie)
    ref = Path(cfg["reference"])
    if checksum(ref) != cfg["reference_sha256"] or digest == cfg["reference_sha256"]:
        raise ValueError("invalid pinned reference")
    private = Path(private)
    private.mkdir(parents=True, exist_ok=True, mode=0o700)
    root = Path(tempfile.mkdtemp(dir=private)) / "run"
    root.mkdir(mode=0o700)
    path = root / "review.mp4"
    shutil.copyfile(movie, path)
    if checksum(path) != digest:
        raise ValueError("candidate changed during staging")
    scope_pin = None
    source = movie.with_suffix(".scope.json")
    if source.exists():
        scope_pin = checksum(source)
        shutil.copyfile(source,root/"scope.json")
        if checksum(root/"scope.json") != scope_pin:
            raise ValueError("changed scope")
    (root/"trial.json").write_text(json.dumps(dict(sha256=digest,scope_sha256=scope_pin,
        reference_sha256=cfg["reference_sha256"], status="pending_review")))
    return root


def review_trial(movie, cfg, private, destination, decide, revise=None, retries=0):
    """Only the host supplies decide/revise. No approval via path, CLI flag or renderer."""
    if type(retries) is not int or not 0 <= retries <= 5:
        raise ValueError("invalid revision limit")
    rejected = set()
    for attempt in range(retries+1):
        if checksum(Path(movie)) in rejected:
            raise ValueError("unchanged rejected trial")
        root = stage(movie, cfg, private)
        path = root/"review.mp4"
        state = json.loads((root/"trial.json").read_bytes())
        if state["sha256"] in rejected:
            raise ValueError("unchanged rejected trial")
        if decide is None:
            return state
        fixes, pin = assess(path, cfg, decide)
        if fixes:
            rejected.add(state["sha256"])
            state.update(status="rejected", fixes=fixes)
            (root/"trial.json").write_text(json.dumps(state, ensure_ascii=False))
            if revise is None or attempt == retries:
                return state
            movie = revise(tuple(fixes))
            continue
        state.update(audience_sha256=pin)
        state.update(status="reviewed_trial")
        dest = Path(destination)
        if not dest.name.endswith(".preview.mp4"):
            raise ValueError("preview destination required")
        copy_verified(path, state, dest)
        (root/"trial.json").write_text(json.dumps(state))
        return state


if __name__ == "__main__":
    from model_review import CommandReviewer
    parser = argparse.ArgumentParser()
    parser.add_argument("movie", type=Path)
    parser.add_argument("host_config", type=Path)
    args = parser.parse_args()
    cfg = json.loads(args.host_config.read_bytes())
    reviewer = CommandReviewer(**cfg["model_review"]).preflight() if cfg.get("model_review") else None
    result = review_trial(args.movie, cfg, cfg["private"], cfg.get("destination"), reviewer)
    print(json.dumps(result, ensure_ascii=False))
    raise SystemExit(0 if result["status"] == "reviewed_trial" else 2)
