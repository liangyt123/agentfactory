"""Offline, non-releasable shot and caption proof on the production frame clock."""
from functools import lru_cache
from pathlib import Path
import subprocess as sp

from PIL import Image, ImageDraw, ImageFont, ImageOps
from portrait_hf import audit_frames, frame, portrait_font, spans
from release_verified import checksum


def compose(cfg, direction, size, selector, seek, count, audio, output):
    if not direction.get("draft") or direction.get("release") is not False:
        raise ValueError("local storyboard requires a private draft")
    w,h=size
    if (w,h)!=(720,1280):
        raise ValueError("local storyboard requires 720x1280")
    font=Path(cfg["preview_font"]) if cfg.get("preview_font") else portrait_font()
    face=cfg.get("preview_face",2 if font.name=="NotoSansCJK-Bold.ttc" else 0)
    @lru_cache(maxsize=64)
    def typeface(px):
        return ImageFont.truetype(str(font),px,index=face)

    def fit(value,px,limit):
        while px>18 and typeface(px).getlength(value)>limit:
            px-=1
        if typeface(px).getlength(value)>limit:
            raise ValueError("caption needs splitting")
        return typeface(px)

    captions=cfg["captions"]
    titles=sorted(cfg.get("caption_titles",{}).values())
    accent=cfg.get("render_style",{}).get("accent","#ffd06b")
    sheet=Image.new("RGBA",size)
    canvas=ImageDraw.Draw(sheet)
    for y in range(655,h):
        canvas.line((0,y,w,y),fill=(12,9,13,min(230,round((y-655)*.5))))
    scenes=list(spans(direction["shots"],count))
    chapter=cfg.get("preview_label","")
    if not isinstance(chapter,str) or len(chapter)>20:
        raise ValueError("invalid preview label")
    @lru_cache(maxsize=5)
    def overlay(idx,layout,copy,title):
        # For unavailable cutaways reserve the lower panel for director copy.
        # Never present a diagram as licensed footage.
        layer=sheet.copy()
        d=ImageDraw.Draw(layer)
        paper=layout=="paper"
        ink="#251e19" if paper else "#fffaf1"
        red="#ba3023" if paper else accent
        if layout!="host":
            d.rectangle((0,822,w,h),fill="#f5efe4" if paper else "#29161a")
            d.rectangle((0,822,w,827),fill="#df4127")
            for j in range(18):
                d.arc((428+j*8,869+j*3,924+j*8,1365+j*3),90,280,
                      fill="#e7dbcb" if paper else "#452328",width=2)
        if chapter:
            d.rounded_rectangle((38,61,68+int(fit(chapter,24,420).getlength(chapter)),108),radius=7,fill="#b3261b")
            d.text((53,84),chapter,font=fit(chapter,24,420),fill="white",anchor="lm")
        d.text((667,85),f"{idx+1:02d} / {len(direction['shots']):02d}",anchor="rm",
               font=typeface(21),fill="white",stroke_width=1,stroke_fill="#473937")
        if title:
            d.text((48,903),title,anchor="lm",font=fit(title,54,620),fill=red,
                   stroke_width=int(layout=="host"),stroke_fill="#362824")
        if copy:
            d.text((48,1007 if title else 948),copy,anchor="lm",font=fit(copy,44,622),
                   fill=ink,stroke_width=2 if layout=="host" else 0,stroke_fill="#221919")
        return layer

    # Decode once in the same order as the HyperFrames source layer. Keep the
    # selector in 30 fps coordinates even for a 60 fps phone recording.
    vf=f"fps=30,{selector}scale={w}:{h}:force_original_aspect_ratio=increase,crop={w}:{h}"
    read=["ffmpeg","-nostdin","-v","error","-xerror","-ss",str(seek),"-i",cfg["host"],
          "-an","-vf",vf,"-frames:v",str(count),"-pix_fmt","rgb24","-f","rawvideo","-"]
    write=["ffmpeg","-nostdin","-v","error","-xerror","-f","rawvideo","-pix_fmt","rgb24",
           "-s",f"{w}x{h}","-r","30","-i","-","-i",str(audio),"-map","0:v","-map","1:a",
           "-c:v","libx264","-threads","4","-preset","veryfast","-crf","17","-pix_fmt","yuv420p",
           "-c:a","aac","-b:a","192k","-movflags","+faststart",str(output)]
    with sp.Popen(read,stdout=sp.PIPE) as src, sp.Popen(write,stdin=sp.PIPE) as dst:
        try:
            for idx,start,end,layout in scenes:
                for n in range(start,end):
                    data=src.stdout.read(w*h*3)
                    if len(data)!=w*h*3:
                        raise ValueError("short storyboard source")
                    img=Image.frombytes("RGB",size,data)
                    if layout!="host":
                        img=ImageOps.fit(img,(w,822),centering=(.5,.55))
                        img=ImageOps.expand(img,border=(0,0,0,h-822))
                    copy=next((v for a,b,v in captions if frame(a)<=n<frame(b)),"")
                    title=next((v for t,v in reversed(titles) if frame(t)<=n<frame(t)+144),"")
                    layer=overlay(idx,layout,copy,title)
                    img.paste(layer,(0,0),layer)
                    bar=ImageDraw.Draw(img)
                    bar.rectangle((48,1140,671,1144),fill="#836967")
                    bar.rectangle((48,1140,48+623*(n+1)//count,1144),fill=accent)
                    dst.stdin.write(img.tobytes())
            dst.stdin.close()
            if src.wait(timeout=60) or dst.wait(timeout=120):
                raise ValueError("storyboard encoding failed")
        finally:
            for child in (src,dst):
                if child.poll() is None:
                    child.kill()
    return dict(engine="local_storyboard",release=False,frames=count,fps=30,
                font=checksum(font),audio=checksum(Path(audio)),
                audit=audit_frames(output,direction["shots"],count))
