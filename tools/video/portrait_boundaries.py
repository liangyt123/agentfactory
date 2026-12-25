"""30 fps reference clock. Host reviews shots, not just detector peaks."""
from collections import deque
import json
from release_verified import checksum
import subprocess as sp

import numpy as np

from template_direction import digest

WINDOW = 360
from portrait_dimensions import TRACKS, ENTRIES, STAMP
REVIEW = "template_boundary_review"
REPAIR = "template_boundary_repair"
TRANSITION = "template_transition_review"
COVERAGE = "template_coverage_review"


def detect(ref):
    cmd=["ffmpeg","-v","error","-xerror","-i",str(ref),"-an","-vf",
         "fps=30,scale=90:160","-pix_fmt","rgb24","-f","rawvideo","-"]
    ring=deque(maxlen=10)
    scores=[]
    with sp.Popen(cmd,stdout=sp.PIPE) as proc:
        while raw:=proc.stdout.read(90*160*3):
            frame=np.frombuffer(raw,"u1").reshape(160,90,3)[8:152,5:85].astype("i2")
            if ring:
                delta=np.abs(frame-ring[-1]).mean(axis=2)
                tiles=delta.reshape(6,24,5,16).mean(axis=(1,3))
                # A single caption band should not outweigh the rest of the frame.
                hard=.4*delta.mean()+.6*np.median(tiles)
                slow=np.abs(frame-ring[0]).mean() if len(ring)==10 else 0
                scores.append([round(float(hard),3),round(float(slow),3)])
            else:
                scores.append([0,0])
            ring.append(frame)
        if proc.wait() or len(scores)<15:
            raise ValueError("reference decode failed or too short")
    cuts=set()
    for i,(fast,slow) in enumerate(scores):
        if fast>=17:
            cuts.add(i)  # including consecutive one-frame inserts
        elif slow>=48 and i>=10 and not cuts.intersection(range(i-10,i+1)):
            cuts.add(i-5)
    return dict(scores=scores,cuts=sorted(cuts))


def clock(cuts,total):
    points=[0,*sorted(cuts),total]
    if any(type(a)!=int or a>=b for a,b in zip(points,points[1:])):
        raise ValueError("broken shot clock")
    return [dict(ordinal=i,start_ms=round(a*1000/30),end_ms=round(b*1000/30))
            for i,(a,b) in enumerate(zip(points,points[1:]))]


def require(condition,msg):
    if not condition:
        raise ValueError(msg)


def note(value):
    return isinstance(value,str) and 3<=len(value.strip())<=800 and value.strip().lower() not in {
        "unknown","n/a","不确定","无法判断","待确认"}


def validate(purpose,data,t):
    require(isinstance(data,dict) and note(data.get("observed")),"need review observation")
    require(purpose in (REVIEW,REPAIR,TRANSITION,COVERAGE),"unknown boundary task")
    if purpose==COVERAGE:
        require(isinstance(data.get("reviewed"),list) and all(type(i)==int for i in data["reviewed"]),"invalid window IDs")
        require(data.get("digest")==t["digest"] and data.get("reviewed")==t["windows"],
                "missing window coverage")
        failed=data.get("revisit")
        require(isinstance(failed,list) and all(type(v)==int and v in t["windows"] for v in failed),
                "invalid revisit list")
        require(type(data.get("ok"))==bool and data["ok"]== (not failed),"unresolved coverage")
        return
    a,b=t["window"]
    if purpose==REVIEW:
        require(type(data.get("ok"))==bool and data.get("checked")==t["cuts"] and all(type(i)==int for i in data["checked"]),"unchecked cuts")
    elif purpose==REPAIR:
        ops=data.get("edits")
        require(isinstance(ops,list) and 0<len(ops)<=b-a,"missing boundary edits")
        removed=set()
        for op in ops:
            require(isinstance(op,dict) and note(op.get("reason")),"missing edit reason")
            kind=op.get("action")
            require(kind in ("split","move","merge"),"bad edit")
            if kind!="split":
                old=op.get("frame")
                require(type(old)==int and old in t["cuts"] and old not in removed,"invalid source cut")
                removed.add(old)
            if kind!="merge":
                at=op.get("target")
                require(type(at)==int and max(1,a)<=at<b and op.get("kind") in ("hard","gradual"),
                        "invalid target frame")
                require(kind!="move" or at!=op["frame"],"unchanged move")
    elif purpose==TRANSITION:
        edges=data.get("boundaries")
        require(isinstance(edges,list) and len(edges)==len(t["cuts"]),"missing transition")
        for cut,r in zip(t["cuts"],edges):
            require(isinstance(r,dict) and type(r.get("frame"))==int and r["frame"]==cut
                    and note(r.get("observed")),"unbound transition")
            kind=r.get("kind")
            require(kind in ("hard","dissolve","wipe","fade","other"),"invalid transition")
            lo,hi=r.get("start"),r.get("end")
            require(type(lo)==type(hi)==int and 0<=lo<=cut<hi<=t["frames"],"bad transition range")
            require((lo==cut and hi==cut+1) if kind=="hard" else hi-lo>=2,"transition duration")
        tracks=data.get("tracks")
        require(isinstance(tracks,dict) and set(tracks)==set(TRACKS),"missing track inspection")
        for key,events in tracks.items():
            require(isinstance(events,list) and len(events)<=b-a,"invalid event list")
            seen=set()
            for e in events:
                require(isinstance(e,dict) and set(e)=={"start","end","observed"} and
                        note(e["observed"]),"missing event evidence")
                lo,hi=e["start"],e["end"]
                require(type(lo)==type(hi)==int and a<=lo<b and lo<hi<=t["frames"],"bad event range")
                require((lo,hi,e["observed"]) not in seen,"duplicate event")
                seen.add((lo,hi,e["observed"]))


def apply(cuts,edits,scores,window):
    lo,hi=window
    output=set(cuts)
    for op in edits:
        if op["action"]!="split":
            output.remove(op["frame"])
    targets=[op["target"] for op in edits if op["action"]!="merge"]
    require(len(set(targets))==len(targets),"duplicate edit target")
    for op in edits:
        if op["action"]=="merge":
            continue
        at=op["target"]
        if op["kind"]=="hard":
            # Bound the search between other cuts, including adjacent flash frames.
            others=(set(targets)-{at})|output
            left=max([1,lo,at-4]+[i+1 for i in others if i<at])
            right=min([hi,at+5]+[i for i in others if i>at])
            at=max((i for i in range(left,right) if i!=op.get("frame")),key=lambda i:(scores[i][0],-abs(i-at)))
        require(at not in output,"colliding boundaries")
        output.add(at)
    require(output!=set(cuts),"repair made no change")
    return sorted(output)


def dense_groups(cuts):
    """Flag clusters for review without suppressing flashes or inferring cuts."""
    groups=[]
    for i,frame in enumerate(cuts):
        if not i or frame-cuts[i-1]>=6:
            groups.append([frame,frame,1])
        else:
            groups[-1][1]=frame
            groups[-1][2]+=1
    return [dict(first=a,last=b,count=n) for a,b,n in groups if n>=3]


WINDOW_REVIEW="template_window_review"


def transition_task(start,end,n,cuts,feedback):
    return dict(window=[start,end],frames=n,fps=30,cuts=cuts,tracks=TRACKS,feedback=feedback,registry=STAMP,
        inspect_tracks={k:ENTRIES[k]["observe"] for k in TRACKS},
        instruction="核对原片画面和声音，返回 observed、boundaries、tracks。每个切点给 frame、kind(hard/dissolve/wipe/fade/other)、start、end、observed。硬切用[frame,frame+1)，渐变给全过程。按 inspect_tracks 逐轨核对。每轨必须返回数组，无事件给空数组；每个事件仅含 start、end、observed，按起点所在窗口归属。帧号为全片绝对帧，左闭右开。")


def review_window(scan,start,ask,feedback,previous=None,*,combined=False):
    scores=scan["scores"]
    n=len(scores)
    end=min(n,start+WINDOW)
    cuts=[e["frame"] for e in previous["boundaries"]] if previous else [i for i in scan["cuts"] if start<=i<end]
    peaks=[i for i in range(max(1,start),end) if scores[i][0]>=6 and
           scores[i][0]==max(v[0] for v in scores[max(0,i-2):i+3])]
    for attempt in range(3):
        task=dict(window=[start,end],frames=n,fps=30,cuts=cuts,peaks=peaks,
                  context=[max(0,start-15),min(n,end+15)],feedback=feedback,
                  instruction="核对整个窗口和两侧上下文，含无候选的区间。帧号从0开始，左闭右开。只判主镜头，字幕和运镜不单独切。返回 checked 等于 cuts、ok 布尔值、observed 具体依据。")
        groups=dense_groups(cuts)
        if groups:
            task.update(dense_groups=groups,dense_policy=(
                "first 至 last 含两端，逐帧对照 cuts 中每个候选与前后画面。区分连续主体运动、"
                "曝光变化、叠化和主镜头变化。检查单帧插入和闪回。不得按整组删除或仅保留峰值。"
                "在 observed 说明每组的判断依据，无法确认时阻断。"))
        if combined:
            transition=transition_task(start,end,n,cuts,feedback)
            bundle=dict(transition,**task)
            bundle["instruction"]+=" 通过时同一回复加 transition 对象，未通过时仅给切点结论。"+transition["instruction"]
            verdict=ask(WINDOW_REVIEW,bundle)
            if verdict["ok"]:
                return verdict["transition"],None
        else:
            verdict=ask(REVIEW,task)
        if verdict["ok"]:
            break
        if attempt==2:
            return None,verdict["observed"]
        request=dict(task,issue=verdict["observed"],
            instruction="返回 observed 和 edits，每项含 action、reason。merge 删除 frame；split 新增 target；move 由 frame 移到 target。新增或移动提供 kind 为 hard 或 gradual。")
        proposal=ask(REPAIR,request)
        try:
            cuts=apply(cuts,proposal["edits"],scores,[start,end])
        except ValueError as exc:
            return None,str(exc)
        feedback=proposal["observed"]
    task=transition_task(start,end,n,cuts,feedback)
    return ask(TRANSITION,task),None


def review(scan,ask,feedback,root,*,combined=False):
    n=len(scan["scores"])
    windows=list(range(0,n,WINDOW))
    reports={}
    todo=windows
    for attempt in range(2):
        for start in todo:
            row,error=review_window(scan,start,ask,feedback,reports.get(start),combined=combined)
            if error:
                return None,error
            reports[start]=row
        manifest={"frames":n,"fps":30,"reports":reports}
        key=digest(manifest)
        path=root/("tracks-"+key+".json")
        path.write_text(json.dumps(manifest,ensure_ascii=False))
        stamp=checksum(path)
        task=dict(frames=n,fps=30,windows=windows,window_size=WINDOW,digest=key,manifest=str(path),
                  instruction="对照全片复核清单，检查窗口接缝、漏切、重复及漏记事件。返回 digest、reviewed 等于 windows、ok、observed 和需重审窗口起点数组 revisit。")
        report=ask(COVERAGE,task)
        require(checksum(path)==stamp,"changed event manifest")
        if report["ok"]:
            break
        todo=report["revisit"]
        feedback=report["observed"]
    else:
        return None,feedback
    edges=[]
    events=[]
    for row in reports.values():
        for item in row["boundaries"]:
            edges.append(item["frame"])
            events.append(["transition",item["start"],item["end"],item["kind"],item["observed"]])
        for track,items in row["tracks"].items():
            events.extend([track,e["start"],e["end"],"event",e["observed"]] for e in items)
    rows=clock(edges,n)
    return dict(rows=rows,events=sorted(events),coverage=report,frames=n,manifest=str(path),stamp=stamp),None
