#!/usr/bin/env python3
"""Bind full slot extent, matte texture and boundary variation to a learned row.

This optional training-side measurement creates a new candidate version. It is
not part of rendering and does not alter earlier independent predictions.
"""
import argparse
from pathlib import Path
import json
import sqlite3
import subprocess

import numpy as np

from discover_template_patterns import HEIGHT, WIDTH, canonical, decode, file_sha, sha
from learn_replay import save
from learn_replay_inset import SCAN_H, fit, measure_matte, partition, repeated_training_sequences, scan


def stable_grain(frame, stable):
    """Quantify the high-frequency appearance of the matte, not its toolchain."""
    gray = frame.mean(-1)
    horizontal = np.diff(gray,axis=1)[stable[:,1:] & stable[:,:-1]]
    vertical = np.diff(gray,axis=0)[stable[1:] & stable[:-1]]
    if min(len(horizontal),len(vertical))<100:
        return None
    def stats(v):
        return [round(float(np.median(np.abs(v))),4), round(float(np.sqrt(np.mean(v**2))),4)]
    return dict(horizontal=stats(horizontal), vertical=stats(vertical),
                samples=[int(len(horizontal)),int(len(vertical))])


def edge_line(delta, nominal):
    """Robust straight boundary estimate over columns, ignoring changed overlays."""
    xy=[]
    for x in range(3,WIDTH,6):
        v=delta[:,x-3:x+3].mean(1)
        hit=next((y for y in range(max(0,nominal-15),min(HEIGHT-9,nominal+25))
                  if (v[y:y+9]>18).sum() >= 7),None)
        if hit is not None:
            xy.append((x,hit))
    if len(xy)<8:
        return None
    x,y=np.array(xy).T
    options=[]
    for j in range(len(x)):
        for k in range(j+1,len(x)):
            if x[k]-x[j]<WIDTH/4:
                continue
            m=(y[k]-y[j])/(x[k]-x[j])
            b=y[j]-m*x[j]
            err=np.abs(y-(m*x+b))
            good=err<=4
            options.append((int(good.sum()),-float(np.median(err)), good))
    if not options:
        return None
    support,_,keep=max(options,key=lambda o:o[:2])
    if support<8 or np.ptp(x[keep])<WIDTH/2:
        return None
    m,b=np.polyfit(x[keep],y[keep],1)
    return dict(left=round(float(b/HEIGHT),4),right=round(float((m*WIDTH+b)/HEIGHT),4),
                contrast_positions=len(xy),matching_positions=support,
                residual_px=round(float(np.median(np.abs(y[keep]-(m*x[keep]+b)))),3))


def area_bottom(delta):
    """Measure change at the left/right flanks beyond words and brand."""
    # The two extreme flanks are independently reliable in all samples where
    # the template's subtitle changes through its central caption lane.
    margin=WIDTH//20
    edge=max(2,WIDTH//5)
    bands=[delta[:,margin:edge], delta[:,WIDTH-edge:WIDTH-margin]]
    support=SCAN_H
    for y in range(SCAN_H,HEIGHT,6):
        q=min(y+6,HEIGHT)
        if min(float(np.median(b[y:q])) for b in bands) < 18:
            break
        support=q
    return round(support/HEIGHT,4)


def collect(frames, rows, blocks):
    measures=[]
    for row in rows:
        i=row["sample"]
        if row["fold"]!=0:
            continue
        if int(blocks[i])!=row["block"]:
            raise ValueError("measurement split changed")
        before,after=frames[i-2].astype(int),frames[i+1].astype(int)
        if [sha(frames[k].tobytes()) for k in (i-2,i+1)] != row["witness"]:
            raise ValueError("unbound measurement")
        top=round(row["box"][1]*HEIGHT)
        delta=np.abs(before-after).mean(-1)
        stable=measure_matte(before,after)
        # Unaffected matte far from the slot. Its grain is residual texture,
        # not a copied pixel tile.
        grain=stable_grain(before[:top//2],stable[:top//2])
        line=edge_line(delta,top)
        measures.append(dict(sample=i,block=row["block"],grain=grain,boundary=line,
                             bottom=area_bottom(delta),box=row["box"]))
    return measures


def augment(frames, source):
    split, block=partition(len(frames))
    rows, neg=scan(frames,split,block)
    payload=fit(rows,neg,source)
    selected=[r for seq in repeated_training_sequences(rows) for r in seq]
    measurements=collect(frames,selected,block)
    variants=[]
    group={}
    for m in measurements:
        if m["boundary"]:
            group.setdefault(m["block"],[]).append(m)
    for k,values in sorted(group.items()):
        if len(values)<2:
            continue
        variants.append(dict(observations=len(values),y_left=round(float(np.median(
            [v["boundary"]["left"] for v in values])),4),
            y_right=round(float(np.median([v["boundary"]["right"] for v in values])),4)))
    grain=[v["grain"] for v in measurements if v["grain"]]
    if len(variants)<2 or len(grain)<2:
        raise ValueError("insufficient material/boundary corroboration")
    original_sha=sha(canonical(payload).encode())
    extension=float(np.percentile([v["bottom"] for v in measurements],25))
    a=payload["action"]
    a["box"][3]=round(extension-a["box"][1],4)
    payload["evidence"]["render_measurements"] = dict(
        based_on_row_sha256=original_sha, observations=len(measurements), known_slot_bottom=extension,
        texture=dict(estimate="luma_neighbor_mad_and_rms", sample_scale=[WIDTH,HEIGHT],
                     horizontal=np.round(np.median([g["horizontal"] for g in grain],axis=0),4).tolist(),
                     vertical=np.round(np.median([g["vertical"] for g in grain],axis=0),4).tolist()),
        boundary_variants=variants, measurement_sha256=sha(canonical(measurements).encode()),
        limitations=["bottom_supported_on_flanks_not_caption_lane",
                     "boundary_variants_not_semantically_selected",
                     "tone_estimate_not_source_material",
                     "hard_cut_duration_is_sample_upper_bound",
                     "border_color_is_boundary_sample_not_a_verified_stroke"])
    return payload,dict(schema="learn-replay-inset-material-audit/v1", parent_row_sha256=original_sha,
                        measurements=measurements, new_row_sha256=sha(canonical(payload).encode()),
                        accepted=False)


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
        payload,report=augment(vals,h)
        with a.report.open("x",encoding="utf-8") as f:
            json.dump(report,f,indent=2)
        save(a.db,payload)
        print(canonical(payload))
    except (OSError,ValueError,TypeError,sqlite3.Error,subprocess.CalledProcessError) as exc:
        p.exit(1,f"no candidate: {exc}\n")


if __name__=="__main__":
    main()
