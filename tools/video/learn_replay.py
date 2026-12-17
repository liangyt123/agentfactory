#!/usr/bin/env python3
"""Learn a framed graphic takeover from private video; emit a portable trial, not a certification."""
import argparse
import json
import re
import sqlite3
from pathlib import Path
from contextlib import closing

import numpy as np

from discover_template_patterns import HEIGHT, WIDTH, RATE, asr_timing, canonical, decode, file_sha, sha
from learn_replay_signal import study_signal

# Segment-wide folds, not alternating frames. Guard partial scenes at fold boundaries.
SPLIT = dict(block_sec=40, phase_sec=10, modulo=3, validation=2)
QUANTITY = re.compile(r"\d+(?:[.,]\d+)?|[〇零两一二三四五六七八九十百千万亿]{2,}|[零两二三四五六七八九十](?![十百千万亿])")


def folds(length):
    block = (np.arange(length) / RATE + SPLIT["phase_sec"]) // SPLIT["block_sec"]
    return (block % SPLIT["modulo"] == SPLIT["validation"]).astype(int)


def segments(mask):
    return np.flatnonzero(np.diff(np.r_[False, mask, False])).reshape(-1, 2).tolist()


def colour(rgb):
    return "#" + "".join(f"{v:02x}" for v in np.rint(rgb).astype(int))


def box(x0, y0, x1, y1):
    return [round(v, 4) for v in (x0 / WIDTH, y0 / HEIGHT, (x1-x0)/WIDTH, (y1-y0)/HEIGHT)]


def borders(frame):
    white = frame.min(axis=-1) > 195
    def bounds(mask):
        # A long white annotation inside the panel is not a second border.
        spans = [(lo, hi) for lo, hi in segments(mask) if hi - lo >= 2]
        if len(spans) < 2 or not spans[0][1] < len(mask) / 2 < spans[-1][0]:
            return None
        return (*spans[0], *spans[-1])
    x = bounds(white[40:129].mean(axis=0) > .6)
    y = bounds(white[:, 22:-22].mean(axis=1) > .6)
    if not x or not y or x[2]-x[1]<WIDTH/2 or y[2]-y[1]<HEIGHT/2:
        return None
    return x,y


def text_signal(cues, at, end):
    inside = [c["text"] for c in cues if c["start"] < end and c["end"] > at]
    return sum(len(QUANTITY.findall(t)) for t in inside)


def observe(frames, split, cue, fold):
    """Blank light plane and separated margins discriminate a mounted insert from a cut."""
    usable = split == fold
    light = np.zeros(len(frames))
    light[usable] = frames[usable, 16:145:3, 16:92:3].mean(axis=(1,2,3))
    events, negatives = [], []
    for paper, after in segments(light > 210):
        if paper < RATE or after+RATE >= len(frames) or not usable[paper-RATE:after+RATE].all():
            continue
        start = int(light[paper-RATE:paper].argmin()) + paper-RATE
        if light[start] > 38 or after-paper>RATE:
            negatives.append(dict(sample=paper,reason="missing_brief_ink_to_paper"))
            continue
        onset = next((i for i in range(after, after+RATE)
                      if light[i] < 95 and borders(frames[i])),None)
        if onset is None or onset+2 >= len(frames) or not usable[onset:onset+3].all():
            negatives.append(dict(sample=paper,reason="no_mounted_panel"))
            continue
        x,y = borders(frames[onset+2]) or borders(frames[onset])
        panel = frames[onset+2, y[1]:y[2], x[1]:x[2]]
        bg = np.median(panel.reshape(-1,3),axis=0)
        # Infer the lifetime from persistence of the panel's own colour, not the soundtrack.
        stop, zoom, zoom_box = None, None, None
        for i in range(onset+2,min(onset+RATE*30,len(frames))):
            if not usable[i]:
                break
            area = np.abs(frames[i].astype(np.int16)-bg).max(axis=-1)<35
            if area[20:138,12:-12].mean() < .5:
                stop = i
                break
            if zoom is None and (frames[i,20:138].min(-1)>195).mean()<.02:
                rows = np.flatnonzero(area.mean(1)>.34)
                cols = np.flatnonzero(area.mean(0)>.34)
                if len(rows) and len(cols) and rows[-1]-rows[0]>=HEIGHT*.5 and cols[-1]-cols[0]>=WIDTH*.5:
                    zoom,zoom_box = i, box(cols[0],rows[0],cols[-1]+1,rows[-1]+1)
        if stop is None or zoom is None or zoom<=onset or stop-zoom<2:
            negatives.append(dict(sample=paper,reason="no_complete_panel_to_zoom"))
            continue
        pixels = frames[onset+2:zoom, y[1]:min(138,y[2]), x[1]:x[2]].reshape(-1,3).astype(int)
        spread = np.ptp(pixels, axis=-1)
        ink = pixels[(spread<48)&(pixels.min(-1)>100)]
        chroma = pixels[(spread>60)&(pixels.max(-1)>115)]
        if min(len(ink),len(chroma))<5:
            negatives.append(dict(sample=paper,reason="palette_uncertain"))
            continue
        # Use a hue actually observed in this scene, not an average of conflicting hues.
        bright = chroma[chroma.mean(-1)>=np.percentile(chroma.mean(-1), 90)]
        accent = bright[int(np.argmax(np.ptp(bright,axis=1)))]
        palette = dict(dark=np.median(frames[start,16:145].reshape(-1,3),axis=0),
                       paper=np.median(frames[paper:after,24:138,22:-22].reshape(-1,3),axis=0),
                       background=bg, foreground=np.percentile(ink,99,axis=0), accent=accent)
        states = dict(dark=start, paper=paper, panel=onset, zoom=zoom, end=stop)
        events.append(dict(samples=states, witnesses={k:sha(frames[i].tobytes()) for k,i in states.items()},
                           palette={k:np.rint(v).astype(int).tolist() for k,v in palette.items()},
                           box=box(x[1],y[1],x[2],y[2]), paper_box=box(x[0],y[0],x[3],y[3]),
                           zoom_box=zoom_box, quantities=text_signal(cue,start/RATE,stop/RATE)))
    return events, negatives


def fit(events):
    if len({int((e["samples"]["dark"]/RATE + SPLIT["phase_sec"]) // SPLIT["block_sec"])
            for e in events}) < 2:
        raise ValueError("insufficient replicated scenes")
    action = dict(op="compare_full")
    for key in ("box","paper_box","zoom_box"):
        action[key] = np.round(np.median([e[key] for e in events],axis=0),4).tolist()
    for phase, field in [("paper","entry_sec"),("panel","reveal_sec"),("zoom","zoom_sec"),("end","duration_sec")]:
        action[field] = round(float(np.median([e["samples"][phase]-e["samples"]["dark"] for e in events]))/RATE,4)
    for key in events[0]["palette"]:
        values = np.array([e["palette"][key] for e in events])
        idx = np.linalg.norm(values-np.median(values,axis=0),axis=1).argmin()
        action[key] = colour(values[idx])
    return action


def study(frames, cues, source, transcript, count_baseline=False):
    """Fit on disjoint blocks. The legacy count baseline is only for ablations."""
    split = folds(len(frames))
    if not cues or any(c["start"]>=len(frames)/RATE or c["end"]>len(frames)/RATE+1 for c in cues):
        raise ValueError("empty or out-of-range ASR timing")
    def fold_cues(fold):
        if count_baseline:
            return cues
        return [c for c in cues
                if (split[int(c["start"]*RATE):int(np.ceil(c["end"]*RATE))]==fold).all()]
    fit_cues = fold_cues(0)
    train, rejected = observe(frames, split, fit_cues, 0)
    action = fit(train)
    controls = []
    n = round(action["duration_sec"] * RATE)
    for i in range(0, len(frames)-n+1,n):
        if split[i:i+n].any() or any(e["samples"]["dark"]<i+n and e["samples"]["end"]>i for e in train):
            continue
        controls.append(text_signal(fit_cues,i/RATE,(i+n)/RATE))
    # Learn count from speech. Relation/unit checks are renderer safety constraints,
    # not evidence the sample taught the arithmetic meaning of the chart.
    if not controls:
        raise ValueError("missing contrast windows")
    scores = []
    for k in range(1,6):
        hits = sum(e["quantities"]>=k for e in train)
        false = sum(v>=k for v in controls)
        scores.append(dict(min_values=k, positives=hits, controls=false,
                           separation=round(hits/len(train)-false/len(controls),5)))
    best = max(scores,key=lambda t:t["separation"])
    signal = None
    if count_baseline:
        if best["separation"] <= 0 or best["positives"] < 2 or best["min_values"] > 2:
            raise ValueError("insufficient or incompatible speech contrast")
        minimum = 2
    else:
        preference, signal = study_signal(frames, cues, split, SPLIT)
        if preference is None or preference["feature"] != "same_unit":
            raise ValueError("no replicated evidence for a comparable-quantity handoff")
        minimum = preference["minimum"]
    condition = dict(relations=["part_whole","comparison"],min_values=minimum,require_same_unit=True)
    evidence = dict(source_sha256=source,asr_sha256=transcript,fit_scenes=len(train),controls=len(controls),
                    selected=best,split=SPLIT,mechanism="plate_then_mounted_panel_then_zoom",
                    limitations=["candidate_only","quantity_association_not_causation","relation_and_unit_are_adapter_guards"])
    if signal is not None:
        evidence["count_baseline"] = evidence.pop("selected")
        evidence["preference"] = dict(
            **preference, target="leave_modal_shot_only",
            evidence_sha256=sha(canonical(dict(prototype=signal["prototype"],train=signal["train"],
                                              rows=[r for r in signal["groups"] if not r["fold"]],
                                              style=train)).encode()))
        evidence["limitations"] += [
            "typed_same_unit_stricter_than_lexical_magnitude",
            "association_does_not_select_chart_form_or_animation",
            "frame_state_detector_and_relation_guards_are_authored",
        ]
    payload = dict(schema="learn-replay/v1",status="candidate",condition=condition,action=action,evidence=evidence)
    # Holdout does not participate in selection, colour, geometry, timing or publication.
    validation, other = observe(frames,split,fold_cues(1),1)
    report = dict(schema="learn-replay-audit/v1",recipe_sha256=sha(canonical(payload).encode()),rate=RATE,
                  length=len(frames),train=train,train_negatives=rejected,validation=validation,
                  validation_negatives=other,count_contrast=scores,controls=controls,accepted=False)
    if signal is not None:
        # An explicit second target prevents upgrading non-host recall into
        # a claim that the speech specified this particular animation.
        for fold, scenes in ((0, train), (1, validation)):
            eligible = [r for r in signal["groups"] if r["fold"] == fold
                        and r["same_unit"] >= minimum]
            signal["fit_style_overlap" if not fold else "validation_style_overlap"] = dict(
                matches=len(eligible), observed_styles=len(scenes),
                overlaps=sum(any(r["start"] < e["samples"]["end"]
                                 and r["stop"] > e["samples"]["dark"] for e in scenes)
                             for r in eligible))
        report["speaker_preference"] = signal
    return payload,report


def save(path, payload):
    raw=canonical(payload)
    path = Path(path)
    with path.open("xb"):
        pass
    with closing(sqlite3.connect(path)) as c, c:
        c.execute("CREATE TABLE learned_recipe(id TEXT PRIMARY KEY,payload TEXT NOT NULL,sha256 TEXT NOT NULL)")
        c.execute("INSERT INTO learned_recipe VALUES(?,?,?)",(payload["action"]["op"],raw,sha(raw.encode())))


def main():
    parser=argparse.ArgumentParser(description=__doc__)
    for flag in ("video","asr","db","report"):
        parser.add_argument("--"+flag,type=Path,required=True)
    parser.add_argument("--count-baseline",action="store_true",
                        help="reproduce the exploratory raw-number rule, not the learned handoff preference")
    a=parser.parse_args()
    if (any(p.exists() or p.is_symlink() or not p.parent.is_dir() for p in (a.db,a.report))
            or a.db.resolve()==a.report.resolve()):
        parser.error("outputs must be distinct and new")
    try:
        _,asr_sha=asr_timing(a.asr)
        raw=a.asr.read_bytes()
        source=file_sha(a.video)
        frames=decode(a.video.resolve(strict=True))
        if sha(raw)!=asr_sha or source!=file_sha(a.video):
            raise ValueError("source changed during observation")
        result,report=study(frames,json.loads(raw),source,asr_sha,a.count_baseline)
        with a.report.open("x",encoding="utf-8") as stream:
            json.dump(report,stream,ensure_ascii=False,indent=2)
        save(a.db,result)
    except (OSError,ValueError,KeyError,TypeError,sqlite3.Error) as exc:
        parser.exit(1,f"no candidate: {exc}\n")
    print(canonical(result))


if __name__=="__main__":
    main()
