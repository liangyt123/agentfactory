"""Measure a circular inset from decoded frames, fit held-out motion, and render on new inputs.

The ROI/radius/frame interval is a research hypothesis supplied by the caller,
not automatic template discovery. Motion of content inside the circle, blur and
flash effects are intentionally excluded. No reference pixels in output.
"""
import argparse
import json
import math
from pathlib import Path
import subprocess
import time
import cv2
import numpy as np
from experiment_protocol import sha, digest, require, write_new, compare, transfer_gate, compose

cv2.setNumThreads(1)


def detect(frame, roi, radius, threshold=24):
    x,y,w,h = roi
    gray = cv2.cvtColor(frame[y:y+h,x:x+w],cv2.COLOR_BGR2GRAY)
    cs = cv2.HoughCircles(cv2.medianBlur(gray,5),cv2.HOUGH_GRADIENT,1.5,100,
                          param1=100,param2=threshold,minRadius=radius[0],maxRadius=radius[1])
    require(cs is not None and len(cs[0]) == 1,'circle missing or ambiguous')
    a,b,r = (float(v) for v in cs[0][0]); return [a+x,b+y,r]


def measure(video,start,end,roi,radius):
    cap=cv2.VideoCapture(str(video)); cap.set(cv2.CAP_PROP_POS_FRAMES,start)
    size=[int(cap.get(cv2.CAP_PROP_FRAME_WIDTH)),int(cap.get(cv2.CAP_PROP_FRAME_HEIGHT))]
    require(float(cap.get(cv2.CAP_PROP_FPS)) == 30 and 0<=start<end and end-start<=300 and
            0<=roi[0]<roi[0]+roi[2]<=size[0] and 0<=roi[1]<roi[1]+roi[3]<=size[1], 'unsupported reference profile')
    rows=[]
    try:
        for i in range(start,end):
            ok,im=cap.read(); require(ok,'incomplete decode')
            rows.append(detect(im,roi,radius))
    finally: cap.release()
    return size,np.array(rows)


def basis(name,t,shape):
    if name=='linear': return np.maximum(1-t/shape,0)
    if name=='smoothstep':
        u=np.clip(t/shape,0,1);return 1-u*u*(3-2*u)
    if name=='exponential':return np.exp(-t/shape)
    if name=='power_ease_out':return np.maximum(1-t/shape,0)**3
    raise ValueError('unknown motion hypothesis')


def fit(rows,train,name):
    t=np.arange(len(rows),dtype=float)
    # Independent x and y rates: a distinct trajectory hypothesis. Radius is
    # constant and estimated from training data only.
    params=[]; pred=[]
    for axis in (0,1):
        best=None
        for shape in np.linspace(.25,25,100):
            design=np.stack([np.ones_like(t),basis(name,t,shape)],axis=1)
            co=np.linalg.lstsq(design[train],rows[train,axis],rcond=None)[0]
            y=design@co; error=float(np.mean((y[train]-rows[train,axis])**2))
            if best is None or error<best[0]:best=(error,float(shape),co.tolist(),y)
        params.append(dict(shape_frames=best[1],offset=best[2][0],amplitude=best[2][1]));pred.append(best[3])
    r=float(np.median(rows[train,2]));pred.append(np.full(len(t),r))
    return dict(family=name,axes=params,radius=r,last_frame=len(rows)-1),np.stack(pred,axis=1)


def evaluate_motion(model,t,width):
    return [float((p['offset']+p['amplitude']*basis(model['family'],np.array(t),p['shape_frames']))*width)
            for p in model['axes']]+[model['radius']*width]


def cover(im,w,h):
    scale=max(w/im.shape[1],h/im.shape[0]); a=cv2.resize(im,(math.ceil(im.shape[1]*scale),math.ceil(im.shape[0]*scale)))
    y=(a.shape[0]-h)//2;x=(a.shape[1]-w)//2;return a[y:y+h,x:x+w].copy()


def circle(im,face,cx,cy,r):
    # Integer pixel rounding, antialiased rim. Caller supplies unrelated imagery.
    x,y,R=round(cx),round(cy),round(r);d=2*R+1
    face=cover(face,d,d);mask=np.zeros((d,d),np.uint8);cv2.circle(mask,(R,R),R,255,-1,lineType=cv2.LINE_AA)
    a=max(0,x-R);b=max(0,y-R);c=min(im.shape[1],x+R+1);e=min(im.shape[0],y+R+1)
    if a<c and b<e:
        u,v=a-x+R,b-y+R; m=mask[v:v+e-b,u:u+c-a,None].astype(np.float32)/255
        im[b:e,a:c]=(im[b:e,a:c]*(1-m)+face[v:v+e-b,u:u+c-a]*m).astype(np.uint8)
    cv2.circle(im,(x,y),R,(220,220,220),2,lineType=cv2.LINE_AA)
    return im


def render_transfer(video,bg,out,model,frames=60):
    W,H=576,1024
    cap=cv2.VideoCapture(str(video)); base=cv2.imread(str(bg));require(base is not None,'missing background')
    base=cover(base,W,H);base=cv2.GaussianBlur(base,(0,0),5)
    proc=subprocess.Popen(['ffmpeg','-v','error','-n','-f','rawvideo','-pix_fmt','bgr24','-s',f'{W}x{H}','-r','30','-i','-',
        '-an','-c:v','libx264','-threads','2','-preset','veryfast','-crf','18','-pix_fmt','yuv420p',str(out)],stdin=subprocess.PIPE)
    start=time.perf_counter()
    try:
        for i in range(frames):
            ok,f=cap.read();require(ok,'transfer source too short')
            f=cover(f,W,H);face=f[130:690,25:551]
            cx,cy,r=evaluate_motion(model,min(i,model['last_frame']),W)
            proc.stdin.write(circle(base.copy(),face,cx,cy,r).tobytes())
        proc.stdin.close();require(proc.wait()==0,'render failed')
    finally:
        cap.release()
        if proc.poll() is None: proc.kill();proc.wait()
    elapsed=time.perf_counter()-start
    # Detect circle in the encoded result with a separate detector from the
    # compositor; test ALL frames. This is geometric, not perceptual acceptance.
    cap=cv2.VideoCapture(str(out));errors=[];count=0;missing=[]
    while True:
        ok,f=cap.read()
        if not ok:break
        want=evaluate_motion(model,min(count,model['last_frame']),W)
        try: got=detect(f,(0,250,W,450),(130,162),40);errors.append(float(np.linalg.norm(np.array(got)-want)))
        except ValueError: missing.append(count)
        count+=1
    cap.release()
    require(count==frames and not missing,'transfer measurement incomplete: '+str(missing))
    return dict(input_sha256=digest([sha(video),sha(bg)]),output_sha256=sha(out),frames=frames,decoded_frames=count,
                max_error=max(errors),mean_error=float(np.mean(errors)),render_seconds=elapsed,
                tool_sha256=sha(__file__))


def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument('--reference',type=Path,required=True);p.add_argument('--output',type=Path,required=True)
    p.add_argument('--start',type=int,required=True);p.add_argument('--end',type=int,required=True);p.add_argument('--roi',nargs=4,type=int,required=True);p.add_argument('--radius',nargs=2,type=int,required=True)
    p.add_argument('--case',nargs=2,type=Path,action='append',required=True);a=p.parse_args();require(len(a.case)==2,'exactly two transfer cases')
    a.output.mkdir(parents=True,exist_ok=False);refhash=sha(a.reference);size,obs=measure(a.reference,a.start,a.end,a.roi,a.radius)
    train=list(range(0,len(obs),2));test=list(range(1,len(obs),2)); require(len(test)>=4 and len(obs)<=60,'reference must provide 8..60 measured frames')
    # This demonstrator is scoped to the 9:16 / 576x1024 output geometry.
    require(size == [576,1024], 'reference must match the supported 576x1024 profile')
    # Normalize all coordinates to width, so tolerance has consistent units.
    rows=obs/size[0];models={};pred={}
    # Initial hypothesis (linear) followed by alternative branches. Only train
    # residual triggers additional branches; the held-out scores are not fed back.
    branches=['linear'];m,v=fit(rows,train,'linear');models['linear']=m;pred['linear']=v.tolist()
    train_error=float(np.sqrt(np.mean(np.sum((v[train]-rows[train])**2,axis=1))))
    if train_error>0.008:branches+=['smoothstep','exponential','power_ease_out']
    else:branches+=['exponential']
    for k in branches[1:]:m,v=fit(rows,train,k);models[k]=m;pred[k]=v.tolist()
    report=compare(rows.tolist(),train,test,pred,'linear',.015,.20)
    report.update(reference_sha256=refhash,reference_frame_range=[a.start,a.end],reference_size=size,observations_px=obs.tolist(),
                  train_frames=[a.start+i for i in train],holdout_frames=[a.start+i for i in test],models=models,branches=branches,
                  initial_train_rmse=train_error, tool_sha256=sha(__file__),protocol_sha256=sha(Path(__file__).with_name('experiment_protocol.py')))
    write_new(a.output/'fit.json',report)
    if report['status']!='measurement_passed':raise SystemExit(2)
    model=models[report['selected']];cases=[]
    for i,(video,bg) in enumerate(a.case):
        require(sha(video)!=refhash and sha(bg)!=refhash,'reference is not transfer material')
        cases.append(render_transfer(video,bg,a.output/f'transfer-{i+1}.mp4',model))
    gate=transfer_gate(report,refhash,sha(__file__),cases,8.0)
    skill=dict(schema='experimental-motion-skill/v1',scope='circular inset center and radius only',model=model,
               evidence_sha256=sha(a.output/'fit.json'),tool_sha256=sha(__file__),gate=gate,
               limitations=['ROI and effect chosen by researcher. No original editor or parameters recovered.',
                            'No rotation, background blur matching, semantic, audio or whole-template validation.',
                            'Transfer clips are silent geometry demonstrations; not production videos.'])
    write_new(a.output/'skill-candidate.json',skill)
    # Sequential composition identity: two independent transfers are not yet
    # evidence of compositional correctness. Decode the actual concatenation.
    if gate['status']=='experimental_skill_candidate':
        h=sha(a.output/'skill-candidate.json');spans=[dict(start=0,end=60,skill_sha256=h),dict(start=60,end=120,skill_sha256=h)]
        key=compose(spans,120); target=a.output/'composition.mp4'
        # Both children come from the same fixed encoder profile. Stream copy
        # avoids changing the measured geometry; verify the actual decoded frames.
        concat=a.output/'concat.txt';concat.write_text("file transfer-1.mp4\nfile transfer-2.mp4\n",encoding='ascii')
        started=time.perf_counter()
        subprocess.run(['ffmpeg','-v','error','-n','-f','concat','-safe','1','-i',str(concat),
            '-map','0:v:0','-c:v','copy',str(target)],check=True)
        compose_seconds=time.perf_counter()-started
        def frame_digest(path):
            raw=subprocess.check_output(['ffmpeg','-v','error','-xerror','-i',str(path),'-map','0:v:0','-f','framemd5','-'])
            return [line.split(b',')[-1].strip().decode('ascii') for line in raw.splitlines() if not line.startswith(b'#')]
        require(frame_digest(target)==frame_digest(a.output/'transfer-1.mp4')+frame_digest(a.output/'transfer-2.mp4'), 'composition changed decoded frames')
        subprocess.run(['ffmpeg','-v','error','-xerror','-i',str(target),'-f','null','-'],check=True)
        cap=cv2.VideoCapture(str(target));count=0;errors=[]
        while True:
            ok,im=cap.read()
            if not ok:break
            want=evaluate_motion(model,min(count%60,model['last_frame']),576)
            got=detect(im,(0,250,576,450),(130,162),40);errors.append(float(np.linalg.norm(np.array(got)-want)));count+=1
        cap.release();require(count==120 and max(errors)<=8,'composition geometry failed')
        write_new(a.output/'composition.json',dict(spans=spans,key=key,decoded_frames=count,max_error=max(errors),video_sha256=sha(target),decoded_frame_hashes_equal=True,compose_seconds=compose_seconds,promotion_allowed=False))
    if gate['status']!='experimental_skill_candidate':raise SystemExit(2)
    print(json.dumps(dict(selected=report['selected'],baseline_px=report['holdout_baseline_rmse']*size[0],
        selected_px=report['holdout_selected_rmse']*size[0],gate=gate),indent=2))


if __name__=='__main__':main()
