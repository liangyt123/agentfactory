"""Portrait orchestration and review. HyperFrames owns visual composition."""
import json
import tempfile
from pathlib import Path
from portrait_hf import compose_project
from audience import media
from portrait_recut import plan, template, AssetGap
from release_verified import checksum
from trial_review import run_trial, review_session


def render(cfg,work,previous=None,findings=(),*,base=None):
    if checksum(Path(cfg["reference"])) != cfg["reference_sha256"]:
        raise ValueError("changed reference")
    profile,_ = template(cfg)
    w,h = profile["canvas"]
    if cfg.get("motion_source") or cfg.get("motion_windows"):
        raise ValueError("use original assets, not a previous render")
    cuts = cfg["cuts"]
    last = 0
    for a,b in cuts:
        if not (type(a)==type(b)==int and last<=a<b):
            raise ValueError("invalid source selection")
        last = b
    count = sum(b-a for a,b in cuts)
    end = round(count*1000/30)
    inputs = dict(host=checksum(Path(cfg["host"])),audio=checksum(Path(cfg["audio"])),cuts=cuts)
    if previous and previous["inputs"] != inputs:
        raise ValueError("repair cannot change inputs")
    music_retry=any(f.get("axis") in ("music_mood","music_curve","music_ducking") for f in findings)
    selected=None
    if music_retry or cfg.get("aligned_mixes"):
        from portrait_director import choose_mix,reference_music
        prior_mix=(previous or {}).get("music_source",inputs["audio"])
        selected=choose_mix(cfg,reference_music(cfg),prior_mix if music_retry else None)
    audio_gaps=[]
    if music_retry and not selected:
        audio_gaps.append(dict(action="aligned_music_mix",target=cfg.get("music_intent"),
                               reason="no_verified_alternate",base_sha256=inputs["audio"]))
    try:
        direction = plan(cfg,end,previous["shots"] if previous else None,findings)
    except AssetGap as gap:
        raise AssetGap(gap.requests+audio_gaps,gap.coverage) from gap
    if audio_gaps:
        raise AssetGap(audio_gaps)
    if cfg.get("bgm_track") and cfg.get("aligned_mixes"):
        raise ValueError("choose one music source")
    events = {}
    if cfg.get("av_effects"):
        from portrait_av import timeline,bind_anchors
        if not previous or direction.get("visual_budget"):
            bind_anchors(direction["shots"],cfg.get("word_anchors",{}))
        from portrait_recut import rebalance_footage,coverage
        rebalance_footage(direction["shots"],profile,template(cfg)[1])
        direction["coverage"]=coverage(direction["shots"],profile)
        direction["av_events"]=timeline(cfg,direction["shots"])
        events={e["ms"]:e for e in direction["av_events"]}
    if not direction["coverage"]["ok"]:
        raise AssetGap([dict(start=s["start"],end=s["end"],intent=s["intent"],
                             cues=[c[2] for c in s["cues"]])
                        for s in direction["shots"] if not s.get("asset") and not s.get("component")],
                       direction["coverage"])
    direction.update(inputs=inputs,revision=previous["revision"]+1 if previous else 0)
    if selected:
        cfg=dict(cfg,audio=selected["path"])
        direction["music_source"]=selected["sha256"]
    seek = max(0,cuts[0][0]//30-1)
    selector = "select='"+"+".join(f"between(n,{a-30*seek},{b-1-30*seek})" for a,b in cuts)+"',setpts=N/(30*TB),"
    if Path(cfg["audio"]).suffix.lower() in (".mp4",".mov",".mkv",".webm"):
        raise ValueError("provide the aligned audio master, not a movie")
    work = Path(work)
    work.mkdir(parents=True,exist_ok=True)
    root = Path(tempfile.mkdtemp(dir=work,prefix="render-"))
    movie = root/"candidate.mp4"
    with tempfile.TemporaryDirectory(dir=root) as tmp:
        tmpfile = Path(tmp)/"encode.mp4"
        audio = cfg["audio"]
        if events or cfg.get("bgm_track"):
            from portrait_av import mix
            audio = str(Path(tmp)/"mix.wav")
            mix(cfg,direction.get("av_events",[]),audio)
            direction["mix_sha256"]=checksum(Path(audio))
        direction["audio_tracks"] = dict(
            master=checksum(Path(cfg["audio"])),kind="aligned_mix" if selected else "source",
            music=cfg.get("bgm_track"),effects=[dict(at_ms=e["at"],name=e["effect"],
                sha256=cfg["av_effects"][e["effect"]]["sha256"]) for e in events.values() if e["effect"]])
        project = root.resolve()/"project"
        project.mkdir(mode=0o700)
        direction["composition"] = compose_project(project,cfg,direction,(w,h),selector,seek,count,audio,tmpfile,previous=previous,base=base)
        verified = media(tmpfile)
        if abs(verified["ms"]-end)>1:
            raise ValueError("frame clock mismatch")
        from portrait_director import director_report
        direction["director"]=director_report(cfg,direction["shots"],tmpfile)
        scope = dict(shots=[[s["start"],s["end"]] for s in direction["shots"]],
                     captions=cfg["captions"],sha256=verified["sha"],portrait=direction)
        credits = [dict(start_ms=s["start"], **{k:s["asset"].get(k) for k in
                   ("source","title","author","license","license_url","credit")})
                   for s in direction["shots"] if s.get("asset")]
        movie.with_suffix(".credits.json").write_text(json.dumps(credits,ensure_ascii=False))
        movie.with_suffix(".scope.json").write_text(json.dumps(scope,ensure_ascii=False))
        tmpfile.replace(movie)
    return movie


def repair(root,cfg,screen):
    """Reuse the existing trial loop. Resume the same correction once per ticket."""
    from final_pull import private_write
    from template_direction import digest
    data = json.loads((root/"scope.json").read_bytes())
    prior = data.get("portrait")
    if not prior:
        raise ValueError("legacy portrait blocked: rebuild from aligned source and original audio")
    if data["captions"] != cfg["captions"]:
        raise ValueError("changed captions")
    edits = cfg.get("caption_repairs", [])
    if edits:
        captions = [list(c) for c in cfg["captions"]]
        for edit in edits:
            a,b,old,new = edit
            if (not isinstance(new,str) or not new.strip() or
                    not any(a <= f["ms"] < b for f in screen["findings"])):
                raise ValueError("unbound caption repair")
            pos = captions.index([a,b,old])
            captions[pos] = [a,b,new]
        cfg = dict(cfg,captions=captions)
    key = digest([screen["request"],screen["findings"]])
    if cfg.get("direct_precheck"):
        key = "first"
    receipt = root/("repair-"+key+".json")
    if receipt.exists():
        saved = json.loads(receipt.read_bytes())
        if saved.get("edits",[]) != edits:
            raise ValueError("repair already consumed with different edits")
        path = Path(saved["movie"]).resolve(strict=True)
        if not path.is_relative_to(Path(cfg["private"]).resolve()) or checksum(path)!=saved["sha"]:
            raise ValueError("stale repair")
        return path
    if prior.get("revision",0) >= min(1,cfg.get("retries",1)):
        raise ValueError("portrait repair budget exhausted")
    lock = receipt.with_suffix(".lock")
    lock.touch(exist_ok=False)
    try:
        path = render(dict(cfg,_repair_pin=data["sha256"]),cfg["private"],prior,
                      screen["findings"],base=root/"review.mp4")
        pin = checksum(path)
        if pin == data["sha256"]:
            raise ValueError("unchanged portrait repair")
        if cfg.get("direct_precheck"):
            from trial_review import stage
            path = stage(path,cfg,cfg["private"])/"review.mp4"
        private_write(receipt,dict(movie=str(path.resolve()),sha=pin,edits=edits))
        return path
    finally:
        lock.unlink()


def submit_screen(cfg, candidate, answer):
    """Trusted function-call entry. Submit once, then resume the existing trial."""
    from precheck import Precheck
    path = Path(candidate).resolve(strict=True)
    if path.name != "review.mp4":
        raise ValueError("invalid candidate")
    checker = Precheck(path.parent,cfg)
    task = checker.call("video_precheck_next",{})
    if task["status"] != "precheck":
        raise ValueError("screen already submitted; resume existing trial")
    checker.call("video_precheck_submit",answer)
    return produce(cfg,path)


def produce(cfg, resume=None, *, screen_host=None):
    cfg = dict(cfg,direct_precheck=True)
    try:
        movie = Path(resume) if resume else render(cfg,cfg["private"])
        return run_trial(movie,cfg,resume=bool(resume),screen_host=screen_host)
    except AssetGap as gap:
        result = dict(status="needs_revision",requires_assets=True,
                      requests=gap.requests,coverage=gap.coverage,release=False)
        if cfg.get("diagnostics") is True:
            from portrait_diagnostics import record
            record(cfg,result)
        return result


if __name__=="__main__":
    import argparse
    parser = argparse.ArgumentParser()
    parser.add_argument("config",type=Path)
    parser.add_argument("--resume",type=Path)
    parser.add_argument("--stdio",action="store_true",help="Send precheck and full review to the trusted host over JSON lines")
    parser.add_argument("--pull",action="store_true",help="Return a pending ticket for manual polling")
    args = parser.parse_args()
    if args.pull and args.stdio:
        parser.error("--pull and --stdio are mutually exclusive")
    cfg=json.loads(args.config.read_text())
    if args.pull:
        cfg.pop("screen_command",None)
        cfg["review_stdio"]=False
        result=produce(cfg,args.resume)
    elif cfg.get("screen_command") and not args.stdio:
        result=produce(cfg,args.resume)
    else:
        from model_review import HostReviewer
        cfg.pop("screen_command",None)
        cfg["review_stdio"]=not cfg.get("model_review")
        result=produce(cfg,args.resume,screen_host=HostReviewer().request)
    print(json.dumps(result,ensure_ascii=False))
    raise SystemExit(0 if result["status"] in ("reviewed_trial","pending_human_review") else 2)
