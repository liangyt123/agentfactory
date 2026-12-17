"""Bounded factorial research: actual production wipe and caption primitives.
A synthetic pre-overlay arm is a negative control, never a production option.
No catalog mutation, no editorial or real-media qualification.
"""
import json
import sys
import subprocess
from pathlib import Path
sys.path.insert(0,str(Path(__file__).resolve().parent))
import cv2
import numpy as np
import director_render as dr
from director_cache import require,sha,read,digest
from director_runtime import atomic
from director_skill_probe import patterns,N,W,H
from director_audit import glyph_coverage
from spatial_layers import reveal,valid_profile

ARMS={'smooth-post':('smooth-v1','post'),'curve-post':('curve-v1-320-500-680','post'),
      'smooth-pre':('smooth-v1','pre'),'curve-pre':('curve-v1-320-500-680','pre')}
BASE='smooth-post'


def inputs(seed,font):
    dr.W,dr.FONT=W,Path(font)
    a,b,ca,cb=patterns(seed)
    old=dr.overlay('旧画面仍在转场' if seed%2 else '之前的内容还未退出')
    new=dr.overlay('当前内容' if seed%2 else '新的论点')
    mask=lambda o:(o[1][:,:,0]>.8)&(o[0].min(axis=2)>235)
    newmask=mask(new);oldonly=mask(old)&~cv2.dilate((new[1][:,:,0]>.05).astype(np.uint8),np.ones((5,5),np.uint8)).astype(bool)
    require(newmask.sum()>100 and oldonly.sum()>100,'ambiguous glyph control')
    return a,b,ca,cb,old,new,newmask,oldonly


def render(path,seed,arm,font):
    profile,order=ARMS[arm]
    return render_profile(path,seed,profile,font,order)


def render_profile(path,seed,profile,font,order='post'):
    require(valid_profile(profile) and order in ('pre','post'),'invalid joint mechanism')
    a,b,_,_,old,new,_,_=inputs(seed,font)
    old_img=a.copy();dr.blend(old_img,old,y=810)
    new_img=b.copy();dr.blend(new_img,new,y=810)
    frames=[old_img]
    for i in range(1,N):
        if order=='pre':f=reveal(old_img,new_img,i/(N-1),profile)
        else:
            f=reveal(a,b,i/(N-1),profile);dr.blend(f,new,y=810)
        frames.append(f)
    subprocess.run(['ffmpeg','-v','error','-n','-f','rawvideo','-pix_fmt','bgr24','-s',f'{W}x{H}','-r','30','-i','-','-an','-c:v','libx264','-threads','1','-preset','ultrafast','-crf','22','-pix_fmt','yuv420p',str(path)],input=b''.join(f.tobytes() for f in frames),check=True,timeout=30)


def measure(path,seed,font,pace='linear'):
    a,b,ca,cb,_,_,mask,ghost=inputs(seed,font);before=sha(path)
    cap=cv2.VideoCapture(str(path));areas=[];vis=[];old=[];spatial=[]
    try:
        require(cap.isOpened() and cap.get(cv2.CAP_PROP_FPS)==30,'invalid decoded stream')
        while True:
            ok,f=cap.read()
            if not ok:break
            require(f.shape==a.shape and len(areas)<N,'invalid decoded frame')
            v=f[:800].astype(np.float32);area=(np.sum((v-cb)**2,axis=2)<np.sum((v-ca)**2,axis=2))
            areas.append(float(area.mean()));spatial.append(float(area[:,:W//4].mean()-area[:,-W//4:].mean()))
            if len(areas)>1:
                vis.append(glyph_coverage(f,mask));old.append(float((f[810:910].min(axis=2)>175)[ghost].mean()))
    finally:cap.release()
    require(len(areas)==N and before==sha(path),'incomplete/mutated evidence')
    t=np.linspace(0,1,N)
    require(pace in ('linear','eased','slow_ease'),'invalid target pace')
    goal=t if pace=='linear' else (t*t*(3-2*t) if pace=='eased' else t**4*(35-84*t+70*t*t-20*t**3))
    loss=round(float(np.abs(np.array(areas)-goal).mean())*100000)
    geometry=areas[0]<.01 and areas[-1]>.99 and all(x<=y+.01 for x,y in zip(areas,areas[1:])) and min(spatial[4:6])>.60
    caption=min(vis)>=.85 and max(old)<=.10
    return dict(video_sha256=before,frames=N,passed=bool(geometry and caption),loss=loss,geometry_passed=bool(geometry),caption_passed=bool(caption),coverage=areas,glyph_coverage=vis,old_glyph_fraction=old)


def suite(path):
    s=read(path);require(set(s)=={'development','holdout'},'invalid suite')
    d,h=s['development'],s['holdout'];require(type(d) is list and type(h) is list and 2<=len(d)<=4 and 2<=len(h)<=4,'invalid suite size')
    require(all(type(x) is int and 0<=x<2**31 for x in d+h) and len(set(d+h))==len(d+h),'reused fixture seed')
    return s


def pairs(out,group,seeds,arms,font,create):
    folder=out/group
    if create:folder.mkdir(mode=0o700,exist_ok=False)
    result={}
    for arm in arms:
        require(arm in ARMS,'unregistered arm')
        result[arm]=[]
        for seed in seeds:
            p=folder/f'{arm}-{seed}.mp4'
            if create:render(p,seed,arm,font)
            result[arm].append(dict(id=str(seed),**measure(p,seed,font)))
    return result


def stage(name,s):
    out=Path(s['output']);font=Path(s['font']);data=suite(s['suite'])
    require(s['suite_sha256']==sha(s['suite']) and s['font_sha256']==sha(font),'immutable inputs changed')
    require(s['promotion_allowed'] is False,'not an admission workflow')
    if name=='joint-develop':
        rows=pairs(out,'development',data['development'],ARMS,font,True)
        atomic(out/'development.json',rows);s['development']=rows
    elif name=='joint-holdout':
        selected=s['selected'];require(selected in ARMS,'unknown selection')
        arms=list(dict.fromkeys([BASE,selected]));rows=pairs(out,'holdout',data['holdout'],arms,font,True)
        atomic(out/'holdout.json',rows);s['holdout']=rows
    elif name=='joint-reconcile':
        require(pairs(out,'development',data['development'],ARMS,font,False)==s['development'],'development replay mismatch')
        arms=list(dict.fromkeys([BASE,s['selected']]));require(pairs(out,'holdout',data['holdout'],arms,font,False)==s['holdout'],'holdout replay mismatch')
        s['replayed']=True
    else:raise ValueError('unregistered joint stage')
    require(s['suite_sha256']==sha(s['suite']) and s['font_sha256']==sha(font),'immutable inputs changed during experiment')
    return s

if __name__=='__main__':
    require(len(sys.argv)==2,'stage required');print(json.dumps(stage(sys.argv[1],json.load(sys.stdin)),allow_nan=False))
