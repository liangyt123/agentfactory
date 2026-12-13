"""Trusted technical transition fixture renderer and independent decoded-pixel measurement.
Synthetic fixtures are deliberately not editorial or independent real-media approval.
"""
import argparse, json, sys, subprocess, math
from pathlib import Path
sys.path.insert(0,str(Path(__file__).resolve().parent))
import cv2
import numpy as np
from director_cache import sha, require
from spatial_layers import reveal, valid_profile

N=10 # preceding original frame + nine-frame production wipe
W,H=540,960

def patterns(seed):
    rng=np.random.default_rng(seed)
    tex=cv2.resize(rng.integers(-25,26,(24,14)).astype(np.float32),(W,H),interpolation=cv2.INTER_NEAREST)
    # Distinct luminance/chroma classes and different spatial textures per seed.
    ca=np.array([25,55,195] if seed%2 else [35,195,35],np.float32)
    cb=np.array([195,55,25] if seed%2 else [185,35,185],np.float32)
    a=np.clip(ca+tex[:,:,None],0,255).astype(np.uint8)
    b=np.clip(cb-tex[:,:,None],0,255).astype(np.uint8)
    return a,b,ca,cb

def render(path,seed,profile):
    a,b,_,_=patterns(seed)
    # Same renderer and timing as Director: previous frame then wipe progress 1/9..1.
    frames=[reveal(a,b,i/(N-1),profile) for i in range(N)]
    subprocess.run(['ffmpeg','-v','error','-n','-f','rawvideo','-pix_fmt','bgr24','-s',f'{W}x{H}','-r','30','-i','-','-an','-c:v','libx264','-threads','1','-preset','ultrafast','-crf','22','-pix_fmt','yuv420p','-video_track_timescale','90000',str(path)],input=b''.join(f.tobytes() for f in frames),check=True,timeout=30)

def measure(path,seed,pace):
    a,b,ca,cb=patterns(seed);before=sha(path);cap=cv2.VideoCapture(str(path));areas=[];deltas=[];ends=[]
    try:
        require(cap.isOpened() and cap.get(cv2.CAP_PROP_FPS)==30,'decode or clock unavailable')
        while True:
            ok,f=cap.read()
            if not ok:break
            require(f.shape==a.shape and len(areas)<N,'unexpected decoded frame')
            v=f.astype(np.float32)
            new=np.sum((v-cb)**2,axis=2)<np.sum((v-ca)**2,axis=2)
            areas.append(float(new.mean()));deltas.append(float(new[:,:W//4].mean()-new[:,-W//4:].mean()))
            ends.append(float(np.abs(v-(a if len(areas)==1 else b)).mean()))
    finally:cap.release()
    require(len(areas)==N and sha(path)==before,'incomplete or mutated decoded output')
    # Desired *coverage* curve is explicitly chosen before evaluation. Not fitted to the renderer.
    t=np.linspace(0,1,N);goal=t if pace=='linear' else (t*t*(3-2*t) if pace=='eased' else t**4*(35-84*t+70*t*t-20*t**3))
    error=float(np.mean(np.abs(np.array(areas)-goal)))
    passed=areas[0]<.01 and areas[-1]>.99 and ends[0]<10 and ends[-1]<10 and all(x<=y+.01 for x,y in zip(areas,areas[1:])) and min(deltas[4:6])>.60
    return dict(video_sha256=before,frames=N,passed=bool(passed),loss=round(error*100000),coverage=areas,spatial_separation=deltas,endpoint_mae=[ends[0],ends[-1]])

def main():
    p=argparse.ArgumentParser();p.add_argument('action',choices=('render','measure'));p.add_argument('--output',required=True,type=Path);p.add_argument('--seed',required=True,type=int);p.add_argument('--pace',required=True,choices=('linear','eased','slow_ease'));p.add_argument('--profile',required=True);a=p.parse_args()
    require(0<=a.seed<2**31 and valid_profile(a.profile),'invalid fixture identity/profile')
    if a.action=='render':render(a.output,a.seed,a.profile)
    print(json.dumps(measure(a.output,a.seed,a.pace),allow_nan=False))
if __name__=='__main__':
    # Running with -I requires explicit trusted sibling path before imports; CLI wrapper supplies it.
    main()
