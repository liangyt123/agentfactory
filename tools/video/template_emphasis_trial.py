#!/usr/bin/env python3
"""Export/read one explicitly scoped same-topic emphasis trial.

The existing learned_recipe rows remain byte-identical in an isolated copy.
Ordinary recipe consumers do not see the separate, opt-in trial table.
"""
import argparse
from contextlib import closing
import hashlib
import json
import os
from pathlib import Path
import re
import sqlite3
from tempfile import TemporaryDirectory

from assemble_learned_profiles import assemble
from replay_relation_contract import interval, keys, parse, require, sha

SCHEMA="agentfactory.template-emphasis-trial/v1"
MODE="same_topic_trial"
OP="paired_emphasis_overlay"
TABLE="same_topic_template_trial"
NAME=re.compile("[a-z][a-z0-9_]{0,47}")
REV=re.compile("r[1-9][0-9]{0,5}")
H=re.compile("[0-9a-f]{64}")
ORIGINAL="subject_then_predicate"
ADAPTED="linked_questions"


def encoded(x):
    return json.dumps(x,ensure_ascii=False,sort_keys=True,separators=(",",":"),allow_nan=False)


def digest(x):
    return hashlib.sha256(x.encode() if isinstance(x,str) else x).hexdigest()


def field(p, pattern):
    return type(p) is str and pattern.fullmatch(p) is not None


def load(path,cap=128<<10):
    with path.open("rb") as f:
        raw=f.read(cap+1)
    require(0<len(raw)<=cap,"invalid trial evidence size")
    return parse(raw),digest(raw)


def validate_key(template,revision,topic):
    require(field(template,NAME) and field(revision,REV) and field(topic,NAME),
            "exact template id, explicit revision and topic id required")


def witness_geom(evidence,verified):
    """Measure supported plate/ink colour geometry from replay-bound training images."""
    import numpy as np
    from PIL import Image
    data,h=load(evidence,1<<20)
    require(h==verified["inspected_shape_sha256"] and data["promotion_allowed"] is False and
            len(data["samples"])==verified["sampled_frames"],"training evidence not bound to replay")
    sample_range=range(*data["frame_interval"])
    rails=[]
    visual_root=(evidence.parent.parent/"work").resolve(strict=True)
    for r in data["samples"]:
        p=Path(r["preview"])
        require(not p.is_symlink() and p.resolve(strict=True).is_relative_to(visual_root) and
                r["frame"] in sample_range and sha(p)==r["preview_sha256"],"training image witness changed")
        with Image.open(p) as img:
            f=np.asarray(img.convert("RGB"),dtype=np.int16)
        h,w,_=f.shape
        require((h,w)==(568,320),"unexpected measured frame")
        top,bottom=round(h*.70),round(h*.84)
        y=f[top:bottom]
        red,green,blue=y.transpose(2,0,1)
        pale=(np.ptp(y,axis=-1)<37)&(y.min(-1)>112)&(y.max(-1)<236)
        cool=(blue-red>=22)&(green-red>=13)&(blue>=47)&(red<140)
        ink=(red>=127)&(red-green>=26)&(red-blue>=24)&(green<172)
        yl=np.flatnonzero(pale[:,8:140].mean(1)>=.6)
        yr=np.flatnonzero(cool[:,179:308].mean(1)>=.6)
        if len(yl)<7 or len(yr)<7 or np.median(yl)<=np.median(yr) or ink.sum()<58:
            continue
        def box(mask, rows):
            cols=np.flatnonzero(mask[rows].mean(0)>=.75)
            if len(cols)<20:
                return None
            a,b,c,d=cols[0],cols[-1]+1,rows[0],rows[-1]+1
            return [a/w,(top+c)/h,(b-a)/w,(d-c)/h]
        a,b=box(pale,yl),box(cool,yr)
        if a is None or b is None:
            continue
        rails.append((a,b,np.median(y[yl][pale[yl]],axis=0),np.median(y[yr][cool[yr]],axis=0),
                      np.median(y[ink],axis=0),float(np.median(np.where(ink)[0]+top)/h)))
    require(len(rails)>=5,"not enough plate and glyph samples within the witnessed original window")
    median=lambda n:np.median([x[n] for x in rails],axis=0)
    color=lambda n:"#"+"".join(f"{int(round(v)):02x}" for v in median(n))
    return dict(rails=[dict(box=np.round(median(0),4).tolist(),composite_rgb=color(2)),
                       dict(box=np.round(median(1),4).tolist(),composite_rgb=color(3))],
                glyph_composite_rgb=color(4),anchor_y=round(float(median(5)),4)),len(rails)


def construct(report_path,report_sha,holdout,frz,geometry,media,topic,template,revision,adapt):
    validate_key(template,revision,topic)
    report,rh=load(report_path)
    require(rh==report_sha and report["status"]=="frozen_hypotheses_only",
            "explanation hash and frozen candidate status required")
    verify,vh=load(holdout)
    fo,fh=load(frz)
    census,gh=load(geometry)
    src=report["source_sha256"]
    require(field(src,H) and src==verify["source_sha256"]==fo["source_sha256"] and
            verify["candidate_file_sha256"]==fh and fo["explanation_sha256"]==rh,
            "explanation and holdout receipts not bound to the same trial")
    require(verify["run_kind"]=="reassessment_of_actual_step_harbor_media_replay" and
            verify["phase"]=="research_candidate_only" and verify["decision"]["promotion_allowed"] is False and
            verify["decision"]["fits_opening_pair"] is True and
            verify["decision"]["holdout_reveal_positives"]==0,
            "a source-supported candidate with a recorded lack of replication is required")
    require(census["schema"]=="agentfactory.emphasis-geometric-scan/v1" and
            census["promotion_allowed"] is False and census["asr_read"] is False and
            census["ocr_used"] is False and census["geometric_candidates"]==[],
            "unexpected whole-source geometry census for this candidate")
    # The scan-plan companion binds the zero-candidate result to the
    # same reference and frozen observer version.
    scan,sh=load(geometry.with_name("scan-plan.json"))
    require(sh==census["scan_plan_sha256"] and scan["source_sha256"]==src and
            scan["holdout_plan_sha256"]==fh and
            scan["observer_sha256"]==fo["visual_observer_sha256"],"unaligned source scan receipt")
    rules=[r for r in report["rules"] if r["id"]=="06"]
    pos=[r for r in verify["observations"] if r["role"]=="training_positive"]
    neg=[r for r in verify["observations"] if r["role"]=="training_negative"]
    require(len(rules)==len(pos)==len(neg)==1 and pos[0]["status"]=="two_glyph_states_on_shared_rails"
            and neg[0]["status"]=="observed_without_two_beat_rails" and neg[0]["frame_witnesses"]
            and pos[0]["frame_witnesses"],"missing observed example or contrast")
    rule=rules[0]
    a,b=rule["frames"]
    found=re.search(r"\[([0-9]+),([0-9]+)\).*?\[([0-9]+),([0-9]+)\)",rule["measurement"])
    require(found is not None,"missing measured phases")
    c,d,e,f=map(int,found.groups())
    require(0<=a<c<d<e<f<=b<=1800,"bad observed phase spans")
    palette,n=witness_geom(media,pos[0])
    op=dict(op=OP,keep_live_speaker=True,align_to_target_cues=True,normal_caption_visibility="suppress_while_active",
            shared_backing=True,beat_count=2,**palette,
            cadence=dict(enter_seconds=round((c-a)/30,4),first_beat_seconds=round((d-c)/30,4),
                         exchange_seconds=round((e-d)/30,4),second_beat_seconds=round((f-e)/30,4)),
            fade_default_opacity=.60)
    return dict(schema=SCHEMA,status="trial_only",template_id=template,revision=revision,topic=topic,
                allowance=dict(mode=MODE,source_observed_intent=ORIGINAL,
                               permitted_target_intents=[ORIGINAL,ADAPTED] if adapt else [ORIGINAL],
                               same_topic_only=True,promotion_allowed=False),
                action=op,evidence=dict(source_sha256=src,explanation_sha256=rh,
                holdout_sha256=vh,holdout_freeze_sha256=fh,census_sha256=gh,
                positive_replay_sha256=pos[0]["replay_receipt_sha256"],negative_replay_sha256=neg[0]["replay_receipt_sha256"],
                geometry_samples=n,heldout_replicated=False,causation_established=False,
                caveats=["Only the same-topic visual trial is admitted.",
                         "The optional linked-questions timing is an explicit adaptation, not the source observation.",
                         "Composite colours are measured; opacity is a preview design default.",
                         "The source duration hints do not schedule target speech."]))


def validate_payload(row,template,revision,topic):
    keys(row,"schema status template_id revision topic allowance action evidence")
    require(row["schema"]==SCHEMA and row["status"]=="trial_only" and
            (row["template_id"],row["revision"],row["topic"])==(template,revision,topic),"trial scope mismatch")
    a,e,o=row["allowance"],row["evidence"],row["action"]
    keys(a,"mode source_observed_intent permitted_target_intents same_topic_only promotion_allowed")
    require(a["mode"]==MODE and a["source_observed_intent"]==ORIGINAL and a["same_topic_only"] is True
            and a["promotion_allowed"] is False and a["permitted_target_intents"] in
            ([ORIGINAL],[ORIGINAL,ADAPTED]),"bad scoped authorization")
    keys(e,"source_sha256 explanation_sha256 holdout_sha256 holdout_freeze_sha256 census_sha256 "
           "positive_replay_sha256 negative_replay_sha256 geometry_samples heldout_replicated causation_established caveats")
    require(e["heldout_replicated"] is False and e["causation_established"] is False
            and type(e["geometry_samples"]) is int and 5<=e["geometry_samples"]<=120
            and all(field(v,H) for k,v in e.items() if k.endswith("_sha256"))
            and type(e["caveats"]) is list and 1<=len(e["caveats"])<=8
            and all(type(x) is str and 0<len(x)<=200 for x in e["caveats"]),"missing evidence bindings")
    keys(o,"op keep_live_speaker align_to_target_cues normal_caption_visibility shared_backing beat_count "
           "rails glyph_composite_rgb anchor_y cadence fade_default_opacity")
    require(o["op"]==OP and o["keep_live_speaker"] is True and o["align_to_target_cues"] is True
            and o["shared_backing"] is True and type(o["beat_count"]) is int and o["beat_count"]==2 and
            o["normal_caption_visibility"]=="suppress_while_active","unexpected two-beat action")
    require(interval(o["anchor_y"],.65,.86) and interval(o["fade_default_opacity"],0,1)
            and re.fullmatch("#[0-9a-f]{6}",o["glyph_composite_rgb"]),"bad preview geometry")
    require(type(o["rails"]) is list and len(o["rails"])==2,"exactly two backing rails required")
    for rail in o["rails"]:
        keys(rail,"box composite_rgb")
        require(type(rail["box"]) is list and len(rail["box"])==4 and
                all(interval(v,0,1) for v in rail["box"]) and
                re.fullmatch("#[0-9a-f]{6}",rail["composite_rgb"]),"malformed rail")
        x,y,w,h=rail["box"]
        require(w>=.15 and h>=.01 and x+w<=1.001 and y+h<=1.001,"outside safe content area")
    keys(o["cadence"],"enter_seconds first_beat_seconds exchange_seconds second_beat_seconds")
    require(all(interval(v,.03,6) for v in o["cadence"].values()),"bad pacing hint")


def export(base,out,trial):
    out=Path(out).absolute()
    require(out.name.endswith(".trial.sqlite") and not out.exists() and not out.is_symlink(),
            "use an isolated NEW *.trial.sqlite export")
    validate_payload(trial,trial["template_id"],trial["revision"],trial["topic"])
    original=sha(base)
    raw=encoded(trial)
    # Stage privately on the same filesystem. Only publish the fully verified
    # clone; link() is exclusive even when two exports race for the same name.
    with TemporaryDirectory(prefix=".emphasis-trial-",dir=out.parent) as tmp:
        staged=Path(tmp)/out.name
        packed=assemble([Path(base)],staged)
        require(packed["source_sha256"]==trial["evidence"]["source_sha256"],"assembled template source differs")
        with closing(sqlite3.connect(staged)) as c, c:
            c.execute(f"CREATE TABLE {TABLE}(template_id TEXT NOT NULL, revision TEXT NOT NULL, op TEXT NOT NULL,"
                      " payload TEXT NOT NULL, sha256 TEXT NOT NULL, PRIMARY KEY(template_id,revision,op)) WITHOUT ROWID")
            c.execute(f"INSERT INTO {TABLE} VALUES(?,?,?,?,?)",
                      (trial["template_id"],trial["revision"],OP,raw,digest(raw)))
            require(c.execute("PRAGMA integrity_check").fetchall()==[("ok",)],"trial export integrity check failed")
        require(sha(base)==original,"candidate input unexpectedly changed")
        os.chmod(staged,0o600)
        os.link(staged,out)
    return dict(schema=SCHEMA,status="exported_same_topic_trial",template_id=trial["template_id"],
                revision=trial["revision"],topic=trial["topic"],mode=MODE,op=OP,
                candidate_sha256=digest(raw),base_sha256=original,database_sha256=sha(out),
                allowed_target_intents=trial["allowance"]["permitted_target_intents"],
                formal_catalog_changed=False,promotion_allowed=False)


def read_director(path,expected_db_sha,mode,template_id,revision,topic,intent):
    validate_key(template_id,revision,topic)
    require(mode==MODE,"ordinary production cannot read the same-topic trial")
    require(intent in (ORIGINAL,ADAPTED),"director must explicitly supply a supported target intent")
    require(field(expected_db_sha,H),"an independently pinned trial DB digest is required")
    p=Path(path)
    require(not p.is_symlink(),"a direct trial database path is required")
    p=p.resolve(strict=True)
    require(p.name.endswith(".trial.sqlite") and p.is_file() and p.stat().st_size<=32<<20
            and sha(p)==expected_db_sha
            and not any(Path(str(p)+s).exists() for s in ("-wal","-journal","-shm")),
            "trial database digest or snapshot invalid")
    with closing(sqlite3.connect(p.as_uri()+"?mode=ro&immutable=1",uri=True)) as c:
        c.execute("PRAGMA trusted_schema=OFF")
        c.execute("PRAGMA query_only=ON")
        require(c.execute("SELECT type FROM sqlite_schema WHERE name=?",(TABLE,)).fetchall()==[("table",)],
                "no scoped trial origin")
        got=c.execute(f"SELECT payload,sha256 FROM {TABLE} WHERE template_id=? AND revision=? AND op=? LIMIT 2",
                      (template_id,revision,OP)).fetchall()
    require(len(got)==1,"unknown or ambiguous template revision")
    raw,row_hash=got[0]
    require(type(raw) is str and len(raw)<32768 and digest(raw)==row_hash and sha(p)==expected_db_sha,
            "trial payload changed")
    row=parse(raw)
    validate_payload(row,template_id,revision,topic)
    require(intent in row["allowance"]["permitted_target_intents"],"target intent not authorized by this revision")
    # No explanatory source text, frame timecodes, or material ever reach
    # the director. Its own narration supplies the two beats and timing.
    return dict(schema="agentfactory.director-emphasis-trial-operation/v1",mode=MODE,
                authorized_target_intent=intent,operation=row["action"],promotion_allowed=False)


def main():
    p=argparse.ArgumentParser(description=__doc__)
    q=p.add_subparsers(dest="command",required=True)
    w=q.add_parser("export")
    for k in ("explanation","holdout","holdout-freeze","geometry","training-media","base","out"):
        w.add_argument("--"+k,type=Path,required=True)
    w.add_argument("--expect-explanation-sha",required=True)
    w.add_argument("--allow-linked-questions",action="store_true",
                   help="explicitly authorize the same-topic linked-question adaptation")
    r=q.add_parser("read")
    r.add_argument("--db",type=Path,required=True)
    for k in ("expect-db-sha","mode","intent"):
        r.add_argument("--"+k,required=True)
    for a in (w,r):
        for k in ("template-id","revision","topic"):a.add_argument("--"+k,required=True)
    a=p.parse_args()
    try:
        if a.command=="export":
            candidate=construct(a.explanation,a.expect_explanation_sha,a.holdout,a.holdout_freeze,
                                a.geometry,a.training_media,a.topic,a.template_id,a.revision,a.allow_linked_questions)
            result=export(a.base,a.out,candidate)
        else:
            result=read_director(a.db,a.expect_db_sha,a.mode,a.template_id,a.revision,a.topic,a.intent)
        print(encoded(result))
    except (ValueError,KeyError,TypeError,OSError,sqlite3.Error) as ex:
        p.exit(2,"same-topic emphasis trial abstained: "+str(ex)+"\n")


if __name__=="__main__":
    main()
