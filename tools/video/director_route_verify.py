"""Decode actual encoded prototype; only diagnostic metrics, not art approval."""
import hashlib,json,subprocess,sys
import cv2
import numpy as np
from pathlib import Path
cv2.setNumThreads(1)
def verify(s):
    p=Path(s['path'])
    if hashlib.sha256(p.read_bytes()).hexdigest()!=s['sha256']:raise ValueError('output hash mismatch')
    cap=cv2.VideoCapture(str(p));prev=None;motion=[];edges=[];frames=0
    try:
        if round(cap.get(cv2.CAP_PROP_FPS),3)!=30:raise ValueError('bad fps')
        while True:
            ok,f=cap.read()
            if not ok:break
            if f.shape!=(960,540,3):raise ValueError('bad shape')
            frames+=1
            if frames>150:raise ValueError('too many frames')
            if (frames-1)%6:continue
            g=cv2.cvtColor(cv2.resize(f,(270,480),interpolation=cv2.INTER_AREA),cv2.COLOR_BGR2GRAY)[144:405,8:262]
            edges.append(float(np.mean(cv2.Canny(g,50,140)>0)))
            if prev is not None:motion.append(float(np.mean(cv2.absdiff(g,prev))))
            prev=g
    finally:cap.release()
    if frames!=s['frames']:raise ValueError('incomplete decode')
    pcm=subprocess.check_output(['ffmpeg','-v','error','-nostdin','-i',str(p),'-map','0:a:0','-f','s16le','-acodec','pcm_s16le','-'])
    if not pcm:raise ValueError('no audio')
    return {'schema':'director-route-verify/v1','video_sha256':s['sha256'],'audio_pcm_sha256':hashlib.sha256(pcm).hexdigest(),'frames':frames,'median_frame_delta':round(float(np.median(motion)),4),'median_edge_density':round(float(np.median(edges)),4)}
if __name__=='__main__':print(json.dumps(verify(json.load(sys.stdin)),sort_keys=True))
