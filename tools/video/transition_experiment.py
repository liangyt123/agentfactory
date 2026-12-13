"""Actual encode/decode test of the moving boundary on unrelated visual patterns.
No source template available; this is a transfer experiment for a candidate mechanism.
"""
import argparse, json, subprocess
from pathlib import Path
import cv2,numpy as np
from spatial_layers import reveal
from director_cache import sha

def test_case(out, seed, case):
    h,w=360,202; rng=np.random.default_rng(seed); yy,xx=np.ogrid[:h,:w]
    # Distinct red/blue or green/magenta images, independently varying texture.
    tex=np.repeat(np.repeat(rng.integers(-24,25,(18,11)),20,0),20,1)[:h,:w]
    ca,cb=([30,55,195],[195,55,30]) if case==0 else ([35,195,35],[185,40,185])
    a=np.uint8(np.clip(np.array(ca)[None,None,:]+tex[:,:,None],0,255));b=np.uint8(np.clip(np.array(cb)[None,None,:]-tex[:,:,None],0,255))
    n=15; frames=[reveal(a,b,i/(n-1)) for i in range(n)];p=out/f'transfer-{case+1}.mp4'
    subprocess.run(['ffmpeg','-v','error','-n','-f','rawvideo','-pix_fmt','bgr24','-s',f'{w}x{h}','-r','30','-i','-','-an','-c:v','libx264','-threads','1','-crf','19','-pix_fmt','yuv420p',str(p)],input=b''.join(f.tobytes() for f in frames),check=True)
    cap=cv2.VideoCapture(str(p));areas=[];left=[];right=[];endpoint=[]
    while True:
        ok,f=cap.read()
        if not ok:break
        # Independent nearest-color classification; no access to renderer mask/curve.
        dist=lambda c:np.sum((f.astype(np.float32)-np.array(c,dtype=np.float32))**2,axis=2)
        new=dist(cb)<dist(ca);areas.append(float(new.mean()));left.append(float(new[:,:w//4].mean()));right.append(float(new[:,-w//4:].mean()))
        endpoint.append(float(np.abs(f.astype(float)-(a if len(areas)==1 else b)).mean()))
    cap.release();passed=len(areas)==n and areas[0]<.01 and areas[-1]>.99 and all(x<=y+.01 for x,y in zip(areas,areas[1:])) and left[n//2]-right[n//2]>.70 and endpoint[0]<10 and endpoint[-1]<10
    return dict(case=case+1,output=p.name,video_sha256=sha(p),decoded_frames=len(areas),coverage=areas,midpoint_left_fraction=left[n//2],midpoint_right_fraction=right[n//2],endpoint_mae=[endpoint[0],endpoint[-1]],status='passed' if passed else 'review_required')

def main():
    p=argparse.ArgumentParser();p.add_argument('--output',required=True,type=Path);a=p.parse_args();a.output.mkdir(exist_ok=False);r=[test_case(a.output,531,0),test_case(a.output,971,1)];report=dict(schema='experimental.occlusion-transition-transfer/v1',source_code_sha256=sha(Path(__file__).with_name('spatial_layers.py')),records=r,status='passed' if all(x['status']=='passed' for x in r) else 'review_required',promotion_allowed=False,limitations=['Two synthetic patterns only, not independent real topics or reference-fit evidence.']);(a.output/'report.json').write_text(json.dumps(report,indent=2));print(json.dumps(report,indent=2))
if __name__=='__main__':main()
