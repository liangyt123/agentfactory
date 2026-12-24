"""Reject probable flat stills before overlays. Never grant visual approval."""
import subprocess
import numpy as np


def residual(before, after):
    """Fit one uniform scale and XY translation. Ignore borders and test local error."""
    h,w = before.shape
    y,x = np.mgrid[h//5:h-h//5:2,w//5:w-w//5:2].astype('f')
    target = after[y.astype(int),x.astype(int)].astype('f')
    x -= w/2
    y -= h/2

    def evaluate(tx,ty,z):
        u,v = w/2+x*z+tx,h/2+y*z+ty
        ix,iy = u.astype(int),v.astype(int)
        dx,dy = u-ix,v-iy
        pred = ((1-dy)*((1-dx)*before[iy,ix]+dx*before[iy,ix+1])+
                dy*((1-dx)*before[iy+1,ix]+dx*before[iy+1,ix+1]))
        return np.abs(target-pred)

    best = (float('inf'),0,0,1)
    for step in (2,1,.5,.25,.125):
        _,cx,cy,cz = best
        offsets = range(-3,4) if step == 2 else range(-1,2)
        for i in offsets:
            for j in offsets:
                for k in (-1,0,1):
                    tx,ty,z = cx+i*step,cy+j*step,cz+k*step/45
                    if abs(tx)>7 or abs(ty)>7 or abs(z-1)>.09:
                        continue
                    score = evaluate(tx,ty,z).clip(max=25).mean()
                    best = min(best,(float(score),tx,ty,z))
    error = evaluate(*best[1:])
    return float(error.mean()),float((error>18).mean())


def check_footage(path, duration_ms):
    raw = subprocess.check_output([
        "ffmpeg","-nostdin","-v","error","-xerror","-threads","2","-i",str(path),
        "-t",str(duration_ms/1000),"-vf","fps=4,scale=128:80:flags=area,format=gray,gblur=sigma=0.85",
        "-frames:v","120","-f","rawvideo","-"],timeout=60)
    frames = np.frombuffer(raw,dtype="u1").reshape(-1,80,128)
    if len(frames)<2:
        raise ValueError("insufficient motion evidence")
    scores = [residual(a,b) for a,b in zip(frames,frames[1:])]
    flat = [(err<4 and area<.035) or (err<6 and area<.01) for err,area in scores]
    run = longest = 0
    for same in flat:
        run = run+1 if same else 0
        longest = max(run,longest)
    if sum(flat)/len(flat)>=.8 or longest>=8:
        raise ValueError("probable static or pan/zoom-only footage")
    return dict(pairs=len(flat),flat_pairs=sum(flat),longest=longest)
