#!/usr/bin/env python3
"""Discover a recurring sharp evidence-slot swap with a stable matte.

Treat regional discontinuities as candidates, not semantic or artwork claims.
Only learn on training video. Rendering must never open this video or report.
"""
import argparse
from collections import Counter
from pathlib import Path
import json
import sqlite3
import subprocess

import numpy as np

from discover_template_patterns import HEIGHT, WIDTH, RATE, canonical, decode, file_sha, sha
from learn_replay import folds, colour, save

TILE = 12
SCAN_H = HEIGHT * 13 // 16  # do not learn the subtitles/brand at the bottom
COLS, ROWS = 12, SCAN_H // TILE
BLIND_BLOCKS = (17, 18)  # reserved whole adjacent intervals, not positive anchors


def partition(length):
    split = folds(length)
    block = np.floor((np.arange(length) / RATE + 10) / 40).astype(int)
    split[np.isin(block, BLIND_BLOCKS)] = 2
    return split, block


def region_diff(frames):
    """Measure a discontinuity against local motion on both sides."""
    sample = np.zeros((len(frames), ROWS, COLS), np.float32)
    noise = np.zeros_like(sample)
    for a in range(2, len(frames) - 2, 100):
        b = min(a + 100, len(frames) - 2)
        def diff(left, right):
            g = np.abs(frames[a+left:b+left, :SCAN_H].astype(np.int16)
                       - frames[a+right:b+right, :SCAN_H].astype(np.int16))
            return g.reshape(-1, ROWS, TILE, COLS, WIDTH//COLS, 3).mean((2,4,5))
        sample[a:b] = diff(-2, 1)
        noise[a:b] = np.maximum(diff(-2,-1), diff(1,2))
    return sample, noise


def measure_matte(a, b):
    return ((a.min(-1) > 165) & (np.ptp(a, axis=-1) < 48)
            & (b.min(-1) > 165) & (np.ptp(b, axis=-1) < 48)
            & (np.abs(a-b).max(-1) < 15))


def align_cut(a,b):
    """Reject likely small camera translations or gain shifts, not all motion."""
    def avg_error(x,y):
        return float(np.abs(x-y).mean())
    tolerance=4
    inside=a[tolerance:-tolerance, tolerance:-tolerance]
    identity=b[tolerance:-tolerance, tolerance:-tolerance]
    errors=[avg_error(inside,b[tolerance+dy:len(b)-tolerance+dy,
                               tolerance+dx:b.shape[1]-tolerance+dx])
            for dx in (-4,-2,0,2,4) for dy in (-4,-2,0,2,4)]
    translated = min(errors)
    # Check absolute residual after offset; dark→bright with different
    # features may reduce relative error while still changing the subject.
    linear = float(np.abs(inside-identity-np.median(inside-identity, axis=(0,1))).mean())
    return min(translated, linear), translated/max(1.,avg_error(inside,identity))


def fade_measured(frames, i, lower):
    before,after=frames[i-2,lower:SCAN_H,::2].astype(float),frames[i+2,lower:SCAN_H,::2].astype(float)
    direction=after-before
    total=float((direction**2).mean())
    if total<25:
        return None
    trans=0
    for frame in frames[i-1:i+2,lower:SCAN_H,::2]:
        t=float(((frame-before)*direction).mean()/total)
        residual=float(((before+t*direction-frame)**2).mean()/total)
        if .16<t<.84 and residual<.08:
            trans+=1
    return trans


def independent_box(a, b, edge):
    """Look for a matching rectangular foreground component, not speech."""
    # Aggregate both states over a rolling scene rather than interpreting a
    # dark patch as a face. These bounds are geometry-only, never identity.
    matte = measure_matte(a, b)
    h = edge * TILE
    occupied = (a.min(-1)<125)&(b.min(-1)<125)
    mask = occupied[:h].reshape(edge,TILE,COLS,WIDTH//COLS).mean((1,3)) > .34
    if mask.any() and float(matte[:h].mean()) > .36:
        yy,xx=np.where(mask)
        x0,x1,y0,y1=xx.min()/COLS,(xx.max()+1)/COLS,yy.min()*TILE/HEIGHT,(yy.max()+1)*TILE/HEIGHT
        if .1<=x1-x0<=.48 and .12<=y1-y0<=.47:
            return [round(float(x),4) for x in (x0,y0,x1-x0,y1-y0)]
    return None


def candidate(frames,i,d,noise):
    # A one-off text overlay affecting a few tiles doesn't fill a slot.
    # Fit the horizontal boundary wherever the measured continuity breaks.
    excess=d-noise
    width=(excess>15).sum(1)
    strength=(d>18).sum(1)
    wide=np.flatnonzero((width>=6)&(strength>=8))
    # Keep the contiguous, width-spanning run anchored at the bottom. A
    # parallel small overlay high in the scene does not enlarge the slot.
    if len(wide):
        breaks=np.flatnonzero(np.diff(wide)>2)
        wide=wide[breaks[-1]+1:] if len(breaks) else wide
    if len(wide)<2 or wide[-1] < ROWS-2 or (np.diff(wide)>2).any():
        return None, "no_wide_bottom_slot"
    edge=int(wide[0])
    # Extrapolate the sloped top boundary by including partial adjacent
    # bands where at least one third of the width already changed.
    while edge>4 and width[edge-1]>=4:
        edge-=1
    if not (4 <= edge <= ROWS-2):
        return None, "no_large_stable_context"
    start=edge*TILE
    a,b=frames[i-2,:SCAN_H].astype(np.int16),frames[i+1,:SCAN_H].astype(np.int16)
    matte=measure_matte(a,b)
    stable=matte[:start]
    if (stable.mean()<.37 or np.median(d[:edge].mean(1))>16):
        return None, "background_changed_or_no_matte"
    roi=[f[start:SCAN_H] for f in (a,b)]
    # Both sides have a substantial existing visual. Low-variance matte is
    # not a prior asset and must not be silently counted as one.
    bg=np.median(a[:start][stable],axis=0)
    occupies=[float((np.abs(f-bg).max(-1)>22).mean()) for f in roi]
    detail=[float(np.abs(np.diff(f,axis=1)).mean()) for f in roi]
    if min(occupies)<.32 or min(detail)<4:
        return None, "blank_or_additive"
    if min(occupies)/max(occupies)<.55:
        return None, "occupancy_jump"
    distance,explainable=align_cut(*roi)
    if distance<22 or explainable<.60:
        return None, "local_motion_or_exposure"
    fade=fade_measured(frames,i,start)
    if fade is None or fade>=1:
        return None, "fade_or_unsettled"
    # Sample below the measured matte boundary; no extracted pixels in DB.
    border=np.median(b[start:start+1],axis=(0,1))
    row=dict(sample=i, box=[0., start/HEIGHT, 1., SCAN_H/HEIGHT-start/HEIGHT],
             preserve_box=[0.,0.,1.,start/HEIGHT], background=colour(bg),border=colour(border),
             border_pct=1/HEIGHT,matte=round(float(stable.mean()),4),occupancy=occupies,
             registered_delta=round(distance,3),registration_ratio=round(explainable,3),
             preserve_detail=independent_box(a,b,edge),
             witness=[sha(frames[k].tobytes()) for k in (i-2,i+1)],strength=round(float(excess[edge:].mean()),3),
             swap_sec=1/RATE,swap_resolution="hard_cut_or_less_than_one_sample")
    return row, None


def scan(frames, split, block):
    d,noise=region_diff(frames)
    roles, neg={},[]
    strength=(d-noise).clip(0).mean((1,2))
    all_events=sorted(np.flatnonzero(strength>=1.3), key=lambda i:(-float(strength[i]),int(i)))
    picked=set()
    for index in all_events:
        i=int(index)
        if (i<3 or i+3>=len(frames) or any(i+j in picked for j in range(-3,4))
                or not (split[i-3:i+4]==split[i]).all()):
            continue
        row,reason=candidate(frames,i,d[i],noise[i])
        picked.add(i)
        if row:
            row.update(block=int(block[i]), fold=int(split[i]))
            roles[i]=row
        else:
            neg.append(dict(sample=i,reason=reason,fold=int(split[i])))
    return sorted(roles.values(),key=lambda r:r["sample"]), sorted(neg,key=lambda r:r["sample"])


def repeated_training_sequences(rows):
    train=[r for r in rows if r["fold"]==0]
    # A lone inset appearance is not an exchange. Measure recurring
    # in-place swaps with geometry and timing; distinct blocks corroborate.
    sequences=[]
    for r in train:
        if (not sequences or r["block"]!=sequences[-1][-1]["block"] or
                r["sample"]-sequences[-1][-1]["sample"]>RATE*10 or
                abs(r["box"][1]-sequences[-1][-1]["box"][1])>.20):
            sequences.append([])
        sequences[-1].append(r)
    reps=[q for q in sequences if len(q)>=2]
    if len({q[0]["block"] for q in reps})<2:
        raise ValueError("insufficient recurrent evidence swaps in distinct training blocks")
    return reps


def fit(rows, neg, source):
    reps = repeated_training_sequences(rows)
    selected=[r for q in reps for r in q]
    def median(name):
        return np.round(np.median([r[name] for r in selected],axis=0),4).tolist()
    def medoid(name):
        ck=[r[name] for r in selected]
        rgb=np.array([[int(c[x:x+2],16) for x in (1,3,5)] for c in ck])
        return ck[int(np.linalg.norm(rgb-np.median(rgb,axis=0),axis=1).argmin())]
    gaps=[(b["sample"]-a["sample"])/RATE for q in reps for a,b in zip(q,q[1:])]
    a=dict(op="evidence_inset_swap",preserve="opaque_context")
    for k in ("box","preserve_box","swap_sec","border_pct"):
        a[k]=median(k)
    for k in ("background","border"):
        a[k]=medoid(k)
    a["dwell_sec"]=round(float(np.median(gaps)),4)
    hits=[r["preserve_detail"] for r in selected if r["preserve_detail"]]
    evidence=dict(source_sha256=source, observed=len(selected), training_sequences=len(reps),
                  negative_counts=dict(Counter(n["reason"] for n in neg if n["fold"]==0)),
                  selected_measurement_sha256=sha(canonical(reps).encode()),
                  stable_foreground=dict(count=len(hits), geometry=np.median(hits,axis=0).tolist() if hits else None),
                  mechanism="stable_matte_and_wide_lower_slot", min_assets_reason="authored_replacement_requires_two",
                  limitations=["candidate_only","foreground_identity_unknown","slot_cosine_rotation_not_measured",
                               "subject_continuity_requires_verified_target_semantics"])
    c=dict(relations=["evidence_sequence"],min_assets=2,require_same_object=True)
    return dict(schema="learn-replay/v1", status="candidate", action=a, condition=c, evidence=evidence)


def study(frames, source):
    split,block=partition(len(frames))
    rows,neg=scan(frames,split,block)
    payload=fit(rows,neg,source)
    return payload,dict(schema="learn-replay-inset-audit/v1", rate=RATE, positive=rows, negative=neg,
                        accepted=False, training_payload_sha256=sha(canonical(payload).encode()))


def main():
    p=argparse.ArgumentParser(description=__doc__)
    for k in ("video","db","report"):
        p.add_argument("--"+k,type=Path,required=True)
    a=p.parse_args()
    if (any(x.exists() or x.is_symlink() or not x.parent.is_dir() for x in (a.db,a.report))
            or a.db.resolve()==a.report.resolve()):
        p.error("use distinct new output files")
    try:
        h=file_sha(a.video)
        vals=decode(a.video.resolve(strict=True))
        if h!=file_sha(a.video):
            raise ValueError("video changed during observation")
        payload,report=study(vals,h)
        with a.report.open("x",encoding="utf-8") as f:
            json.dump(report,f,indent=2)
        save(a.db,payload)
        print(canonical(payload))
    except (OSError,ValueError,TypeError,sqlite3.Error,subprocess.CalledProcessError) as exc:
        p.exit(1,f"no candidate: {exc}\n")


if __name__=="__main__":
    main()
