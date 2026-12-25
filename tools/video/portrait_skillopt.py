"""Conditional portrait feedback. Only validated director defects enter SkillOpt."""
from portrait_lock import exclusive
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import secrets
import tempfile

from skillopt_editorial import TRAIN_SCHEMA, write_bound
from skillopt_host_decision import PURPOSE, RESPONSE, HostDecision, digest, encode, read_packet
from template_direction import digest as key
from portrait_versions import ROUTES, resolve
from portrait_dimensions import AXES, STAMP, CHECKS

BASELINE = Path(__file__).with_name("portrait-director.md")
DEFECTS = {
    "plan must cover all captions": "Cover each caption exactly once, keyed by its supplied starting millisecond.",
    "unbound word emphasis": "Emphasize an actual spoken word within its caption interval.",
    "invalid title": "Keep each title within the matching caption interval and the allowed length.",
    "unsupported layout": "Select only a supported layout present in the current template.",
}


class RejectedPlan(ValueError):
    def __init__(self, error, feedback):
        super().__init__(error)
        self.feedback=feedback


def baseline(reference=None):
    return resolve(BASELINE.read_text(encoding="utf-8").strip(),reference)


def record_review(root, plan, screen):
    """A failed output is evidence of a symptom, never a diagnosis of planner error."""
    if screen["status"]!="needs_revision" or not screen.get("findings"):
        return
    cases=[]
    for finding in screen["findings"]:
        axis=finding.get("axis")
        target=("assets" if screen.get("requires_assets") or axis=="visual_semantics" else
                "audio" if axis in ("speech_join","speech","mix","layer_voice","layer_sfx","layer_bgm","music_ducking") else
                "motion_review" if axis=="motion" else "stage_diagnosis")
        cases.append(dict(ms=finding["ms"],axis=axis if isinstance(axis,str) and (axis in AXES or axis in CHECKS) else None,target=target,evidence_sha256=key(finding)))
    evidence=dict(schema="portrait-quality-feedback/v2",registry=STAMP,request=screen["request"],
                  baseline_sha256=plan.get("director_skill_sha256"),cases=cases,
                  status="blocked_needs_responsible_stage_evidence",promotion_allowed=False)
    from final_pull import private_write
    path=root/("feedback-"+key(evidence)+".json")
    try:
        private_write(path,evidence)
    except FileExistsError:
        if json.loads(path.read_bytes())!=evidence:
            raise ValueError("changed portrait failure evidence")


def reject(cfg,purpose,task,answers,error):
    raw=baseline(cfg["reference_sha256"]).encode()
    if task.get("director_skill_sha256")!=digest(raw) or not task["instruction"].startswith(raw.decode()):
        raise ValueError("unbound director baseline")
    marker=dict(schema="portrait-plan-rejection/v2",registry=STAMP,axis=ROUTES[error],stage=purpose,task_sha256=key(task),
                answer_hashes=answers,reference_sha256=cfg["reference_sha256"],
                baseline_sha256=digest(raw),error=error)
    job=key(marker)
    folder=Path(cfg["private"]).resolve()/"portrait-skillopt"/job
    folder.mkdir(mode=0o700,parents=True,exist_ok=True)
    if folder.resolve()!=folder or folder.stat().st_mode&0o077:
        raise ValueError("unsafe feedback directory")
    write_bound(folder/"baseline.md",raw)
    write_bound(folder/"failure.json",encode(marker))
    return resume(cfg,job)


def resume(cfg,job):
    if not re.fullmatch("[0-9a-f]{64}",job):
        raise ValueError("invalid feedback ID")
    root=Path(cfg["private"]).resolve()/"portrait-skillopt"/job
    if root.resolve()!=root or root.stat().st_mode&0o077:
        raise ValueError("unsafe feedback directory")
    with (root/"worker.lock").open("a") as lock:
        exclusive(lock,wait=True)
        marker=json.loads(read_packet(root/"failure.json"))
        raw=read_packet(root/"baseline.md")
        if (key(marker)!=job or marker["baseline_sha256"]!=digest(raw) or raw!=baseline(cfg["reference_sha256"]).encode()
                or marker["stage"] not in ("portrait_direct","portrait_replan")
                or marker["reference_sha256"]!=cfg["reference_sha256"]):
            raise ValueError("stale portrait feedback")
        expected=DEFECTS[marker["error"]]
        axis=ROUTES[marker["error"]]
        legacy=marker["schema"]=="portrait-plan-rejection/v1"
        if not legacy and (marker["schema"]!="portrait-plan-rejection/v2" or
                           marker["registry"]!=STAMP or marker["axis"]!=axis):
            raise ValueError("stale dimension feedback")
        prompt="Plan portrait caption cues."
        if not legacy:
            prompt+=" Focus on "+axis+". "+AXES[axis]["observe"]
        training=dict(schema=TRAIN_SCHEMA,skill_sha256=digest(raw),cases=[
            dict(id="director-contract",split="train",instruction=prompt,
                 answer="The director proposal failed the structural validator after correction.",
                 failure=expected)])
        write_bound(root/"training.json",encode(training))
        fresh=not (root/"reflection"/"request.json").exists()
        result=dispatch(root,raw)
        # Only relay a new native request once. On ambiguous transport failure
        # keep the original ticket for manual reconciliation without resending.
        host=cfg.get("_portrait_host")
        if fresh and result["status"]=="waiting_for_host" and host:
            if relay(host,result,cfg["private"]):
                result=dispatch(root,raw)
        return dict(result,job=job,axis=axis,registry=None if legacy else STAMP,
                    rollback_sha256=marker["baseline_sha256"],promotion_allowed=False,release=False)


def relay(host,ticket,private=None):
    path=Path(ticket["request"])
    packet=read_packet(path)
    if digest(packet)!=ticket["request_sha256"]:
        raise ValueError("changed reflection request")
    request=json.loads(packet)
    nonce=secrets.token_hex(20)
    msg=dict(purpose=PURPOSE,nonce=nonce,fresh_context=True,request_sha256=digest(packet),
             task=request,contract="Echo id if supplied, nonce, request_sha256, reviewer and result. "
             "Supply only a short editorial justification in the reasoning field. No raw media or transcript.")
    from model_review import HostDisconnected
    try:
        from portrait_usage import invoke
        reply=invoke(private,host,msg)
    except (HostDisconnected,RuntimeError,ValueError,OSError):
        return False
    if (not isinstance(reply,dict) or reply.get("blocked") or reply.get("nonce")!=nonce
            or reply.get("request_sha256")!=digest(packet)
            or ("id" in msg and reply.get("id")!=msg["id"])):
        return False
    response=encode(dict(schema=RESPONSE,request_sha256=digest(packet),reviewer=reply.get("reviewer"),
                         result=reply.get("result")))
    # Apply the existing host decoder before sealing a response.
    system,sep,user=request["prompt"].partition("\n\n--- TRAINING DATA ONLY ---\n")
    if not sep:
        return False
    with tempfile.TemporaryDirectory(dir=path.parent.parent) as tmp:
        trial=HostDecision(Path(tmp)/path.parent.name)
        trial.directory.mkdir(mode=0o700)
        try:
            write_bound(trial.response,response)
            trial.exchange(system,user)
        except (TypeError,ValueError):
            return False
    write_bound(path.with_name("response.json"),response)
    return True


def dispatch(root,raw):
    host=root/"reflection"
    request=host/"request.json"
    response=host/"response.json"
    candidate=root/"candidate.md"
    terminal=root/"outcome.json"
    def waiting():
        data=read_packet(request)
        if json.loads(data).get("purpose")!=PURPOSE:
            raise ValueError("wrong reflection purpose")
        return dict(status="waiting_for_host",request=str(request),request_sha256=digest(data))
    if host.is_symlink():
        raise ValueError("unsafe decision directory")
    if terminal.exists():
        result=json.loads(read_packet(terminal))
        if (result["request_sha256"]!=waiting()["request_sha256"]
                or result["response_sha256"]!=digest(read_packet(response))
                or result.get("candidate_sha256")!=(digest(read_packet(candidate)) if candidate.exists() else None)):
            raise ValueError("changed reflection evidence")
        return result
    if candidate.exists() or response.exists() and not request.exists():
        return dict(status="feedback_blocked",reason="incomplete_receipt")
    if request.exists() and not response.exists():
        return waiting()
    python=os.environ.get("AF_SKILLOPT_PYTHON") or sys.executable
    if not Path(python).is_absolute() or not os.access(python,os.X_OK):
        return dict(status="awaiting_provider",reason="missing_python")
    cmd=[python,"-E","-s",str(Path(__file__).with_name("skillopt_editorial.py").resolve()),"propose",
         "--skill",str(root/"baseline.md"),"--training",str(root/"training.json"),
         "--output",str(candidate),"--provider","external","--decision-dir",str(host)]
    try:
        run=subprocess.run(cmd,capture_output=True,timeout=90,text=True)
    except (OSError,subprocess.TimeoutExpired):
        return dict(status="feedback_blocked",reason="worker_unavailable")
    if run.returncode==75:
        return waiting()
    if run.returncode==2 and "No module named" in run.stderr:
        return dict(status="awaiting_provider",reason="missing_skillopt_dependency")
    if run.returncode not in (0,1) or not request.exists() or not response.exists():
        return dict(status="feedback_blocked",reason="reflection_failed",exit_code=run.returncode)
    result=dict(request_sha256=waiting()["request_sha256"],response_sha256=digest(read_packet(response)))
    if run.returncode==0:
        proposed=read_packet(candidate)
        if not proposed.startswith(raw+b"\n\n") or not proposed[len(raw):].strip():
            raise ValueError("invalid candidate")
        result.update(status="awaiting_independent_validation",candidate=str(candidate),
                      candidate_sha256=digest(proposed))
    elif run.stdout.strip()=="No planning Skill edit proposed.":
        result.update(status="blocked_no_candidate")
    else:
        return dict(status="feedback_blocked",reason="unexpected_worker_exit")
    write_bound(terminal,encode(result))
    return result
