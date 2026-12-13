"""Bounded conceptual diagram primitive; no model-supplied code or assets.
Coordinates are normalized to the director's fixed 540x960 profile.
This is a candidate mechanism inspired by sampled template evidence, not a recovered editor project.
"""
import cv2
import numpy as np
from PIL import Image, ImageDraw
from functools import lru_cache

PROGRAM = 'packaging-compare/v1'

def valid(shot):
    p=shot.get('scene_program')
    if p is None:return True
    return (p==PROGRAM and shot['mode']!='person' and shot['end']-shot['start']>=75 and
            '2.5D' in shot['source_excerpt'] and '3D' in shot['source_excerpt'] and
            ('堆叠' in shot['source_excerpt'] or '封装' in shot['source_excerpt']))

def easing(v):
    v=max(0.,min(1.,v));return v*v*(3-2*v)

def positions(t,n):
    # Separate timing for the vertically moving die; the base stays anchored.
    progress=easing((t/max(n-1,1)-.10)/.63)
    return 384, 274+round(77*progress), progress

def plate(im,x,y,w,top,face):
    # Isometric schematic, not a photo or literal chip geometry.
    a=np.array([[x-w//2,y],[x+w//2-20,y],[x+w//2,y-13],[x-w//2+20,y-13]],np.int32)
    cv2.fillConvexPoly(im,a,top,lineType=cv2.LINE_AA)
    b=np.array([[x-w//2,y],[x+w//2-20,y],[x+w//2-20,y+11],[x-w//2,y+11]],np.int32)
    cv2.fillConvexPoly(im,b,face,lineType=cv2.LINE_AA)
    c=np.array([[x+w//2-20,y],[x+w//2,y-13],[x+w//2,y-2],[x+w//2-20,y+11]],np.int32)
    cv2.fillConvexPoly(im,c,tuple(int(k*.8) for k in face),lineType=cv2.LINE_AA)
    cv2.polylines(im,[a],True,(212,231,233),1,cv2.LINE_AA)

@lru_cache(maxsize=4)
def text_layer(font_path):
    from PIL import ImageFont
    image=Image.new('RGBA',(540,300));d=ImageDraw.Draw(image)
    def f(z):return ImageFont.truetype(font_path,z,index=2)
    d.text((138,34),'2.5D 封装',font=f(25),fill='#e6eef4',anchor='mm')
    d.text((400,34),'3D 堆叠',font=f(25),fill='#e6eef4',anchor='mm')
    d.text((138,252),'横向互连',font=f(19),fill='#dae8ee',anchor='mm')
    d.text((400,252),'垂直互连',font=f(19),fill='#dae8ee',anchor='mm')
    d.text((270,281),'结构概念示意 · 非比例图',font=f(15),fill='#bacbd6',anchor='mm')
    a=np.asarray(image);return a[:,:,:3][:,:,::-1].copy(),a[:,:,3:4].astype(np.float32)/255

def draw(im,t,n,font_path):
    """Draw fixed interposer + independent die translation + sequential signal.
    Preserves source image outside the central explanatory panel.
    """
    if im.shape!=(960,540,3):raise ValueError('unsupported canvas')
    roi=im[190:490,16:524];roi[:]=(roi*.18+np.array([25,19,15],dtype=np.float32)*.82).astype(np.uint8)
    cv2.rectangle(im,(16,190),(523,489),(93,115,127),1,cv2.LINE_AA)
    cv2.line(im,(270,245),(270,420),(89,108,120),1,cv2.LINE_AA)
    base,upper,p=positions(t,n)
    # Interposer and side-by-side dies.
    plate(im,138,399,206,(132,119,79),(85,76,49))
    plate(im,91,363,75,(160,189,65),(90,119,35))
    plate(im,181,363,75,(65,154,233),(39,98,157))
    cv2.line(im,(118,377),(155,377),(195,219,230),3,cv2.LINE_AA)
    # Vertical stack: bottom amber die is an invariant anchor, cyan die moves.
    plate(im,400,399,194,(132,119,79),(85,76,49))
    plate(im,400,base,130,(45,155,241),(24,93,174))
    for x in (373,399,425):
        cv2.line(im,(x,upper+11),(x,base-12),(108,122,130),1,cv2.LINE_AA)
    plate(im,400,upper,130,(205,210,38),(140,145,23))
    # Moving pulses in both diagrams, only once connections are established.
    if p>.90:
        u=((t/max(n-1,1)-.68)*5)%1
        cv2.circle(im,(int(118+37*u),377),4,(244,248,251),-1,cv2.LINE_AA)
        cv2.circle(im,(399,int(upper+12+(base-upper-24)*u)),3,(244,248,251),-1,cv2.LINE_AA)
    b,a=text_layer(str(font_path));im[190:490]=(im[190:490]*(1-a)+b*a).astype(np.uint8)
    return im
