"""Private media cache and keyframe-bounded visual repairs for portrait trials."""
import json
import os
import shutil
import subprocess as sp
import tempfile
from pathlib import Path
from template_direction import digest
from release_verified import checksum


def workers(cfg):
    cap = cfg.get("render_workers", 2)
    if type(cap) is not int or not 1 <= cap <= 8:
        raise ValueError("render_workers must be 1..8")
    cpu = len(os.sched_getaffinity(0)) if hasattr(os, "sched_getaffinity") else os.cpu_count() or 1
    try:
        memory = os.sysconf("SC_AVPHYS_PAGES") * os.sysconf("SC_PAGE_SIZE")
        limit = Path("/sys/fs/cgroup/memory.max")
        if limit.exists() and limit.read_text().strip() != "max":
            memory = min(memory, int(limit.read_text()) - int(limit.with_name("memory.current").read_text()))
        quota = Path("/sys/fs/cgroup/cpu.max")
        if quota.exists():
            q, period = quota.read_text().split()
            if q != "max":
                cpu = min(cpu, int(q)//int(period))
    except (OSError, ValueError, AttributeError):
        return 1
    return max(1, min(cap, cpu//2, memory//(1500*1024**2)))


class Prepared:
    """Cache only derived silent layers; original hashes must be checked on every call."""
    def __init__(self, cache_parent, size, shared=None):
        self.shared=shared
        self.root = cache_parent / ".portrait-layers"
        self.root.mkdir(mode=0o700, exist_ok=True)
        self.context = [size,checksum(Path(__file__).with_name("portrait_hf.py")),
                        sp.check_output(["ffmpeg","-version"]).decode().splitlines()[0]]
        self.hits = []

    def obtain(self, path, source, create):
        if self.shared:
            hits=len(self.shared.hits)
            self.shared.artifact("layer",[self.context,source],path,create)
            if len(self.shared.hits)>hits:
                self.hits.append(path.name)
            return
        key = digest([self.context,source])
        cached = self.root / key
        if cached.is_dir():
            pin = (cached/"sha").read_text()
            shutil.copyfile(cached/"clip.mp4",path)
            if checksum(path) != pin:
                raise ValueError("corrupt prepared layer")
            self.hits.append(path.name)
            return
        create()
        with tempfile.TemporaryDirectory(dir=self.root) as tmp:
            staging = Path(tmp)/"new"
            staging.mkdir()
            shutil.copyfile(path,staging/"clip.mp4")
            (staging/"sha").write_text(checksum(path))
            try:
                staging.rename(cached)
            except OSError:
                if not cached.is_dir():
                    raise


def visual_keys(direction):
    events = {e["ms"]:(e.get("anchor"),e.get("word")) for e in direction.get("av_events",[])}
    return [digest([{k:v for k,v in s.items() if k not in ("repairs","retired_assets")}, [events.get(c[0]) for c in s["cues"]]]) for s in direction["shots"]]


def packets(path, n):
    data = json.loads(sp.check_output(["ffprobe","-v","error","-select_streams","v:0",
        "-show_entries","stream=has_b_frames,codec_name,time_base:packet=pts,dts,flags",
        "-of","json",path],timeout=90))
    stream = data["streams"][0]
    rows = data["packets"]
    if (stream["codec_name"]!="h264" or stream["has_b_frames"] or len(rows)!=n
            or stream["time_base"]!="1/15360" or any(int(r["pts"])!=512*i or
            r["pts"]!=r["dts"] for i,r in enumerate(rows))):
        raise ValueError("non-contiguous or incompatible video clock")
    return [i for i,r in enumerate(rows) if "K" in r["flags"]] + [n]


def interval(before, after, boundaries):
    from portrait_hf import frame
    old, new = before["shots"], after["shots"]
    if [(s["start"],s["end"]) for s in old] != [(s["start"],s["end"]) for s in new]:
        return 0,boundaries[-1]
    changed = [s for s,a,b in zip(new,visual_keys(before),visual_keys(after)) if a!=b]
    if not changed:
        return None
    left = frame(changed[0]["start"])
    right = frame(changed[-1]["end"])
    return max(t for t in boundaries if t<=left), min(t for t in boundaries if t>=right)


def splice(previous, patch, out, a,b,n):
    from portrait_hf import ff
    packets(patch,b-a)
    with tempfile.TemporaryDirectory(dir=out.parent) as folder:
        tmp=Path(folder)
        files=[]
        for index,(src,start,frames) in enumerate(((previous,0,a),(patch,0,b-a),(previous,b,n-b))):
            if not frames:
                continue
            part=tmp/f"{index}.mp4"
            ff("-ss",f"{start/30:.9f}","-i",src,"-map","0:v:0","-frames:v",str(frames),
               "-c:v","copy",part)
            packets(part,frames)
            files.append(f"file '{part.name}'\nduration {frames/30:.9f}\n")
        listing=tmp/"parts.txt"
        listing.write_text("".join(files))
        ff("-f","concat","-safe","1","-i",listing,"-map","0:v:0","-c:v","copy",out)
    packets(out,n)


def render_picture(run,root,direction,previous,base,count,cfg,signature):
    """Only the original, verified private trial can supply an unchanged GOP."""
    target=root.parent/"picture.mp4"
    parallel=workers(cfg)
    start,stop=0,count
    if previous and base and previous.get("composition",{}).get("runtime_key")==signature:
        if checksum(base)!=cfg["_repair_pin"]:
            raise ValueError("changed repair source")
        if previous["inputs"]!=direction["inputs"]:
            raise ValueError("changed source clock")
        try:
            boundaries=packets(base,count)
        except ValueError:
            boundaries=[0,count]
        span=interval(previous,direction,boundaries)
        if span is None:
            return base,dict(start=0,end=0,workers=0,reused=count)
        start,stop=span
    partial=(start,stop)!=(0,count)
    output=root.parent/"patch.mp4" if partial else target
    options=["--start",f"{start/30:.9f}","--end",f"{stop/30:.9f}"] if partial else []
    if parallel==1:
        options.append("--low-memory-mode")
    run("render","--output",str(output),"--fps","30","--workers",str(parallel),
        "--no-best-effort","--quality","standard",*options)
    if partial:
        if checksum(base)!=cfg["_repair_pin"]:
            raise ValueError("changed source during render")
        splice(base,output,target,start,stop,count)
        output.unlink()
    return target,dict(start=start,end=stop,workers=parallel,reused=count-stop+start)
