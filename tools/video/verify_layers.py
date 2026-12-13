"""Decoded pixel geometry verifier, independent of renderer code."""
import cv2,numpy as np
from director_cache import sha,read,require
PROGRAM='packaging-compare/v1'

def measure(img):
    a=img[245:412,330:474];b,g,r=cv2.split(a)
    out=[]
    for m in [(b>145)&(g>145)&(r<95),(r>165)&(g>105)&(b<100)]:
        n,labels,stats,centers=cv2.connectedComponentsWithStats(m.astype(np.uint8),8)
        if n<=1:return None
        k=1+int(np.argmax(stats[1:,4]));area=int(stats[k,4])
        if area<250:return None
        out.append({'y':round(float(centers[k,1])+245,2),'area':area})
    return {'moving':out[0],'anchor':out[1]}

def check_rows(rows):
    vals=[r['measurement'] for r in rows]
    if len(vals)!=5 or not all(v is not None for v in vals):return False,{}
    moving=[v['moving']['y'] for v in vals];anchor=[v['anchor']['y'] for v in vals]
    metrics=dict(moving_displacement_px=round(moving[-1]-moving[0],2),anchor_range_px=round(max(anchor)-min(anchor),2),initial_gap_px=round(anchor[0]-moving[0],2),final_gap_px=round(anchor[-1]-moving[-1],2))
    return metrics['moving_displacement_px']>=45 and metrics['anchor_range_px']<=3 and 15<=metrics['final_gap_px']<=50 and all(a<=b+2 for a,b in zip(moving,moving[1:])),metrics

def verify(plan,video):
    ph,vh=sha(plan),sha(video);p=read(plan);cap=cv2.VideoCapture(str(video));records=[]
    try:
        for s in p['shots']:
            if s.get('scene_program')!=PROGRAM:continue
            rows=[]
            for q in (.22,.40,.58,.82,.94):
                f=s['start']+round((s['end']-s['start']-1)*q);cap.set(cv2.CAP_PROP_POS_FRAMES,f);ok,im=cap.read();m=measure(im) if ok else None
                rows.append(dict(frame=f,measurement=m))
            passed,metrics=check_rows(rows)
            records.append(dict(shot=s['shot_id'],samples=rows,metrics=metrics,status='passed' if passed else 'review_required'))
    finally:cap.release()
    require(sha(plan)==ph and sha(video)==vh,'input changed')
    return dict(schema='experimental.layer-geometry/v1',plan_sha256=ph,video_sha256=vh,records=records,status='passed' if records and all(r['status']=='passed' for r in records) else 'review_required',promotion_allowed=False,limitations=['Five frames per shot; same recording, not independent transfer. Color geometry does not validate template mechanism or semantic quality.'])
