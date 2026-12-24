"""Native portrait rendering. Only host frames, reviewed footage and drawn graphics."""
import json
import os
import select
import subprocess as sp
import tempfile
from contextlib import contextmanager, ExitStack
from functools import lru_cache
from pathlib import Path

from PIL import Image, ImageDraw, ImageFont
from audience import media
from portrait_recut import plan, template, FOOTAGE, AssetGap
from release_verified import checksum
from trial_review import run_trial


@lru_cache(96)
def font(size):
    return ImageFont.truetype("/usr/share/fonts/opentype/noto/NotoSansCJK-Bold.ttc",size,index=2)


def label(im, y, text, size, color="white", stroke=0, fraction=.92):
    draw = ImageDraw.Draw(im)
    while size >= im.width*.029:
        face = font(size)
        if draw.textlength(text,font=face) <= im.width*fraction:
            draw.text((im.width//2,y),text,fill=color,font=face,anchor="mm",
                      stroke_width=stroke,stroke_fill="#19131a")
            return
        size -= 1
    raise ValueError("split long caption before rendering: "+text)


def fit(w,h):
    return f"scale={w}:{h}:force_original_aspect_ratio=increase,crop={w}:{h},setsar=1"


@contextmanager
def frames(path, w, h, count, selector="",seek_seconds=0):
    # Decode to a bounded, seekable temporary clip. No producer waiting on a full pipe.
    with tempfile.TemporaryDirectory() as tmp:
        target = Path(tmp)/"frames.mkv"
        cmd = ["ffmpeg","-nostdin","-v","error","-xerror","-threads","2","-ss",str(seek_seconds),"-i",str(path),
               "-an","-vf","fps=30,"+selector+fit(w,h),"-frames:v",str(count),
               "-fps_mode","passthrough","-c:v","mjpeg","-q:v","2","-threads","2",str(target)]
        sp.run(cmd,check=True,timeout=max(60,count//3))
        with sp.Popen(["ffmpeg","-nostdin","-v","error","-threads","2","-i",str(target),
                       "-pix_fmt","rgb24","-f","rawvideo","-"],stdout=sp.PIPE) as proc:
            def read():
                data = bytearray()
                while len(data) < w*h*3:
                    if not select.select([proc.stdout],[],[],60)[0]:
                        raise TimeoutError("frame decoder stalled")
                    block = os.read(proc.stdout.fileno(), w*h*3-len(data))
                    if not block:
                        break
                    data.extend(block)
                if len(data) != w*h*3:
                    raise ValueError(f"short frame in {path}: {len(data)} of {w*h*3}")
                return Image.frombytes("RGB",(w,h),data)
            try:
                yield read
            finally:
                proc.stdout.close()
                if proc.poll() is None:
                    proc.kill()
                proc.wait(timeout=10)


def compose(face, shot, ms, clip):
    w,h = face.size
    layout = shot["layout"]
    if layout == "host":
        return face.copy(), .68
    if shot.get("component"):
        im = Image.new("RGB",face.size,"#312441")
        graphic = clip()
        # Keep the diagram, exclude the horizontal renderer's draft header.
        im.paste(graphic.crop((0,int(w*.094),w,int(w*.55))),(0,int(h*.095)))
        im.paste(face.crop((0,h//5,w,h//5+int(h*.55))),(0,int(h*.45)))
        return im,.402
    if layout in FOOTAGE:
        picture = clip()
        if layout == "split":
            im = Image.new("RGB",face.size,"#261d36")
            im.paste(picture)
            im.paste(face.crop((0,h//4,w,h*3//4)),(0,h//2))
            y = .47
        else:
            im,y = picture,.66
            if layout == "circle":
                side = w*3//10
                mask = Image.new("L",(side,side))
                ImageDraw.Draw(mask).ellipse((0,0,side-1,side-1),fill=255)
                inset = face.crop((w//10,h//4,9*w//10,h//4+4*w//5)).resize(mask.size)
                im.paste(inset,(w-side-w//20,h//14),mask)
        item = shot["asset"]
        credit = item.get("credit")
        if not credit and item.get("author") and item.get("license"):
            credit = item["author"]+" · "+item["license"]+" · 裁切"
        if credit:
            label(im,int(h*.96),credit,int(w*.035),stroke=2)
        return im,y
    dark = layout == "dark"
    bg,ink = ("#111929","#ffce61") if dark else ("#fbefd8","#49247b")
    im = Image.new("RGB",face.size,bg)
    draw = ImageDraw.Draw(im)
    draw.line((w*.08,h*.08,w*.92,h*.08),fill=ink,width=2)
    for i,(start,end,text) in enumerate(shot["cues"]):
        if ms < start:
            continue
        y = int(h*(.16+i*.128+.04*max(0,1-(ms-start)/260)**3))
        active = ms < end
        draw.rounded_rectangle((w*.055,y-h*.05,w*.945,y+h*.05),radius=w//40,
                               outline=ink,width=3,fill=ink if active else bg)
        label(im,y,text.rstrip("，,。；;") or text,int(w*.08),bg if active else ink,fraction=.82)
        progress = min(1,(ms-start)/(end-start))
        draw.line((w*.08,y+h*.057,w*(.08+.84*progress),y+h*.057),fill=ink,width=4)
    if layout == "diagram_host":
        im.paste(face.crop((0,h//4,w,3*h//4)),(0,h//2))
    else:
        size = int(h*.405)
        im.paste(face.crop(((w-size)//2,h//4,(w-size)//2+size,h//4+size)),
                 ((w-size)//2,int(h*.55)))
    return im,None


def render(cfg,work,previous=None,findings=()):
    if checksum(Path(cfg["reference"])) != cfg["reference_sha256"]:
        raise ValueError("changed reference")
    profile,_ = template(cfg)
    w,h = profile["canvas"]
    if cfg.get("motion_source") or cfg.get("motion_windows"):
        raise ValueError("use original assets, not a previous render")
    cuts = cfg["cuts"]
    last = 0
    for a,b in cuts:
        if not (type(a)==type(b)==int and last<=a<b):
            raise ValueError("invalid source selection")
        last = b
    count = sum(b-a for a,b in cuts)
    end = round(count*1000/30)
    inputs = dict(host=checksum(Path(cfg["host"])),audio=checksum(Path(cfg["audio"])),cuts=cuts)
    if previous and previous["inputs"] != inputs:
        raise ValueError("repair cannot change inputs")
    direction = plan(cfg,end,previous["shots"] if previous else None,findings)
    if not direction["coverage"]["ok"]:
        raise AssetGap([dict(start=s["start"],end=s["end"],intent=s["intent"],
                             cues=[c[2] for c in s["cues"]])
                        for s in direction["shots"] if not s.get("asset") and not s.get("component")],
                       direction["coverage"])
    direction.update(inputs=inputs,revision=previous["revision"]+1 if previous else 0)
    seek = max(0,cuts[0][0]//30-1)
    selector = "select='"+"+".join(f"between(n,{a-30*seek},{b-1-30*seek})" for a,b in cuts)+"',setpts=N/(30*TB),"
    if Path(cfg["audio"]).suffix.lower() in (".mp4",".mov",".mkv",".webm"):
        raise ValueError("provide the aligned audio master, not a movie")
    work = Path(work)
    work.mkdir(parents=True,exist_ok=True)
    root = Path(tempfile.mkdtemp(dir=work,prefix="render-"))
    movie = root/"candidate.mp4"
    with tempfile.TemporaryDirectory(dir=root) as tmp, ExitStack() as stack:
        host = stack.enter_context(frames(cfg["host"],w,h,count,selector,seek))
        tmpfile = Path(tmp)/"encode.mp4"
        cmd = ["ffmpeg","-nostdin","-v","error","-f","rawvideo","-pix_fmt","rgb24",
               "-s",f"{w}x{h}","-r","30","-i","-","-i",cfg["audio"],"-map","0:v","-map","1:a",
               "-c:a","aac","-b:a","192k","-pix_fmt","yuv420p","-c:v","libx264","-threads","4",
               "-preset","veryfast","-crf","17","-movflags","+faststart",str(tmpfile)]
        proc = sp.Popen(cmd,stdin=sp.PIPE)
        try:
            for s in direction["shots"]:
                a,b = (round(s[k]*.03) for k in ("start","end"))
                with ExitStack() as source:
                    clip = None
                    if s["layout"] in FOOTAGE:
                        asset = s["asset"]
                        if checksum(Path(asset["path"])) != asset["sha256"]:
                            raise ValueError("changed footage")
                        if asset.get("license")=="CC BY 4.0" and not (asset.get("credit") or asset.get("author")):
                            raise ValueError("attribution required in catalog")
                        height = 2*round(h*.22) if s["layout"]=="split" else h
                        clip = source.enter_context(frames(asset["path"],w,height,b-a))
                    elif s.get("component"):
                        folder = source.enter_context(tempfile.TemporaryDirectory())
                        js = Path(__file__).parent/"animation"/"portrait.cjs"
                        sp.run(["node",str(js),s["component"],str(b-a),str(w),folder],
                               timeout=max(60,(b-a)//3),check=True)
                        indices = iter(range(b-a))
                        def clip():
                            with Image.open(Path(folder)/f"{next(indices)}.png") as image:
                                return image.convert("RGB")
                    for n in range(a,b):
                        ms = round(n*1000/30)
                        im,y = compose(host(),s,ms,clip)
                        if y:
                            for start,stop,text in s["cues"]:
                                if start<=ms<stop:
                                    label(im,int(h*y),text,int(w*.058),stroke=3)
                                    break
                        block = memoryview(im.tobytes())
                        while block:
                            if not select.select([], [proc.stdin], [], 60)[1]:
                                raise TimeoutError("encoder stalled")
                            block = block[os.write(proc.stdin.fileno(),block[:4096]):]
            proc.stdin.close()
            if proc.wait(timeout=60):
                raise RuntimeError("encode failed")
        finally:
            if proc.poll() is None:
                proc.kill()
                proc.wait(timeout=10)
            proc.stdin.close()
        verified = media(tmpfile)
        if abs(verified["ms"]-end)>1:
            raise ValueError("frame clock mismatch")
        scope = dict(shots=[[s["start"],s["end"]] for s in direction["shots"]],
                     captions=cfg["captions"],sha256=verified["sha"],portrait=direction)
        movie.with_suffix(".scope.json").write_text(json.dumps(scope,ensure_ascii=False))
        tmpfile.replace(movie)
    return movie


def repair(root,cfg,screen):
    """Reuse the existing trial loop. Resume the same correction once per ticket."""
    from final_pull import private_write
    from template_direction import digest
    data = json.loads((root/"scope.json").read_bytes())
    prior = data.get("portrait")
    if not prior:
        raise ValueError("legacy portrait blocked: rebuild from aligned source and original audio")
    if data["captions"] != cfg["captions"]:
        raise ValueError("changed captions")
    key = digest([screen["request"],screen["findings"]])
    receipt = root/("repair-"+key+".json")
    if receipt.exists():
        saved = json.loads(receipt.read_bytes())
        path = Path(saved["movie"]).resolve(strict=True)
        if not path.is_relative_to(Path(cfg["private"]).resolve()) or checksum(path)!=saved["sha"]:
            raise ValueError("stale repair")
        return path
    if prior.get("revision",0) >= cfg.get("retries",2):
        raise ValueError("portrait repair budget exhausted")
    lock = receipt.with_suffix(".lock")
    lock.touch(exist_ok=False)
    try:
        path = render(cfg,cfg["private"],prior,screen["findings"])
        pin = checksum(path)
        if pin == data["sha256"]:
            raise ValueError("unchanged portrait repair")
        private_write(receipt,dict(movie=str(path.resolve()),sha=pin))
        return path
    finally:
        lock.unlink()


def submit_screen(cfg, candidate, answer):
    """Trusted function-call entry. Submit once, then resume the existing trial."""
    from precheck import Precheck
    path = Path(candidate).resolve(strict=True)
    if path.name != "review.mp4":
        raise ValueError("invalid candidate")
    checker = Precheck(path.parent,cfg)
    task = checker.call("video_precheck_next",{})
    if task["status"] != "precheck":
        raise ValueError("screen already submitted; resume existing trial")
    checker.call("video_precheck_submit",answer)
    return produce(cfg,path)


def produce(cfg, resume=None):
    cfg = dict(cfg,direct_precheck=True)
    try:
        movie = Path(resume) if resume else render(cfg,cfg["private"])
        return run_trial(movie,cfg,resume=bool(resume))
    except AssetGap as gap:
        return dict(status="needs_revision",requires_assets=True,
                    requests=gap.requests,coverage=gap.coverage)


if __name__=="__main__":
    import argparse
    parser = argparse.ArgumentParser()
    parser.add_argument("config",type=Path)
    parser.add_argument("--resume",type=Path)
    args = parser.parse_args()
    result = produce(json.loads(args.config.read_text()),args.resume)
    print(json.dumps(result,ensure_ascii=False))
    raise SystemExit(0 if result["status"]=="reviewed_trial" else 2)
