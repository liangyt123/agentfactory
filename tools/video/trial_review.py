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


def review_trial(movie, cfg, private, destination, decide, revise=None, retries=0, *, resume=False, screen_host=None):
    """Only the host supplies decide/revise. No approval via path, CLI flag or renderer."""
    if type(retries) is not int or not 0 <= retries <= 5:
        raise ValueError("invalid revision limit")
    rejected = set()
    for attempt in range(retries+1):
        if checksum(Path(movie)) in rejected:
            raise ValueError("unchanged rejected trial")
        if resume and attempt == 0:
            path = Path(movie).resolve(strict=True)
            root = path.parent
            if (root.parent.parent != Path(private).resolve() or root.name != "run"
                    or path.name != "review.mp4"):
                raise ValueError("not a staged trial")
            prior = json.loads((root/"trial.json").read_bytes())
            if (prior.get("status") != "pending_review" or checksum(path) != prior["sha256"]
                    or checksum(root/"scope.json") != prior["scope_sha256"]
                    or prior["reference_sha256"] != cfg["reference_sha256"]
                    or checksum(Path(cfg["reference"])) != cfg["reference_sha256"]):
                raise ValueError("stale pending trial")
        else:
            root = stage(movie, cfg, private)
        path = root/"review.mp4"
        state = json.loads((root/"trial.json").read_bytes())
        if state["sha256"] in rejected:
            raise ValueError("unchanged rejected trial")
        portrait = bool(cfg.get("profile"))
        if state.get("scope_sha256"):
            portrait = portrait or "portrait" in json.loads((root/"scope.json").read_bytes())
        if portrait or (root/"precheck-request.json").exists() or cfg.get("direct_precheck") or cfg.get("direction_db"):
            from precheck import Precheck
            checker = Precheck(root, dict(cfg, private=str(private)))
            screen = checker.call("video_precheck_next", {})
            if portrait and screen["status"] == "precheck" and screen_host:
                reply = screen_host(dict(purpose="video_precheck", candidate=str(path),
                                         reference=str(cfg["reference"]), task=screen))
                screen = checker.call("video_precheck_submit",reply)
            if screen["status"] == "precheck":
                return dict(screen,candidate=str(path))
            if screen["status"] == "needs_revision":
                fixes = [f'{f["ms"]}ms {f["observed"]} {f["fix"]}' for f in screen["findings"]]
                if screen.get("requires_assets"):
                    return dict(screen,fixes=fixes)
                if portrait and attempt < retries:
                    from portrait_trial import repair
                    rejected.add(state["sha256"])
                    movie = repair(root, cfg, screen)
                    continue
                if revise is None or attempt == retries:
                    return dict(screen, fixes=fixes)
                if hasattr(decide, "candidate_path"):
                    decide.candidate_path = path
                rejected.add(state["sha256"])
                movie = revise(tuple(fixes))
                continue
        if decide is None:
            return state
        if hasattr(decide, "candidate_path"):
            decide.candidate_path = path
            if decide.model is None:
                decide.preflight()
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



def run_trial(movie, cfg, *, resume=False, stdio=False):
    from model_review import CommandReviewer, HostReviewer
    stdio = stdio or cfg.get("review_stdio") is True
    reviewer = HostReviewer() if stdio else (
        CommandReviewer(**cfg["model_review"]) if cfg.get("model_review") else None)
    repair = HostReviewer() if stdio else (
        CommandReviewer(**cfg["revision"]) if cfg.get("revision") else None)
    if reviewer is not None:
        reviewer.candidate_path = None

    def revise(fixes):
        source = reviewer.candidate_path
        pin = checksum(source)
        reply = repair.request(dict(purpose="revise-trial", candidate=str(source),
                                    sha256=pin, fixes=list(fixes)))
        if reply.get("sha256") != pin or checksum(source) != pin:
            raise ValueError("wrong revision source")
        output = Path(reply["movie"]).resolve(strict=True)
        if (not output.is_relative_to(Path(cfg["private"]).resolve())
                or output.suffix != ".mp4" or not output.with_suffix(".scope.json").is_file()):
            raise ValueError("missing private revision or scope")
        return output

    screen_host = (CommandReviewer(**cfg["screen_command"]).request
                   if cfg.get("screen_command") else None)
    return review_trial(movie, cfg, cfg["private"], cfg.get("destination"), reviewer,
                        revise if repair and reviewer else None, cfg.get("retries", 2 if repair or cfg.get("profile") else 0),
                        resume=resume,screen_host=screen_host)


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("movie", type=Path)
    parser.add_argument("host_config", type=Path)
    parser.add_argument("--resume", action="store_true")
    parser.add_argument("--stdio", action="store_true")
    args = parser.parse_args()
    cfg = json.loads(args.host_config.read_bytes())
    result = run_trial(args.movie, cfg, resume=args.resume, stdio=args.stdio)
    print(json.dumps(result, ensure_ascii=False))
    raise SystemExit(0 if result["status"] == "reviewed_trial" else 2)
