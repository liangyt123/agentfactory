"""Independent decoded-image checks for collage motion, backing stability and occlusion.
Image matching is scoped to this card layout; not an aesthetic or semantic gate.
"""
from pathlib import Path
import cv2,numpy as np
from director_cache import read,sha,require

def locate(im,patch):
    area=im[180:690];g=cv2.cvtColor(area,cv2.COLOR_BGR2GRAY);p=cv2.cvtColor(patch,cv2.COLOR_BGR2GRAY)
    if p.std()<8:return None
    _,score,_,(x,y)=cv2.minMaxLoc(cv2.matchTemplate(g,p,cv2.TM_CCOEFF_NORMED))
    return dict(x=x,y=y+180,score=round(float(score),3))

def error(a,b):return float(np.abs(a.astype(np.float32)-b.astype(np.float32)).mean())
def inspect(frames,back,front):
    # Use interior image patches, not renderer positions/keyframe function. The
    # early overlap contains backing image; after ingress it must be foreground.
    back=cv2.resize(back,(324,216),interpolation=cv2.INTER_AREA);front=cv2.resize(front,(324,216),interpolation=cv2.INTER_AREA)
    bp=back[40:100,90:150];fp=front[65:125,30:90]
    a=[locate(f,bp) for f in frames];b=[locate(f,fp) for f in frames[1:]]
    if any(v is None for v in a+b):return False,{'reason':'ambiguous texture'}
    # x=236..278, y=390..422 lies in both settled cards. Early back origin (3,225), late front (193,366).
    region=lambda f:f[390:422,236:278]
    backpatch=back[165:197,233:275];frontpatch=front[24:56,43:85]
    be=error(region(frames[0]),backpatch);bf=error(region(frames[0]),frontpatch)
    fe=error(region(frames[-1]),frontpatch);fb=error(region(frames[-1]),backpatch)
    metrics=dict(back_positions=a,front_positions=b,front_travel_px=b[0]['x']-b[-1]['x'],back_range_px=max(v['x'] for v in a)-min(v['x'] for v in a),back_y_range_px=max(v['y'] for v in a)-min(v['y'] for v in a),early_back_mae=round(be,2),early_front_mae=round(bf,2),late_front_mae=round(fe,2),late_back_mae=round(fb,2))
    passed=all(v['score']>=.75 for v in a+b) and metrics['front_travel_px']>=35 and metrics['back_range_px']<=3 and metrics['back_y_range_px']<=3 and be<18 and fe<18 and be+6<bf and fe+6<fb
    return passed,metrics

def verify(plan,video):
    ph,vh=sha(plan),sha(video);p=read(plan);cap=cv2.VideoCapture(str(video));records=[]
    try:
        for s in p['shots']:
            if not s.get('collage'):continue
            idx=[s['start']+round((s['end']-s['start']-1)*u) for u in (.12,.30,.47,.85)]
            frames=[]
            for i in idx:
                cap.set(cv2.CAP_PROP_POS_FRAMES,i);ok,f=cap.read();require(ok,'collage frame unavailable');frames.append(f)
            imgs=[cv2.imread(str(Path(plan).parent/p['assets'][k]['path'])) for k in s['collage']]
            require(all(x is not None for x in imgs),'collage asset unavailable')
            passed,metrics=inspect(frames,*imgs);records.append(dict(shot=s['shot_id'],frames=idx,metrics=metrics,status='passed' if passed else 'review_required'))
    finally:cap.release()
    require(sha(plan)==ph and sha(video)==vh,'input changed')
    return dict(schema='experimental.spatial-layer-review/v1',plan_sha256=ph,video_sha256=vh,records=records,status='passed' if records and all(r['status']=='passed' for r in records) else 'review_required',promotion_allowed=False,limitations=['Four sampled frames per scene; image correlation and occlusion, not template mechanism or editorial quality.'])
