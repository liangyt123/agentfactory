"""Template-conditioned external renderer. Host owns DB, cues and asset rights."""
import csv
import hashlib
import json
import math
import re
import sqlite3
import subprocess
from pathlib import Path

from release_verified import checksum

KINDS = ("host","paper","footage","illustration")
AXES = ("composition","motion","story","assets","transitions","speech","mix","numbers")
LIMITS = dict(opening_delta=18, host_delta=16, still_pct=12, repeat=2, long_hold_ms=9000)
POLICY = {
    "reaction": ("host","hold face, reveal one side detail"),
    "context": ("still","ground the delay with a single location"),
    "turn": ("illustration","carry one object across the change of topic"),
    "evidence": ("paper","build comparisons in speech order"),
    "action": ("footage","show the action and its result"),
    "judgment": ("host","return to speaker for the conclusion"),
}


def digest(data):
    return hashlib.sha256(json.dumps(data,sort_keys=True).encode()).hexdigest()


def learn(db, reference, pin, sections, gray, audio):
    """30 fps 96x54 luma and 8 kHz mono PCM from the same trusted decode."""
    import numpy as np
    if checksum(reference)!=pin:
        raise ValueError("wrong master")
    frames=np.memmap(gray,dtype="u1",mode="r").reshape(-1,54,96)
    pcm=np.memmap(audio,dtype="<i2",mode="r")
    if abs(len(frames)/30-len(pcm)/8000)>.25:
        raise ValueError("clocks disagree")
    change=np.zeros(len(frames))
    for i in range(1,len(frames),300):
        a=frames[i-1:i+300].astype("int16")
        change[i:i+300]=np.abs(np.diff(a,axis=0)).mean((1,2))
    categories=dict(zip(("人物主讲及叠层","纸面图解及文档","场景片段及录屏","插画及风格转场"),KINDS))
    cuts={0:None}
    last=0
    with sections.open(encoding="utf-8-sig") as f:
        for r in csv.DictReader(f):
            start,end=[round(float(r[k])*30) for k in ("start","end")]
            if start!=last or end<=start:
                raise ValueError("bad section clock")
            cuts[start]=categories[r["category"]]
            last=end
    if abs(last-len(frames))>7:
        raise ValueError("wrong section duration")
    for i in np.where(change>25)[0]:
        if change[i]==max(change[max(i-6,0):i+7]) and not any(j in cuts for j in range(i-6,i+7)):
            cuts[int(i)]=None
    db.executescript("""
    CREATE TABLE IF NOT EXISTS rhythm(pin,start,end,kind,change,motion,light,dbfs,PRIMARY KEY(pin,start));
    CREATE TABLE IF NOT EXISTS feedback(pin,owner,source,setting,value,PRIMARY KEY(pin,owner,source,setting));
    CREATE TABLE IF NOT EXISTS plans(id PRIMARY KEY,pin,body);
    """)
    edges=sorted(cuts)+[len(frames)]
    db.execute("DELETE FROM rhythm WHERE pin=?",(pin,))
    kind=None
    for a,b in zip(edges,edges[1:]):
        kind=cuts[a] or kind
        samples=pcm[round(a*8000/30):round(b*8000/30)].astype(float)
        level=20*math.log10(max(1,np.sqrt(np.mean(samples**2)))/32768)
        db.execute("INSERT INTO rhythm VALUES(?,?,?,?,?,?,?,?)",(pin,round(a*1000/30),
            round(b*1000/30),kind,float(change[a]),float(np.median(change[a:b])),
            float(frames[a:b].mean()),round(level,2)))
    db.commit()


def feedback(db,pin,owner,source,setting,value):
    """Only trusted host may promote an explicitly selected user preference."""
    if not owner or not source or setting not in LIMITS or type(value)!=int or not 0<value<=LIMITS[setting]:
        raise ValueError("invalid preference")
    db.execute("INSERT OR REPLACE INTO feedback VALUES(?,?,?,?,?)",(pin,owner,source,setting,value))
    db.commit()


def ratios(rows,until):
    result=dict.fromkeys((*KINDS,"still"),0)
    for r in rows:
        result[r["kind"]]+=max(0,min(until,r["end"])-r["start"])
    return {k:round(v*100/until,2) for k,v in result.items()}


def material(catalog, tag, duration):
    for item in catalog:
        if tag not in item["tags"] or item.get("rights") not in ("owned","licensed","public_domain") or not item.get("source"):
            continue
        path=Path(item["path"])
        if not path.is_file() or checksum(path)!=item["sha256"]:
            continue
        data=json.loads(subprocess.check_output(["ffprobe","-v","error","-select_streams","v:0",
            "-show_entries","stream=duration,nb_frames","-of","json",str(path)]))
        if any(float(s.get("duration",0))*1000>=duration and int(s.get("nb_frames",0))>1 for s in data["streams"]):
            return item
    return None


def inspect(rows, reference, limits):
    end=rows[-1]["end"]
    if not reference or end>reference[-1]["end"]:
        raise ValueError("master too short")
    report={}
    issues=[]
    for label,until in (("opening",min(end,30000)),("whole",end)):
        target,actual=ratios(reference,until),ratios(rows,until)
        report[label]=dict(target=target,actual=actual)
        if abs(target["host"]-actual["host"])>limits["opening_delta" if label=="opening" else "host_delta"]:
            issues.append(label+":host_share")
        if actual["still"]>limits["still_pct"]:
            issues.append(label+":still_overuse")
        for k in KINDS[1:]:
            if abs(target[k]-actual[k])>22:
                issues.append(label+":"+k+"_share")
    prev=0
    for row in rows:
        if row["start"]!=prev or row["end"]<=prev:
            raise ValueError("shot gap")
        if row["end"]-prev>limits["long_hold_ms"]:
            issues.append(str(prev)+":long_hold")
        prev=row["end"]
    for layout in {r["layout"] for r in rows if r["kind"]=="paper"}:
        if sum(r["layout"]==layout for r in rows)>limits["repeat"]:
            issues.append("layout:"+layout)
    return report,issues


def animation_options(beat):
    options=beat.get("animation")
    if options is None:
        return {}
    if beat["layout"] not in ("dashboard","board","flow") or not isinstance(options,dict):
        raise ValueError("unsupported animation override")
    if set(options)-{"title","topic","items"}:
        raise ValueError("unexpected animation fields")
    def text(t):
        return isinstance(t,str) and 0<len(t.strip())<=24 and t.isprintable()
    if not all(text(options[k]) for k in ("title","topic") if k in options):
        raise ValueError("invalid animation text")
    if "items" in options:
        rows=options["items"]
        if not isinstance(rows,list) or len(rows)!=3:
            raise ValueError("supply three animation cues")
        prior=-1
        for row in rows:
            if (not isinstance(row,list) or len(row)!=4 or row[0] not in ("order","machine","roll")
                    or not text(row[1]) or not text(row[2]) or type(row[3]) not in (int,float)
                    or not (0<=row[3]<.9 and row[3]>prior)):
                raise ValueError("invalid animation cue")
            prior=row[3]
    return {"animation":options}


def direct(db,pin,owner,captions,beats,catalog=(),motion=None,diagram_engine="canvas"):
    ref=[dict(start=a,end=b,kind=k,motion=m,dbfs=v) for a,b,k,m,v in db.execute(
        "SELECT start,end,kind,motion,dbfs FROM rhythm WHERE pin=? ORDER BY start",(pin,))]
    limits=LIMITS.copy()
    for key,value in db.execute("SELECT setting,min(value) FROM feedback WHERE pin=? AND owner=? GROUP BY setting",(pin,owner)):
        limits[key]=value
    rows=[]
    missing=[]
    prev=0
    for beat in beats:
        i=beat["until"]
        if not prev<i<=len(captions):
            raise ValueError("uncovered speech")
        start=captions[prev][0] if prev else 0
        end=captions[i][0] if i<len(captions) else captions[-1][1]
        text="".join(c[2] for c in captions[prev:i])
        if not beat["anchor"] or beat["anchor"] not in text:
            raise ValueError("stale semantic anchor")
        intent=beat["intent"]
        kind,move=POLICY[intent]
        if intent=="reaction" and re.search(r'\d',text) and ratios(ref,min(30000,end))["paper"]>30:
            kind,move=POLICY["evidence"]
        asset=None
        if intent=="action":
            tag=beat["tag"]
            asset=material([a for a in catalog if a.get("brand_verified")],tag,end-start)
            if not asset and motion is not None:
                from motion_source import MotionLibrary
                asset=MotionLibrary(db,owner,motion).resolve(tag,end-start)
            if not asset:
                asset=material(catalog,tag,end-start)
            if not asset:
                missing.append(beat["tag"])
                if not beat.get("diagram"):
                    raise ValueError("missing footage "+beat["tag"])
                kind="illustration"
        match=[r for r in ref if r["kind"]==("footage" if intent=="action" else ("footage" if kind=="still" else kind))]
        if not match:
            raise ValueError("no template example")
        sample=min(match,key=lambda r:abs(r["end"]-r["start"]-(end-start))+.06*abs(start-r["start"]))
        engine="footage" if kind=="footage" else "canvas"
        if kind!="footage" and beat["layout"] in ("dashboard","board","flow","hang"):
            if diagram_engine!="canvas":
                raise ValueError("unknown renderer")
            engine="konva-anime"
        rows.append(dict(start=start,end=end,kind=kind,intent=intent,layout=beat["layout"],renderer=engine,
                         cue=beat["anchor"],move=move,example=sample,asset=asset,**animation_options(beat)))
        prev=i
    if prev!=len(captions):
        raise ValueError("missing ending")
    comparison,issues=inspect(rows,ref,limits)
    body=dict(pin=pin,owner=owner,clock=digest(captions),shots=rows,comparison=comparison,
              issues=issues,limits=limits,missing=missing)
    db.execute("INSERT OR IGNORE INTO plans VALUES(?,?,?)",(digest(body),pin,json.dumps(body,ensure_ascii=False)))
    db.commit()
    return body


def approve_plan(plan,captions,pin):
    if plan["pin"]!=pin or plan["clock"]!=digest(captions) or plan["issues"]:
        raise ValueError("storyboard rejected")
    for row in plan["shots"]:
        if row["kind"]=="footage" and (not row["asset"] or checksum(Path(row["asset"]["path"]))!=row["asset"]["sha256"]):
            raise ValueError("footage missing or changed")
    return digest(plan)


def review_plan(data,cfg):
    plan=data.get("direction")
    if not plan and not cfg.get("direction_db"):
        return None
    if not plan or not cfg.get("direction_db"):
        raise ValueError("missing direction plan or database")
    from contextlib import closing
    key=approve_plan(plan,data["captions"],cfg["reference_sha256"])
    with closing(sqlite3.connect(Path(cfg["direction_db"]).resolve().as_uri()+"?mode=ro",uri=True)) as db:
        stored=db.execute("SELECT body FROM plans WHERE id=?",(key,)).fetchone()
        for key,value in db.execute("SELECT setting,min(value) FROM feedback WHERE pin=? AND owner=? GROUP BY setting",(plan["pin"],cfg["owner"])):
            if plan["limits"][key]>value:
                raise ValueError("new preference requires replan")
        if not stored or json.loads(stored[0])!=plan or plan["owner"]!=cfg["owner"]:
            raise ValueError("unbound direction plan")
    if [[s["start"],s["end"]] for s in plan["shots"]]!=data["shots"]:
        raise ValueError("wrong shot clock")
    return plan


def validate_notes(plan,notes,axes=AXES):
    if not isinstance(notes,dict) or set(notes)!=set(axes):
        raise ValueError("all review dimensions required")
    findings=[]
    for name,row in notes.items():
        if (type(row["ok"])!=bool or type(row["shot"])!=int or
                not 0<=row["shot"]<len(plan["shots"])):
            raise ValueError("invalid review verdict")
        shot=plan["shots"][row["shot"]]
        example=shot["example"]
        for key,clock in (("ms",shot),("reference_ms",example)):
            if type(row[key])!=int or not clock["start"]<=row[key]<clock["end"]:
                raise ValueError("invalid paired evidence")
        if not isinstance(row["observed"],str) or len(row["observed"].strip())<10:
            raise ValueError("missing observation")
        if not row["ok"]:
            if not isinstance(row.get("fix"),str) or not row["fix"].strip():
                raise ValueError("missing repair")
            findings.append(dict(axis=name,ms=row["ms"],observed=row["observed"],fix=row["fix"]))
    if len({v["observed"].strip() for v in notes.values()})!=len(axes):
        raise ValueError("repeated review")
    return findings



class DirectorCalls:
    """Bind authorized inputs once. The model cannot choose asset paths or user IDs."""
    def __init__(self,db,pin,owner,captions,catalog=(),motion=None):
        self.motion=motion
        self.db,self.pin,self.owner,self.captions,self.catalog=db,pin,owner,captions,catalog

    def call(self,name,args):
        if name in ("motion_next","motion_submit") and self.motion:
            from motion_source import MotionLibrary
            return MotionLibrary(self.db,self.owner,self.motion).call(name,args)
        if name=="director_next":
            sections=[dict(start=a,end=b,kind=k,change=d,motion=m,level=v)
                      for a,b,k,d,m,v in self.db.execute(
                          "SELECT start,end,kind,change,motion,dbfs FROM rhythm WHERE pin=? AND start<? ORDER BY start",
                          (self.pin,self.captions[-1][1]))]
            if not sections:
                raise ValueError("missing template")
            return dict(captions=self.captions,clock=digest(self.captions),reference=self.pin,
                        examples=sections,intents=POLICY,assets=[a["tags"] for a in self.catalog],online=list((self.motion or {}).get("queries",{})),
                        instructions="Group complete phrases. Supply exclusive caption index until, exact anchor, intent and layout. For action include tag. Respect host-controlled asset policy.")
        if name!="director_submit" or args["clock"]!=digest(self.captions) or args["reference"]!=self.pin:
            raise ValueError("stale direction")
        beats=args["beats"]
        if any(b.get("diagram") for b in beats):
            raise ValueError("only trusted host permits diagrams")
        plan=direct(self.db,self.pin,self.owner,self.captions,beats,self.catalog,self.motion)
        return dict(status="revise" if plan["issues"] else "planned",
                    id=digest(plan),issues=plan["issues"],comparison=plan["comparison"])


def prepare(config,subtitles,beats,stage):
    import itertools
    from contextlib import closing
    frames=json.loads(subtitles.read_text())[:1871]
    if len(frames)!=1871:
        raise ValueError("wrong commerce cut")
    frames.extend([frames[-1]]*21)
    captions=[]
    i=0
    for text,group in itertools.groupby(frames):
        j=i+len(list(group))
        if text:
            captions.append([round(i*1000/30),round(j*1000/30),text])
        i=j
    pin=config["reference_sha256"]
    if checksum(Path(config["reference"]))!=pin:
        raise ValueError("master changed")
    with closing(sqlite3.connect(config["direction_db"])) as db:
        plan=direct(db,pin,config["owner"],captions,beats,config.get("catalog",[]),config.get("motion"),config.get("diagram_engine","canvas"))
        if plan["issues"]:
            raise ValueError("revise storyboard: "+json.dumps(plan["issues"]))
    approve_plan(plan,captions,pin)
    layouts={"host":{"origin","era","rank","honors","story","turn","manual","wait","factory","payoff"},
             "paper":{"dashboard","board","flow"},"illustration":{"swap","jacket","agv","hang"},
             "footage":{"agv","hang"},"still":{"empty"}}
    if any(s["layout"] not in layouts[s["kind"]] for s in plan["shots"]):
        raise ValueError("choose compatible commerce layouts")
    for i,s in enumerate(plan["shots"]):
        if s["kind"]=="footage":
            dest=stage/str(i)
            dest.mkdir()
            fit=("fps=30,scale=-2:540" if s["asset"].get("usage")=="industry_example"
                 else "fps=30,scale=960:540:force_original_aspect_ratio=increase,crop=960:540")
            subprocess.run(["ffmpeg","-v","error","-i",s["asset"]["path"],"-an","-vf",fit,
                            "-frames:v",str(round(s["end"]*.03)-round(s["start"]*.03)),
                            "-start_number","0",str(dest/"%d.jpg")],check=True)
    (stage/"plan.json").write_text(json.dumps(plan,ensure_ascii=False))
    (stage/"scope.json").write_text(json.dumps(dict(direction=plan,captions=captions,
        shots=[[r["start"],r["end"]] for r in plan["shots"]]),ensure_ascii=False))


def learn_reference(db, cfg, sections):
    import tempfile
    ref=Path(cfg["reference"])
    with tempfile.TemporaryDirectory() as tmp:
        gray=Path(tmp)/"gray"
        audio=Path(tmp)/"audio"
        subprocess.run(["ffmpeg","-v","error","-threads","4","-i",str(ref),"-map","0:v:0",
            "-vf","fps=30,scale=96:54:flags=fast_bilinear,format=gray","-f","rawvideo",str(gray),
            "-map","0:a:0","-ac","1","-ar","8000","-f","s16le",str(audio)],check=True)
        learn(db,ref,cfg["reference_sha256"],sections,gray,audio)


if __name__=="__main__":
    import sys
    mode,config,folder=sys.argv[1:]
    cfg=json.loads(Path(config).read_bytes())
    stage=Path(folder)
    if mode=="prepare":
        prepare(cfg,Path("sub.json"),json.loads(Path(cfg["beats"]).read_bytes()),stage)
    elif mode=="learn":
        with sqlite3.connect(cfg["direction_db"]) as db:
            learn_reference(db,cfg,stage)
    elif mode=="bind":
        data=json.loads((stage/"scope.json").read_bytes())
        review_plan(data,cfg)
        data["sha256"]=checksum(stage/"candidate.mp4")
        (stage/"candidate.scope.json").write_text(json.dumps(data,ensure_ascii=False))
    else:
        raise ValueError("unknown mode")
