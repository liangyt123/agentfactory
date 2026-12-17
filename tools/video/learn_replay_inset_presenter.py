#!/usr/bin/env python3
"""Learn co-preserved dominant footage from multiscale, material-only matching.

The detector treats a crop of the dominant source shot as a motif, not a
biometric identity. No template crop, feature raster or pixels survive in SQLite.
"""
import argparse
import json
from pathlib import Path
import sqlite3
import subprocess

import numpy as np
from PIL import Image

from discover_template_patterns import HEIGHT, WIDTH, RATE, canonical, decode, file_sha, sha
from learn_replay import save
from learn_replay_inset import SCAN_H, TILE, partition, region_diff, scan
from learn_replay_inset_material import area_bottom, edge_line
from learn_replay_signal import mode

# Generic central-subject prior, not a target-scene location.
CROP = (15, 31, 70, 108)
SCALES = (11, 14, 17, 21, 23, 26, 30, 34)
MATCH_STRIDE = 4
FIT_MIN_SCORE = .78


def features(image):
    rgb=image.astype(np.float64)
    return np.stack([rgb.mean(-1),rgb[...,0]-rgb[...,2]],axis=-1)


def integral(v):
    return np.pad(v.cumsum(0).cumsum(1),((1,0),(1,0)))


def area(i,h,w):
    return i[h:,w:]-i[:-h,w:]-i[h:,:-w]+i[:-h,:-w]


class Motif:
    def __init__(self, raster):
        x0,y0,x1,y1=CROP
        self.shape=(1<<(HEIGHT+56-1).bit_length(),1<<(WIDTH+40-1).bit_length())
        self.filters=[]
        for w in SCALES:
            h=round(w*(y1-y0)/(x1-x0))
            z=np.asarray(Image.fromarray(raster[y0:y1,x0:x1]).resize((w,h),Image.Resampling.BOX))
            template=features(z)
            t=template-template.mean((0,1))
            norm=np.sqrt((t*t).sum((0,1)))
            if min(norm)<h*w*.3:
                continue
            spectra=np.fft.rfft2(t[::-1,::-1,:],s=self.shape,axes=(0,1))
            self.filters.append((h,w,norm,spectra))
        if not self.filters:
            raise ValueError("dominant footage crop has insufficient usable texture")

    def match(self,frame):
        f=features(frame)
        s=np.fft.rfft2(f,s=self.shape,axes=(0,1))
        integral_values=[integral(f[...,k]) for k in (0,1)]
        integral_sq=[integral(f[...,k]**2) for k in (0,1)]
        best=(-1.,0,0,0,0)
        for h,w,norm,ts in self.filters:
            corr=np.fft.irfft2(s*ts,s=self.shape,axes=(0,1))[h-1:HEIGHT,w-1:WIDTH]
            vals=np.array([area(t,h,w) for t in integral_values]).transpose(1,2,0)
            sq=np.array([area(t,h,w) for t in integral_sq]).transpose(1,2,0)
            denom=np.sqrt(np.maximum(25*h*w,sq-vals**2/(h*w)))
            response=np.mean(corr/denom/norm,axis=-1)
            y,x=np.unravel_index(response.argmax(),response.shape)
            q=float(response[y,x])
            if q>best[0]:
                best=(q,int(x),int(y),w,h)
        return best


def tracks(frames, split, block):
    d,p=mode(frames,split)
    motif=Motif(frames[p["anchor_sample"]])
    runs=[]
    for i in range(0,len(frames),MATCH_STRIDE):
        # Partial central-template matches in the full dominant shot do not
        # constitute a smaller composited inset.
        if d[i]<24:
            continue
        q,x,y,w,h=motif.match(frames[i])
        if q < FIT_MIN_SCORE:
            continue
        row=dict(sample=i,fold=int(split[i]),block=int(block[i]),q=round(q,4),xywh=[x,y,w,h])
        start=(not runs or i-runs[-1][-1]["sample"] > RATE*2
               or row["block"] != runs[-1][-1]["block"])
        if not start:
            ref=np.median([r["xywh"] for r in runs[-1][-4:]],axis=0)
            start=np.linalg.norm(np.array([x+w/2,y+h/2])-(ref[:2]+ref[2:]/2))>9
            start|=abs(w-ref[2])>7
        if start:
            runs.append([])
        runs[-1].append(row)
    return [r for r in runs if len(r)>=5 and r[-1]["sample"]-r[0]["sample"]>=RATE*3],p


def host_box(frames, group):
    x,y,w,h=np.median([m["xywh"] for m in group],axis=0)
    cx=x+w/2
    cy=y+h/2
    ids=[r["sample"] for r in group]
    patches=frames[ids].astype(np.float32)
    dx=np.median(np.abs(np.diff(patches,axis=2)).mean(-1),axis=0)
    dy=np.median(np.abs(np.diff(patches,axis=1)).mean(-1),axis=0)
    # Stable lines outside the matched center, measured from multiple frames
    # before and after swaps. Signs of tall rectangular boundaries must
    # remain present, rather than just a face-shaped color mass.
    left=dx[int(y):int(y+h),:].mean(0)
    upper=dy[:,max(0,int(x)):min(WIDTH,int(x+w))].mean(1)
    lower=upper
    def line(profile,a,b):
        a=max(0,int(a))
        b=min(int(b),len(profile))
        if b-a<2:
            return None
        i=int(profile[a:b].argmax())+a
        return i+1 if profile[i]>=9 else None
    x0=line(left,x-w*.55,x+2)
    x1=line(left,x+w-1,x+w*1.55)
    if None in (x0,x1):
        return None
    width=x1-x0
    if not .19<=width/WIDTH<=.56 or not x0<cx<x1:
        return None
    # Jointly fit four real rails. Picking the strongest horizontal lines
    # alone can accidentally include a nearby caption separator or logo.
    tops=[j+1 for j in range(max(0,int(y-h*.65)),min(len(upper),int(y+1))) if upper[j]>9]
    bottoms=[j+1 for j in range(max(0,int(y+h-1)),min(len(lower),int(y+h*2))) if lower[j]>9]
    options=[]
    for y0 in tops:
        for y1 in bottoms:
            height=y1-y0
            if not (.20<=height/HEIGHT<=.51 and 1.2<=height/width<=2.1 and y0<cy<y1):
                continue
            v=max(2,height//7)
            hz=max(2,width//7)
            samples=[dx[y0+v:y1-v,i-1] for i in (x0,x1)]+[dy[i-1,x0+hz:x1-hz] for i in (y0,y1)]
            rails=[float((q>10).mean()) for q in samples]
            if min(rails)<.55:
                continue
            energy=np.clip([np.median(x) for x in samples],0,150).mean()
            score=float(np.mean(rails)+energy/150-.15*abs(height/width-HEIGHT/WIDTH))
            options.append((score,y0,y1,rails))
    if not options:
        return None
    _,y0,y1,rails=max(options,key=lambda s:s[0])
    return dict(pixels=[x0,y0,x1,y1],rails=[round(r,4) for r in rails],
                box=[round(v,4) for v in (x0/WIDTH,y0/HEIGHT,width/WIDTH,(y1-y0)/HEIGHT)])


def bracketed_cuts(frames, group, edges, noise, host):
    left,top,right,bottom=host["pixels"]
    y0=top//TILE
    y1=(bottom+TILE-1)//TILE
    top_host = (top+bottom)/2 < HEIGHT/2
    loc=slice(y1,SCAN_H//TILE) if top_host else slice(0,y0)
    if loc.stop-loc.start<3:
        return []
    runs=[]
    ids=np.array([m["sample"] for m in group])
    for i in range(ids[0]+2,ids[-1]-1):
        a=ids[ids<=i-1]
        b=ids[ids>=i+1]
        if not len(a) or not len(b) or i-a[-1]>RATE*1.5 or b[0]-i>RATE*1.5:
            continue
        e=edges[i,loc]
        n=noise[i,loc]
        active=(e-n)>14
        hit=np.flatnonzero(active.sum(1)>=7)
        if len(hit)<2 and not (len(hit)>=1 and active.sum()>=20):
            continue
        if active.mean()<.27 or (np.mean(e)-np.mean(n))<10:
            continue
        # Foreground must still match in both neighboring source reads, as
        # evidenced by the bracketed motif scores (not raw-frame equality).
        out=dict(sample=i,side="lower" if top_host else "upper")
        out.update(strength=round(float((e-n).mean()),3),
                   witness=[sha(frames[j].tobytes()) for j in (int(a[-1]),i-2,i+1,int(b[0]))],
                   host_scores=[group[np.searchsorted(ids,j)]["q"] for j in (a[-1],b[0])],
                   row_span=[int(loc.start+hit[0]),int(loc.start+hit[-1]+1)])
        runs.append(out)
    out=[]
    for r in sorted(runs,key=lambda x:(-x["strength"],x["sample"])):
        if any(abs(r["sample"]-j["sample"])<=3 for j in out):
            continue
        out.append(r)
    return sorted(out,key=lambda r:r["sample"])


def observe(frames):
    split,block=partition(len(frames))
    g,prototype=tracks(frames,split,block)
    edge,noise=region_diff(frames)
    events=[]
    for q in g:
        host=host_box(frames,q)
        row=dict(first=q[0]["sample"],last=q[-1]["sample"],block=q[0]["block"],fold=q[0]["fold"],
                 host=host,points=len(q),median_score=round(float(np.median([m["q"] for m in q])),4))
        row["swaps"]=bracketed_cuts(frames,q,edge,noise,host) if host else []
        events.append(row)
    return events,prototype


def fit_presenter(frames, source, events, proto, measured):
    # Learn the two-channel invariant using supported sequences of both
    # orientations. Only the requested lower-slot variant is published.
    train=[r for r in events if r["fold"]==0 and len(r["swaps"])>=2]
    lower=[r for r in train if r["swaps"][0]["side"]=="lower"]
    if len({r["block"] for r in train})<2 or not lower:
        raise ValueError("insufficient independent inset/asset co-preservation")
    winner=max(lower,key=lambda r:(len(r["swaps"]),r["points"]))
    same=[]
    for v in winner["swaps"]:
        found=[m for m in measured if m["fold"]==0 and abs(m["sample"]-v["sample"])<=1]
        if found:
            same+=found[:1]
    if len(same)<2:
        raise ValueError("persistent presenter has insufficient measured lower slot swaps")
    top=round(float(np.median([m["box"][1] for m in same])),4)
    measurements=[]
    for m in same:
        i=m["sample"]
        a,b=frames[i-2].astype(int),frames[i+1].astype(int)
        delta=np.abs(a-b).mean(-1)
        measurements.append(dict(flank_bottom=area_bottom(delta),line=edge_line(delta,round(HEIGHT*top))))
    bottom=round(float(np.percentile([m["flank_bottom"] for m in measurements],25)),4)
    if bottom-top < .32:
        raise ValueError("observed evidence reading area is too small")
    gaps=np.diff([m["sample"] for m in same])/RATE
    h=winner["host"]
    if h["box"][1]+h["box"][3] >= top:
        raise ValueError("foreground overlaps measured evidence area")
    action=dict(op="evidence_inset_swap",preserve="narrator_inset",
                box=[0.,top,1.,round(bottom-top,4)],preserve_box=h["box"],dwell_sec=round(float(np.median(gaps)),4),
                swap_sec=round(1/RATE,4),background=same[0]["background"],border=same[0]["border"],
                border_pct=round(1/HEIGHT,4))
    condition=dict(relations=["evidence_sequence"],min_assets=2,require_same_object=True)
    evidence=dict(source_sha256=source, mechanism="measured_rectangular_foreground_co_preservation",
                  training_tracks=len(train),training_lower_tracks=len(lower),matched_lower_swaps=len(same),
                  opposite_layout_supported=any(r["swaps"][0]["side"]=="upper" for r in train),
                  training_evidence_sha256=sha(canonical(dict(train=train,style=same,measured=measurements)).encode()),
                  host_mode_sha256=proto["anchor_sha256"], host_rail_fraction=h["rails"],
                  limitations=["candidate_only","source_motif_not_biometric_or_semantic_check",
                               "speech_asset_choice_requires_verified_target_semantics",
                               "lower_layout_support_separate_from_cross_orientation_support"])
    payload=dict(schema="learn-replay/v1", status="candidate", condition=condition, action=action,evidence=evidence)
    return payload,dict(schema="learn-replay-inset-presenter-audit/v1", prototype=proto,
                        events=events, training_measurements=measurements,
                        recipe_sha256=sha(canonical(payload).encode()), accepted=False)



def study(frames, source):
    events,proto=observe(frames)
    split,block=partition(len(frames))
    measured,_=scan(frames,split,block)
    return fit_presenter(frames,source,events,proto,measured)


def main():
    p=argparse.ArgumentParser(description=__doc__)
    for k in ("video","db","report"):
        p.add_argument("--"+k,type=Path,required=True)
    a=p.parse_args()
    if any(x.exists() or x.is_symlink() or not x.parent.is_dir() for x in (a.db,a.report)) or a.db.resolve()==a.report.resolve():
        p.error("use distinct new output files")
    try:
        h=file_sha(a.video)
        vals=decode(a.video.resolve(strict=True))
        if h!=file_sha(a.video):
            raise ValueError("video changed during observation")
        payload,report=study(vals,h)
        with a.report.open("x",encoding="utf-8") as stream:
            json.dump(report,stream,indent=2)
        save(a.db,payload)
        print(canonical(payload))
    except (OSError,ValueError,TypeError,sqlite3.Error,subprocess.CalledProcessError) as exc:
        p.exit(1,f"no candidate: {exc}\n")


if __name__=="__main__":
    main()
