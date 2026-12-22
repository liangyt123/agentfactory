#!/usr/bin/env python3
"""Discover repeatable candidate editing patterns from video and optional ASR timing."""
import argparse
from bisect import bisect_right
from collections import defaultdict
import hashlib
import json
import math
from pathlib import Path
from itertools import combinations
import sqlite3
import subprocess

import numpy as np

RATE, WIDTH, HEIGHT = 6, 108, 192
BAND_END = 162  # exclude the ordinary bottom subtitle/branding lane
BLOCK = 40     # seconds; every third block is held out
RANGES = [(0, 54), (54, 108), (108, BAND_END)]
NAMES = ("upper", "middle", "lower")


def sha(data):
    return hashlib.sha256(data).hexdigest()


def canonical(value):
    return json.dumps(value, ensure_ascii=False, sort_keys=True, separators=(",", ":"))


def file_sha(path):
    with path.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def decode(video):
    command = ["ffmpeg", "-nostdin", "-v", "error", "-i", str(video), "-an", "-sn",
               "-vf", f"fps={RATE}:start_time=0,scale={WIDTH}:{HEIGHT}:flags=area",
               "-pix_fmt", "rgb24", "-f", "rawvideo", "-"]
    raw = subprocess.check_output(command)
    size = WIDTH * HEIGHT * 3
    if not raw or len(raw) % size:
        raise ValueError("incomplete VFR-normalized raster")
    return np.frombuffer(raw, dtype=np.uint8).reshape(-1, HEIGHT, WIDTH, 3)


def asr_timing(path):
    if path is None:
        return [], None
    raw = path.read_bytes()
    rows = json.loads(raw)
    if not isinstance(rows, list):
        raise ValueError("ASR input must be [{start,end,text}, ...]")
    cue = []
    for row in rows:
        a, b = row["start"], row["end"]
        if (type(a) not in (int, float) or type(b) not in (int, float) or
                not (math.isfinite(a) and math.isfinite(b) and 0 <= a < b) or
                not isinstance(row["text"], str)):
            raise ValueError("invalid ASR cue")
        cue.append((a,b,sha(row["text"].strip().encode("utf-8"))))
    cue.sort()
    return cue,sha(raw)


def measure(frames, subtitle_top=BAND_END):
    """Contrast across a putative edge against motion within adjacent subwindows."""
    if len(frames) < 7:
        raise ValueError("video must contain seven or more analysis samples")
    # Compare with two already-settled samples on either side. Max over neighboring
    # same-side motion suppresses movement that continues rather than settles.
    lengths = len(frames)
    scores = np.zeros((lengths, len(RANGES)), dtype=np.float32)
    strengths = np.zeros_like(scores)
    for lo, hi in [(j,min(lengths-3,j+192)) for j in range(3,lengths-3,192)]:
        for k,(top,bottom) in enumerate(RANGES):
            bottom=min(bottom,subtitle_top)
            def zone(offset):
                return frames[lo+offset:hi+offset, top:bottom, :, :].astype(np.int16)
            a,b,c,d = (zone(offset) for offset in (-3,-1,0,2))
            mean = lambda x,y: np.abs(x-y).mean(axis=(1,2,3))
            cross = (mean(a,c)+mean(b,d))/2
            within = np.maximum(mean(a,b),mean(c,d))
            strengths[lo:hi,k] = cross
            scores[lo:hi,k] = np.maximum(0,cross-within)
    return scores,strengths


def events_from(frames, cue, subtitle_top=BAND_END):
    score,strength = measure(frames, subtitle_top)
    # Gate depends on the edge's local motion, not on holdout outcomes.
    peak = score.max(axis=1)
    selected = []
    for i in sorted(np.flatnonzero(peak >= 9),key=lambda n:(-float(peak[n]),int(n))):
        i=int(i)
        if any(abs(i-j)<=3 for j in selected):
            continue
        selected.append(i)
    starts=[r[0] for r in cue]
    def witness(i, regional):
        second=i/RATE
        idx=bisect_right(starts, second)-1
        current=cue[idx] if idx>=0 and cue[idx][0]<=second<cue[idx][1] else None
        timed = ("inside_cue" if current and current[0]+.28 < second < current[1]-.28
                 else "near_cue_boundary" if current or (idx+1<len(cue) and abs(starts[idx+1]-second)<.28)
                 or (idx>=0 and abs(cue[idx][1]-second)<.28)
                 else "cue_unknown")
        return dict(sample=i,seconds=round(second,6),block=int(second)//BLOCK,
                    raster_before_sha256=sha(frames[i-1].tobytes()),
                    raster_after_sha256=sha(frames[i].tobytes()),
                    changed=[NAMES[k] for k in range(3) if score[i,k]>=9] if regional else [],
                    stable=[NAMES[k] for k in range(3) if strength[i,k]<=7],
                    cue_relation=timed,cue_sha256=current[2] if current else None,
                    score=[round(float(v),3) for v in score[i]],
                    cross_delta=[round(float(v),3) for v in strength[i]])
    actual=[witness(i,True) for i in sorted(selected)]
    controls=[witness(i,False) for i in range(RATE,len(frames)-3,RATE*2)
              if strength[i].max()<=7 and not any(abs(i-j)<=3 for j in selected)]
    return actual,controls


def inside_scoring_block(row):
    within = (row["sample"] / RATE) % BLOCK
    return row["block"] == int(row["sample"] / RATE) // BLOCK and 1 <= within < BLOCK - 1


def discover(events, controls):
    """Group repeated signatures on training blocks; seek independent matches and contrasts."""
    groups=defaultdict(list)
    for ev in events:
        # Drop a guard band so adjacent frames or peak suppression cannot
        # use an observation across the training/holdout boundary.
        if not inside_scoring_block(ev):
            continue
        # Do not assert stable state where feature evidence falls between thresholds.
        if not ev["changed"] or not ev["stable"]:
            continue
        if set(ev["changed"]) & set(ev["stable"]):
            raise ValueError("overlapping changed/stable observation")
        groups[tuple(ev["changed"]),tuple(ev["stable"])].append(ev)
    holdout=lambda ev: ev["block"]%3 == 2
    candidates=[]
    for signature,group in sorted(groups.items()):
        train=[e for e in group if not holdout(e)]
        test=[e for e in group if holdout(e)]
        tr_blocks={e["block"] for e in train}
        if len(tr_blocks)<2:
            continue
        # A large batch of adjacent cuts in one block is not a repeated finding.
        def witnesses(rows):
            byblock={}
            for e in sorted(rows,key=lambda r:(-max(r["score"]),r["sample"])):
                byblock.setdefault(e["block"],e)
            return list(byblock.values())[:6]
        conflict=[]
        for event in witnesses(test or train):
            similar=[x for x in controls if inside_scoring_block(x) and x["block"]==event["block"] and
                     x["cue_relation"]==event["cue_relation"] and abs(x["seconds"]-event["seconds"])<=20]
            if similar:
                control=min(similar,key=lambda x:abs(event["seconds"]-x["seconds"]))
                if control not in conflict:conflict.append(control)
        changed,stable=signature
        candidates.append(dict(id="changes-"+"-".join(changed)+"__keeps-"+"-".join(stable),
                        changed=list(changed),stable=list(stable),training_count=len(train),
                        holdout_count=len(test),training_blocks=len(tr_blocks),
                        holdout_blocks=len({e["block"] for e in test}),
                        status="candidate_with_same_video_holdout" if test else "candidate_unconfirmed",
                        trigger="unknown",
                        recipe_status="not_executable",
                        train_examples=witnesses(train),holdout_examples=witnesses(test),
                        quiet_controls_at_same_cue_relation=conflict))
    return sorted(candidates,key=lambda row:(-row["holdout_blocks"],-row["training_blocks"],row["id"]))


def persist(db, report):
    """Write append-only discovery runs. Never edit AgentFactory's production rule tables."""
    body=canonical(report)
    checksum=sha(body.encode())
    with sqlite3.connect(db) as c:
        c.execute("PRAGMA foreign_keys=ON")
        c.execute("""CREATE TABLE IF NOT EXISTS discovery_run(
          digest TEXT PRIMARY KEY, source_sha TEXT NOT NULL, payload TEXT NOT NULL CHECK(json_valid(payload)))""")
        c.execute("""CREATE TABLE IF NOT EXISTS discovered_pattern(
          run_digest TEXT NOT NULL REFERENCES discovery_run(digest), id TEXT NOT NULL,
          payload TEXT NOT NULL CHECK(json_valid(payload)),
          PRIMARY KEY(run_digest,id))""")
        def ensure_row(query, values, expected):
            existing=c.execute(query,values).fetchone()
            if existing is not None and existing!=(expected,):
                raise ValueError("inconsistent existing discovery record")
        ensure_row("SELECT payload FROM discovery_run WHERE digest=?",(checksum,),body)
        c.execute("INSERT OR IGNORE INTO discovery_run VALUES(?,?,?)",(checksum,report["source_sha256"],body))
        for row in report["candidates"]:
            payload=canonical(row)
            ensure_row("SELECT payload FROM discovered_pattern WHERE run_digest=? AND id=?",
                       (checksum,row["id"]),payload)
            c.execute("INSERT OR IGNORE INTO discovered_pattern VALUES(?,?,?)",(checksum,row["id"],payload))
    return checksum


def bind_ocr(path, source_hash, events):
    """Retain the nearest actual OCR sample on each side, without labeling a cut."""
    digest = file_sha(path)
    with sqlite3.connect(path.resolve().as_uri() + "?mode=ro", uri=True) as db:
        db.execute("PRAGMA trusted_schema=OFF")
        meta = db.execute("SELECT source_sha256,step,engine FROM metadata").fetchall()
        if len(meta)!=1 or meta[0][0]!=source_hash or meta[0][2]!="PaddlePaddle CPU / PP-OCRv4":
            raise ValueError("unbound OCR source or provider")
        step=meta[0][1]
        if type(step)!=int or not 1<=step<=30:
            raise ValueError("invalid OCR sampling step")
        rows=db.execute("SELECT frame,seconds,subtitle,confidence FROM samples ORDER BY frame").fetchall()
    if not rows or file_sha(path)!=digest:
        raise ValueError("empty or changed OCR database")
    samples={}
    for frame,seconds,text,score in rows:
        if (type(frame)!=int or frame<0 or frame in samples or abs(seconds-frame/30)>1e-5
                or not isinstance(text,str) or len(text)>512 or (text and not 0<=score<=1)):
            raise ValueError("invalid OCR sample")
        samples[frame]=dict(frame=frame,text=text,confidence=score)
    frames=list(samples)
    if frames[0]!=0 or any(b-a>step for a,b in zip(frames,frames[1:])):
        raise ValueError("incomplete OCR sampling")
    from bisect import bisect_left
    pairs=[]
    for ev in events:
        frame=round(ev["seconds"]*30)
        idx=bisect_left(frames,frame)
        before=samples[frames[idx-1]] if idx and frame-frames[idx-1]<=step else None
        after=samples[frames[idx]] if idx<len(frames) and frames[idx]-frame<=step else None
        relation="unknown"
        if before and after and before["text"] and after["text"]:
            relation="same" if before["text"]==after["text"] else "different"
        pairs.append(dict(sample=ev["sample"],before=before,after=after,relation=relation))
    return dict(sha256=digest,step=step,last_frame=frames[-1],events=pairs,production_eligible=False)


def main():
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--video",required=True,type=Path)
    parser.add_argument("--asr",type=Path)
    parser.add_argument("--out",required=True,type=Path)
    parser.add_argument("--db",required=True,type=Path)
    parser.add_argument("--ocr-db",type=Path)
    args=parser.parse_args()
    try:
        paths = [args.video, args.out, args.db] + ([args.asr] if args.asr else []) + ([args.ocr_db] if args.ocr_db else [])
        for a,b in combinations(paths,2):
            if a.resolve() == b.resolve() or (a.exists() and b.exists() and a.samefile(b)):
                raise ValueError("inputs and outputs must be distinct")
        source_hash=file_sha(args.video)
        cue,cue_hash=asr_timing(args.asr)
        frames=decode(args.video)
        if source_hash != file_sha(args.video):
            raise ValueError("source changed during read")
        subtitle_top = HEIGHT*710//1024 if args.ocr_db else BAND_END
        events,controls=events_from(frames,cue,subtitle_top)
        report=dict(schema="agentfactory.template-discovery/v1",source_sha256=source_hash,
                    asr_sha256=cue_hash,analysis_rate=RATE,analyzed_samples=len(frames),
                    discovery_seconds=BLOCK,holdout_policy="every third 40s block; one-second edge guard; same asset, not transfer",
                    changed_events=len(events),quiet_controls=len(controls),
                    asr_alignment="timing only, not an explanation or words verified against source",
                    limitations="RGB change signatures, not speaker/evidence identities or reasons to cut; stability is visual, not semantic",
                    candidates=discover(events,controls))
        if args.ocr_db:
            report["visual_band_end_exclusive"]=subtitle_top
            report["unverified_ocr"]=bind_ocr(args.ocr_db,source_hash,events)
            if abs(len(frames)/RATE - (report["unverified_ocr"]["last_frame"]+1)/30)>0.25:
                raise ValueError("OCR duration mismatch")
        d=persist(args.db,report)
        args.out.write_text(json.dumps(report, ensure_ascii=False,indent=2)+"\n",encoding="utf-8")
        print(json.dumps({"run_sha256":d,"samples":len(frames),"events":len(events),
                          "candidates":len(report["candidates"])}))
    except (ValueError, KeyError, TypeError, OSError, sqlite3.Error, subprocess.CalledProcessError) as exc:
        parser.exit(1,f"discovery rejected: {exc}\n")


if __name__=="__main__":
    main()
