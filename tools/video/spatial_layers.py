"""Bounded independent image layers and occlusion transition; no arbitrary code.
Candidate inspired by E05/E06/E11 static evidence, not exact recovered motion.
"""
import math
import re
from functools import lru_cache
import cv2
import numpy as np

def ease(t):
    t=max(0.,min(1.,t));return t*t*(3-2*t)

def sample(keys,t):
    if not 1<=len(keys)<=8 or keys[0][0]!=0 or keys[-1][0]!=1 or any(a[0]>=b[0] for a,b in zip(keys,keys[1:])):raise ValueError('invalid keyframes')
    if any(len(k)!=6 or not all(math.isfinite(v) for v in k) or not (0<k[3]<=2 and -45<=k[4]<=45 and 0<=k[5]<=1) for k in keys):raise ValueError('invalid transform')
    t=max(0.,min(1.,t))
    for a,b in zip(keys,keys[1:]):
        if t<=b[0]:
            u=ease((t-a[0])/(b[0]-a[0]));return tuple(x+(y-x)*u for x,y in zip(a[1:],b[1:]))
    return keys[-1][1:]

def composite(canvas, sprite, transform):
    """BGRA sprite, premultiplied alpha before interpolation; clipped ROI."""
    if sprite.ndim!=3 or sprite.shape[2]!=4 or sprite.dtype!=np.uint8:raise ValueError('BGRA expected')
    x,y,scale,angle,opacity=transform;h,w=sprite.shape[:2];H,W=canvas.shape[:2]
    if not all(math.isfinite(v) for v in transform) or not 0<scale<=2 or not 0<=opacity<=1:raise ValueError('invalid transform')
    M=cv2.getRotationMatrix2D((w/2,h/2),angle,scale);M[:,2]+=[x-w/2,y-h/2]
    corners=np.array([[0,0],[w,0],[0,h],[w,h]],dtype=np.float32)@M[:,:2].T+M[:,2]
    L,T=np.maximum(np.floor(corners.min(axis=0)-2).astype(int),0);R,B=np.minimum(np.ceil(corners.max(axis=0)+2).astype(int),[W,H]);
    if R<=L or B<=T:return
    M[:,2]-=[L,T];alpha=sprite[:,:,3:4].astype(np.float32)/255*opacity
    premul=np.concatenate([sprite[:,:,:3].astype(np.float32)*alpha,alpha],axis=2)
    warped=cv2.warpAffine(premul,M,(int(R-L),int(B-T)),flags=cv2.INTER_LINEAR,borderMode=cv2.BORDER_CONSTANT)
    roi=canvas[T:B,L:R];roi[:]=np.clip(warped[:,:,:3]+roi*(1-warped[:,:,3:4]),0,255).astype(np.uint8)

def card(image):
    # Intrinsic image fits the visual card without cropping or changing aspect.
    im=cv2.resize(image,(324,216),interpolation=cv2.INTER_AREA)
    out=np.zeros((224,332,4),np.uint8);out[:]=[205,218,225,255];out[4:-4,4:-4,:3]=im
    return out

# Explicit z order. The front image moves independently of the back image.
# These trajectories are experimental design parameters, not template measurements.
BACK=((0,165,333,1,0,1),(.35,165,333,1,0,1),(1,165,333,1,0,1))
FRONT=((0,650,520,1,0,1),(.55,355,474,1,0,1),(1,355,474,1,0,1))

def collage(canvas,back,front,t):
    roi=canvas[180:690];roi[:]=(roi.astype(np.float32)*.38+np.array([20,15,12],np.float32)*.62).astype(np.uint8)
    composite(canvas,back,sample(BACK,t));composite(canvas,front,sample(FRONT,t));return canvas

@lru_cache(maxsize=2)
def paper_field(h,w):
    rng=np.random.default_rng(751);noise=rng.normal(0,2,(h,w,1));yy,xx=np.ogrid[:h,:w]
    shade=(3*np.sin(xx/43)+2*np.cos(yy/57))[:,:,None]
    return np.clip(np.array([198,216,226],dtype=np.float32)+noise+shade,0,255).astype(np.uint8)

def paper_collage(canvas,back,front,t):
    # Original warm paper background; keep experimentally verified card geometry.
    # Upper title and lower captions remain on dark source background.
    roi=canvas[180:690];roi[:]=paper_field(*roi.shape[:2]);
    cv2.line(canvas,(18,191),(522,191),(122,148,150),1,cv2.LINE_AA)
    cv2.line(canvas,(18,676),(522,676),(122,148,150),1,cv2.LINE_AA)
    composite(canvas,back,sample(BACK,t));composite(canvas,front,sample(FRONT,t));return canvas

@lru_cache(maxsize=4)
def field(h,w):
    yy,xx=np.ogrid[:h,:w];return (xx/max(w-1,1)*.78+yy/max(h-1,1)*.22).astype(np.float32)

def curve_profile(points):
    """Canonical identifier for a bounded monotone piecewise-linear program.
    It is data interpreted by the trusted compositor, never executable code.
    """
    if (type(points) is not list or len(points)!=3 or
        any(type(v) is not int for v in points) or not 0<points[0]<points[1]<points[2]<1000):
        raise ValueError('invalid monotone curve control points')
    return 'curve-v1-'+'-'.join(f'{v:03d}' for v in points)

def profile_points(profile):
    if not isinstance(profile,str):raise ValueError('invalid reveal profile')
    m=re.fullmatch(r'curve-v1-([0-9]{3})-([0-9]{3})-([0-9]{3})',profile)
    if m is None:raise ValueError('unknown reveal profile')
    points=[int(v) for v in m.groups()]
    if curve_profile(points)!=profile:raise ValueError('noncanonical reveal profile')
    return points

def valid_profile(profile):
    if profile in ('smooth-v1','linear-v1'):return True
    try:profile_points(profile);return True
    except ValueError:return False

def progress(t,profile):
    if profile=='smooth-v1':return ease(t)
    if profile=='linear-v1':return t
    points=[0]+profile_points(profile)+[1000]
    u=max(0.,min(1.,t))*4;i=min(3,int(u))
    return (points[i]+(points[i+1]-points[i])*(u-i))/1000

def reveal(old,new,t,profile="smooth-v1"):
    """Moving diagonal occlusion boundary, no global brightness flash."""
    if not valid_profile(profile):raise ValueError("unknown reveal profile")
    if old.shape!=new.shape or old.dtype!=np.uint8 or new.dtype!=np.uint8:raise ValueError('incompatible images')
    if t<=0:return old.copy()
    if t>=1:return new.copy()
    edge=-.04+1.08*progress(t,profile);a=np.clip((edge-field(*old.shape[:2]))/.04+.5,0,1)[:,:,None]
    return np.rint(old*(1-a)+new*a).astype(np.uint8)
