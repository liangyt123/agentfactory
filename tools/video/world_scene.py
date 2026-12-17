"""Bounded native perspective scene. Geometry, camera and cue-clock are data, not executable proposals.
Original conceptual illustrations; not footage of real facilities.
"""
import math
from functools import lru_cache
from PIL import Image, ImageDraw, ImageFont
import cv2
import numpy as np

PROFILE='flow-world/v1'
PALETTE=((175,202,30),(35,145,245),(205,65,190)) # BGR teal, amber, magenta
KINDS={'server','storage','chip','factory','orders','equipment'}
POSITIONS=((-2.5,0.65),(0,-.15),(2.5,-.95))
Y0,Y1=218,692
LABELS={"server":"AI 推理","storage":"数据储存","chip":"高端闪存","factory":"晶圆厂","orders":"订单","equipment":"半导体设备"}

# Perspective camera in world coordinates; Z is vertical.
def camera(i,first,last,sweep_milli=1000):
    if type(sweep_milli) is not int or not 500<=sweep_milli<=1800:raise ValueError("invalid camera sweep")
    u=np.clip((i-first)/max(1,last-first),0.,1.)
    yaw=.03+(-.27+.54*u)*sweep_milli/1000
    eye=np.array([8*math.sin(yaw),-8*math.cos(yaw),5.0-.35*u]); target=np.array([0.,0.,.9]); f=target-eye;f/=np.linalg.norm(f)
    right=np.cross(f,[0,0,1]);right/=np.linalg.norm(right);up=np.cross(right,f)
    return eye,np.stack([right,up,f])

def project(points,cam):
    v=(np.asarray(points)-cam[0])@cam[1].T
    if np.any(v[:,2]<=.1):raise ValueError('scene geometry behind camera')
    return np.column_stack((270+510*v[:,0]/v[:,2],455-510*v[:,1]/v[:,2])),v[:,2]

def boxes(kind):
    # Local axis-aligned solid geometry: (center, dimensions, material).
    # Colored face material identifies a concept; darker steel/ceramic details do not.
    if kind=='server':
        a=[((0,0,.95),(1.18,.95,1.9),'steel')]
        for z in (.25,.68,1.11,1.54):
            a.append(((0,-.52,z),(1.02,.12,.27),'color'))
            for x in (-.33,-.12,.09):a.append(((x,-.59,z),(.09,.035,.07),'dark'))
        return a
    if kind=='storage':
        return [((0,0,.20+j*.30),(1.38,1.02,.22),'color' if j%2==0 else 'steel') for j in range(5)]+[((0,0,1.52),(1.18,.86,.10),'steel')]
    if kind=='chip':
        return [((0,0,.18),(1.55,1.35,.28),'steel'),((0,0,.39),(1.17,1.04,.19),'color'),((0,0,.51),(.72,.64,.08),'dark')]+[((x,y,.18),(.16,.18,.10),'silver') for x in (-.58,-.29,0,.29,.58) for y in (-.77,.77)]
    if kind=='factory':
        return [((0,0,.62),(1.63,1.08,1.24),'steel'),((0,0,1.27),(1.73,1.16,.12),'color'),((-.48,.23,1.58),(.22,.22,.64),'color'),((.13,.23,1.44),(.22,.22,.38),'steel')]+[((x,-.56,.68),(.25,.045,.43),'color') for x in (-.56,0,.56)]
    if kind=='orders':
        return [((0,0,.13+j*.22),(1.26,.94,.16),'color' if j%2==0 else 'steel') for j in range(6)]+[((0,0,1.32),(.9,.62,.14),'silver')]
    if kind=='equipment':
        return [((0,0,.25),(1.6,1.26,.5),'steel'),((0,0,.97),(1.04,.96,1.05),'color'),((0,-.52,.96),(.71,.1,.65),'dark'),((0,0,1.56),(.64,.60,.16),'silver'),((.64,0,.83),(.18,.70,.88),'steel')]
    raise ValueError('unknown world object')

VERTICES=np.array([[-1,-1,-1],[1,-1,-1],[1,1,-1],[-1,1,-1],[-1,-1,1],[1,-1,1],[1,1,1],[-1,1,1]],dtype=float)*.5
FACES=((0,1,2,3),(0,4,5,1),(1,5,6,2),(2,6,7,3),(3,7,4,0),(4,7,6,5))
LIGHT=(.34,.88,.66,.52,.73,1.)
MAT={'steel':(83,94,104),'dark':(26,37,45),'silver':(145,155,159)}

def add_box(faces,center,dim,color,cam):
    p,z=project(VERTICES*np.asarray(dim)+center,cam)
    for ids,light in zip(FACES,LIGHT):
        q=list(ids);faces.append((float(z[q].mean()),np.rint(p[q]).astype(np.int32),tuple(int(c*light) for c in color)))

def curve(x):
    x=max(0.,min(1.,x));return x*x*(3-2*x)

@lru_cache(maxsize=32)
def label_tile(text,font_path):
    f=ImageFont.truetype(str(font_path),21,index=2);im=Image.new('RGBA',(154,39));d=ImageDraw.Draw(im);d.rounded_rectangle((0,0,153,38),radius=7,fill=(9,22,33,225),outline=(82,124,137,255));d.text((77,19),text,font=f,fill=(235,243,243),anchor='mm');a=np.asarray(im);return a[:,:,:3][:,:,::-1].copy(),a[:,:,3:4]/255.

def scene(image,starts,i,asset,shot_end=None,font_path=None):
    kinds=asset['world_kinds'];end=shot_end if shot_end is not None else asset['world_end']
    cam=camera(i,starts[0],end,asset.get("world_camera_milli",1000));out=image.copy()
    # fixed, dark scene aperture, independent of any earlier editorial rows.
    y=np.arange(Y0,Y1,dtype=np.float32)[:,None,None];tone=np.clip((y-Y0)/(Y1-Y0),0,1)
    bg=np.rint(np.array([32,24,18])*(1-tone)+np.array([47,36,26])*tone).astype(np.uint8)
    out[Y0:Y1]=bg
    canvas=out[Y0:Y1].copy();offset=np.array([0,Y0])
    def pt(v):return tuple(np.rint(project([v],cam)[0][0]-offset).astype(int))
    for a in np.arange(-7,8,1):
        cv2.line(canvas,pt((a,-5,0)),pt((a,7,0)),(58,48,36),1,cv2.LINE_AA)
    for a in np.arange(-5,8,1):
        cv2.line(canvas,pt((-7,a,0)),pt((7,a,0)),(58,48,36),1,cv2.LINE_AA)
    # Subtle background depth ribs and recessed ceiling strips.
    for x in (-6,-4,-2,0,2,4,6):
        a,b=pt((x,4.8,0)),pt((x,4.8,3.6));cv2.line(canvas,a,b,(57,46,38),5,cv2.LINE_AA)
    detail=asset.get('world_detail',0)
    packet=asset.get('world_packet_milli',1000)
    if type(detail) is not int or detail not in (0,1) or type(packet) is not int or not (1000<=packet<=1800 and packet%50==0):raise ValueError('invalid world mechanism')
    finish=asset.get('world_finish_milli',0)
    if type(finish) is not int or not 0<=finish<=1000 or finish%250:raise ValueError('invalid world finish')
    # A bounded original lighting/material primitive: depth falloff, fine neutral
    # panel seams and lit bevels. Concept-identifying hues are not changed.
    if finish:
        u=finish/1000.
        yy,xx=np.ogrid[:canvas.shape[0],:canvas.shape[1]]
        spot=np.exp(-((xx-270)/190.)**2-((yy-240)/170.)**2)
        gain=1-u*.69+u*1.12*spot
        canvas[:]=np.clip(canvas.astype(float)*gain[:,:,None],0,255).astype(np.uint8)
    faces=[]
    # Dark infrastructure behind the hero geometry creates real depth and parallax.
    for x in (-4.5,4.5):
        for y in (2.1,4.1):
            add_box(faces,(x,y,1.38),(1.2,1.4,2.76),(45,50,57),cam)
            for z in (.4,.85,1.3,1.75,2.2):
                add_box(faces,(x,y-.72,z),(1.06,.055,.21),(66,77,81),cam)
                if detail:
                    for dx in (-.35,0,.35):
                        add_box(faces,(x+dx,y-.76,z),(.12,.03,.075),(121,137,143),cam)
            if detail:
                for dx in (-.55,.55):add_box(faces,(x+dx,y-.77,1.38),(.06,.06,2.68),(130,139,145),cam)
    for k,(x,y) in enumerate(POSITIONS[:len(starts)]):
        if i<starts[k]:continue
        u=curve((i-starts[k]+1)/20);col=PALETTE[k]
        add_box(faces,(x,y,.04),(1.92,1.62,.08),(77,84,85),cam)
        add_box(faces,(x,y,.12),(1.72,1.42,.10),(46,59,63),cam)
        for center,dim,material in boxes(kinds[k]):
            cx,cy,cz=center;dx,dy,dz=dim
            add_box(faces,(x+cx,y+cy,.17+cz*u),(dx,dy,max(.015,dz*u)),col if material=='color' else MAT[material],cam)
    # floor connection and moving packets, distinct from the solid concept colors.
    for k in range(1,len(starts)):
        if i<starts[k]:continue
        a=np.array((*POSITIONS[k-1],.09));b=np.array((*POSITIONS[k],.09))
        cv2.line(canvas,pt(a),pt(b),(161,165,111),3,cv2.LINE_AA)
        for phase in ((0.,.5) if packet==1000 else (0.,.25,.5,.75)):
            t=((i-starts[k])/37* (packet/1000)+phase)%1.;v=a*(1-t)+b*t;v[2]=.43
            add_box(faces,v,(.17,.17,.17),(105,245,130),cam)
    for _,poly,col in sorted(faces,key=lambda x:x[0],reverse=True):
        q=poly-offset
        neutral=max(col)-min(col)<40
        material=col
        if finish and neutral:
            # Steel gets a broader range of face tones; geometry supplies the
            # normal-dependent base shading. No global edge/noise filter.
            u=finish/1000.;material=tuple(int(np.clip(c+(c-48)*.85*u,0,255)) for c in col)
        cv2.fillConvexPoly(canvas,q,material,cv2.LINE_AA);cv2.polylines(canvas,[q],True,(27,39,47),1,cv2.LINE_AA)
        if finish and neutral and max(material)>55 and cv2.contourArea(q)>35:
            rim=tuple(min(255,int(c+finish*.06)) for c in material)
            cv2.line(canvas,tuple(q[0]),tuple(q[1]),rim,1,cv2.LINE_AA)
    if font_path is not None:
        for k,(x,y) in enumerate(POSITIONS[:len(starts)]):
            if i<starts[k]+10:continue
            a,b=label_tile(LABELS[kinds[k]],str(font_path));px,py=pt((x,y-1.,0));px=max(0,min(540-a.shape[1],px-a.shape[1]//2));py=min(canvas.shape[0]-a.shape[0],py+12);py=max(0,py);roi=canvas[py:py+a.shape[0],px:px+a.shape[1]];roi[:]=(roi*(1-b)+a*b).astype(np.uint8)
    # Soft scene aperture edges; title, source disclaimer and subtitles stay legible.
    alpha=np.minimum(np.clip(np.arange(Y1-Y0)/16,0,1),np.clip((Y1-Y0-1-np.arange(Y1-Y0))/16,0,1))[:,None,None]
    out[Y0:Y1]=np.rint(canvas*alpha+image[Y0:Y1]*(1-alpha)).astype(np.uint8)
    return out

# Decode-only evidence: independently count surface hues and calculate centers in the aperture.
# The expected object locations come from projected authored geometry, not a re-rendered frame.
def measure(image):
    roi=image[Y0+16:Y1-16];hsv=cv2.cvtColor(roi,cv2.COLOR_BGR2HSV);h,s,v=cv2.split(hsv)
    result=[]
    for lo,hi in ((77,93),(8,27),(137,169)):
        yy,xx=np.where((h>=lo)&(h<=hi)&(s>130)&(v>95))
        result.append({'pixels':int(len(xx)),'center_x':round(float(xx.mean()),2) if len(xx)>0 else None,'center_y':round(float(yy.mean()+Y0+16),2) if len(yy)>0 else None})
    return result

def expected_x(k,i,starts,end,sweep_milli=1000):
    return float(project([(*POSITIONS[k],.75)],camera(i,starts[0],end,sweep_milli))[0][0,0])
