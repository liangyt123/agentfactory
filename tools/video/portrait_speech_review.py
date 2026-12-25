"""Recheck flagged aligned cues with another local ASR pass. Never edits cues."""
import argparse
import json
from pathlib import Path
import re
import subprocess

from portrait_diagnostics import review_flags
from release_verified import checksum
from template_direction import digest


def compare(captions, words, alternate, names):
    flags = {f["cue"]: f for f in review_flags(captions,words)}
    rows = []
    for i,(a,b,text) in enumerate(captions):
        other = "".join(t for l,r,t in alternate if 2*a <= l+r < 2*b).strip()
        terms = [name for name in names if name in text or name in other]
        if i not in flags and not terms:
            continue
        def numbers(s):
            return re.findall(r"\d+(?:\.\d+)?(?:%|万亿|亿|万)?(?:美元|元|倍|家|分钟)?",s)
        def norm(s):
            return re.sub(r"[\s，。！？、,!?]+","",s)
        rows.append(dict(cue=i,start=a,end=b,original=text,alternate=other,
                         flagged=i in flags,names=terms,matched=bool(other) and norm(text)==norm(other),
                         numeric=[numbers(text),numbers(other)],status="unverified"))
    return rows


def semantic(cfg,path,host):
    """Collect scoped suggestions; only narration_align may authorize the clock."""
    from portrait_input import request
    report=json.loads(path.read_bytes())
    cues=cfg["captions"]
    if (path.name!=digest(report)+".review.json" or report["aligned_audio"]!=checksum(Path(cfg["audio"]))
            or report["words"]!=checksum(Path(cfg["diagnostic_words"])) or report["caption_digest"]!=digest(cues)):
        raise ValueError("stale speech review")
    rows=report["rows"]
    if not rows:
        return []
    sample=dict(id="COPY_IF_PRESENT",nonce="COPY_NONCE",result=[
        dict(cue=r["cue"],action="listen",suggestion="",reason="替换为具体原因") for r in rows])
    task=dict(report=digest(report),rows=rows,context=cues,instruction=(
        "只提语义候选，不批准字幕。按 rows 顺序逐条返回 cue、action、suggestion、reason。"
        "action 为 listen（需复听）、retain（保留候选）或 suggest（建议纠错）。仅 suggest 填入完整建议句，"
        "其他 suggestion 必须为空串。涉及数字、专名或转写冲突须复听。不得增删数字或单位。"
        "复制请求的 nonce 和 id（没有 id 则省略），替换示例原因。示例："+json.dumps(sample,ensure_ascii=False)))
    def validate(results):
        if not isinstance(results,list) or len(results)!=len(rows):
            raise ValueError("incomplete speech review")
        for r,v in zip(rows,results):
            if (not isinstance(v,dict) or set(v)!={"cue","action","suggestion","reason"} or
                    type(v["cue"]) is not int or v["cue"]!=r["cue"] or
                    v["action"] not in ("listen","retain","suggest") or
                    not isinstance(v["reason"],str) or not 2<=len(v["reason"].strip())<=250 or
                    v["reason"].strip()=="替换为具体原因" or not isinstance(v["suggestion"],str)):
                raise ValueError("invalid speech observation")
            if v["action"]=="suggest":
                if (r["names"] or any(r["numeric"]) or not 1<=len(v["suggestion"].strip())<=80
                        or re.search(r"[\d%％元亿万]",v["suggestion"]) or v["suggestion"]==r["original"]):
                    raise ValueError("protected or unchanged suggestion")
            elif v["suggestion"] or (v["action"]=="retain" and
                    (r["names"] or any(r["numeric"]) or not r["matched"])):
                raise ValueError("unresolved cue needs listening")
        return results
    return request(dict(cfg,_portrait_host=host),"portrait_speech_audit",task,validate)


def original_samples(source,end):
    # Trimming by container duration can discard a partial resampler packet.
    # Count decoded samples; never pad an incomplete recording for review.
    count=round(end*16000/30)
    buf=subprocess.check_output(["ffmpeg","-nostdin","-v","error","-xerror","-i",str(source),
        "-map","0:a:0","-af",f"aresample=16000,atrim=end_sample={count}",
        "-ac","1","-f","f32le","-"],timeout=90)
    if len(buf)!=4*count:
        raise ValueError("incomplete original audio")
    return buf


def review(cfg,model,names):
    import numpy as np
    import faster_whisper
    from faster_whisper import WhisperModel
    root=Path(cfg["private"])/"speech-review"
    root.mkdir(mode=0o700,parents=True,exist_ok=True)
    audio=Path(cfg["audio"])
    source=Path(cfg["host"])
    words=Path(cfg["diagnostic_words"])
    # Only an uncut prefix can use the original stream without a cut map.
    if len(cfg["cuts"])!=1 or cfg["cuts"][0][0]!=0:
        raise ValueError("requires continuous source prefix")
    end=cfg["cuts"][0][1]
    if type(end)!=int or not 0<end<=1800:
        raise ValueError("invalid sample duration")
    pins={n:checksum(model/n) for n in ("model.bin","config.json","tokenizer.json","vocabulary.txt")}
    identity=dict(source=checksum(source),frames=end,model=pins,engine=faster_whisper.__version__,clock="sample16k",
                  language="zh",beam_size=8,condition_on_previous_text=False,device="cpu",compute_type="int8",
                  decoder=subprocess.check_output(["ffmpeg","-version"],text=True).splitlines()[0])
    key=digest(identity)
    cache=root/(key+".json")
    if cache.exists():
        saved=json.loads(cache.read_bytes())
        if saved["identity"]!=identity or digest(saved["words"])!=saved["digest"]:
            raise ValueError("changed speech evidence")
        alt=saved["words"]
    else:
        buf=original_samples(source,end)
        engine=WhisperModel(str(model),device="cpu",compute_type="int8",cpu_threads=6,local_files_only=True)
        segments,_=engine.transcribe(np.frombuffer(buf,"<f4").copy(),language="zh",beam_size=8,
            temperature=0,condition_on_previous_text=False,word_timestamps=True)
        alt=[[round(w.start*1000),round(w.end*1000),w.word] for s in segments for w in s.words]
        if not alt or checksum(source)!=identity["source"]:
            raise ValueError("missing recognition or source changed")
        with cache.open("x") as out:
            json.dump(dict(identity=identity,words=alt,digest=digest(alt)),out,ensure_ascii=False)
    rows=compare(cfg["captions"],json.loads(words.read_bytes()),alt,names)
    result=dict(asr_key=key,aligned_audio=checksum(audio),words=checksum(words),
                caption_digest=digest(cfg["captions"]),rows=rows,release=False)
    path=root/(digest(result)+".review.json")
    if not path.exists():
        with path.open("x") as out:
            json.dump(result,out,ensure_ascii=False,indent=2)
    elif json.loads(path.read_bytes())!=result:
        raise ValueError("changed review")
    return path


if __name__=="__main__":
    p=argparse.ArgumentParser()
    p.add_argument("config",type=Path)
    p.add_argument("model",type=Path)
    p.add_argument("--term",action="append",default=[])
    args=p.parse_args()
    print(review(json.loads(args.config.read_bytes()),args.model,args.term))
