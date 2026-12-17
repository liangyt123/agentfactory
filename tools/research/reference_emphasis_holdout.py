#!/usr/bin/env python3
"""Freeze one reference explanation and test its visual claim on held-out speech opportunities.

Uses the existing AgentFactory media-research StepHarbor capture/replay
command. It never writes SQLite, invokes a reviewer, or promotes a rule.
"""
import argparse
from collections import Counter
import hashlib
import json
import math
from pathlib import Path
import re
import subprocess
import sys

import numpy as np
from PIL import Image

from prepare_media_study import prepare
from research_backend import prepare_external, write_new
from research_provider import hash_file, read_json, require, validate_request

SCHEMA = "agentfactory.reference-emphasis-holdout/v1"
FPS = 30
BOUNDARY = 60*FPS
REVEAL = re.compile(r"关键问题来了|答案是|你是不是猜到了|你猜到了|真正的答案|到底是谁")
RECAP = re.compile(r"说白了|换句话说|也就是说|归根结底|说穿了")
HANDOFF = re.compile(r"我们再看|我们再说|接下来|回到前面")


def compact(d):
    return json.dumps(d,sort_keys=True,separators=(",",":"),ensure_ascii=False,allow_nan=False).encode()


def digest(raw):
    return hashlib.sha256(raw).hexdigest()


def digest_ok(x):
    return type(x) is str and re.fullmatch("[0-9a-f]{64}",x) is not None


def freeze(explanation,speech,expected,source):
    notes=explanation.read_bytes()
    spoken=speech.read_bytes()
    require(len(notes)<=64<<10 and digest_ok(expected) and digest(notes)==expected,
            "the exact frozen explanation SHA is required")
    doc,asr=json.loads(notes),json.loads(spoken)
    require(doc["status"]=="frozen_hypotheses_only" and doc["decode"]["frames"]==BOUNDARY and
            doc["decode"]["time_base"]=="1/15360","unsupported source clock or candidate status")
    require(digest_ok(source) and doc["source_sha256"]==asr["source_sha256"]==source
            and doc["asr_sha256"]==digest(spoken),"source or speech differs from frozen explanation")
    rules=[r for r in doc["rules"] if r["id"]=="06"]
    require(len(rules)==1,"exactly one emphasis hypothesis required")
    rule=rules[0]
    start,stop=rule["frames"]
    witness = re.search(r"f([0-9]+)[–-]([0-9]+)",rule["counterexample"])
    require(witness is not None,"missing frozen same-meaning counterexample")
    c0,c1=map(int,witness.groups())
    require(0<=c0<c1<start<stop<BOUNDARY and stop-start<250,"invalid training evidence boundary")
    windows=[dict(id="first_minute_emphasis",role="training_positive",start=max(0,start-3),end=min(BOUNDARY,stop+2),step=2),
             dict(id="first_minute_plain_same_meaning",role="training_negative",start=c0,end=c1+1,step=3)]
    last=-1
    segments=asr["segments"]
    require(type(segments) is list and 1<=len(segments)<=4096,"invalid speech coverage")
    for row in segments:
        t0,t1=row["start"],row["end"]
        require(all(type(t) in (int,float) and math.isfinite(t) for t in (t0,t1))
                and last<=t0<t1<=1800 and isinstance(row["text"],str),"speech range invalid")
        last=t0
    for tag,pattern,budget in (("answer_opportunity",REVEAL,2),("recap_control",RECAP,1),("handoff_control",HANDOFF,1)):
        matches=[]
        for i,row in enumerate(segments):
            if row["start"]<60 or not pattern.search(row["text"]):
                continue
            a=max(BOUNDARY,math.floor((row["start"]-.42)*FPS))
            b=min(a+294, math.ceil((row["end"]+6.25)*FPS))
            if b>a+300 or any(not (b+18<=w["start"] or a>=w["end"]+18)
                             for w in windows if w["role"] not in ("training_positive","training_negative")):
                continue
            matches.append(i)
            windows.append(dict(id=f"{tag}_{len(matches)}",role=tag,start=a,end=b,step=5,cue=i,
                                cue_sha256=digest(row["text"].encode())))
            if len(matches)>=budget:break
    require(any(r["role"]=="answer_opportunity" for r in windows) and
            any(r["role"].endswith("_control") for r in windows),"no independent opportunities and controls")
    return dict(schema=SCHEMA,source_sha256=source,rule_id="06",promotion_allowed=False,
                explanation_sha256=expected,asr_sha256=digest(spoken),
                candidate=dict(label=rule["label"],hypothesis=rule["hypothesis"],
                               reference_frames=rule["frames"],counterexample_frames=[c0,c1],
                               pending=rule["pending"]),
                selection="Same source ASR only; nonoverlapping held-out cues beyond first minute selected before decoding.",
                windows=windows)


def visual(frame):
    """Conservative mechanism proxy for the spatial rail + two red glyph shapes."""
    h,w,channels=frame.shape
    require(channels==3 and h>=128 and w>=72,"unexpected evidence raster")
    crop=frame[round(h*.716):round(h*.835)].astype(np.int16)
    r,g,b=crop.transpose(2,0,1)
    lhs=slice(round(w*.025),round(w*.44))
    rhs=slice(round(w*.56),round(w*.963))
    pale=(np.ptp(crop,axis=-1)<37)&(crop.min(axis=-1)>112)&(crop.max(axis=-1)<236)
    blue=(b-r>=22)&(g-r>=13)&(b>=47)&(r<140)
    glyph=(r>=127)&(r-g>=26)&(r-b>=24)&(g<172)
    lrows=pale[:,lhs].mean(1)>=.64
    rrows=blue[:,rhs].mean(1)>=.62
    left=np.flatnonzero(lrows)
    right=np.flatnonzero(rrows)
    # The observed rails are adjacent, offset strips. Their rows need not
    # overlap. Keep the spacing bound to reject unrelated colour blocks.
    rails=(len(left)>=h*.012 and len(right)>=h*.012 and
           h*.012<=np.median(left)-np.median(right)<=h*.10 and left[0]-right[-1]<=h*.045)
    xy=np.where(glyph)
    visible=bool(rails and len(xy[0])>=h*w*.00032 and np.ptp(xy[1])>=w*.09)
    white=((crop.min(-1)>184)&(np.ptp(crop,axis=-1)<39)).sum()
    scene=frame[::8,::8].astype(np.int16)[:round(h*.66/8)]
    return dict(rails=bool(rails),glyph=glyph,visible=visible,white=int(white),context=scene)


def assess(pictures):
    vis=[(f,visual(r)) for f,r in pictures]
    var=[]
    def mask_iou(a,b):
        return float((a&b).sum()/max(1,(a|b).sum()))
    settled={}
    for i,(f,m) in enumerate(vis[1:-1],start=1):
        prior,next_=vis[i-1][1],vis[i+1][1]
        if (m["visible"] and prior["visible"] and next_["visible"] and
                min(mask_iou(m["glyph"],q["glyph"]) for q in (prior,next_))>=.46):
            settled[f]=m
    for i,(a,x) in enumerate(vis):
        if a not in settled:continue
        for b,y in vis[i+1:]:
            if b-a>3.6*FPS:break
            if b not in settled or b-a<.55*FPS:continue
            change=float(np.abs(x["context"]-y["context"]).mean())
            if change>24:continue
            iou=mask_iou(x["glyph"],y["glyph"])
            if iou<.26:
                var.append(dict(first_frame=a,second_frame=b,mask_iou=round(iou,4),
                                context_rgb_mae=round(change,3)))
    # A contrast requires non-rail lit caption observations rather than
    # only silence, motion, or unlabelled absence of signal.
    ordinary=[f for f,m in vis if not m["rails"] and 25<=m["white"]<=1700]
    matches=sum(m["rails"] for _,m in vis)
    return dict(status=("two_glyph_states_on_shared_rails" if var else
                        "observed_without_two_beat_rails" if matches==0 and len(ordinary)>=3 else "unknown"),
                observed_rails_frames=matches,white_caption_proxy_frames=ordinary[:6],
                pair=var[0] if var else None,sampled_frames=len(vis),
                semantic_and_audio_verification="not_assessed")


def study_window(plan,w,source,root,agentfactory):
    # Reuse the tested local external handoff and capture/replay DAG.
    loc=root/w["id"]
    request=prepare(source,loc,w["start"],w["end"],w["step"],timeout=180)
    pinned=loc/"input"/"frozen-hypothesis.json"
    write_new(pinned,plan)
    r=read_json(request)
    p=validate_request(r)
    external=prepare_external(r,p)
    # Application processes the already-frozen handoff as declarative data.
    write_new(Path(external["candidate"]),dict(schema="agentfactory.external-research-candidate/v1",
              request_sha256=external["request_sha256"], findings=[plan["candidate"]["hypothesis"]],
              unknowns=["The source hypothesis is not a decision about this new sample.",
                        "This replay proves sampled bytes, not causation or visual semantics."],promotion_allowed=False))
    team=Path(__file__).resolve().parent
    cmd=[str(agentfactory),"media-research","-execute","-python",str(Path(sys.executable).resolve()),
         "-runner",str(team/"research_provider.py"),"-request",str(request)]
    run=subprocess.run(cmd,check=True,capture_output=True,text=True,timeout=185)
    packet=json.loads(run.stdout)
    return verify_study(plan,w,loc,packet)


def verify_study(plan,w,loc,packet):
    receipt,replay=packet["research"],packet["media_replay"]
    evidence=loc/"run1"/"media-evidence.json"
    require(receipt["status"]=="completed_candidate" and receipt["agent_process_started"] is False
            and replay["status"]=="observation_reproduced" and replay["promotion_allowed"] is False and
            replay["source_sha256"]==plan["source_sha256"] and replay["evidence_sha256"]==hash_file(evidence) and
            replay["frame_interval"]==[w["start"],w["end"]] and replay["step"]==w["step"] and
            replay["research_receipt_sha256"]==hash_file(loc/"run1"/"receipt.json"),
            "the StepHarbor replay receipt failed explicit re-binding")
    p=read_json(evidence,1<<20)
    wanted=list(range(w["start"],w["end"],w["step"]))
    require([x["frame"] for x in p["samples"]]==wanted and
            replay["samples_verified"]==len(wanted),"missing reference frames")
    pictures=[]
    for row in p["samples"]:
        # Never follow a path invented by an external candidate.
        f=Path(row["preview"])
        require(f.resolve(strict=True).is_relative_to(loc/"work") and
                not f.is_symlink() and hash_file(f)==row["preview_sha256"],"unbound frame preview")
        with Image.open(f) as im:
            pictures.append((row["frame"],np.asarray(im.convert("RGB"))))
    result=assess(pictures)
    used={f for f in result["white_caption_proxy_frames"]}
    if result["pair"]:used|={result["pair"]["first_frame"],result["pair"]["second_frame"]}
    if not used:used|={wanted[0],wanted[len(wanted)//2],wanted[-1]}
    result["frame_witnesses"]=[{k:r[k] for k in ("frame","preview_sha256","decoded_rgb_sha256")}
                               for r in p["samples"] if r["frame"] in used]
    result.update(window=w["id"], role=w["role"], inspected_shape_sha256=hash_file(evidence),
                  research_receipt_sha256=hash_file(loc/"run1"/"receipt.json"),
                  replay_receipt_sha256=hash_file(loc/"run1"/"media-replay.json"))
    return result


def conclude(results):
    r={x["window"]:x for x in results}
    train_yes=r["first_minute_emphasis"]["status"]=="two_glyph_states_on_shared_rails"
    train_no=r["first_minute_plain_same_meaning"]["status"]=="observed_without_two_beat_rails"
    later=[x for x in results if not x["role"].startswith("training")]
    counted=Counter((x["role"],x["status"]) for x in later)
    found=counted["answer_opportunity","two_glyph_states_on_shared_rails"]
    controls=sum(v for (role,state),v in counted.items() if role.endswith("_control") and
                 state=="observed_without_two_beat_rails")
    return dict(status=("detector_unqualified_abstained" if not (train_yes and train_no) else
                        "underpowered_no_heldout_reveal_positive" if not found else
                        "visual_candidate_needs_independent_semantic_review"),
                fits_opening_pair=bool(train_yes and train_no),holdout_reveal_positives=found,
                holdout_plain_controls=controls,causation_established=False,promotion_allowed=False)


def main():
    p=argparse.ArgumentParser(description=__doc__)
    for k in ("explanation","speech","video","root","agentfactory"):
        p.add_argument("--"+k,type=Path,required=True)
    p.add_argument("--expected-explanation-sha",required=True)
    p.add_argument("--previous-study",type=Path,
                   help="reassess already reproduced private samples; this does not re-decode video")
    a=p.parse_args()
    try:
        root=a.root.parent.resolve(strict=True)/a.root.name
        root.mkdir(mode=0o700)
        source=a.video.resolve(strict=True)
        src=hash_file(source)
        agentfactory=a.agentfactory.resolve(strict=True)
        plan=freeze(a.explanation,a.speech,a.expected_explanation_sha,src)
        plan["visual_observer_sha256"]=hash_file(Path(__file__))
        frozen=root/"candidate-frozen.json"
        write_new(frozen,plan)
        fh=hash_file(frozen)
        print(f"frozen candidate {fh}, windows={len(plan['windows'])}",flush=True)
        out=[]
        previous=a.previous_study.resolve(strict=True) if a.previous_study else None
        if previous:
            old=read_json(previous/"candidate-frozen.json")
            historical=read_json(previous/"verification.json")
            require({k:v for k,v in old.items() if k!="visual_observer_sha256"}==
                    {k:v for k,v in plan.items() if k!="visual_observer_sha256"} and
                    historical["candidate_file_sha256"]==hash_file(previous/"candidate-frozen.json") and
                    historical["run_kind"]=="actual_media_research_step_harbor_replay" and
                    historical["agentfactory_binary_sha256"]==hash_file(agentfactory),
                    "previous actual replay does not match these frozen windows and source")
        for w in plan["windows"]:
            if previous:
                loc=previous/w["id"]
                packet=dict(research=read_json(loc/"run1"/"receipt.json"),
                            media_replay=read_json(loc/"run1"/"media-replay.json"))
                earlier=[b for b in historical["observations"] if b["window"]==w["id"]]
                require(len(earlier)==1 and earlier[0]["replay_receipt_sha256"]==
                        hash_file(loc/"run1"/"media-replay.json") and
                        earlier[0]["research_receipt_sha256"]==hash_file(loc/"run1"/"receipt.json"),
                        "completed study's media receipt changed")
                out.append(verify_study(plan,w,loc,packet))
            else:
                out.append(study_window(plan,w,source,root,agentfactory))
            print(f"{w['id']}={out[-1]['status']}",flush=True)
        require(hash_file(source)==src and hash_file(frozen)==fh and
                hash_file(a.explanation)==a.expected_explanation_sha and hash_file(a.speech)==plan["asr_sha256"],
                "reference, frozen candidate or evidence inputs changed during replay")
        result=dict(schema=SCHEMA,phase="research_candidate_only",source_sha256=src,
                    candidate_file_sha256=fh,agentfactory_binary_sha256=hash_file(agentfactory),
                    run_kind=("reassessment_of_actual_step_harbor_media_replay" if previous
                              else "actual_media_research_step_harbor_replay"),
                    decision=conclude(out),observations=out,
                    limitations=["No audio, OCR, speaker identity or independently verified narrative causation.",
                                 "ASR-only opportunity sampling is not a human-labeled census.",
                                 "Frame reproduction verifies occupancy measurements, not reuse readiness.",
                                 "A negative visual detector result is scoped to this measured visual variant."])
        write_new(root/"verification.json",result)
        print(json.dumps(result["decision"],ensure_ascii=False))
    except (ValueError,KeyError,OSError,subprocess.SubprocessError) as e:
        p.exit(1,f"reference holdout aborted: {e}\n")


if __name__=="__main__":
    main()
