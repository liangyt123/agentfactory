"""Trusted HyperFrames route compiler. No arbitrary agent JS, network assets or cloud commands.
The local runtime is operator-trusted, not an OS security sandbox. No art certification.
"""
import hashlib, html, json, os, shutil, subprocess
from pathlib import Path
from PIL import Image

VERSION='0.10.30'
FPS=30

def digest(p):
    with open(p,'rb') as f:return hashlib.file_digest(f,'sha256').hexdigest()

def runtime(s):
    h=s['hyperframes']
    if set(h)!={'node','entry','gsap','browser'}:raise ValueError('invalid HF runtime')
    for f in h.values():
        if not Path(f['path']).is_absolute() or digest(f['path'])!=f['sha256']:raise ValueError('HF runtime mismatch')
    return {k:v['path'] for k,v in h.items()}

def seconds(frames):
    # Floor to microseconds to avoid a late cue on a frame boundary.
    return f'{frames*1000000//FPS/1000000:.6f}'

def compile_html(s):
    n=s['end']-s['start']; sw=s['switch']-s['start']; duration=seconds(n)
    esc=html.escape
    def clip(id,body,start=0,end=n,track=1,cls=''):
        return f'<div id="{id}" class="clip {cls}" data-start="{seconds(start)}" data-duration="{seconds(end-start)}" data-track-index="{track}" data-layout-allow-overlap="true">{body}</div>'
    # Same source-bound cues, no new factual numbers or misleading manufacturing arrows.
    captions=''.join(clip(f'cue-{i}',esc(c['text']),c['start']-s['start'],s['captions'][i+1]['start']-s['start'] if i+1<len(s['captions']) else n,8,'caption') for i,c in enumerate(s['captions']))
    title=clip('title',f'<div class="title-inner">{esc(s["title"])}</div><div class="kicker">概念示意</div>',track=7,cls='title')
    if s['scene']=='compute_flash':
        before='数据中心';after='高端闪存';relation='存储需求';
        main=clip('scene-before','<div class="photo"><img src="assets/upper.jpg"></div><div class="label">'+before+'</div>',0,sw,1,'hero')+clip('scene-after','<div class="photo"><img src="assets/lower.jpg"></div><div class="label">'+after+'</div>',sw,n,2,'hero')
        callout=clip('relation',f'<div class="relation-inner">{relation}<span>→</span>{after}</div>',sw,n,6,'relation')
    elif s['scene']=='wafer_expansion':
        # Demand -> capacity, not wafer -> chip manufacturing.
        main=clip('scene-before','<div class="photo"><img src="assets/upper.jpg"></div><div class="label">晶圆厂扩产</div>',0,sw,1,'hero')+clip('scene-after','<div class="photo"><img src="assets/upper.jpg"></div><div class="label">扩产投入</div><div class="orders-inner"><div class="order">订单</div><div class="order">订单</div><div class="order">订单</div></div>',sw,n,2,'hero')
        callout=clip('relation','<div class="relation-inner">下游订单<span>→</span>扩产投入</div>',sw,n,6,'relation')
    else:raise ValueError('unknown scene')
    # Only locally staged images, presenter, font and GSAP. All motion seeks timeline time.
    return f'''<!doctype html><html lang="zh"><head><meta charset="utf-8"><meta name="viewport" content="width=540,height=960"><script src="assets/gsap.min.js"></script><style>
@font-face{{font-family:SceneCJK;src:url('assets/font.ttc')}}*{{box-sizing:border-box}}html,body{{margin:0;width:540px;height:960px;overflow:hidden;background:#071119;font-family:SceneCJK,sans-serif;color:#fff}}#root{{position:relative;width:540px;height:960px;overflow:hidden;background:#071119}}.clip{{position:absolute}}.hero{{left:0;top:0;width:540px;height:960px;overflow:hidden;z-index:1}}.photo{{position:absolute;inset:0;overflow:hidden}}.photo img{{width:100%;height:100%;object-fit:cover}}.hero:after{{content:"";position:absolute;inset:0;background:linear-gradient(180deg,rgba(4,13,21,.85),transparent 29%,transparent 57%,rgba(4,13,21,.9) 90%);pointer-events:none}}.title{{left:24px;top:35px;z-index:7;width:490px}}.title-inner{{font-size:34px;font-weight:bold;letter-spacing:1px}}.kicker{{font-size:18px;color:#c8d7df;margin-top:7px}}.label{{position:absolute;left:25px;top:155px;background:#122b38e8;border-left:5px solid #ffc76d;font-size:25px;padding:9px 15px;z-index:3}}#presenter{{position:absolute;left:383px;top:126px;width:137px;height:171px;object-fit:cover;z-index:9;border:2px solid #b6d3df;border-radius:12px}}.relation{{left:27px;top:690px;width:486px;z-index:6}}.relation-inner{{background:#09212bea;border:1px solid #92b8c6;border-radius:13px;display:flex;align-items:center;justify-content:center;gap:14px;padding:18px 8px;font-size:25px;font-weight:bold}}.relation-inner span{{color:#ffc76d;font-size:30px}}.orders-inner{{position:absolute;left:25px;top:410px;display:flex;gap:9px;z-index:4}}.order{{background:#f5e9d0;color:#172836;padding:18px 12px;border-radius:3px;font-size:19px;border-bottom:4px solid #d69d50}}.caption{{left:30px;top:827px;width:480px;height:100px;display:flex;align-items:center;justify-content:center;text-align:center;line-height:1.35;white-space:normal;font-size:29px;font-weight:bold;text-shadow:0 2px 5px #000;z-index:10}}#foot{{position:absolute;left:0;bottom:0;width:540px;height:145px;background:#06101be6;z-index:5}}
</style></head><body><div id="root" data-composition-id="root" data-start="0" data-duration="{duration}" data-width="540" data-height="960" data-fps="30">{main}{title}{callout}<div id="foot" class="clip" data-start="0" data-duration="{duration}" data-track-index="5" data-layout-allow-overlap="true"></div><video id="presenter" class="clip" src="assets/presenter.mp4" data-start="0" data-duration="{duration}" data-track-index="9" data-layout-allow-overlap="true" muted playsinline></video>{captions}</div><script>
window.__timelines=window.__timelines||{{}};const tl=gsap.timeline({{paused:true}});
tl.fromTo('#scene-before .photo img',{{scale:1.01}},{{scale:1.09,duration:{seconds(sw)},ease:'none'}},0);
tl.fromTo('#scene-after .photo img',{{scale:1.07}},{{scale:1.01,duration:{seconds(n-sw)},ease:'none'}},{seconds(sw)});
tl.fromTo('.relation-inner',{{opacity:0,y:16}},{{opacity:1,y:0,duration:.24,ease:'power2.out'}},{seconds(sw)});
{ "tl.fromTo('.order',{opacity:0,y:18},{opacity:1,y:0,duration:.22,stagger:.12},"+seconds(sw)+");" if s['scene']=='wafer_expansion' else '' }
window.__timelines.root=tl;</script></body></html>'''

def author_project(s):
    """Compile bounded scene data, not executable source supplied by the agent."""
    p=s['hf_program'];n=s['end']-s['start'];duration=seconds(n)
    if set(p)!={'background','layers'} or p['background'] not in ('dark','upper','lower') or not 2<=len(p['layers'])<=10:raise ValueError('invalid program')
    colors={'teal':('#103e49','#8ce1df'),'gold':('#4a3521','#ffcf8a'),'paper':('#e8ddc4','#172836'),'dark':('#071c29','#dceaf2')}
    parts=[];files={};has_image=has_text=False
    def clip(id,body,start,end,track,style='',cls=''):
        return f'<div id="{id}" class="clip {cls}" data-start="{seconds(start)}" data-duration="{seconds(end-start)}" data-track-index="{track}" data-layout-allow-overlap="true" style="{style}">{body}</div>'
    def mount(name,body,track,tweens=(),kind='graphics'):
        # Each child owns an independent timeline, in the same frame coordinates.
        # Parent mounts span the whole beat, so children retain original cue times.
        rel=f'compositions/{name}.html'
        script=("<script>window.__timelines=window.__timelines||{};const tl=gsap.timeline({paused:true});"+''.join(tweens)+f'window.__timelines["{name}"]=tl;</script>') if tweens else ''
        static='' if tweens else ' data-no-timeline="true"'
        files[rel]=f'<template><div id="{name}-root" data-composition-id="{name}" data-width="540" data-height="960" data-duration="{duration}"{static} style="position:absolute;inset:0;width:540px;height:960px;overflow:hidden;">{body}</div>{script}</template>'
        parts.append(f'<div id="mount-{name}" class="clip" data-composition-id="{name}" data-composition-src="{rel}" data-start="0" data-duration="{duration}" data-width="540" data-height="960" data-track-index="{track}" data-track-kind="{kind}" data-layout-allow-overlap="true" style="inset:0;width:540px;height:960px;z-index:{track}"></div>')
    if p['background']!='dark':mount('background',clip('back',f'<img id="background-media" src="assets/{p["background"]}.jpg" alt="">',0,n,0,cls='back'),0)
    for i,l in enumerate(p['layers']):
        required={'kind','tone','x','y','w','h','start','end','enter','motion'}
        if not required<=set(l) or set(l)-required-{'asset','text'}:raise ValueError('unknown layer field')
        if any(type(l[k]) is not int for k in ('x','y','w','h','start','end')):raise ValueError('integer geometry required')
        kind=l['kind'];x,y,w,h,a,b=(l[k] for k in ('x','y','w','h','start','end'));enter=l['enter'];motion=l['motion']
        if not (24<=x and 310<=y and 32<=w<=492 and 32<=h<=495 and x+w<=516 and y+h<=805 and 0<=a<b<=n and b-a>=12 and kind in ('image','label','card','arrow') and l['tone'] in colors and enter in ('none','rise','fade','slide') and motion in ('none','push','drift')):raise ValueError('invalid layer geometry or enum')
        asset=l.get('asset','');text=l.get('text','');bg,fg=colors[l['tone']];id=f'layer-{i}'
        if kind=='image':
            if asset not in ('upper','lower') or text:raise ValueError('invalid image')
            body=f'<img id="{id}-media" src="assets/{asset}.jpg" alt="">';has_image=True
        else:
            if asset or motion!='none':raise ValueError('invalid nonimage')
            if kind in ('label','card'):
                if not isinstance(text,str) or not text.strip() or len(text)>24 or any(c in text for c in '\r\n\x00'):raise ValueError('invalid text')
                body=f'<div class="copy">{html.escape(text)}</div>';has_text=True
            else:
                if text:raise ValueError('invalid arrow text')
                # Trusted SVG, not agent markup.
                d='M4 50 H88 M68 28 L92 50 L68 72' if w>=h else 'M50 4 V88 M28 68 L50 92 L72 68'
                body=f'<svg viewBox="0 0 100 100" aria-hidden="true"><path d="{d}" fill="none" stroke="{fg}" stroke-width="8" stroke-linecap="round" stroke-linejoin="round"/></svg>'
        style=f'left:{x}px;top:{y}px;width:{w}px;height:{h}px;z-index:{i+1};--bg:{bg};--fg:{fg}'
        layer=clip(id,f'<div class="inner">{body}</div>',a,b,i+1,style,kind)
        tweens=[]
        if enter!='none':
            start={'fade':'{opacity:0}','rise':'{opacity:0,y:16}','slide':'{opacity:0,x:-16}'}[enter]
            tweens.append(f"tl.fromTo('#{id} .inner',{start},{{opacity:1,x:0,y:0,duration:{seconds(min(10,b-a))},ease:'power2.out'}},{seconds(a)});")
        if motion!='none':
            start,end=('{scale:1.02}','{scale:1.12}') if motion=='push' else ('{scale:1.10,x:-7}','{scale:1.10,x:7}')
            tweens.append(f"tl.fromTo('#{id} img',{start},{{{end[1:-1]},duration:{seconds(b-a)},ease:'none'}},{seconds(a)});")
        mount(f'scene-{i}',layer,i+1,tweens)
    if not has_image or not has_text:raise ValueError('missing visual or explanation')
    mount('heading',clip('title',html.escape(s['title'])+'<small>概念示意</small>',0,n,20,cls='title'),20)
    parts.append(f'<video id="presenter" class="clip" src="assets/presenter.mp4" data-start="0" data-duration="{duration}" data-track-index="21" data-layout-allow-overlap="true" muted playsinline></video>')
    captions=[]
    for i,c in enumerate(s['captions']):
        a=c['start']-s['start'];b=s['captions'][i+1]['start']-s['start'] if i+1<len(s['captions']) else n
        captions.append(clip(f'cue-{i}',html.escape(c['text']),a,b,0,cls='caption'))
    mount('captions',''.join(captions),22,kind='captions')
    # Keep media and font local; no network, arbitrary styles or scripts from the proposal.
    css="""@font-face{font-family:SceneCJK;src:url('assets/font.ttc')}*{box-sizing:border-box}html,body{margin:0;width:540px;height:960px;background:#071119;color:white;font-family:SceneCJK,sans-serif;overflow:hidden}#root{position:relative;width:540px;height:960px;overflow:hidden}.clip{position:absolute}.back{inset:0;opacity:.35}.back img,.image img{width:100%;height:100%;object-fit:cover}.inner{width:100%;height:100%;overflow:hidden}.image .inner{border:2px solid var(--fg);border-radius:12px}.label .inner,.card .inner{background:var(--bg);color:var(--fg);border:1px solid var(--fg);border-radius:9px;display:flex;align-items:center;justify-content:center;text-align:center;padding:4px}.copy{font-size:22px;line-height:1.25;overflow-wrap:anywhere}.arrow svg{width:100%;height:100%}.title{top:28px;left:24px;width:492px;font-size:32px;font-weight:bold;z-index:20}.title small{display:block;font-size:18px;font-weight:normal;color:#c2d7e0}#presenter{position:absolute;left:383px;top:126px;width:137px;height:171px;object-fit:cover;border:2px solid #b6d3df;border-radius:12px;z-index:21}.caption{left:24px;top:827px;width:492px;height:105px;background:#071119ed;display:flex;align-items:center;justify-content:center;text-align:center;font-size:29px;line-height:1.35;z-index:22}"""
    files['index.html']='<!doctype html><html lang="zh"><head><meta charset="utf-8"><script src="assets/gsap.min.js"></script><style>'+css+'</style></head><body><div id="root" data-composition-id="root" data-start="0" data-duration="'+duration+'" data-width="540" data-height="960" data-fps="30" data-no-timeline="true">'+''.join(parts)+'</div></body></html>'
    return files

def render(s,out):
    h=runtime(s); n=s['end']-s['start']; project=out/'project'; assets=project/'assets';assets.mkdir(parents=True)
    with Image.open(s['asset']) as im:
        im=im.convert('RGB');w,v=im.size
        boxes=[(w//2,0,w,v//2),(w//2,v//2,w,v)] if s['scene']=='compute_flash' else [(0,v//2,w//2,v),(0,0,w//2,v//2)]
        for name,box in zip(('upper','lower'),boxes):im.crop(box).save(assets/(name+'.jpg'),quality=94)
    shutil.copyfile(s['font'],assets/'font.ttc');shutil.copyfile(h['gsap'],assets/'gsap.min.js')
    def ff(*args):subprocess.run(['ffmpeg','-nostdin','-v','error','-threads','1',*args],check=True)
    ff('-ss',str(s['start']/FPS),'-i',s['source'],'-an','-vf','crop=iw*0.78:ih*0.62:iw*0.11:ih*0.26,scale=270:336:force_original_aspect_ratio=increase,crop=270:336','-frames:v',str(n),'-c:v','libx264','-threads','2','-pix_fmt','yuv420p',str(assets/'presenter.mp4'))
    files=author_project(s) if 'hf_program' in s else {'index.html':compile_html(s)}
    for name,content in files.items():
        f=project/name;f.parent.mkdir(parents=True,exist_ok=True);f.write_text(content,encoding='utf-8')
    home=out/'home';home.mkdir();env={'PATH':os.environ.get('PATH','/usr/bin:/bin'),'HOME':str(home),'LANG':'C.UTF-8','HYPERFRAMES_NO_TELEMETRY':'1','DO_NOT_TRACK':'1','PUPPETEER_EXECUTABLE_PATH':h['browser'],'CHROME_PATH':h['browser'],'HYPERFRAMES_BROWSER_PATH':h['browser'],'CI':'1'}
    def cli(args,log):
        p=subprocess.run([h['node'],h['entry'],*args],cwd=project,env=env,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=145)
        (out/(log+'.stdout')).write_bytes(p.stdout);(out/(log+'.stderr')).write_bytes(p.stderr)
        if p.returncode:raise RuntimeError(f'HyperFrames {log} failed: '+p.stderr[-1800:].decode(errors='replace'))
        return p.stdout
    version=cli(['--version'],'version').decode().strip()
    if VERSION != version:raise ValueError('unexpected HF version: '+version)
    lint=json.loads(cli(['lint','.','--json'],'lint'))
    if lint.get('errorCount')!=0:raise ValueError('HF lint failed')
    if s.get('compile_only') is True:
        if 'hf_program' not in s:raise ValueError('compile only requires an authored program')
        return {'schema':'director-hf-compile/v1','route':s['route'],'project_sha256':digest(project/'index.html'),'project_files':{str(f.relative_to(project)):digest(f) for f in sorted(project.rglob('*')) if f.is_file()},'program_sha256':s['program_sha256'],'version':version,'status':'lint_pass_browser_not_checked','promotion_allowed':False}
    check=json.loads(cli(['check','.','--json'],'check'))
    if lint.get('errorCount')!=0 or check.get('ok') is not True or check.get('browserSkipped') is not False:raise ValueError('HF quality check failed')
    silent=out/'hf-render.mp4'
    cli(['render','--output',str(silent),'--fps','30','--workers','1','--low-memory-mode','--no-best-effort','--quality','draft'],'render')
    # Same production audio encoder and source slice as baseline. No changes to speech.
    ff('-i',str(silent),'-ss',str(s['start']/FPS),'-i',s['source'],'-map','0:v:0','-map','1:a:0','-t',str(n/FPS),'-c:v','copy','-c:a','aac','-b:a','128k','-movflags','+faststart',str(out/'candidate.mp4'))
    runtime(s)
    (out/'hyperframes-receipt.json').write_text(json.dumps({'version':version,'project_sha256':digest(project/'index.html'),'runtime':s['hyperframes'],'provider_video_sha256':digest(silent),'candidate_sha256':digest(out/'candidate.mp4'),'promotion_allowed':False},indent=2))
