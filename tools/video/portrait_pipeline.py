"""Domain callbacks for the StepHarbor portrait graph. No offline scheduler."""
import hashlib
from functools import lru_cache
import json
import os
from pathlib import Path
import subprocess
import tempfile

import portrait_input as speech
import portrait_trial as trial
import portrait_voice as voice
from model_review import CommandReviewer, HostDisconnected
from portrait_recut import AssetGap
from portrait_skillopt import RejectedPlan
from release_verified import checksum
from trial_review import current_review_host


@lru_cache(maxsize=1)
def binary():
    configured=os.environ.get("AF_PORTRAIT_DAG")
    if configured:
        path=Path(configured)
        if not path.is_absolute() or not path.is_file():
            raise ValueError("AF_PORTRAIT_DAG must name an absolute installed binary")
        return path
    # Source checkout: use the pinned module and Go's build cache, never a PATH
    # lookup for a possibly obsolete agentfactory from another worktree.
    import atexit
    tmp=tempfile.TemporaryDirectory(prefix="portrait-dag-")
    atexit.register(tmp.cleanup)
    exe=Path(tmp.name)/("portrait-dag.exe" if os.name=="nt" else "portrait-dag")
    subprocess.run(["go","build","-mod=readonly","-o",str(exe),"./cmd/portrait-dag"],
                   cwd=Path(__file__).resolve().parents[2],check=True,timeout=240,
                   env=dict(os.environ,GOWORK="off"),stdout=subprocess.DEVNULL)
    return exe


class Production:
    def __init__(self, config, resume, host, submission):
        cfg=self.cfg={k:v for k,v in config.items() if not k.startswith("_")}
        cfg["direct_precheck"]=True
        self.host=host
        self.resume=Path(resume) if resume else None
        self.submission=submission
        self.private=Path(cfg["private"]).resolve()
        self.private.mkdir(mode=0o700,parents=True,exist_ok=True)
        self.runtime=None
        self.check_only=False
        self.on_stage=None
        self.movie=None
        self.work=self.private
        self.draft_id=None
        self.steps=None
        self.pending=None
        self.result=None
        self.retries=cfg.get("retries",2)
        if type(self.retries)!=int or not 0<=self.retries<=5:
            raise ValueError("invalid revision limit")
        self.draft=cfg.get("allow_draft_preview") is True and not resume and not cfg.get("learn_only")
        if cfg.get("diagnostic_only") is True:
            if not self.draft or cfg.get("narration") or cfg.get("roughcut_dir"):
                raise ValueError("diagnostic input is restricted to private prealigned drafts")
            self.mode="diagnostic"
        elif cfg.get("learn_only"):
            self.mode="learn"
        else:
            trial.normalize_voice(cfg)
            if resume:
                self.mode="resumeVoice" if cfg.get("narration") else "resume"
            else:
                self.mode="production"
        if cfg.get("voice_only"):
            if self.mode!="production" or not cfg.get("narration"):
                raise ValueError("voice_only requires a fresh narration run")
            self.mode="voice"
        cfg["_portrait_host"]=host or current_review_host()
        if not cfg["_portrait_host"] and cfg.get("screen_command"):
            cfg["_portrait_host"]=CommandReviewer(**cfg["screen_command"]).request

    def source(self):
        cfg=self.cfg
        if not cfg.get("narration"):
            self.result=dict(status="needs_narration",release=False)
            return
        task=self.task=speech.source_task(cfg)
        rows=task.get("prior_captions",[])
        tokens=[]
        if task.get("words_sha256"):
            path=Path(cfg["diagnostic_words"])
            raw=path.read_bytes()
            if hashlib.sha256(raw).hexdigest()!=task["words_sha256"]:
                raise ValueError("ASR changed during roughcut")
            segment=0
            for i,(a,b,text,score) in enumerate(json.loads(raw)):
                while segment+1<len(rows) and a>=rows[segment+1][0]:
                    segment+=1
                tokens.append(dict(index=i,segment=segment,text=text,start_ms=a,end_ms=b,probability=score))
        else:
            evidence=dict(source=task["source"],sha256=task["sha256"],frames=task["frames"],
                instruction="从原声获取真实 ASR 词时钟。返回 [起始毫秒,结束毫秒,原词,置信度,语句序号] 数组。禁止插值或猜测，不能转写则 blocked。")
            def validate(words):
                if not isinstance(words,list) or not 0<len(words)<=50000:
                    raise ValueError("missing original ASR")
                last=segment=0
                for a,b,text,score,index in words:
                    if (not all(type(x) is int for x in (a,b,index)) or not last<=a<=b or
                            b>round(task["frames"]*1000/30)+33 or index<segment or
                            not isinstance(text,str) or not text or type(score) not in (int,float)
                            or not 0<=score<=1):
                        raise ValueError("invalid original word")
                    last,segment=b,index
                return words
            words=speech.request(cfg,"narration_transcribe",evidence,validate)
            task["source_words"]=words
            tokens=[dict(index=i,segment=seg,text=t,start_ms=a,end_ms=b,probability=p)
                    for i,(a,b,t,p,seg) in enumerate(words)]
        return dict(frames=task["frames"],tokens=tokens,quiet=[
            dict(start_ms=round(a*1000/30),end_ms=round(b*1000/30))
            for a,b in task.get("quiet_candidates",[])])

    def splice(self):
        cfg=self.cfg
        speech.splice(cfg,self.task,*self.selection)
        frames=sum(b-a for a,b in cfg["cuts"])
        from precheck import join_times
        joins=join_times({"inputs":{"cuts":cfg["cuts"]}})+voice.inherited_joins(self.task,cfg["cuts"])
        return dict(frames=frames,audio=cfg["audio"],audioSHA=checksum(Path(cfg["audio"])),
                    joins=sorted({round(ms*.03) for ms in joins}),captions=[dict(start=round(a*.03),end=round(b*.03),text=t)
                                             for a,b,t in cfg["captions"]])

    def commit_voice(self):
        cfg=self.cfg
        voice.checkpoint(cfg,self.task)
        if self.mode=="voice":
            from portrait_diagnostics import source_clock,run
            proof=None
            if sum(b-a for a,b in cfg["cuts"])<=1800 and len(cfg["cuts"])<=100:
                proof=source_clock(cfg,self.private/"voice"/"checks",
                                   dict(ffmpeg=run("ffmpeg","-version").splitlines()[0]))
            self.result=dict(status="voice_ready",voice=cfg["_voice"],audio=cfg["audio"],
                             speech_preview=proof,release=False)

    def template(self):
        cfg=self.cfg
        if cfg.get("profile") and self.mode!="learn" and not self.draft:
            return
        self.original=dict(cfg)
        stopped=trial.prepare_template(cfg,self.host)
        if stopped:
            if self.draft and stopped["status"]=="waiting_for_template_host":
                self.stopped=stopped
                selected=trial.preview(cfg,self.original,stopped)
                if isinstance(selected,dict):
                    self.result=selected
                else:
                    self.draft_id,self.work=selected
            else:
                self.result=dict(stopped,voice=cfg.get("_voice"))
        elif self.mode=="learn":
            self.result=dict(status="template_ready",profile=cfg["profile"],portrait_db=cfg["portrait_db"],
                             reference_sha256=cfg["reference_sha256"],release=False)
        elif self.mode=="diagnostic":
            self.result=dict(status="diagnostic_only",reason="use narration for production",release=False)

    def restore(self):
        cfg=self.cfg
        self.movie=self.resume.resolve(strict=True)
        root=self.movie.parent
        if self.movie.name!="review.mp4" or root.name!="run" or root.parent.parent!=self.private:
            raise ValueError("not a staged trial")
        if cfg.get("_voice"):
            scope=json.loads((root/"scope.json").read_bytes())
            if scope.get("portrait",{}).get("voice_checkpoint")!=cfg["_voice"]["id"]:
                raise ValueError("resume requires matching voice checkpoint")
        if self.submission is not None:
            from precheck import Precheck
            checker=Precheck(root,cfg)
            if checker.call("video_precheck_next",{})["status"]!="precheck":
                raise ValueError("screen already submitted; resume existing trial")
            checker.call("video_precheck_submit",self.submission)

    def assets(self):
        for attempt in range(2):
            try:
                self.steps=trial.render(self.cfg,self.work,draft=self.draft_id,staged=True)
                self.pending=next(self.steps)
                return
            except AssetGap as gap:
                # A rejected budget used to exit before the draft replanner
                # could ask the director for footage topics.
                if (self.draft_id and not attempt and self.cfg.get("_portrait_host")
                        and self.cfg.get("_director_task")
                        and any(r.get("action")=="replan" for r in gap.requests)):
                    try:
                        speech.replan(self.cfg,gap.requests)
                    except (HostDisconnected,AssetGap):
                        pass
                    else:
                        self.cfg["_budget_replanned"]=True
                        continue
                if self.draft_id:
                    self.result=dict(self.stopped,draft_blocker="unresolved plan",requests=gap.requests,
                                     voice=self.cfg.get("_voice"))
                    return
                if attempt or not self.cfg.get("_portrait_host"):
                    raise
                speech.replan(self.cfg,gap.requests)

    def advance(self,name):
        if name=="precheck" and self.steps is None:
            self.steps=trial.run_trial(self.movie,self.cfg,resume=bool(self.resume),
                                        screen_host=self.host,staged=True)
            self.pending=next(self.steps)
        if name!=self.pending:
            if name in ("assets","mix","encode","inspect") and self.pending=="precheck":
                return {"status":"skipped"}
            if name in ("review","export") and self.pending=="repair":
                return {"status":"skipped"}
            raise ValueError("unexpected production phase: "+name+" awaiting "+str(self.pending))
        try:
            self.pending=next(self.steps)
        except StopIteration as done:
            self.steps=self.pending=None
            if name=="inspect" and self.movie is None:
                self.movie=done.value
                if self.draft_id:
                    self.result=trial.draft_result(self.cfg,self.original,self.stopped,self.draft_id,self.movie)
            else:
                self.result=done.value

    def dispatch(self,name,editorial):
        if name=="runtime":
            from portrait_runtime import inspect_runtime
            self.runtime=inspect_runtime(self.mode,self.cfg,self.draft)
            self.cfg["_runtime"]=self.runtime
            if self.runtime["renderer"]=="local" and not self.runtime["missing"]:
                self.cfg.update(draft_renderer="local",preview_font=self.runtime["preview_font"])
            if self.runtime["missing"] or self.check_only:
                self.result=dict(status="runtime_blocked" if self.runtime["missing"] else "runtime_ready",release=False)
            return
        if name=="source":
            return self.source()
        if name=="roughcut":
            self.selection=speech.roughcut(self.cfg,self.task,editorial)
        elif name=="splice":
            return self.splice()
        elif name=="finecut":
            failed=[x for x in editorial.get("seams") or [] if not x["passed"]]
            if failed:
                raise speech.UnresolvedJoin(failed)
            self.cfg["_finecut"]=editorial
        elif name=="voice":
            self.commit_voice()
        elif name=="template":
            self.template()
        elif name=="director":
            if (self.runtime and self.runtime["renderer"]=="local" and not self.draft_id
                    and self.runtime["native_missing"]):
                self.result=dict(status="runtime_blocked",release=False,voice=self.cfg.get("_voice"))
                return
            if self.mode=="diagnostic":
                speech.stems(self.cfg)
            else:
                speech.direct(self.cfg)
        elif name=="restore":
            self.restore()
        elif name=="assets" and self.steps is None:
            self.assets()
        else:
            return self.advance(name)

    def execute(self,phase):
        cfg=self.cfg
        try:
            return self.dispatch(phase["stage"],phase["editorial"]) or {}
        except speech.UnresolvedJoin as error:
            self.result=dict(status="needs_revision",requires_realignment=True,
                             failed_joins=error.args[0],release=False)
        except RejectedPlan as exc:
            self.result=dict(status="needs_revision",reason=str(exc),skillopt=exc.feedback,release=False)
        except HostDisconnected as exc:
            self.result=dict(status="waiting_for_production_host",reason=str(exc),voice=cfg.get("_voice"),
                             candidate=cfg.get("_resume_candidate"),release=False)
        except AssetGap as gap:
            self.result=dict(status="needs_revision",requires_assets=True,voice=cfg.get("_voice"),
                             requests=gap.requests,coverage=gap.coverage,release=False)
            if cfg.get("diagnostics") is True and all(cfg.get(k) for k in ("host","cuts","audio","diagnostic_words")):
                from portrait_diagnostics import record
                record(cfg,self.result)
        return {}

    def run(self):
        folder=self.private/"dag"
        folder.mkdir(mode=0o700,exist_ok=True)
        try:
            executable=binary()
        except (ValueError,OSError,subprocess.SubprocessError) as error:
            return dict(status="runtime_blocked",release=False,reason=str(error),
                        action="Check Go dependencies or run setup-portrait.sh to rebuild portrait-dag")
        with tempfile.NamedTemporaryFile(dir=folder,prefix="run-",suffix=".jsonl",mode="w",delete=False) as log, \
                subprocess.Popen([str(executable)],stdin=subprocess.PIPE,stdout=subprocess.PIPE,
                                 text=True,encoding="utf8") as process:
            def send(data):
                print(json.dumps(data,allow_nan=False),file=process.stdin,flush=True)
            try:
                send(dict(mode=self.mode,retries=self.retries))
                last=None
                for line in process.stdout:
                    phase=json.loads(line)
                    if "done" in phase:
                        if (not self.result or phase["done"]!=last or phase["status"]!=self.result["status"]
                                or process.wait(timeout=15)!=0):
                            raise RuntimeError("invalid StepHarbor terminal receipt")
                        if self.runtime is not None:
                            self.result["runtime"]=self.runtime
                        return self.result
                    if last is None and phase.get("stage")!="runtime":
                        return dict(status="runtime_blocked",release=False,
                                    reason="outdated portrait-dag, rebuild with setup-portrait.sh")
                    if self.result is not None:
                        raise RuntimeError("unexpected work after terminal result")
                    last=phase["id"]
                    print(json.dumps(dict(node=last,state="started")),file=log,flush=True)
                    if self.on_stage:
                        self.on_stage(phase["stage"])
                    cache=self.cfg.get("_cache")
                    offset=len(cache.hits) if cache else 0
                    payload=self.execute(phase)
                    status=self.result["status"] if self.result is not None else payload.pop("status","completed")
                    print(json.dumps(dict(node=last,state=status,cache_hits=cache.hits[offset:] if cache else [],
                                          voice=(self.cfg.get("_voice") or {}).get("id"))),
                          file=log,flush=True)
                    send(dict(id=last,status=status,stop=self.result is not None,**payload))
                raise RuntimeError("StepHarbor stopped before a terminal receipt at "+str(last))
            finally:
                if process.poll() is None:
                    process.kill()
                if self.steps is not None:
                    self.steps.close()
