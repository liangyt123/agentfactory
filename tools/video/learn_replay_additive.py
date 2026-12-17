#!/usr/bin/env python3
"""Discover conservative source-like overlays that leave a visible old anchor.

Geometry is a proposal; static picture-in-picture, flags, quotation graphics
and documentary pages are not interchangeable. Avoid emitting an executable
row when the documentary family lacks independent repetitions.
"""
import argparse
from collections import Counter
from csv import DictReader
from io import BytesIO, StringIO
import json
import math
from pathlib import Path
import re
import shutil
import subprocess

import numpy as np
from PIL import Image, ImageOps

from discover_template_patterns import RATE, WIDTH, HEIGHT, canonical, decode, file_sha, sha
from learn_replay import colour, save
from learn_replay_inset import COLS, ROWS, SCAN_H, TILE, partition, region_diff

DOCUMENT_INTENT = re.compile(r"文献|论文|长文|文章|报告|文件|档案|法案|书上|发表|報告|長文|論文|檔案")
NEGATED_INTENT = re.compile(r"(?:没有|不用|不必|并非|不看|沒|不看)[^。？！]{0,5}(?:报告|文章|文件|档案|论文|文献)")
DOCUMENT_LEXICON = {"report", "paper", "journal", "guide", "policy", "document", "article",
                    "abstract", "government", "edition", "archive", "table", "chapter", "appendix"}
PIX_PER_COL = WIDTH // COLS


def connected(mask):
    remaining = set(map(tuple, np.argwhere(mask).tolist()))
    pieces = []
    while remaining:
        start = min(remaining)
        remaining.remove(start)
        nodes = [start]
        for y, x in nodes:
            for nxt in ((y-1, x),(y+1, x),(y,x-1),(y,x+1)):
                if nxt in remaining:
                    remaining.remove(nxt)
                    nodes.append(nxt)
        pieces.append(nodes)
    return sorted(pieces, key=lambda p:(-len(p),p[0]))


def tiles(values):
    return values.reshape(ROWS,TILE,COLS,PIX_PER_COL).mean((1,3))


def common_tone(pixels):
    p = pixels.astype(np.int16)//16
    hist = np.bincount(p[:,0]*256 + p[:,1]*16 + p[:,2], minlength=4096)
    k = int(hist.argmax())
    return np.array([k//256,k//16%16,k%16])*16+8


def detect(frames, i):
    before, old, new, after = (frames[i+j,:SCAN_H].astype(np.int16) for j in (-4,-2,2,7))
    change = np.abs(old-new).mean(-1)
    pre_noise = np.abs(before-old).mean(-1)
    post_noise = np.abs(new-after).mean(-1)
    noise = np.maximum(pre_noise,post_noise)
    coarse, dynamic = tiles(change),tiles(noise)
    parts = connected((coarse>17)&(coarse-dynamic>10))
    if not parts or not 6 <= len(parts[0]) <= 64:
        return None, "no_bounded_new_region"
    coords = np.array(parts[0])
    y0,x0 = (coords.min(0)*[TILE,PIX_PER_COL]).tolist()
    y1,x1 = ((coords.max(0)+1)*[TILE,PIX_PER_COL]).tolist()
    if x1-x0 < 18 or y1-y0 < 24:
        return None, "tiny_insert"
    region = np.zeros((SCAN_H,WIDTH), dtype=bool)
    region[y0:y1,x0:x1] = True
    outer = ~region
    stable = (change < 13)&outer
    if outer.sum() < (WIDTH*SCAN_H)*.30 or stable.sum() < .5*outer.sum():
        return None, "context_did_not_survive"
    tone = common_tone(old[stable])
    def near(frame):
        return np.abs(frame-tone).max(-1)<=31
    blank = near(old)[region].mean()
    filled = (~near(new)[region]).mean()
    if blank < .51 or filled < .41:
        return None, "replacement_not_addition"
    if float(change[region].mean())<18 or float(post_noise[region].mean())>18:
        return None,"motion_or_nonpersistent_new_region"
    outside = (~near(old))&outer
    persists = (outside & (np.abs(old-new).max(-1)<31) & (np.abs(old-after).max(-1)<34))
    if persists.mean()<.07 or persists.sum() < .54*outside.sum():
        return None,"no_retained_old_visual"
    yy,xx = np.where(persists)
    anchor = [int(np.percentile(xx,5)),int(np.percentile(yy,5)),
              int(np.percentile(xx,95))+1,int(np.percentile(yy,95))+1]
    area = [int(x0),int(y0),int(x1),int(y1)]
    return dict(sample=i, pixel_box=area, old_anchor_extent=anchor,
                earlier_blank=round(float(blank),4), later_filled=round(float(filled),4),
                old_persists=round(float(persists.sum()/outside.sum()),4),
                motion_after=round(float(post_noise[region].mean()),4),
                stable_composite_seconds_lower_bound=round(5/RATE,4), matte=colour(tone),
                witnesses=[sha(frames[i+j].tobytes()) for j in (-2,2,7)]),None


def inventory(frames):
    split, blocks = partition(len(frames))
    d,n = region_diff(frames)
    excess=(d-n).clip(0)
    strongly_changed = excess.max((1,2))>20
    ranking = sorted(np.flatnonzero(strongly_changed),
                     key=lambda i:(-float(excess[i].mean()),int(i)))
    picked={0:[],1:[],2:[]}
    audit={0:Counter(),1:Counter(),2:Counter()}
    for j in ranking:
        i=int(j)
        fold=int(split[i])
        if (i<4 or i+8>=len(frames) or np.any(blocks[i-4:i+8]!=blocks[i])
                or any(abs(i-r["sample"])<5 for r in picked[fold])):
            continue
        event, why=detect(frames,i)
        audit[fold][why or "measured_addition"]+=1
        if event is not None:
            picked[fold].append(dict(**event, block=int(blocks[i]),fold=fold))
    return sorted((v for track in picked.values() for v in track),key=lambda v:v["sample"]),audit


def observe_speech(path, source):
    if path is None:
        return [],None
    raw=path.read_bytes()
    doc=json.loads(raw)
    if type(doc) is not dict or doc.get("source_sha256")!=source or type(doc.get("segments")) is not list:
        raise ValueError("speech must have same source_sha256 and typed segments")
    for c in doc["segments"]:
        if (type(c.get("text")) is not str or type(c.get("start")) not in (int,float)
                or type(c.get("end")) not in (int,float)
                or not (math.isfinite(c["start"]) and math.isfinite(c["end"]) and 0<=c["start"]<c["end"])):
            raise ValueError("invalid speech cue")
    return doc["segments"],sha(raw)


def speech_signal(cues,event):
    t = event["sample"]/RATE
    # Restrict weak lexical hints to the same fold block (no label leakage).
    start = event["block"]*40-10
    stop = start+40
    nearby = [c["text"] for c in cues if max(start,t-2.5)<c["end"]<=stop and
              start<=c["start"]<min(stop,t+3)]
    phrase = "。".join(nearby)
    return bool(DOCUMENT_INTENT.search(phrase) and not NEGATED_INTENT.search(phrase))


def private_crop(video,sample,area):
    png=subprocess.check_output(["ffmpeg","-nostdin","-v","error","-ss",f"{sample/RATE:.6f}",
        "-i",str(video),"-an","-sn","-frames:v","1","-c:v","png","-f","image2pipe","-"],timeout=20)
    with Image.open(BytesIO(png)) as im:
        w,h=im.size
        if max(w,h)>8192:
            raise ValueError("unsupported source raster")
        x0,y0,x1,y1=area
        cropped=im.crop((round(x0*w/WIDTH),round(y0*h/HEIGHT),round(x1*w/WIDTH),round(y1*h/HEIGHT)))
        gray=ImageOps.autocontrast(cropped.convert("L"), cutoff=1)
        return gray.resize((gray.width*2,gray.height*2),Image.Resampling.BICUBIC)


def document_signal(video,event,ocr):
    crop=private_crop(video,event["sample"]+4,event["pixel_box"])
    f=BytesIO()
    crop.save(f,format="PNG")
    cmd=[ocr,"stdin","stdout","--psm","11","-l","eng","tsv"]
    output=subprocess.check_output(cmd,input=f.getvalue(),stderr=subprocess.DEVNULL,timeout=12)
    words={}
    for row in DictReader(StringIO(output.decode("utf-8",errors="replace")),delimiter="\t"):
        t = (row.get("text") or "").lower().strip(".,:;()")
        if re.fullmatch(r"[a-z]{3,30}",t) and float(row.get("conf") or -1)>=45:
            key=tuple(row.get(k) for k in ("block_num","par_num","line_num"))
            words.setdefault(key,[]).append(t)
    credible=[v for v in words.values() if len(v)>=2]
    terms={x for v in credible for x in v}
    return dict(readable_lines=len(credible),english_terms=len(terms),
                documentary_lexicon=bool(terms & DOCUMENT_LEXICON),
                candidate_document=(len(credible)>=3 and len(terms)>=10 and bool(terms & DOCUMENT_LEXICON)))


def classify(path,event,cues,ocr):
    if not ocr:
        return dict(role="new_region_document_status_unknown",reason="local_ocr_unavailable")
    text=document_signal(path,event,ocr)
    hint=speech_signal(cues,event) if cues else None
    if text["candidate_document"] and hint is True:
        role="document_added_to_existing_visual"
    elif text["candidate_document"]:
        role="document_like_unbound_to_speech"
    else:
        role="new_region_not_corroborated_as_document"
    return dict(role=role, speech_document_hint=hint, crop_text_counts=text)


def fit(candidates, source, asr):
    pos=[r for r in candidates if r["fold"]==0 and r["role"]=="document_added_to_existing_visual"]
    contrast=[r for r in candidates if r["fold"]==0 and r["role"]=="new_region_not_corroborated_as_document"]
    n=len({r["block"] for r in pos})
    overlaps=[]
    # Two chronological events with corresponding geometry in distinct
    # source blocks; do not merge titles, flags and actual pages for support.
    for left in pos:
        a = np.array(left["pixel_box"])
        for right in pos:
            if left["block"] >= right["block"]:
                continue
            b=np.array(right["pixel_box"])
            union=(a[2:]-a[:2]).prod()+(b[2:]-b[:2]).prod()
            area=np.maximum(0,np.minimum(a[2:],b[2:])-np.maximum(a[:2],b[:2])).prod()
            if area/(union-area)>=.5:
                overlaps.append([left,right])
    if not overlaps or not contrast:
        return None, dict(distinct_document_training_blocks=n,
                          measured_geometry_repetitions=len(overlaps), training_unconfirmed_visual_additions=len(contrast),
                          abstention="two_independent_document_placements_and_contrast_required")
    chosen=max(overlaps, key=lambda v:sum(r["old_persists"] for r in v))
    def extent(key):
        x,y,a,b=np.median([c[key] for c in chosen],axis=0)
        return np.round([x/WIDTH,y/HEIGHT,(a-x)/WIDTH,(b-y)/HEIGHT],4).tolist()
    action=dict(op="evidence_additive_overlay",new_box=extent("pixel_box"),
                retain_extent=extent("old_anchor_extent"),
                stable_seconds=min(r["stable_composite_seconds_lower_bound"] for r in chosen))
    condition=dict(relations=["verified_source_explains_retained_anchor"],requires_new_document=True,
                   keep_previous_anchor=True)
    evidence=dict(source_sha256=source,asr_sha256=asr,independent_training_blocks=n,
                  heldout_not_used=True, mechanism="static_anchored_document_insertion",
                  geometry_receipt=sha(canonical(chosen).encode()),
                  limitations=["candidate_only","old_anchor_content_not_certified","layout_and_document_match_are_proxies"])
    return dict(schema="learn-replay/v1",status="candidate",condition=condition,action=action,evidence=evidence),None


def analyze(frames,source,video,cues,asr,ocr):
    events, negatives=inventory(frames)
    detail=[dict(**e,**classify(video,e,cues,ocr)) for e in events]
    candidate, reason=fit(detail,source,asr)
    return candidate,dict(schema="learn-replay-additive-audit/v1",source_sha256=source,
                          asr_sha256=asr,ocr_engine="tesseract-eng" if ocr else None,
                          events=detail,discovery_rejections=negatives,abstention=reason,
                          recipe_sha256=sha(canonical(candidate).encode()) if candidate else None,
                          consumption_allowed=False,
                          limitations=["OCR tests readable English only; other languages remain unknown.",
                                       "Candidate counts do not establish recall or universality.",
                                       "Retained pixels are not proof earlier claims are still legible.",
                                       "Verified document provenance and true relevance are renderer guards."])


def main():
    p=argparse.ArgumentParser(description=__doc__)
    for k in ("video","report"):
        p.add_argument("--"+k,type=Path,required=True)
    for k in ("db","speech"):
        p.add_argument("--"+k,type=Path)
    a=p.parse_args()
    outputs = [a.report]+([a.db] if a.db else [])
    if len(set(q.resolve() for q in outputs))!=len(outputs) or any(
            q.exists() or q.is_symlink() or not q.parent.is_dir() for q in outputs):
        p.error("use distinct new output files")
    try:
        video=a.video.resolve(strict=True)
        source=file_sha(video)
        cues,asr=observe_speech(a.speech,source)
        frames=decode(video)
        if file_sha(video)!=source:
            raise ValueError("video changed during observation")
        c,r=analyze(frames,source,video,cues,asr,shutil.which("tesseract"))
        if file_sha(video)!=source:
            raise ValueError("video changed during examination")
        with a.report.open("x",encoding="utf-8") as stream:
            json.dump(r,stream,ensure_ascii=False,indent=2)
        if c and a.db:
            save(a.db,c)
        print(canonical(r["abstention"] or dict(recipe_sha256=r["recipe_sha256"])))
        return 0 if c else 2
    except (ValueError,OSError,subprocess.SubprocessError) as ex:
        p.exit(1,f"no candidate: {ex}\n")


if __name__=="__main__":
    raise SystemExit(main())
