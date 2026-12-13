"""Bounded REA-style discriminator: global affine motion versus local motion.
Does not infer the author's actual software, semantic causality, or quality.
"""
import hashlib,json,sys
from pathlib import Path
import cv2
import numpy as np
cv2.setNumThreads(1)
cv2.setRNGSeed(1)

def measure(path, expected):
    def digest(): return hashlib.sha256(path.read_bytes()).hexdigest()
    if path.stat().st_size>4<<20 or digest()!=expected: raise ValueError('clip binding mismatch')
    cap=cv2.VideoCapture(str(path)); prev=None; residuals=[]; independent=0; samples=0; i=0
    try:
        fps=cap.get(cv2.CAP_PROP_FPS)
        if not 1<=fps<=120: raise ValueError('invalid fps')
        stride=max(1,round(fps/5))
        while i<1800 and samples<120:
            ok,im=cap.read()
            if not ok: break
            i+=1
            if (i-1)%stride: continue
            # Remove bottom captions and top headline; presenter inset may remain.
            g=cv2.cvtColor(cv2.resize(im,(270,480),interpolation=cv2.INTER_AREA),cv2.COLOR_BGR2GRAY)[96:350,8:262]
            samples+=1
            if prev is not None:
                pts=cv2.goodFeaturesToTrack(prev,250,0.01,5)
                if pts is not None and len(pts)>=12:
                    nxt,st,_=cv2.calcOpticalFlowPyrLK(prev,g,pts,None)
                    if nxt is not None and st is not None:
                        a=pts[st.ravel()==1].reshape(-1,2); b=nxt[st.ravel()==1].reshape(-1,2)
                        if len(a)>=12:
                            M,mask=cv2.estimateAffinePartial2D(a,b,method=cv2.RANSAC,ransacReprojThreshold=1.5)
                            if M is not None and mask is not None and mask.sum()>=8:
                                predicted=a@M[:,:2].T+M[:,2]
                                err=np.linalg.norm(predicted-b,axis=1)
                                residuals.append(float(np.median(err)))
                                # Non-global tracks can also be caused by cuts,
                                # occlusions, parallax or tracking errors.
                                if np.mean(err>2)>=.25: independent+=1
            prev=g
    finally:cap.release()
    if samples<2 or digest()!=expected: raise ValueError('incomplete or changed clip')
    return {'schema':'director-mechanism-motion/v1','video_sha256':expected,'samples':samples,'valid_pairs':len(residuals),'non_global_pairs':independent,'median_residual_milli':round(1000*np.median(residuals)) if residuals else 0,'inference':'non_global_motion_observed' if independent else 'insufficient_to_reject_global_warp','promotion_allowed':False}
if __name__=='__main__':
    r=json.load(sys.stdin);print(json.dumps(measure(Path(r['path']),r['sha256']),sort_keys=True,separators=(',',':')))
