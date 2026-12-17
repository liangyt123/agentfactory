#!/usr/bin/env python3
"""Measure all-episode palette, motion, ASR coverage and mixed audio by window.

This is an observation adapter. It does not identify assets, read subtitles,
infer semantic triggers, separate stems or certify a reusable style recipe.
"""
import argparse
import json
from itertools import combinations
from pathlib import Path
import subprocess

import numpy as np

from discover_template_patterns import RATE, asr_timing, decode, file_sha

AUDIO_RATE = 16000


def quant(values, percentiles=(10,50,90)):
    return [round(float(v),3) for v in np.percentile(values,percentiles)] if len(values) else None


def visual_window(frames):
    # Downsample each analysis frame further for distribution statistics; still
    # sample every 1/6s. Exclude bottom branding/caption band for color only.
    core = frames[:, :162:3, ::3, :].astype(np.float32)/255
    lum = core @ np.array([.2126,.7152,.0722],dtype=np.float32)
    sat = core.max(axis=-1)-core.min(axis=-1)
    percentiles = np.percentile(lum,[5,95],axis=(1,2))
    bands = np.array_split(frames[:, ::3, ::3, :].astype(np.int16), 4, axis=1)
    delta = lambda b: quant(np.abs(np.diff(b,axis=0)).mean(axis=(1,2,3)))
    return dict(luma_percentiles=quant(lum.flatten()),
                saturation_range_percentiles=quant(sat.flatten()),
                sampled_luma_span_percentiles=quant(percentiles[1]-percentiles[0]),
                red_minus_blue_percentiles=quant((core[...,0]-core[...,2]).flatten()),
                adjacent_rgb_delta_each_height_quartile=[delta(b) for b in bands])


def mix_window(pcm):
    if pcm is None:
        return None
    duration=.02
    width=round(AUDIO_RATE*duration)
    region=pcm[:len(pcm)//width*width].reshape(-1,width)
    if not len(region):
        return None
    power=np.mean(region.astype(np.float64)**2,axis=1)
    rms=np.maximum(-120,10*np.log10(np.maximum(power,1e-12)))
    return dict(window_ms=20,count=len(rms),rms_dbfs_percentiles=quant(rms),
                near_quiet_20ms_windows=int(np.count_nonzero(rms < -55)),
                peak_dbfs=round(float(20*np.log10(max(1e-6,float(np.max(np.abs(region)))))),3))


def decode_mix(path):
    info=json.loads(subprocess.check_output(
        ["ffprobe","-v","error","-select_streams","a:0",
         "-show_entries","stream=start_time","-of","json",str(path)]))
    if not info.get("streams"):
        return None, None
    t=float(info["streams"][0].get("start_time",0))
    raw=subprocess.check_output(["ffmpeg","-nostdin","-v","error","-i",str(path),
        "-map","0:a:0","-vn","-ac","1","-ar",str(AUDIO_RATE),"-f","f32le","-"])
    return np.frombuffer(raw,dtype="<f4"),t


def cue_coverage(cues, a, b):
    clipped=[(max(a,u),min(b,v)) for u,v,_ in cues if u<b and v>a]
    total=0
    end=a
    for u,v in clipped:
        if v>end:
            total+=v-max(u,end)
            end=v
    return dict(overlapping_asr_cues=len(clipped),
                cue_fraction=round(total/(b-a),5))


def report_for(frames,pcm,offset,cues,width):
    out=[]
    for start in range(0,len(frames),RATE*width):
        end=min(start+RATE*width,len(frames))
        a,b=start/RATE,end/RATE
        mix=None if pcm is None else pcm[
            max(0,round(AUDIO_RATE*(a-offset))):max(0,round(AUDIO_RATE*(b-offset)))]
        out.append(dict(start_s=round(a,6),end_s=round(b,6),samples=end-start,
            visual=visual_window(frames[start:end]),
            audio=mix_window(mix),asr=cue_coverage(cues,a,b) if cues is not None else None))
    return out


def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("--video",required=True,type=Path)
    p.add_argument("--asr",type=Path)
    p.add_argument("--out",required=True,type=Path)
    p.add_argument("--window-secs",type=int,default=40)
    a=p.parse_args()
    try:
        if not 2<=a.window_secs<=120:
            raise ValueError("window length must be 2–120s")
        paths=[a.video,a.out]+([a.asr] if a.asr else [])
        if any(x.resolve()==y.resolve() or (x.exists() and y.exists() and x.samefile(y)) for x,y in combinations(paths,2)):
            raise ValueError("inputs and output must be distinct")
        sh=file_sha(a.video)
        frames=decode(a.video)
        pcm,offset=decode_mix(a.video)
        cues,ch=asr_timing(a.asr)
        if sh!=file_sha(a.video):
            raise ValueError("source changed during read")
        rows=report_for(frames,pcm,offset,cues if a.asr else None,a.window_secs)
        report=dict(schema="agentfactory.template-style-observations/v1",source_sha256=sh,
                    asr_sha256=ch,visual_sample_hz=RATE,full_mono_mix_sample_hz=AUDIO_RATE,
                    sample_seconds=round(len(frames)/RATE,6),
                    unknown=["scene function and asset match","authorial rationale and timing rules",
                             "subtitle text, font and exact layer","music, dialogue and SFX separation",
                             "color layer and authoring settings","generation and usage rights"],
                    windows=rows)
        a.out.write_text(json.dumps(report,ensure_ascii=False,indent=2)+"\n",encoding="utf-8")
        print(json.dumps({"source_sha256":sh,"window_count":len(rows),
                          "video_seconds":report["sample_seconds"],"asr_cues":len(cues)}))
    except (ValueError,KeyError,TypeError,OSError,subprocess.CalledProcessError) as e:
        p.exit(1,f"measurement rejected: {e}\n")


if __name__=="__main__":
    main()
