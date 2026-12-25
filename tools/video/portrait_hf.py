"""Compile trusted portrait plans to a local, frame-addressed HyperFrames project."""
import json
import os
import re
import shutil
import subprocess as sp
import tempfile
from html import escape
from pathlib import Path

from release_verified import checksum


def portrait_font():
    if os.environ.get("PORTRAIT_FONT"):
        font = Path(os.environ["PORTRAIT_FONT"])
        if not font.is_file():
            raise RuntimeError("configured PORTRAIT_FONT missing")
        return font.resolve()
    path = Path(sp.check_output(["fc-match","-f","%{file}",
                                "Noto Sans CJK SC:style=Bold"],text=True).strip())
    if path.name != "NotoSansCJK-Bold.ttc" or not path.is_file():
        raise RuntimeError("NotoSansCJK-Bold.ttc required")
    return path


def frame(ms):
    return round(ms * 30 / 1000)


def active_number_card(shot, ms):
    cues = shot["cues"]
    if shot["layout"] not in ("dark", "paper") or len(cues) < 2:
        return False
    stop = min(shot["end"], shot.get("return_to_host", shot["end"]))
    if len(cues) > 2:
        stop = min(stop, cues[2][0])
    return shot["start"] <= ms < stop and all(
        re.fullmatch(r"[^0-9]{1,6}[0-9]{1,3}强", c[2]) for c in cues[:2])


def spans(shots, count):
    cursor = 0
    for i, s in enumerate(shots):
        a, b = frame(s["start"]), frame(s["end"])
        if a != cursor or not a < b <= count:
            raise ValueError("visual clock gap or overlap")
        pivot = frame(s.get("return_to_host", s["end"]))
        if not a <= pivot <= b:
            raise ValueError("invalid host pivot")
        if a < pivot:
            yield i, a, pivot, s["layout"]
        if pivot < b:
            yield i, pivot, b, "host"
        cursor = b
    if cursor != count:
        raise ValueError("incomplete visual clock")


def ff(*args):
    sp.run(["ffmpeg","-nostdin","-v","error","-xerror","-threads","2",*args],
           check=True,timeout=1200)


def prepare(root, cfg, direction, size, selector, seek, count):
    w,h = size
    encode = ["-an","-c:v","libx264","-threads","3","-preset","veryfast",
              "-crf","15","-pix_fmt","yuv420p"]
    def cover(x,y):
        return f"scale={x}:{y}:force_original_aspect_ratio=increase,crop={x}:{y},setsar=1"
    from portrait_incremental import Prepared
    cache = Prepared(Path(cfg.get("private",root)),size,cfg.get("_cache"))
    host = checksum(Path(cfg["host"]))
    if direction.get("inputs",{}).get("host",host)!=host:
        raise ValueError("presenter changed")
    cache.obtain(root/"host.mp4",["host",host,seek,selector,count],lambda:
        ff("-ss",str(seek),"-i",cfg["host"],"-vf","fps=30,"+selector+cover(w,h),
           "-frames:v",str(count),*encode,root/"host.mp4"))
    for i,s in enumerate(direction["shots"]):
        n = frame(s["end"])-frame(s["start"])
        dst = root/f"layer{i}.mp4"
        item = s.get("asset")
        if item:
            if checksum(Path(item["path"])) != item["sha256"]:
                raise ValueError("changed footage")
            if item.get("license")=="CC BY 4.0" and not (item.get("credit") or item.get("author")):
                raise ValueError("attribution required in catalog")
            height = 2*round(.22*h) if s["layout"]=="split" else h
            cache.obtain(dst,["asset",item["sha256"],n,height],lambda: ff("-i",item["path"],"-vf","fps=30,"+cover(w,height),"-frames:v",str(n),*encode,dst))
        elif s.get("component"):
            folder=Path(__file__).resolve().parent/"animation"
            deps=[checksum(folder/f) for f in ("portrait.cjs","node.cjs","line.js","scenes.js","package-lock.json")]
            def draw():
                with tempfile.TemporaryDirectory() as tmp:
                    js = Path(__file__).resolve().parent/"animation"/"portrait.cjs"
                    sp.run(["node",js,s["component"],str(n),str(w),tmp],timeout=max(60,n),check=True)
                    crop = "crop=2*trunc(iw*0.38):2*trunc(ih*0.35):iw*0.12:ih*0.20" if s["component"]=="hang" else "crop=iw:2*trunc(ih*0.405):0:ih*0.17"
                    ff("-framerate","30","-i",tmp+"/%d.png","-vf",crop+",setsar=1",*encode,dst)
            cache.obtain(dst,["component",s["component"],n,deps],draw)
        else:
            continue
        verify_frames(dst,n)
    verify_frames(root/"host.mp4",count)
    return cache.hits


def verify_frames(path,n):
    value = sp.check_output(["ffprobe","-v","error","-select_streams","v:0",
        "-show_entries","stream=nb_frames,r_frame_rate","-of","json",path])
    stream=json.loads(value)["streams"][0]
    if stream.get("nb_frames")!=str(n) or stream["r_frame_rate"]!="30/1":
        raise ValueError(f"short frame sequence or invalid fps: {path.name}")


def compile_html(direction,size,count):
    w,h = size
    shots = direction["shots"]
    events = {e["ms"]:e for e in direction.get("av_events",[])}
    tracks,html,js = [],[],[]
    # Inspect visible copy only. Provenance stays in the private scope.
    source_label = re.compile(r"^(?:行业影像|素材来源|画面来源|视频来源|数据来源|示意图|草稿|调试信息)(?:[：:·|丨\s]|$)|(?:videezy\.com|mixkit\.co|CC\s*BY\s*\d)",re.I)
    for shot in shots:
        item=shot.get("asset") or {}
        texts=[c[-1] for c in shot["cues"]]+[c[-1] for c in shot.get("graphic_cues",[])]+list(item.get("process_steps",[]))
        if any(source_label.search(t.strip()) or (item.get("credit") and item["credit"] in t) for t in texts):
            raise ValueError("source or draft label in visible copy")
    def clip(track,a,b,style,body="",src=None):
        if b<=a:
            raise ValueError("empty clip")
        if track==8:
            raise ValueError("source track forbidden")
        name = f"c{len(tracks)}"
        tracks.append(dict(id=name,track=track,start=a,end=b,source=src))
        tag = "video" if src else "div"
        media = f' muted playsinline src="{src}" data-has-audio="false"' if src else ""
        html.append(f'<{tag} class="clip" id="{name}" data-start="{a/30:.9f}" '
                    f'data-duration="{(b-a)/30:.9f}" data-track-index="{track}" '
                    f'data-layout-allow-overlap="true" style="z-index:{track};{style}"{media}>{body}</{tag}>')
        return name

    def entrance(ident,target,start,end):
        model=direction.get("layer_model") or {}
        matched=next((x for x in model.get("entrances",[]) if x["layout"]==layout and x["target"]==target),None)
        if not matched and target!="card":
            return
        rule=matched or {}
        rise=sty.get("rise_px",rule.get("rise_px",18))
        duration=sty.get("enter_ms",rule.get("frames",7.2)*1000/30)/1000
        ease=sty.get("ease",rule.get("ease","power2.out"))
        if (ease not in ("none","power1.out","power2.out","sine.out") or type(rise) not in (int,float)
                or not -40<=rise<=40 or not 0<duration<=.5):
            raise ValueError("unsafe entrance controls")
        if end-start<2 or not rise:
            return
        params=dict(y=rise*w/720,duration=min(duration,(end-start-1)/30),ease=ease,immediateRender=False)
        js.append(f'tl.from("#{ident}",{json.dumps(params)},{start/30});')
        tracks[-1]["entrance"]=dict(params,event=rule.get("event"))

    def label(track,a,b,top,text,scale=.055,color="white",extra="",body=None):
        if track==6:
            scale=sty.get("caption_pct",scale*100)/100
        size = round(min(w*scale,w*.89/max(1,len(text))))
        if track==6 and (s.get("caption_contrast") or layout in ("circle","full_scene","host")):
            extra+="text-shadow:0 2px 4px #000,0 0 3px #000;-webkit-text-stroke:0.085em #161620;paint-order:stroke fill;"
        return clip(track,a,b,f"top:{top}%;width:100%;font-size:{size}px;color:{color};"
                    "transform:translateY(-50%);"+extra,escape(text) if body is None else body)

    html.append('<div id="presenter">')
    clip(3,0,count,"inset:0;width:100%;height:100%",src="host.mp4")
    html.append('</div>')
    for i,a,b,layout in spans(shots,count):
        s=shots[i]
        sty=s.get("render_style",{})
        if sty:
            from portrait_input import style as validate_style
            validate_style(sty)
        accent=sty.get("accent","#ffdb62")
        card = layout in ("paper","dark")
        numbers = card and active_number_card(s,s["start"])
        # The presenter clock runs continuously, even while masked.
        masks = {"host":("inset(0%)",0,0,1),"full_scene":("inset(100%)",0,0,1),
                 "split":("inset(25% 0%)",0,h*.25,1),
                 "circle":(f"circle({w*.4}px at 50% 47%)",w*.6125,h*.047,.375),
                 "diagram_host":("inset(20% 0% 25%)",0,h*.25,1),
                 "photo_frame":("inset(25% 14.5% 35%)",0,h*.30,1)}
        mask,x,y,scale = (("inset(18% 0% 22%)",0,h*.22,1) if numbers else
                          masks["photo_frame"]) if card else masks[layout]
        props=dict(clipPath=mask,x=x,y=y,scale=scale,transformOrigin="0 0")
        js.append(f'tl.set("#presenter",{json.dumps(props)},{a/30});')
        if layout!="host" and (s.get("asset") or s.get("component")):
            css = ("top:9%;height:27%" if s.get("component") else
                   "top:0;height:44%" if layout=="split" else "top:0;height:100%")
            clip(1,a,b,css+";width:100%;object-fit:fill",src=f"layer{i}.mp4")
            item=s.get("asset") or {}
            if item.get("requires_on_screen_credit"):
                raise ValueError("replace asset requiring on-screen credit")
            for j,step in enumerate(item.get("process_steps",[])):
                start=a+int(j*(b-a)/len(item["process_steps"]))
                clip(10+j,start,b,f"top:3%;left:{j*100/len(item['process_steps'])}%;width:{100/len(item['process_steps'])}%;color:#ffdb62;font-size:{w*.04}px",escape(step))
        if card:
            bg,ink=("#121626","#ffcd54") if layout=="dark" else ("#fbefd8","#49247b")
            bg=sty.get(layout,bg)
            if layout=="dark":
                ink=sty.get("accent",ink)
            clip(0,a,b,f"inset:0;background:{bg}")
            for j,(start,end,text) in enumerate(s["cues"]):
                t=max(a,frame(start))
                if t>=b:
                    continue
                if numbers and j<2:
                    title,num=re.split(r"(?=\d)",text,maxsplit=1)
                    body=f'{escape(title)}<br><b style="color:{ink};font-size:{w*.15}px">{escape(num)}</b>'
                    style=f"top:9%;left:{j*48+2}%;width:46%;font-size:{w*.055}px;border-bottom:4px solid {ink};color:{'white' if layout=='dark' else ink}"
                else:
                    body=escape(text)
                    style=f"top:{11+j*12}%;left:6%;width:88%;background:{ink};color:{bg};border-radius:15px;font-size:{min(w*.075,w*.81/len(text))}px;padding:12px 0"
                ident=clip(20+j,t,b,style,body)
                entrance(ident,"card",t,b)
            continue
        graphics=s.get("graphic_cues",[])
        for j,(at,title) in enumerate(graphics):
            stop=frame(graphics[j+1][0]) if j+1<len(graphics) else b
            ident=label(7,frame(at),stop,6,title,color=accent,extra="background:#211d30;")
            entrance(ident,"title",frame(at),stop)
        top={"host":sty.get("caption_top",68),"diagram_host":40,"split":47}.get(layout,66)
        for start,end,text in s["cues"]:
            l,r=max(a,frame(start)),min(b,frame(end))
            if l>=r:
                continue
            event=events.get(start,{})
            word,at=s.get("word_anchors",{}).get(str(start),(event.get("word"),event.get("anchor",start)))
            anchor=max(l,min(r,frame(at)))
            if l<anchor:
                ident=label(6,l,anchor,top,text)
                if l==frame(start):
                    entrance(ident,"caption",l,anchor)
            if anchor<r:
                body=escape(text)
                if word and word in text:
                    pct=sty.get("emphasis_pct",113)
                    body=body.replace(escape(word),f'<b style="color:{accent};font-size:{pct}%">'+escape(word)+'</b>',1)
                ident=label(6,anchor,r,top,text,body=body)
                if anchor==l==frame(start):
                    entrance(ident,"caption",anchor,r)
    css=f"""@font-face{{font-family:Portrait;src:url('portrait.otf');font-weight:700}}html,body,#root,#presenter{{margin:0;position:relative;width:{w}px;height:{h}px;overflow:hidden}}
    #root{{background:#261d36}}#presenter{{position:absolute;z-index:3;transform-origin:0 0}}
    .clip{{position:absolute;box-sizing:border-box;text-align:center;white-space:nowrap;
    font-family:Portrait,sans-serif;font-weight:700;color:white;text-shadow:0 1px 4px #111}}"""
    doc=f"""<!doctype html><html><head><meta charset="utf-8"><style>{css}</style></head><body>
    <div id="root" data-composition-id="root" data-start="0" data-duration="{count/30:.9f}" data-width="{w}" data-height="{h}" data-fps="30">
    {''.join(html)}</div><script src="gsap.min.js"></script><script>
    window.__timelines=window.__timelines||{{}};const tl=gsap.timeline({{paused:true}});
    tl.to({{}},{{duration:{count/30}}},0);{''.join(js)}window.__timelines.root=tl;</script></body></html>"""
    return doc,tracks


def source_motion(project,shots,frames,i,j):
    """Confirm a localized motion against every corresponding decoded source frame."""
    import numpy as np
    if project is None:
        return False
    for index,s in enumerate(shots):
        a,b=frame(s["start"]),frame(s["end"])
        if s["layout"] not in ("split","circle") or not s.get("asset") or not a<=i-1<j<=b:
            continue
        region=frames[i-1:j].astype("i2")
        circle=s["layout"]=="circle"
        presenter=region[:,14:21,35:41] if circle else region[:,37:]
        height=84 if circle else 37
        if np.abs(np.diff(presenter,axis=0)).mean(axis=(1,2)).max()>4:
            return False
        raw=sp.check_output(["ffmpeg","-nostdin","-v","error","-xerror","-threads","1",
            "-ss",str((i-1-a)/30),"-i",project/f"layer{index}.mp4","-an","-vf",
            f"scale=48:{height}:flags=area,format=gray","-frames:v",str(len(region)),
            "-f","rawvideo","-"],timeout=30)
        source=np.frombuffer(raw,"u1").reshape(-1,height,48)
        if len(source)!=len(region):
            return False
        mask=np.ones((height,48),dtype=bool)
        if circle:
            # Exclude the inset, subtitle and attribution. A global source flash
            # must still fail even when it is already present in the asset.
            mask[5:27,30:]=False
            mask[51:60]=False
            mask[73:]=False
            if (np.abs(np.diff(source[:,mask].astype("i2"),axis=0))<10).mean(axis=1).min()<.40:
                return False
        else:
            mask[-1]=False
        return np.abs(region[:,:height][:,mask]-source[:,mask]).mean(axis=1).max()<5
    return False


def audit_frames(path,shots,count,project=None):
    import numpy as np
    verify_frames(path,count)
    cuts={a for _,a,_,_ in spans(shots,count)}
    raw=sp.check_output(["ffmpeg","-nostdin","-v","error","-xerror","-threads","2",
        "-i",path,"-an","-vf","scale=48:84:flags=area,format=gray","-fps_mode","passthrough",
        "-f","rawvideo","-"],timeout=600)
    frames=np.frombuffer(raw,"u1").reshape(-1,84,48)
    if len(frames)!=count:
        raise ValueError("incomplete frame audit")
    black=np.flatnonzero((frames<14).mean(axis=(1,2))>.985)
    if len(black):
        raise ValueError(f"black frame {black[0]}")
    # Large spatial replacements, including short inserts immediately before a planned cut.
    def distance(a,b):
        return np.abs(a.astype("i2")-b).mean()
    confirmed=[]
    for i in range(1,count):
        if i in cuts:
            continue
        diff=distance(frames[i],frames[i-1])
        if diff>44:
            raise ValueError(f"unplanned cut at frame {i}")
        if diff>16:
            for j in range(i+1,min(count,i+7)):
                if distance(frames[j],frames[j-1])>16 and (
                        j in cuts or distance(frames[j],frames[i-1])<diff*.48):
                    if source_motion(project,shots,frames,i,j):
                        confirmed.append([i,j])
                        break
                    raise ValueError(f"flash at frames {i}..{j-1}")
                if j in cuts:
                    break
    return dict(decoded=count,black=0,flash=0,unplanned=0,confirmed_motion=confirmed)


def compose_project(root,cfg,direction,size,selector,seek,count,audio,output,*,previous=None,base=None):
    import time
    from portrait_incremental import render_picture
    from template_direction import digest
    started=time.monotonic()
    runtime=cfg.get("_runtime",{})
    binary=runtime.get("binary") or shutil.which("hyperframes")
    if not binary:
        raise RuntimeError("hyperframes 0.10.30 required on PATH")
    binary=os.path.abspath(binary)
    env=dict(os.environ,DO_NOT_TRACK="1",HYPERFRAMES_TELEMETRY_DISABLED="1")
    if runtime.get("browser"):
        env["HYPERFRAMES_BROWSER_PATH"]=runtime["browser"]
    def run(*args):
        with (root.parent/(args[0]+".log")).open("w") as log:
            result=sp.run([binary,*args],cwd=root,env=env,stdout=sp.PIPE,stderr=log,
                          text=True,timeout=max(180,count*2))
        if result.returncode:
            raise RuntimeError((result.stdout+(root.parent/(args[0]+".log")).read_text())[-2400:])
        return result.stdout.strip()
    version=run("--version")
    if version!="0.10.30":
        raise RuntimeError("expected HyperFrames 0.10.30")
    vendor=Path(binary).resolve().parents[1]/"dist/vendor/npm/gsap@3.14.2/dist/gsap.min.js"
    shutil.copyfile(vendor,root/"gsap.min.js")
    doc,tracks=compile_html(direction,size,count)
    (root/"index.html").write_text(doc)
    from html import unescape
    (root/"glyphs.txt").write_text("".join(sorted(set(unescape(doc)))))
    font=str(portrait_font())
    face=os.environ.get("PORTRAIT_FONT_FACE","2" if font.lower().endswith(".ttc") else "0")
    sp.run(["pyftsubset",font,
            "--font-number="+face,"--text-file="+str(root/"glyphs.txt"),
            "--output-file="+str(root/"portrait.otf")],check=True,timeout=90)
    (root/"glyphs.txt").unlink()
    hits=prepare(root,cfg,direction,size,selector,seek,count)
    prepared=time.monotonic()
    for command in ("lint","check"):
        report=json.loads(run(command,".","--json"))
        (root.parent/f"{command}.json").write_text(json.dumps(report))
        if (command=="lint" and report["errorCount"]) or (command=="check" and
                (not report["ok"] or report.get("browserSkipped") is not False)):
            raise ValueError("HyperFrames "+command+" failed")
    checked=time.monotonic()
    folder=Path(__file__).resolve().parent/"animation"
    signature=digest([size,version,checksum(vendor),checksum(Path(__file__)),
                      checksum(Path(font)),face,
                      [checksum(folder/f) for f in ("portrait.cjs","node.cjs","line.js","scenes.js","package-lock.json")]])
    video,performance=render_picture(run,root,direction,previous,base,count,cfg,signature)
    encoded=time.monotonic()
    ff("-i",video,"-i",audio,"-map","0:v:0","-map","1:a:0","-c:v","copy",
       "-c:a","aac","-b:a","192k","-movflags","+faststart",output)
    audit=audit_frames(output,direction["shots"],count,root)
    if video!=base:
        video.unlink()
    performance.update(layer_hits=hits,prepare_s=prepared-started,checks_s=checked-prepared,
                       render_s=encoded-checked,mux_audit_s=time.monotonic()-encoded)
    return dict(engine="hyperframes",runtime_key=signature,performance=performance,version=version,fps=30,frames=count,tracks=tracks,
                html=checksum(root/"index.html"),audio=checksum(Path(audio)),audit=audit)
