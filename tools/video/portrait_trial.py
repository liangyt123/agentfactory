"""Portrait orchestration and review. HyperFrames owns visual composition."""
import json
import tempfile
from pathlib import Path
from portrait_hf import compose_project
from audience import media
from portrait_recut import plan, template, AssetGap
from release_verified import checksum
from trial_review import run_trial, review_session, current_review_host


def render(cfg,work,previous=None,findings=(),*,base=None,draft=None):
    if checksum(Path(cfg["reference"])) != cfg["reference_sha256"]:
        raise ValueError("changed reference")
    profile,_ = template(cfg)
    if profile.get("candidate_only") and not draft:
        raise ValueError("candidate template requires private draft rendering")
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
    if cfg.get("_source_pin",inputs["host"])!=inputs["host"]:
        raise ValueError("narration changed before rendering")
    if cfg.get("_voice"):
        from portrait_voice import verify
        verify(cfg,inputs)
    if previous and previous["inputs"] != inputs:
        raise ValueError("repair cannot change inputs")
    music_retry=any(f.get("axis") in ("music_mood","music_curve","music_ducking") for f in findings)
    selected=None
    if music_retry and cfg.get("_gain_repair"):
        music_retry=False
    if music_retry or cfg.get("aligned_mixes"):
        from portrait_director import choose_mix,reference_music
        prior_mix=(previous or {}).get("music_source",inputs["audio"])
        selected=choose_mix(cfg,reference_music(cfg),prior_mix if music_retry else None)
    audio_gaps=[]
    if music_retry and not selected:
        audio_gaps.append(dict(action="aligned_music_mix",target=cfg.get("music_intent"),
                               reason="no_verified_alternate",base_sha256=inputs["audio"]))
    try:
        direction = plan(cfg,end,previous["shots"] if previous else None,findings,**({"draft":True} if draft else {}))
    except AssetGap as gap:
        raise AssetGap(gap.requests+audio_gaps,gap.coverage) from gap
    if audio_gaps:
        raise AssetGap(audio_gaps)
    if draft and direction.get("missing") and cfg.get("_director_task"):
        from portrait_input import replan
        from model_review import HostDisconnected
        alternate=dict(cfg,motion=dict(cfg.get("motion") or {}))
        try:
            replan(alternate,direction["missing"])
            revised=plan(alternate,end,draft=True)
            def gaps(item):
                return sum(r.get("action")=="source_motion" for r in item["missing"])
            if not revised["missing"] or gaps(revised)<gaps(direction):
                cfg,direction=alternate,revised
        except (AssetGap,HostDisconnected) as exc:
            direction["missing"].append(dict(action="replan_blocked",reason=type(exc).__name__))
    if cfg.get("bgm_track") and cfg.get("aligned_mixes"):
        raise ValueError("choose one music source")
    for shot in direction["shots"]:
        if cfg.get("render_style"):
            shot.setdefault("render_style",cfg["render_style"])
    events = {}
    if cfg.get("av_effects"):
        from portrait_av import timeline,bind_anchors
        if not previous or direction.get("visual_budget"):
            bind_anchors(direction["shots"],cfg.get("word_anchors",{}))
        from portrait_recut import rebalance_footage,coverage
        rebalance_footage(direction["shots"],profile,template(cfg)[1])
        direction["coverage"]=coverage(direction["shots"],profile)
        direction["av_events"]=timeline(cfg,direction["shots"],direction.get("layer_model"))
        events={e["ms"]:e for e in direction["av_events"]}
    elif cfg.get("word_anchors"):
        from portrait_av import bind_anchors
        bind_anchors(direction["shots"],cfg["word_anchors"])
    if draft:
        direction.update(draft=draft,release=False)
        if not cfg.get("_voice"):
            direction["missing"].append(dict(action="unverified_voice"))
        if not direction["coverage"]["ok"]:
            direction["missing"].append(dict(action="coverage",metrics=direction["coverage"]))
    elif not direction["coverage"]["ok"]:
        raise AssetGap([dict(start=s["start"],end=s["end"],intent=s["intent"],
                             cues=[c[2] for c in s["cues"]])
                        for s in direction["shots"] if not s.get("asset") and not s.get("component")],
                       direction["coverage"])
    direction.update(inputs=inputs,revision=previous["revision"]+1 if previous else 0)
    if cfg.get("_voice"):
        direction["voice_checkpoint"]=cfg["_voice"]["id"]
    if profile.get("rules"):
        direction["template_rules"]=profile["rules"]
    if cfg.get("_director_task"):
        recalled=cfg.get("_director_task",{}).get("repair_examples_by_layout",{})
        direction["director_skill_sha256"]=cfg.get("_director_task",{}).get("director_skill_sha256")
        direction["feedback_offered"]={k:[r["id"] for r in v] for k,v in recalled.items()}
        direction["production_controls"]={k:cfg[k] for k in
            ("render_style","topics","word_anchors","preferred_layouts","caption_titles","components","public_queries")}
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
    movie = root/("diagnostic.preview.mp4" if draft and direction["missing"] else
                  "draft.preview.mp4" if draft else "candidate.mp4")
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
        for name,stem in cfg.get("audio_files",{}).items():
            credits.append(dict(kind=name,source=stem["source"],credit=stem.get("credit"),rights=stem["rights"]))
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
    if cfg.get("narration") and prior and prior.get("production_controls"):
        cfg.update(prior["production_controls"])
        if cfg.get("allow_public_search") is True:
            cfg["motion"]=dict(cfg["motion"],queries=cfg["public_queries"])
    if cfg.get("narration") and prior and not (root/"repair-first.json").exists():
        cfg["_resume_candidate"]=str(root/"review.mp4")
        from portrait_input import repair_controls
        edits_by_shot=repair_controls(cfg,prior,screen,root/"review.mp4")
        cfg=dict(cfg,_shot_edits=edits_by_shot,word_anchors=dict(cfg.get("word_anchors",{})))
        cfg["caption_repairs"]=list(cfg.get("caption_repairs",[]))
        for change in edits_by_shot.values():
            if "gain_db" in change:
                cfg.update(bgm_track=dict(cfg["bgm_track"],gain_db=change["gain_db"]),_gain_repair=True)
            if "caption" in change:
                start,old,new=change["caption"]
                end=next(b for a,b,text in cfg["captions"] if a==start and text==old)
                cfg["caption_repairs"].append([start,end,old,new])
                cfg["word_anchors"].pop(str(start),None)
            if "emphasis" in change:
                start,word,ms=change["emphasis"]
                cfg["word_anchors"][str(start)]=[word,ms]
    if not prior:
        raise ValueError("legacy portrait blocked: rebuild from aligned source and original audio")
    if data["captions"] != cfg["captions"]:
        raise ValueError("changed captions")
    edits = cfg.get("caption_repairs", [])
    if cfg.get("narration") and (root/"repair-first.json").exists():
        edits=json.loads((root/"repair-first.json").read_bytes()).get("edits",[])
    if edits:
        captions = [list(c) for c in cfg["captions"]]
        for edit in edits:
            a,b,old,new = edit
            if (not isinstance(new,str) or not new.strip() or
                    not any(a <= f["ms"] < b for f in screen["findings"])):
                raise ValueError("unbound caption repair")
            pos = captions.index([a,b,old])
            captions[pos] = [a,b,new]
        if cfg.get("_voice"):
            if prior.get("voice_checkpoint")!=cfg["_voice"]["id"]:
                raise ValueError("caption repair on another voice checkpoint")
            cfg=dict(cfg,_voice=dict(cfg["_voice"],captions=digest(captions)))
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
    if not cfg.get("profile"):
        cfg=dict(cfg)
        stopped=prepare_template(cfg)
        if stopped:
            return stopped
    original=cfg
    if cfg.get("narration") or cfg.get("host") or cfg.get("roughcut_dir"):
        from portrait_input import prepare
        cfg=dict(cfg,_portrait_host=current_review_host())
        normalize_voice(cfg)
        prepare(cfg)
        scope=json.loads((path.parent/"scope.json").read_bytes())
        if scope.get("portrait",{}).get("voice_checkpoint")!=cfg["_voice"]["id"]:
            raise ValueError("screen requires matching voice checkpoint")
    checker = Precheck(path.parent,cfg)
    task = checker.call("video_precheck_next",{})
    if task["status"] != "precheck":
        raise ValueError("screen already submitted; resume existing trial")
    checker.call("video_precheck_submit",answer)
    return produce(original,path)


def prepare_template(cfg, screen_host=None):
    from portrait_learning import ensure
    from model_review import CommandReviewer
    host = screen_host or current_review_host()
    if cfg.get("template_command"):
        host = None
    elif not host and cfg.get("screen_command"):
        host = CommandReviewer(**cfg["screen_command"]).request
    from portrait_media import route
    if cfg.get("media_tool") and cfg.get("template_command"):
        host = CommandReviewer(**cfg["template_command"]).request
    return ensure(cfg,route(cfg,host))


def preview(cfg,source,stopped):
    from portrait_learning import draft_template
    if source.get("profile") and not Path(source["profile"]).is_file():
        return dict(stopped,draft_blocker="missing candidate profile")
    if not all(cfg.get(k) for k in ("host","cuts","captions","audio")):
        return dict(stopped,draft_blocker="aligned source, cuts, audio and captions required")
    try:
        identity=draft_template(cfg,source)
    except (ValueError,FileNotFoundError) as exc:
        return dict(stopped,draft_blocker=str(exc))
    work=Path(cfg["profile"]).parent/"previews"
    work.mkdir(exist_ok=True,mode=0o700)
    if cfg.get("draft_sample") is True:
        from portrait_voice import sample
        sample(cfg,work)
    if cfg.get("_voice"):
        from portrait_input import direct
        direct(cfg)
    else:
        from portrait_input import stems
        stems(cfg)
    try:
        movie=render(cfg,work,draft=identity)
    except AssetGap as exc:
        return dict(stopped,draft_blocker="unresolved plan",requests=exc.requests,voice=cfg.get("_voice"))
    scope=json.loads(movie.with_suffix(".scope.json").read_bytes())
    if draft_template(cfg,source)!=identity:
        raise ValueError("candidate changed while rendering")
    missing=scope["portrait"]["missing"]
    tracks=scope["portrait"]["audio_tracks"]
    return dict(status="diagnostic_preview" if missing or not cfg.get("_voice") else "candidate_preview",
                voice=cfg.get("_voice"),music=bool(tracks.get("music") or tracks["kind"]=="aligned_mix"),
                effect_count=len(tracks["effects"]),
                template_status=stopped["status"],reason=stopped["reason"],candidate=str(movie),
                sha256=scope["sha256"],requests=missing,template_id=identity,release=False)


def normalize_voice(cfg):
    if cfg.get("roughcut_dir"):
        if cfg.get("narration") and Path(cfg["narration"]).resolve()!=(Path(cfg["roughcut_dir"])/"roughcut.mp4").resolve():
            raise ValueError("choose raw narration or Go roughcut")
        cfg["narration"]=str(Path(cfg["roughcut_dir"])/"roughcut.mp4")
    if not cfg.get("narration") and cfg.get("host"):
        cfg["narration"]=cfg["host"]
        if cfg.get("cuts"):
            cfg.setdefault("target_frames",sum(b-a for a,b in cfg["cuts"]))
    if cfg.get("narration"):
        path=Path(cfg["narration"])
        if path.name=="roughcut.mp4" and (path.parent/"receipt.json").is_file():
            cfg.setdefault("roughcut_dir",str(path.parent))


def produce(cfg, resume=None, *, screen_host=None):
    from portrait_skillopt import RejectedPlan
    from model_review import HostDisconnected,CommandReviewer
    from portrait_input import prepare_voice, direct, UnresolvedJoin
    cfg = dict(cfg,direct_precheck=True)
    for key in ("_voice","_source_pin","_director_task"):
        cfg.pop(key,None)
    learning=cfg.get("learn_only")
    draft=cfg.get("allow_draft_preview") is True and not resume and not learning
    diagnostic=cfg.get("diagnostic_only") is True
    if diagnostic and (not draft or cfg.get("narration") or cfg.get("roughcut_dir")):
        raise ValueError("diagnostic input is restricted to private prealigned drafts")
    if not learning and not diagnostic:
        normalize_voice(cfg)
    if cfg.get("voice_only") and (learning or resume or not cfg.get("narration")):
        raise ValueError("voice_only requires a fresh narration run")
    if cfg.get("narration") or learning:
        Path(cfg["private"]).mkdir(mode=0o700,parents=True,exist_ok=True)
    cfg["_portrait_host"]=screen_host or current_review_host()
    if not cfg["_portrait_host"] and cfg.get("screen_command"):
        cfg["_portrait_host"]=CommandReviewer(**cfg["screen_command"]).request
    try:
        # Voice decisions are keyed to the original recording, never the visual template.
        if cfg.get("narration") and not learning:
            prepare_voice(cfg)
        if cfg.get("voice_only") is True:
            from portrait_diagnostics import source_clock,run
            proof=None
            if sum(b-a for a,b in cfg["cuts"])<=1800 and len(cfg["cuts"])<=100:
                proof=source_clock(cfg,Path(cfg["private"])/"voice"/"checks",
                                   dict(ffmpeg=run("ffmpeg","-version").splitlines()[0]))
            return dict(status="voice_ready",voice=cfg["_voice"],audio=cfg["audio"],
                        speech_preview=proof,release=False)
        if not cfg.get("profile") or learning or draft:
            source=dict(cfg)
            stopped=prepare_template(cfg,screen_host)
            if stopped:
                if draft and stopped["status"]=="waiting_for_template_host":
                    return preview(cfg,source,stopped)
                return dict(stopped,voice=cfg.get("_voice"))
            if learning:
                return dict(status="template_ready",profile=cfg["profile"],portrait_db=cfg["portrait_db"],
                            reference_sha256=cfg["reference_sha256"],release=False)
        if diagnostic:
            return dict(status="diagnostic_only",reason="use narration for production",release=False)
        if cfg.get("narration"):
            direct(cfg)
        elif not resume:
            return dict(status="needs_narration",release=False)
        try:
            movie = Path(resume) if resume else render(cfg,cfg["private"])
        except AssetGap as gap:
            if not cfg.get("narration") or not cfg.get("_portrait_host"):
                raise
            from portrait_input import replan
            replan(cfg,gap.requests)
            movie=render(cfg,cfg["private"])
        if resume and cfg.get("_voice"):
            scope=json.loads((movie.parent/"scope.json").read_bytes())
            if scope.get("portrait",{}).get("voice_checkpoint")!=cfg["_voice"]["id"]:
                raise ValueError("resume requires matching voice checkpoint")
        return run_trial(movie,cfg,resume=bool(resume),screen_host=screen_host)
    except UnresolvedJoin as error:
        return dict(status="needs_revision",requires_realignment=True,
                    failed_joins=error.args[0],release=False)
    except RejectedPlan as exc:
        return dict(status="needs_revision",reason=str(exc),skillopt=exc.feedback,release=False)
    except HostDisconnected as exc:
        return dict(status="waiting_for_production_host",reason=str(exc),voice=cfg.get("_voice"),candidate=cfg.get("_resume_candidate"),release=False)
    except AssetGap as gap:
        result = dict(status="needs_revision",requires_assets=True,voice=cfg.get("_voice"),
                      requests=gap.requests,coverage=gap.coverage,release=False)
        if cfg.get("diagnostics") is True and all(cfg.get(k) for k in ("host","cuts","audio","diagnostic_words")):
            from portrait_diagnostics import record
            record(cfg,result)
        return result


if __name__=="__main__":
    import argparse
    parser = argparse.ArgumentParser()
    parser.add_argument("config",type=Path)
    parser.add_argument("--resume-feedback",help="Resume one private SkillOpt job without rendering")
    parser.add_argument("--voice-only",action="store_true",help="Prepare speech and stop before template work")
    parser.add_argument("--learn-only",action="store_true",help="Learn the reference without rendering")
    parser.add_argument("--resume",type=Path)
    parser.add_argument("--stdio",action="store_true",help="Send precheck and full review to the trusted host over JSON lines")
    parser.add_argument("--pull",action="store_true",help="Return a pending ticket for manual polling")
    args = parser.parse_args()
    cfg=json.loads(args.config.read_bytes())
    if args.resume_feedback:
        from portrait_skillopt import resume
        cfg["reference_sha256"]=checksum(Path(cfg["reference"]))
        answer=resume(cfg,args.resume_feedback)
        print(json.dumps(answer,ensure_ascii=False))
        raise SystemExit(0 if answer["status"]=="awaiting_independent_validation" else 2)
    if args.voice_only:
        cfg["voice_only"]=True
    if args.learn_only:
        cfg["learn_only"]=True
    if args.pull and args.stdio:
        parser.error("--pull and --stdio are mutually exclusive")
    if args.pull:
        cfg.pop("screen_command",None)
        cfg.pop("template_command",None)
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
    raise SystemExit(0 if result["status"] in ("reviewed_trial","pending_human_review","template_ready","voice_ready",
                                              "candidate_preview","diagnostic_preview") else 2)
