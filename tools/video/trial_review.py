"""Trusted host entry for external renderer trials. Never promotes a production master."""
import argparse
from contextlib import contextmanager
from contextvars import ContextVar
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


def human_preview(root, state, plan, screen, cfg):
    """Expose only the checked private copy. No release or playback approval."""
    from final_pull import private_write
    path = root/"review.mp4"
    if checksum(path)!=state["sha256"] or checksum(root/"scope.json")!=state["scope_sha256"]:
        raise ValueError("stale human preview")
    checks = [f for shot in plan["shots"] for f in shot.get("repairs",[])]
    if plan.get("revision") and (not checks or len(screen.get("rechecks",[]))!=len(checks)):
        raise ValueError("repair verification required")
    result = dict(status="pending_human_review", candidate=str(path.resolve()),
                  sha256=state["sha256"], scope_sha256=state["scope_sha256"],
                  revision=plan.get("revision",0), ai_status=screen["status"],
                  original_findings=checks, rechecks=screen.get("rechecks",[]),
                  findings=screen["findings"], evidence=screen["evidence"], release=False)
    from portrait_similarity import report
    report(root,state,plan,screen,cfg)
    receipt = root/"human-review.json"
    try:
        private_write(receipt,result)
    except FileExistsError:
        if json.loads(receipt.read_bytes())!=result:
            raise ValueError("changed human review")
    if plan.get("revision"):
        from portrait_feedback import remember
        remember(cfg,plan,result)
    return dict(result,similarity_report=str(root/"template-similarity.json"))


_screen_host = ContextVar("portrait_screen_host", default=None)


@contextmanager
def review_session(function_call):
    """Bind a trusted host to this task, never globally across workspaces."""
    if not callable(function_call):
        raise TypeError("function-call host must be callable")
    token = _screen_host.set(function_call)
    try:
        yield
    finally:
        _screen_host.reset(token)


def current_review_host():
    return _screen_host.get()


def review_payload(task):
    """Keep evidence clocks and policy; leave renderer internals in the pinned scope."""
    if not task.get("direction"):
        return task
    plan=task["direction"]
    brief={k:plan[k] for k in ("pin","profile","revision","coverage","av_events","template_rules","layer_model") if k in plan}
    brief["shots"]=[]
    for shot in plan["shots"]:
        row={k:v for k,v in shot.items() if k not in ("asset","retired_assets")}
        asset=shot.get("asset")
        row["asset"]={k:asset[k] for k in ("title","credit","usage","sha256","process_steps")
                      if k in asset} if asset else None
        brief["shots"].append(row)
    if plan.get("visual_budget"):
        data=plan["visual_budget"]
        brief["visual_budget"]={k:data[k] for k in ("id","budget_ms","selected") if k in data}
    if plan.get("director"):
        director=plan["director"]
        brief["director"]=dict(director,shots=[
            {k:v for k,v in row.items() if k not in ("hashes","source")}
            for row in director.get("shots",[])])
    return dict(task,direction=brief)


def dispatch_screen(root, checker, path, cfg, host):
    """Serialize only this ticket, release automatically on process exit."""
    import os
    with (root/"precheck.dispatch.lock").open("a") as lock:
        try:
            if os.name == "nt":
                import msvcrt
                import errno
                lock.seek(0)
                try:
                    msvcrt.locking(lock.fileno(),msvcrt.LK_NBLCK,1)
                except OSError as exc:
                    if exc.errno != errno.EACCES:
                        raise
                    raise BlockingIOError from exc
            else:
                import fcntl
                fcntl.flock(lock,fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            return dict(status="precheck_running",candidate=str(path),release=False)
        task=checker.call("video_precheck_next",{})
        if task["status"]!="precheck":
            return task
        request=dict(purpose="video_precheck",candidate=str(path),
                     reference=str(cfg["reference"]),fresh_context=True,
                     task=review_payload(task) if cfg.get("compact_screen",not cfg.get("screen_command")) else task)
        from model_review import HostDisconnected
        try:
            from portrait_usage import invoke
            reply=invoke(cfg.get("private"),host,request)
        except HostDisconnected as exc:
            return dict(task,reason=str(exc))
        if not isinstance(reply,dict) or reply.get("nonce")!=task["request"]["nonce"]:
            raise ValueError("stale screen host response")
        if checksum(Path(cfg["reference"]))!=task["request"]["reference_sha256"]:
            raise ValueError("reference changed during precheck")
        return checker.call("video_precheck_submit",reply)


def blocked_preview(root, state, stage, reason, **details):
    path = root / "review.mp4"
    if (checksum(path) != state["sha256"] or
            (state.get("scope_sha256") and checksum(root/"scope.json") != state["scope_sha256"])):
        raise ValueError("stale blocked preview")
    return dict(details, status="blocked_with_preview", candidate=str(path.resolve()),
                sha256=state["sha256"], stage=stage, reason=reason, release=False,
                running=False, resume=str(path.resolve()) if state["status"]=="pending_review" else None)


def review_trial(movie, cfg, private, destination, decide, revise=None, retries=0, *, resume=False, screen_host=None):
    return finish_review(review_steps(movie,cfg,private,destination,decide,revise,retries,
                                      resume=resume,screen_host=screen_host))


def finish_review(steps):
    while True:
        try:
            next(steps)
        except StopIteration as done:
            return done.value


def review_steps(movie,cfg,private,destination,decide,revise,retries,*,resume,screen_host,graph=False):
    """Only the host supplies decide/revise. No approval via path, CLI flag or renderer."""
    if type(retries) is not int or not 0 <= retries <= 5:
        raise ValueError("invalid revision limit")
    rejected = set()
    staged = resume
    for attempt in range(retries+1):
        yield "precheck"
        if checksum(Path(movie)) in rejected:
            raise ValueError("unchanged rejected trial")
        if staged:
            staged = False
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
        plan = None
        if state.get("scope_sha256"):
            plan = json.loads((root/"scope.json").read_bytes()).get("portrait")
            portrait = portrait or plan is not None
        if portrait or (root/"precheck-request.json").exists() or cfg.get("direct_precheck") or cfg.get("direction_db"):
            from precheck import Precheck
            checker = Precheck(root, dict(cfg, private=str(private)))
            from model_review import ReviewUnavailable
            screen = checker.call("video_precheck_next", {})
            if portrait and screen["status"] == "precheck" and screen_host:
                try:
                    screen = dispatch_screen(root,checker,path,cfg,screen_host)
                except ReviewUnavailable as exc:
                    return blocked_preview(root,state,"precheck",str(exc),waiting_for="review_host")
                if screen["status"]=="precheck_running":
                    return screen
            if screen["status"] == "precheck":
                if decide is not None:
                    return blocked_preview(root,state,"precheck",screen.get("reason","no host"),
                                           waiting_for="review_host",action="video_precheck")
                return dict(screen,candidate=str(path),release=False,
                            waiting_for="review_host",action="video_precheck",running=False)
            if portrait and plan and screen["status"]=="needs_revision":
                from portrait_skillopt import record_review
                record_review(root,plan,screen)
            if (decide is None and plan and cfg.get("direct_precheck") and not screen.get("requires_assets")
                    and screen["status"] in ("pending_full_review","needs_revision")
                    and (plan.get("revision",0) or screen["status"]=="pending_full_review")):
                return human_preview(root,state,plan,screen,cfg)
            if screen["status"] == "needs_revision":
                if decide is not None and portrait and (screen.get("requires_assets") or
                        attempt == retries or (plan and plan.get("revision",0)>=1)):
                    return blocked_preview(root,state,"precheck","needs_revision",screen=screen)
                fixes = [f'{f["ms"]}ms {f["observed"]} {f["fix"]}' for f in screen["findings"]]
                if any(f.get("axis")=="speech_join" for f in screen["findings"]):
                    return dict(screen,fixes=fixes,requires_realignment=True,release=False)
                if screen.get("requires_assets"):
                    return dict(screen,fixes=fixes)
                if portrait and plan and plan.get("revision",0)>=1:
                    return dict(screen,fixes=fixes)
                if portrait and attempt < retries:
                    from portrait_trial import repair
                    rejected.add(state["sha256"])
                    from portrait_trial import AssetGap
                    try:
                        yield "repair"
                        if graph:
                            movie = yield from repair(root, cfg, screen, staged=True)
                        else:
                            movie = repair(root, cfg, screen)
                    except AssetGap as gap:
                        if decide is None:
                            raise
                        return blocked_preview(root,state,"revision","missing_assets",
                                               requests=gap.requests,coverage=gap.coverage)
                    if cfg.get("direct_precheck") and Path(movie).name=="review.mp4":
                        staged = True
                    continue
                if revise is None or attempt == retries:
                    return dict(screen, fixes=fixes)
                if hasattr(decide, "candidate_path"):
                    decide.candidate_path = path
                rejected.add(state["sha256"])
                yield "repair"
                movie = revise(tuple(fixes))
                continue
        if decide is None:
            return state
        yield "review"
        from model_review import ReviewUnavailable
        try:
            if hasattr(decide, "candidate_path"):
                decide.candidate_path = path
                if decide.model is None:
                    decide.preflight()
            fixes, pin = assess(path, cfg, decide)
        except ReviewUnavailable as exc:
            if not cfg.get("direct_precheck"):
                raise
            return blocked_preview(root,state,"full_review",str(exc),waiting_for="review_host")
        if fixes:
            rejected.add(state["sha256"])
            state.update(status="rejected", fixes=fixes)
            if revise is None or attempt == retries:
                (root/"trial.json").write_text(json.dumps(state, ensure_ascii=False))
                if portrait and cfg.get("direct_precheck"):
                    return blocked_preview(root,state,"full_review","rejected",fixes=fixes)
                return state
            try:
                yield "repair"
                movie = revise(tuple(fixes))
            except ReviewUnavailable as exc:
                if not cfg.get("direct_precheck"):
                    raise
                return blocked_preview(root,json.loads((root/"trial.json").read_bytes()),
                                       "revision",str(exc),fixes=fixes)
            (root/"trial.json").write_text(json.dumps(state, ensure_ascii=False))
            continue
        yield "export"
        state.update(audience_sha256=pin)
        state.update(status="reviewed_trial")
        dest = Path(root/"reviewed.preview.mp4" if portrait and destination is None else destination)
        if not dest.name.endswith(".preview.mp4"):
            raise ValueError("preview destination required")
        copy_verified(path, state, dest)
        (root/"trial.json").write_text(json.dumps(state))
        return dict(state,candidate=str(dest.resolve())) if portrait else state



def run_trial(movie, cfg, *, resume=False, stdio=False, screen_host=None, staged=False):
    from model_review import CommandReviewer, HostReviewer
    stdio = stdio or cfg.get("review_stdio") is True
    reviewer = HostReviewer() if stdio else (
        CommandReviewer(**cfg["model_review"]) if cfg.get("model_review") else None)
    registered = _screen_host.get()
    if registered and reviewer is None and cfg.get("direct_precheck"):
        reviewer = HostReviewer()
        reviewer.request = registered
    repair = HostReviewer() if stdio else (
        CommandReviewer(**cfg["revision"]) if cfg.get("revision") else None)
    if registered and not repair and cfg.get("direct_precheck"):
        repair = HostReviewer()
        repair.request = registered
    if reviewer is not None:
        reviewer.candidate_path = None
    # Meter model preflight, independent checks and revision commands at the transport.
    # The screen path below already has its own meter.
    from portrait_usage import invoke
    raw_screen=reviewer.request if stdio else None
    for endpoint in (reviewer,repair):
        if endpoint is not None and cfg.get("profile"):
            request=endpoint.request
            endpoint.request=lambda message,send=request: invoke(cfg["private"],send,message)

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

    if screen_host is None:
        if cfg.get("screen_command"):
            screen_host=CommandReviewer(**cfg["screen_command"]).request
        elif stdio:
            screen_host=raw_screen
        else:
            screen_host=_screen_host.get()
    steps=review_steps(movie, cfg, cfg["private"], cfg.get("destination"), reviewer,
                        revise if repair and reviewer else None, cfg.get("retries", 2 if repair or cfg.get("profile") else 0),
                        resume=resume,screen_host=screen_host,graph=staged)
    return steps if staged else finish_review(steps)


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("movie", type=Path)
    parser.add_argument("host_config", type=Path)
    parser.add_argument("--resume", action="store_true")
    parser.add_argument("--stdio", action="store_true")
    args = parser.parse_args()
    cfg = json.loads(args.host_config.read_bytes())
    if cfg.get("profile") or cfg.get("narration") or cfg.get("roughcut_dir"):
        parser.error("Use portrait_trial.py with --resume for portrait production")
    result = run_trial(args.movie, cfg, resume=args.resume, stdio=args.stdio)
    print(json.dumps(result, ensure_ascii=False))
    raise SystemExit(0 if result["status"] == "reviewed_trial" else 2)
