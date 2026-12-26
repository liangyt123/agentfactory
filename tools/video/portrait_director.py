"""Conservative retrieval filters and evidence requirements for portrait cuts."""
from contextlib import closing
import json
import sqlite3
import subprocess
from pathlib import Path
import numpy as np
from release_verified import checksum

RULES=json.loads(Path(__file__).with_suffix(".json").read_bytes())
AXES=("music_mood","music_curve","music_ducking","visual_diversity")


def classes(text, table):
    return [k for k,terms in table.items() if any(t.casefold() in text.casefold() for t in terms)]


def brief(words,cfg):
    text="".join(c[2] for c in words)
    return classes(text,{**RULES["intents"],**cfg.get("visual_intents",{})})


def shot_topics(words):
    """Public discovery vocabulary only. A title match cannot verify an action."""
    return [dict(start=a,end=b,topic=k,terms=terms)
            for a,b,text in words for k,(triggers,terms) in RULES["shot_topics"].items()
            if any(t in text for t in triggers)]


def shot_query(spec,words,topics,needs,*,window=None):
    from template_direction import digest
    by_cue=spec.get("by_cue",{})
    explicit=[by_cue[str(a)] for a,_,_ in words if str(a) in by_cue]
    if by_cue and not explicit:
        return None
    if not topics and not explicit and not needs and not window:
        return spec
    # Only public terms leave the process. Keep the local review scoped to
    # this speech window even when two shots have identical durations.
    terms=[*explicit,*(r["terms"][0] for r in topics)]
    if not by_cue:
        terms.append(spec["query"])
    terms.extend(t for r in topics for t in r["terms"][1:])
    terms.extend(spec.get("aliases",[]))
    terms=list(dict.fromkeys(terms))
    result=dict(spec,query=terms[0],aliases=terms[1:6],scope=digest([window,words,needs,topics]))
    result.pop("by_cue",None)
    return result


def fingerprints(item):
    raw=subprocess.check_output(["ffmpeg","-v","error","-threads","1","-i",item["path"],
        "-an","-vf","fps=2,scale=9:8,format=gray","-frames:v","12","-f","rawvideo","-"],timeout=30)
    frames=np.frombuffer(raw,dtype="u1").reshape(-1,8,9)
    return [int.from_bytes(np.packbits(frame[:,1:]>frame[:,:-1]).tobytes(),"big") for frame in frames]


def assess_asset(item, needs, prior, cfg):
    # Keep reviewed actions on this selection through retries and audit. Never
    # mutate the shared catalog or replace an operator's SHA-specific evidence.
    reviewed=item.get("visual_evidence")
    if reviewed is not None and (not isinstance(reviewed,dict) or not reviewed.get("ticket")
            or not item.get("id") or reviewed.get("candidate")!=item["id"]
            or reviewed.get("sha256")!=item["sha256"] or type(reviewed.get("at_ms")) is not int
            or not 0<=reviewed["at_ms"]<item.get("duration_ms",0)):
        raise ValueError("unbound action evidence")
    evidence=cfg.get("visual_evidence",{}).get(item["sha256"],reviewed or {})
    if evidence and (not isinstance(evidence.get("actions"),list) or
                     not all(isinstance(k,str) for k in evidence["actions"]) or
                     not isinstance(evidence.get("observed"),str) or not evidence["observed"].strip()):
        raise ValueError("invalid action evidence")
    subjects=evidence.get("actions") if evidence else classes(
        item.get("title",""),RULES["evidence"])
    subjects=subjects or []
    source=item.get("sha1") or item["source"].split("?")[0]
    reasons=[]
    if item.get("requires_on_screen_credit"):
        reasons.append("on_screen_credit")
    if not set(needs).issubset(subjects):
        reasons.append("action_mismatch")
    if any(v["source"]==source for v in prior):
        reasons.append("source_reuse")
    n=RULES["max_subject_run"]
    detail=evidence.get("subject")
    depicted=[detail.strip()] if isinstance(detail,str) and detail.strip() else subjects
    if len(prior)>=n and subjects and all(set(depicted).intersection(v.get("depicted",v["subjects"])) for v in prior[-n:]):
        reasons.append("subject_run")
    hashes=fingerprints(item)
    if not hashes:
        reasons.append("no_frames")
    for prev in prior:
        distances=[min((a^b).bit_count() for b in prev["hashes"]) for a in hashes if prev["hashes"]]
        if distances and np.median(distances)<RULES["min_hash_distance"]:
            reasons.append("similar_framing")
            break
    return dict(subjects=subjects,depicted=depicted,source=source,hashes=hashes,reasons=reasons)


def audit(shots,cfg):
    history=[]
    rows=[]
    for s in shots:
        needs=brief(s["cues"],cfg)
        item=s.get("asset")
        row=dict(start=s["start"],end=s["end"],needs=needs,layout=s["layout"],reasons=[])
        if item:
            if checksum(Path(item["path"]))!=item["sha256"]:
                raise ValueError("unbound source")
            mark=assess_asset(item,needs,history,cfg)
            history.append(mark)
            row.update(mark)
        elif s.get("component"):
            row["component"]=s["component"]
            row["verify_action"]=True
            for need in needs:
                if need in RULES["components"] and s["component"] not in RULES["components"][need]:
                    row["reasons"].append("wrong_component")
        rows.append(row)
    return rows


def music_features(path):
    # All measurements describe the combined soundtrack, never an isolated BGM.
    raw=subprocess.check_output(["ffmpeg","-v","error","-i",str(path),"-vn","-ac","1",
                                 "-ar","8000","-f","f32le","-"],timeout=120)
    x=np.frombuffer(raw,"<f4")
    if not len(x):
        raise ValueError("empty soundtrack")
    curve=[]
    for start in range(0,len(x),8000*6):
        part=x[start:start+48000]
        if len(part)<800:
            continue
        windows=np.lib.stride_tricks.sliding_window_view(part,800)[::160]
        power=abs(np.fft.rfft(windows*np.hanning(800)))**2
        bass=power[:,4:16].sum(1)
        attacks=np.maximum(0,np.diff(np.log1p(bass)))
        corr=np.correlate(attacks-attacks.mean(),attacks-attacks.mean(),"full")[len(attacks)-1:]
        lag=20+np.argmax(corr[20:51]) if len(corr)>50 else None
        confidence=float(corr[lag]/max(1e-10,corr[0])) if lag else 0
        curve.append(dict(ms=start//8,rms_db=round(float(10*np.log10(1e-12+np.mean(part**2))),2),
            bass_share=round(float(bass.sum()/(power.sum()+1e-10)),4),
            pulse_bpm=round(3000/lag) if confidence>.25 else None,
            periodicity=round(confidence,3),attacks=int((attacks>1.0).sum())))
    return dict(source="mixed_audio",isolated_bgm=False,curve=curve)


def reference_music(cfg):
    db=Path(cfg.get("portrait_db") or Path(cfg["profile"]).with_suffix(".sqlite"))
    pin=cfg["reference_sha256"]
    if checksum(Path(cfg["reference"]))!=pin:
        raise ValueError("changed reference music")
    with closing(sqlite3.connect(db)) as con,con:
        con.execute("create table if not exists music_curve_v1(pin text primary key,data text)")
        row=con.execute("select data from music_curve_v1 where pin=?",(pin,)).fetchone()
        if row:
            return json.loads(row[0])
        data=music_features(cfg["reference"])
        con.execute("insert or ignore into music_curve_v1 values(?,?)",(pin,json.dumps(data)))
        return data


def director_report(cfg,shots,movie):
    return dict(version=1,shots=audit(shots,cfg),target=cfg.get("music_intent","对照母版听辨情绪与推进感"),
                reference=reference_music(cfg),candidate=music_features(movie))


def verify_director(plan, answer):
    from template_direction import validate_notes
    rows=answer.get("director_shots")
    if not isinstance(rows,list) or len(rows)!=len(plan["shots"]):
        raise ValueError("director evidence required for each shot")
    axes=AXES+("whole_film_rhythm","layout_balance") if plan.get("visual_budget") else AXES
    failures=validate_notes(plan,answer.get("director_axes"),axes)
    seen=set()
    for i,(shot,note) in enumerate(zip(plan["shots"],rows)):
        if (not isinstance(note,dict) or note.get("shot")!=i or type(note.get("ms"))!=int
                or type(note.get("ok"))!=bool or not shot["start"]<=note["ms"]<shot["end"]
                or not all(isinstance(note.get(k),str) and len(note[k].strip())>=4
                           for k in ("claim","visible","reason"))
                or note["visible"].strip() in seen):
            raise ValueError("invalid director observation")
        seen.add(note["visible"].strip())
        if not note["ok"]:
            if not isinstance(note.get("fix"),str) or not note["fix"].strip():
                raise ValueError("director fix required")
            failures.append(dict(axis="visual_semantics",ms=note["ms"],
                                 observed=note["visible"]+" / "+note["reason"],fix=note["fix"]))
    return failures


def curve_distance(reference,candidate):
    """Compare normalized section positions, not absolute soundtrack durations."""
    if not reference["curve"] or not candidate["curve"]:
        return float("inf")
    def envelope(data,key):
        series=[r[key] for r in data["curve"]]
        return np.interp(np.linspace(0,1,16),np.linspace(0,1,len(series)),series)
    a=envelope(reference,"rms_db")
    b=envelope(candidate,"rms_db")
    return float(np.mean(abs((a-a.mean())-(b-b.mean())))/10+
                 np.mean(abs(envelope(reference,"bass_share")-envelope(candidate,"bass_share")))+
                 np.mean(abs(envelope(reference,"periodicity")-envelope(candidate,"periodicity"))))


def choose_mix(cfg,reference,exclude=None):
    """Host-provided, rights-cleared alternate mixes of exactly the same voice edit."""
    import wave
    def fmt(path):
        with wave.open(str(path),"rb") as f:
            return f.getparams()[:4]
    def pcm(path):
        import hashlib
        with wave.open(str(path),"rb") as f:
            return hashlib.sha256(f.readframes(f.getnframes())).digest()
    base=checksum(Path(cfg["audio"]))
    choices=[]
    for row in cfg.get("aligned_mixes",[]):
        if (row.get("rights") not in ("owned","licensed","public_domain")
                or not row.get("source") or row.get("base_sha256")!=base
                or not row.get("mood") or row["mood"]!=cfg.get("music_intent")
                or row.get("sha256") in (exclude,base)):
            continue
        path=Path(row["path"])
        if not path.is_file() or checksum(path)!=row["sha256"] or fmt(path)!=fmt(cfg["audio"]):
            continue
        if pcm(path)==pcm(cfg["audio"]):
            continue
        score=curve_distance(reference,music_features(path))
        if np.isfinite(score):
            choices.append((score,row))
    return min(choices,key=lambda pair:pair[0])[1] if choices else None
