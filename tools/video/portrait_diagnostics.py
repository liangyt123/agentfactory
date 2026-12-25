"""Private source-clock diagnostics. No candidate, approval or export capability."""
import hashlib
import os
import json
import re
import subprocess
import tempfile
from collections import Counter, defaultdict
from pathlib import Path
from statistics import median

from release_verified import checksum


def run(*args):
    return subprocess.check_output(args, stderr=subprocess.PIPE, timeout=180).decode().strip()


def environment():
    commands = {
        "ffmpeg": ["ffmpeg", "-version"], "ffprobe": ["ffprobe", "-version"],
        "node": ["node", "--version"], "hyperframes": ["hyperframes", "--version"],
        "browser": ["hyperframes","browser","path"], "subset": ["pyftsubset","--help"],
        "canvas": ["node", "-e",
                   "console.log(require('module').createRequire(process.argv[1])('@napi-rs/canvas').createCanvas(1,1).width)",
                   str(Path(__file__).resolve().with_name("animation")/"package.json")],
        "font": ["fc-match", "-f", "%{family}", "Noto Sans CJK SC"],
    }
    result = {}
    for name, command in commands.items():
        try:
            result[name] = run(*command).splitlines()[0]
        except (OSError, subprocess.SubprocessError, IndexError):
            result[name] = None
    from portrait_hf import portrait_font
    try:
        result["bold"] = str(portrait_font())
    except (OSError, subprocess.SubprocessError, RuntimeError):
        result["bold"] = None
    result["missing"] = [k for k,v in result.items() if not v]
    if result["hyperframes"] and result["hyperframes"] != "0.10.30":
        result["missing"].append("hyperframes")
    return result


def review_flags(captions, words):
    flags = []
    for i,(a,b,text) in enumerate(captions):
        low = [w[:2] for w in words if a <= w[0] < b and w[3] < .6]
        numbers = re.findall(r"\d+(?:\.\d+)?%?", text)
        if low or numbers:
            flags.append(dict(cue=i,start=a,end=b,low_confidence=low,numbers=numbers))
    return flags


def motion_gaps(requests):
    """Keep query evidence distinct from a human rejection and a motion failure."""
    by_span=defaultdict(list)
    for r in requests:
        if r.get("action") in ("motion_unavailable","motion_next","motion_rejected"):
            by_span[r["start"],r["end"]].append(r)
    rows=[]
    for r in requests:
        if r.get("action")!="source_motion" or not {"start","end","tags"}<=r.keys():
            continue
        attempts=[]
        for q in by_span[r["start"],r["end"]]:
            reasons=Counter()
            if q.get("action")=="motion_rejected":
                reasons["host_rejected"]+=1
            elif q.get("ticket"):
                reasons["awaiting_host"]+=1
            for event in q.get("log",[]):
                name=event[0]
                if name in ("search","categorymembers","Pexels","Pixabay"):
                    reason=("provider_unconfigured" if event[-1]=="key_unavailable" else
                            "search_failed" if type(event[-1])!=int else
                            "empty" if not event[-1] else "metadata_returned")
                elif name=="not_cleared":
                    reason="clearance_"+(event[2] if len(event)>2 else "unknown")
                elif name in ("download_failed","motion_probe_failed","clip_encode_failed",
                              "no_moving_window","excluded_source"):
                    reason=name
                else:
                    reason="unknown"
                reasons[reason]+=1
            attempts.append(dict(tag=q["tag"],events=dict(reasons)))
        rows.append(dict(start=r["start"],end=r["end"],tags=r["tags"],attempts=attempts))
    return rows


def measured_layouts(cfg):
    """Derive candidate timing rules from bound observations, never overwrite a profile."""
    from portrait_recut import template
    _, examples = template(cfg)
    rows = sorted((r["start"],r["end"],k) for k,spans in examples.items() for r in spans)
    lengths = defaultdict(list)
    transitions = Counter()
    for i,(a,b,key) in enumerate(rows):
        lengths[key].append(b-a)
        if i and rows[i-1][1] == a:
            transitions[rows[i-1][2],key] += 1
    total = sum(b-a for a,b,_ in rows)
    return dict(status="candidate",included_ms=total,
                layouts={k:dict(median_ms=median(v),pct=round(100*sum(v)/total,3))
                         for k,v in lengths.items()},
                transitions=[dict(source=a,target=b,count=n) for (a,b),n in transitions.items()])


def source_clock(cfg, root, env):
    host, audio = Path(cfg["host"]), Path(cfg["audio"])
    cuts = cfg["cuts"]
    frames = sum(b-a for a,b in cuts)
    if not 0 < frames <= 1800 or len(cuts)>100:
        raise ValueError("source diagnostics limited to 1800 frames and 100 cuts")
    identity = dict(host=checksum(host),audio=checksum(audio),cuts=cuts,
                    encoder=env["ffmpeg"],format="source-clock-v1")
    key = hashlib.sha256(json.dumps(identity,sort_keys=True).encode()).hexdigest()
    cache = root/key
    cache.mkdir(mode=0o700,parents=True,exist_ok=True)
    movie, receipt = cache/"source-clock.mp4", cache/"receipt.json"
    if receipt.exists():
        prior = json.loads(receipt.read_bytes())
        expected = dict(identity=identity,sha256=checksum(movie),frames=frames,
                        path=str(movie.resolve()),kind="source_only",release=False)
        if receipt.is_symlink() or movie.is_symlink() or prior != expected:
            raise ValueError("changed source diagnostic")
        return dict(expected,reused=True)
    select = "+".join(f"between(n,{a},{b-1})" for a,b in cuts)
    with tempfile.TemporaryDirectory(dir=cache) as work:
        temp = Path(work)/"clock.mp4"
        run("ffmpeg","-v","error","-xerror","-i",str(host),"-i",str(audio),
            "-map","0:v:0","-map","1:a:0","-vf",
            f"fps=30,select='{select}',setpts=N/(30*TB),scale=-2:720",
            "-t",str(frames/30),"-c:v","libx264","-preset","veryfast","-threads","4",
            "-pix_fmt","yuv420p","-c:a","aac","-movflags","+faststart",str(temp))
        streams = json.loads(run("ffprobe","-v","error","-count_frames","-show_entries",
            "stream=codec_type,nb_read_frames,duration","-of","json",str(temp)))["streams"]
        if ([s["codec_type"] for s in streams] != ["video","audio"]
                or int(streams[0]["nb_read_frames"]) != frames
                or any(abs(float(s["duration"])-frames/30)>.04 for s in streams)):
            raise ValueError("source clock mismatch")
        run("ffmpeg","-v","error","-xerror","-i",str(temp),"-f","null","-")
        if checksum(host)!=identity["host"] or checksum(audio)!=identity["audio"]:
            raise ValueError("source changed during diagnostic")
        data = dict(identity=identity,sha256=checksum(temp),frames=frames,
                    path=str(movie.resolve()),kind="source_only",release=False)
        if os.name=="nt":
            temp.rename(movie)
        else:
            movie.hardlink_to(temp)
        receipt.write_text(json.dumps(data))
        return dict(data,reused=False)


def record(cfg,result):
    root = Path(cfg["private"])/"diagnostics"
    root.mkdir(mode=0o700,parents=True,exist_ok=True)
    env = environment()
    words = []
    word_error = None
    if cfg.get("diagnostic_words"):
        try:
            raw = json.loads(Path(cfg["diagnostic_words"]).read_bytes())
            if not isinstance(raw,list) or not all(
                isinstance(w,list) and len(w)==4 and type(w[0]) is type(w[1]) is int
                and 0 <= w[0] <= w[1] and isinstance(w[2],str)
                and type(w[3]) in (int,float) and 0 <= w[3] <= 1 for w in raw):
                raise ValueError("invalid diagnostic word clock")
            words = raw
        except (OSError, ValueError, TypeError) as exc:
            word_error = str(exc)
    report = dict(environment=env,reference=cfg["reference_sha256"],timing=measured_layouts(cfg),
                  motion_gaps=motion_gaps(result["requests"]),
                  requests_by_action=dict(Counter(r.get("action","other") for r in result["requests"])),
                  caption_digest=hashlib.sha256(json.dumps(cfg["captions"]).encode()).hexdigest(),
                  profile=checksum(Path(cfg["profile"])),review_flags=review_flags(cfg["captions"],words),
                  word_clock="unverified" if words else "missing")
    if word_error:
        report.update(word_clock="invalid",word_error=word_error)
    try:
        report["source"] = source_clock(cfg,root,env)
    except (ValueError, OSError, subprocess.SubprocessError) as exc:
        report["source_error"] = str(exc)
    result["diagnostics"] = report
    with tempfile.NamedTemporaryFile(mode="w",dir=root,suffix=".json",delete=False) as out:
        report["report"] = out.name
        json.dump(result,out,ensure_ascii=False,indent=2)


if __name__ == "__main__":
    import argparse
    parser = argparse.ArgumentParser(description="Inspect private portrait diagnostics")
    parser.add_argument("report",nargs="?",type=Path)
    args = parser.parse_args()
    if not args.report:
        env = environment()
        print(json.dumps(env,ensure_ascii=False,indent=2))
        raise SystemExit(bool(env["missing"]))
    result = json.loads(args.report.read_bytes())
    report = result["diagnostics"]
    source = report.get("source")
    if source and checksum(Path(source["path"])) != source["sha256"]:
        raise ValueError("changed source diagnostic")
    print(json.dumps(dict(status=result["status"],release=False,
                          missing=report["environment"]["missing"],
                          actions=report["requests_by_action"],
                          word_clock=report["word_clock"],
                          review_cues=len(report["review_flags"]),
                          source_only=source["path"] if source else report.get("source_error")),
                     ensure_ascii=False,indent=2))
