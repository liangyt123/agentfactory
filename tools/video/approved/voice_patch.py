"""Private, source-bound Mandarin pickup. No remote inference."""
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess as sp
import sys
import wave
import numpy as np


def digest(path):
    with path.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def assets():
    root = Path(os.environ["AF_ZIPVOICE"])
    folder = root / "sherpa-onnx-zipvoice-distill-int8-zh-en-emilia"
    paths = [folder / n for n in ("tokens.txt", "encoder.int8.onnx", "decoder.int8.onnx", "lexicon.txt")]
    paths.append(root / "vocos_24khz.onnx")
    expected = [
        "ce98c1afc5f7a20c2484dffdd68a1fff0a4a2cc707328833750c4476c37cdbda",
        "f2de9a761a85e5ddd125dee6e05bad1c7ee92c11b83b4d775dab216a6aa41379",
        "3cc2e08a96610d7ea1b227398e97cdbbe0414499741d3aec0b8113db2a2ab251",
        "c94b049d970e971acdc2a7e5e7b23ca594222a9d640e417c711f2ad1e7bb7d46",
        "bcb3b970e384161c4d634f0bb9e999ff1c471b34c9bc0b1049a5014065ed3cc0",
    ]
    if list(map(digest, paths)) != expected:
        raise ValueError("unverified local voice model")
    return dict(zip(("tokens", "encoder", "decoder", "lexicon", "vocoder"), map(str, paths)))


def synthesize(reference, reference_text, text, files):
    import sherpa_onnx as s
    from scipy.signal import resample_poly
    z = s.OfflineTtsZipvoiceModelConfig(**files)
    conf = s.OfflineTtsConfig(model=s.OfflineTtsModelConfig(zipvoice=z, num_threads=3, provider="cpu"))
    if not conf.validate():
        raise ValueError("invalid ZipVoice configuration")
    gen = s.GenerationConfig()
    gen.reference_audio = resample_poly(reference, 1, 2)
    gen.reference_sample_rate = 24000
    gen.reference_text = reference_text
    gen.num_steps = 4
    result = s.OfflineTts(conf).generate(text, gen)
    if result.sample_rate != 24000 or not len(result.samples):
        raise ValueError("invalid synthesized speech")
    return np.asarray(result.samples, dtype="<f4")


def pcm(path):
    return np.frombuffer(sp.check_output(["ffmpeg","-v","error","-i",str(path),"-map","0:a:0",
        "-ar","48000","-ac","1","-f","f32le","-"]), "<f4")


def save(path, audio):
    if not np.isfinite(audio).all() or np.max(abs(audio)) >= 1:
        raise ValueError("unsafe preview")
    with wave.open(str(path), "wb") as w:
        w.setparams((1, 2, 48000, 0, "NONE", ""))
        w.writeframes(np.rint(audio*32767).astype("<i2").tobytes())


def check_text(expected, actual, lexicon):
    from opencc import OpenCC
    conv = OpenCC("t2s")
    def phones(text):
        text = re.sub(r"[，。！？、,.!?\s]", "", conv.convert(text))
        if not text or any(c not in lexicon and c not in "0123456789%" for c in text):
            raise ValueError("unsupported pickup transcript")
        return [lexicon.get(c, c) for c in text]
    if phones(expected) != phones(actual):
        raise ValueError("pickup pronunciation or numeric mismatch: " + actual)


def blend(x, a, b, y):
    if not 0 <= a < b <= len(x) or not 24000 <= b-a <= 480000 or len(y) != b-a:
        raise ValueError("pickup outside source clock")
    old = x[a:b]
    for v in (old, y):
        if not np.isfinite(v).all() or np.mean(v*v) < 1e-5:
            raise ValueError("invalid pickup")
        if max(np.mean(z*z) for z in (v[:480],v[-480:])) > .012**2:
            raise ValueError("pickup touches active speech")
    y = y * np.sqrt(np.mean(old**2)/np.mean(y**2))
    t = np.linspace(0, np.pi/2, 480)
    for part, orig in ((y,old),(y[::-1],old[::-1])):
        part[:480] = part[:480]*np.sin(t)**2 + orig[:480]*np.cos(t)**2
    if np.max(abs(y)) >= .94:
        raise ValueError("pickup clipping")
    return y


def validate(plan, source, size):
    if plan["source"] != source or plan.get("authorized") is not True:
        raise ValueError("missing source-specific voice authorization")
    a,b = plan["target_ms"]
    l,r = plan["reference_ms"]
    if not all(type(i) is int for i in [a,b,l,r,plan["crop_ms"]]):
        raise ValueError("invalid clock")
    if not (0 <= l < r <= size and 2500 <= r-l <= 12000 and
            0 <= a < b <= size and 500 <= b-a <= 10000 and (r<=a or b<=l)
            and plan["crop_ms"] >= 0):
        raise ValueError("invalid source spans")
    if not all(0 < len(plan[k].strip()) <= 120 for k in ("reference_text","spoken","expected","context")):
        raise ValueError("invalid pickup text")
    if plan["context"].count(plan["spoken"]) != 1:
        raise ValueError("ambiguous phrase")


def discover_cases(db_path, source):
    """Offer prior reviews of this recording only. Never infer consent from sentiment."""
    import sqlite3
    from contextlib import closing
    with closing(sqlite3.connect(Path(db_path).resolve().as_uri()+"?mode=ro", uri=True)) as db:
        db.execute("PRAGMA trusted_schema=OFF")
        rows = db.execute(
            "SELECT review_json,feedback,lesson FROM speech_cases WHERE source_sha=? "
            "ORDER BY start_ms,clip_sha", (source,))
        return [dict(review=hashlib.sha256(raw.encode()).hexdigest(),
                     target_ms=json.loads(raw)["target_ms"], feedback=feedback, lesson=lesson)
                for raw,feedback,lesson in rows]


def find_take(db_path, source, plan_pin, approval):
    """Only reuse the exact audition chosen by the operator. Feedback is not authorization."""
    import sqlite3
    from contextlib import closing
    if not approval:
        raise ValueError("review digest required for reuse")
    with closing(sqlite3.connect(Path(db_path).resolve().as_uri()+"?mode=ro", uri=True)) as db:
        db.execute("PRAGMA trusted_schema=OFF")
        rows = db.execute(
            "SELECT clip_sha,start_ms,end_ms,review_json,plan_json,comparison_wav,pickup_f32 "
            "FROM speech_cases WHERE source_sha=? AND length(pickup_f32)<=1920000 "
            "AND length(comparison_wav)<=2000000", (source,))
        for clip, start, end, review, plan, comparison, pickup in rows:
            if hashlib.sha256(review.encode()).hexdigest() != approval:
                continue
            record = json.loads(review)
            if (record["plan"] != plan_pin or hashlib.sha256(plan.encode()).hexdigest()!=plan_pin
                    or record["source"] != source or record["target_ms"] != [start,end]
                    or record["clip"] != clip or hashlib.sha256(pickup).hexdigest()!=clip
                    or record["comparison"] != hashlib.sha256(comparison).hexdigest()
                    or record["accepted_review"] is not None):
                raise ValueError("corrupt speech case")
            return record, np.frombuffer(pickup, "<f4")
    raise ValueError("no matching reviewed pickup")


def auto_batch(video,root,model,plan,src,pin,x,folder):
    from scipy.signal import resample_poly
    items = plan["items"]
    if not items or os.getenv("AF_VOICE_ACCEPT"):
        raise ValueError("ambiguous voice application")
    last = 0
    for p in items:
        validate(p,src,len(x)//48)
        a,b = p["target_ms"]
        if a<last or p["expected"]!=p["spoken"]:
            raise ValueError("overlap or unbound script")
        last = b
    files = assets()
    lex = {k:tuple(v) for k,*v in (s.split() for s in Path(files["lexicon"]).read_text().splitlines() if s.strip())}
    from faster_whisper import WhisperModel
    engine = WhisperModel(str(model),device="cpu",compute_type="int8",cpu_threads=3,local_files_only=True)
    records,clips = [],[]
    for i,p in enumerate(items):
        a,b = [n*48 for n in p["target_ms"]]
        l,r = [n*48 for n in p["reference_ms"]]
        if p.get("context_sha256"):
            take = folder/f"{i}.raw"
            if take.stat().st_size>5760000 or digest(take)!=p["context_sha256"]:
                raise ValueError("unbound take")
            raw = np.fromfile(take,"<f4")
        else:
            raw = synthesize(x[l:r],p["reference_text"],p["context"],files)
        start = p["crop_ms"]*24
        y = blend(x,a,b,resample_poly(raw[start:start+(b-a)//2],2,1))
        words = engine.transcribe(resample_poly(resample_poly(y,1,2),2,3),language="zh",
                                  beam_size=3,word_timestamps=True)[0]
        heard = "".join(w.word for seg in words for w in seg.words)
        check_text(p["expected"],heard,lex)
        records.append(dict(target_ms=p["target_ms"],expected=p["expected"],heard=heard))
        clips.append(y)
    del engine
    z = x.copy()
    for rec,y in zip(records,clips):
        a,b = rec["target_ms"]
        z[a*48:b*48] = y
    np.concatenate(clips).astype("<f4").tofile(root/"pickup.f32")
    report = dict(source=src,plan=pin,clip=digest(root/"pickup.f32"),auto_applied=True,
                  accepted_review=None,items=records,target_ms=records[0]["target_ms"],engine="ZipVoice-distill-int8")
    (root/"voice-review.json").write_text(json.dumps(report,ensure_ascii=False))
    install(video,root,src,z)


def run(video, root, model):
    from scipy.signal import resample_poly
    src = digest(video)
    if os.getenv("AF_VOICE_CASES"):
        matches = discover_cases(os.environ["AF_VOICE_CASES"], src)
        (root/"voice-matches.json").write_text(json.dumps(matches, ensure_ascii=False))
        if not os.getenv("AF_VOICE_PLAN"):
            return
    path = Path(os.environ["AF_VOICE_PLAN"])
    raw = path.read_bytes()
    pin = hashlib.sha256(raw).hexdigest()
    if pin != os.environ["AF_VOICE_PIN"]:
        raise ValueError("changed voice plan")
    plan = json.loads(raw)
    if video.name != "normalized.mp4" or video.parent.resolve()!=root.resolve() or video.is_symlink():
        raise ValueError("use a private staging copy")
    x = pcm(video)
    if plan.get("auto_apply") is True:
        return auto_batch(video,root,model,plan,src,pin,x,path.parent)
    validate(plan, src, len(x)//48)
    files = assets()
    a,b = [n*48 for n in plan["target_ms"]]
    l,r = [n*48 for n in plan["reference_ms"]]
    approval = os.getenv("AF_VOICE_ACCEPT")
    cases = os.getenv("AF_VOICE_CASES")
    if approval and cases:
        record, y = find_take(cases, src, pin, approval)
    elif approval:
        folder = Path(os.environ["AF_VOICE_REVIEW"])
        data = (folder/"voice-review.json").read_bytes()
        record = json.loads(data)
        if (hashlib.sha256(data).hexdigest()!=approval or record["plan"]!=pin or
                record["source"]!=src or record["clip"]!=digest(folder/"pickup.f32") or
                record["comparison"]!=digest(folder/"compare.wav") or record["accepted_review"] is not None):
            raise ValueError("unbound reviewed pickup")
        y = np.fromfile(folder/"pickup.f32","<f4")
    if approval:
        if len(y)!=b-a or not np.isfinite(y).all() or np.max(abs(y)) >= .94:
            raise ValueError("invalid reviewed pickup")
    else:
        if plan.get("reference_frames"):
            left,right = plan["reference_frames"]
            if [round(n*1000/30) for n in (left,right)] != plan["reference_ms"]:
                raise ValueError("reference mismatch")
            l,r = left*1600,right*1600
        if plan.get("context_sha256"):
            # Reuse an auditioned model take. A new crop is always rechecked.
            take = Path(os.environ["AF_VOICE_TAKE"])
            if digest(take) != plan["context_sha256"] or take.stat().st_size > 24000*4*60:
                raise ValueError("unbound generated take")
            generated = np.fromfile(take,"<f4")
        else:
            generated = synthesize(x[l:r],plan["reference_text"],plan["context"],files)
        generated.tofile(root/"generated.f32")
        save(root/"generated-context.wav",resample_poly(generated,2,1))
        start = plan["crop_ms"]*24
        y = blend(x,a,b,resample_poly(generated[start:start+(b-a)//2],2,1))
    from faster_whisper import WhisperModel
    engine = WhisperModel(str(model),device="cpu",compute_type="int8",cpu_threads=4,local_files_only=True)
    # Return to the model's 24 kHz bandwidth before ASR on the fitted take.
    base = resample_poly(y, 1, 2)
    words = engine.transcribe(resample_poly(base, 2, 3), language="zh",
                              beam_size=3, word_timestamps=True)[0]
    heard = "".join(w.word for seg in words for w in seg.words)
    lex = {}
    for line in Path(files["lexicon"]).read_text().splitlines():
        if line.strip():
            key,*phones = line.split()
            lex[key] = tuple(phones)
    check_text(plan["expected"],heard,lex)
    y.astype("<f4").tofile(root/"pickup.f32")
    z = x.copy()
    z[a:b] = y
    lo,hi = max(0,a-96000),min(len(x),b+96000)
    save(root/"compare.wav",np.r_[x[lo:hi],np.zeros(33600),z[lo:hi]])
    if approval and digest(root/"compare.wav") != record["comparison"]:
        raise ValueError("reviewed comparison changed")
    report = dict(source=src,plan=pin,clip=digest(root/"pickup.f32"),heard=heard,
                  expected=plan["expected"],target_ms=plan["target_ms"],engine="ZipVoice-distill-int8",
                  reused_case=bool(approval and cases), accepted_review=approval,comparison=digest(root/"compare.wav"))
    (root/"voice-review.json").write_text(json.dumps(report,ensure_ascii=False))
    if not approval:
        raise ValueError("listen to compare.wav and approve the review digest before proceeding")
    install(video,root,src,z)


def install(video,root,src,z):
    patched = root/"voice-normalized.mp4"
    sp.run(["ffmpeg","-v","error","-n","-i",str(video),"-f","f32le","-ar","48000","-ac","1","-i","-",
            "-map","0:v:0","-map","1:a:0","-c:v","copy","-c:a","alac",str(patched)],input=z.astype("<f4").tobytes(),check=True)
    test = pcm(patched)
    if len(test)!=len(z) or np.max(abs(test-z))>2e-6 or digest(video)!=src:
        raise ValueError("repaired voice clock or samples changed")
    os.replace(patched,video)


if __name__ == "__main__":
    run(*map(Path,sys.argv[1:]))
