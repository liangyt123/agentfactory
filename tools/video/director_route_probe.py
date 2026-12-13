"""Prototype competition, not admission. Same source window and overlays across routes.
VTK is optional; no network, model, or external authoring assumption.
"""
import hashlib,json,math,subprocess,sys,os,time
from pathlib import Path
import cv2
import numpy as np
from PIL import Image, ImageDraw, ImageFont, ImageOps
cv2.setNumThreads(1)
W,H,FPS=540,960,30

def digest(p):
    h=hashlib.sha256()
    with open(p,'rb') as f:
        for block in iter(lambda:f.read(1<<20),b''): h.update(block)
    return h.hexdigest()

def cover(im,w,h,scale=1):
    a,b=im.size; s=max(w/a,h/b)*scale
    im=im.resize((math.ceil(a*s),math.ceil(b*s)),Image.Resampling.LANCZOS)
    a,b=im.size
    return im.crop(((a-w)//2,(b-h)//2,(a+w)//2,(b+h)//2))

class Layered:
    def __init__(self, asset, scene):
        with Image.open(asset) as im:
            im=im.convert('RGB'); w,h=im.size
            self.rack=im.crop((w//2,0,w,h//2)) if scene=="compute_flash" else im.crop((0,h//2,w//2,h)); self.flash=im.crop((w//2,h//2,w,h)) if scene=="compute_flash" else im.crop((0,0,w//2,h//2))
        y=np.arange(H)[:,None]; self.mix=np.clip((y-400)/180,0,1)[:,:,None]
        self.path=np.array([[265,280],[265,365],[215,430],[215,480],[320,540],[320,620]],dtype=float)
    def frame(self,i,n):
        t=i/max(n-1,1)
        upper=np.asarray(cover(self.rack,W,H,1+.045*t),dtype=np.float32)
        lower=np.asarray(cover(self.flash,W,H,1.09-.045*t),dtype=np.float32)
        # Coherent montage of conceptual regions, not an actual physical layout.
        im=Image.fromarray(np.uint8(np.clip(upper*(1-self.mix)+lower*self.mix,0,255)))
        d=ImageDraw.Draw(im,'RGBA'); pts=[tuple(p) for p in self.path]
        for k in range(3):
            q=[(x+12*(k-1),y) for x,y in pts]; d.line(q,fill=(3,15,26,180),width=9); d.line(q,fill=(56,193,231,150),width=3)
            for j in range(4):
                p=(t*2.6+j/4+k*.08)%1*(len(q)-1); a=int(p); f=p-a
                x=q[a][0]*(1-f)+q[a+1][0]*f; y=q[a][1]*(1-f)+q[a+1][1]*f
                d.ellipse((x-5,y-5,x+5,y+5),fill=(189,247,255,240))
        return im

class CausalStoryboard:
    """A bounded scene program: cue-triggered focus changes, not physical wiring."""
    def __init__(self, asset, scene, program, switch):
        if program not in ({'layout':'sequential','reveal':'cue','connector':'none'}, {'layout':'split','reveal':'cue','connector':'pulse'}):
            raise ValueError('unsupported scene program')
        self.program=program; self.switch=switch; self.layers=Layered(asset,scene)
    def frame(self,i,n):
        p=self.program; t=max(0,min(1,(i-self.switch)/8)); t=t*t*(3-2*t)
        if p['layout']=='sequential':
            a=cover(self.layers.rack,W,H,1.04+.035*i/max(1,n-1)); b=cover(self.layers.flash,W,H,1.04+.035*i/max(1,n-1))
            # A cue-driven cut/dissolve instead of an unexplained permanent connector.
            return Image.blend(a,b,t)
        im=Image.new('RGB',(W,H),(8,18,26))
        upper=cover(self.layers.rack,W-28,330,1.02); lower=cover(self.layers.flash,W-28,332,1.03)
        im.paste(upper,(14,112)); im.paste(Image.blend(Image.new('RGB',lower.size,(10,20,30)),lower,.24+.76*t),(14,484))
        d=ImageDraw.Draw(im,'RGBA');d.rounded_rectangle((14,112,W-14,442),radius=5,outline=(128,190,214,220),width=2)
        d.rounded_rectangle((14,484,W-14,816),radius=5,outline=(108,208,220,round(90+150*t)),width=2)
        if i>=self.switch:
            q=(i-self.switch)%18/18; y=445+int(29*q);d.line((270,444,270,480),fill=(100,214,235,200),width=4);d.polygon([(261,471),(279,471),(270,481)],fill=(100,214,235,220));d.ellipse((265,y-4,275,y+4),fill=(230,255,255,255))
        return im

class Integrated:
    def __init__(self):
        # Real connected 3D geometry, physically shared support/cabling; no sprite icons.
        import vtk
        from vtk.util.numpy_support import vtk_to_numpy
        self.vtk=vtk;self.to_numpy=vtk_to_numpy
        r=vtk.vtkRenderer(); self.r=r; r.SetBackground(.015,.027,.043);r.SetBackground2(.065,.10,.14);r.GradientBackgroundOn()
        w=vtk.vtkRenderWindow();w.SetOffScreenRendering(1);w.SetSize(W,H);w.SetMultiSamples(0);w.AddRenderer(r);self.w=w
        # Merge static geometry by material to avoid hundreds of draw calls.
        self.groups={}
        steel=(.29,.37,.44); edge=(.48,.59,.66); dark=(.055,.082,.11); board=(.045,.20,.21); gold=(.78,.48,.14); black=(.024,.034,.048)
        def box(x,y,z,dx,dy,dz,c):
            s=vtk.vtkCubeSource();s.SetCenter(x,y,z);s.SetXLength(dx);s.SetYLength(dy);s.SetZLength(dz);s.Update(); self.add(s.GetOutput(),c)
        def tube(points,radius,c):
            p=vtk.vtkPoints();[p.InsertNextPoint(*v) for v in points];lines=vtk.vtkCellArray();lines.InsertNextCell(len(points));[lines.InsertCellPoint(i) for i in range(len(points))];poly=vtk.vtkPolyData();poly.SetPoints(p);poly.SetLines(lines);s=vtk.vtkTubeFilter();s.SetInputData(poly);s.SetRadius(radius);s.SetNumberOfSides(10);s.CappingOn();s.Update();self.add(s.GetOutput(),c)
        # One upright cutaway cabinet with rack rails, backplane, shelves and power bus.
        box(0,0,-.22,5.7,4,.4,steel);box(0,1.15,3.1,4.4,.18,6.3,dark)
        for x in [-2.2,2.2]:
            for y in [-.95,1.0]: box(x,y,3.15,.14,.14,6.35,edge)
        for z in [.0,2.65,3.13,6.2]:box(0,0,z,4.5,2.3,.15,steel)
        for z in np.linspace(3.4,5.9,7):
            box(0,0,z,4.14,1.87,.28,dark);box(0,-1.03,z,3.98,.14,.20,steel)
            for x in np.linspace(-1.66,1.66,18):box(float(x),-1.12,z,.063,.04,.13,black)
            for x in [-1.9,1.9]:box(x,-1.13,z,.12,.055,.10,(.05,.76,.79))
        # Bank of stacked flash PCBs and packages in lower bay.
        for z in [.35,.82,1.29,1.76,2.23]:
            box(0,-.02,z,3.95,1.86,.09,board)
            for x in [-1.25,0,1.25]:
                box(x,-.18,z+.12,.94,1.20,.18,dark);box(x,-.18,z+.225,.86,1.13,.055,steel)
                for k in range(8):box(x-.35+k*.10,-.84,z+.055,.045,.15,.06,gold)
        # Connected buses, extending from upper compute shelves to lower memory bay.
        self.paths=[]
        for k in range(4):
            x=-.55+k*.34
            pts=[(x,-1.04,4.78),(x,-1.34,4.78),(x,-1.56,4.5),(x,-1.56,3.26),(x,-1.58,2.84),(x,-1.49,2.52),(x,-1.03,2.3)]
            self.paths.append(np.array(pts));tube(pts,.08,steel);tube([(a,b-.08,c) for a,b,c in pts],.025,(.05,.38,.49))
        for x in [-2.05,2.05]:tube([(x,-1.07,.35),(x,-1.20,3.1),(x,-1.07,5.92)],.045,gold)
        # Contextual base tracks and ambient structural ribs.
        for k in range(9):box(-2.6+k*.65,.1,-.43,.035,3.7,.04,dark)
        for c,app in self.groups.items():
            app.Update();m=vtk.vtkPolyDataMapper();m.SetInputConnection(app.GetOutputPort());a=vtk.vtkActor();a.SetMapper(m);p=a.GetProperty();p.SetColor(*c);p.SetAmbient(.22);p.SetDiffuse(.73);p.SetSpecular(.58);p.SetSpecularPower(38);r.AddActor(a)
        self.packets=[]
        for k in range(12):
            s=vtk.vtkSphereSource();s.SetRadius(.075);s.SetThetaResolution(8);s.SetPhiResolution(8);m=vtk.vtkPolyDataMapper();m.SetInputConnection(s.GetOutputPort());a=vtk.vtkActor();a.SetMapper(m);p=a.GetProperty();p.SetColor(.45,1,1);p.SetAmbient(1);p.SetDiffuse(0);r.AddActor(a);self.packets.append(a)
        r.AutomaticLightCreationOff()
        for pos,color,intensity in [((3,-6,8),(.78,.9,1),1.1),((-5,-3,4),(.15,.58,1),.8),((2,3,7),(1,.68,.35),.9)]:
            l=vtk.vtkLight();l.SetLightTypeToSceneLight();l.SetPosition(*pos);l.SetFocalPoint(0,0,3);l.SetColor(*color);l.SetIntensity(intensity);r.AddLight(l)
        cam=r.GetActiveCamera();cam.SetViewUp(0,0,1);cam.SetFocalPoint(0,0,3.1);cam.SetPosition(5,-13,6.8);cam.SetViewAngle(34);r.ResetCameraClippingRange()
        self.capture=vtk.vtkWindowToImageFilter();self.capture.SetInput(w);self.capture.ReadFrontBufferOff()
    def add(self,poly,c):
        if c not in self.groups:self.groups[c]=self.vtk.vtkAppendPolyData()
        clone=self.vtk.vtkPolyData();clone.DeepCopy(poly);self.groups[c].AddInputData(clone)
    def frame(self,i,n):
        t=i/max(n-1,1);cam=self.r.GetActiveCamera();cam.SetPosition(4.9-1.9*t,-13+.5*t,6.8-.8*t);self.r.ResetCameraClippingRange()
        for k,a in enumerate(self.packets):
            p=self.paths[k%4].copy();p[:,1]-=.10;f=(t*3+k/12)%1*(len(p)-1);j=int(f);a.SetPosition(*(p[j]*(1-(f-j))+p[j+1]*(f-j)))
        self.w.Render();self.capture.Modified();self.capture.Update();out=self.capture.GetOutput();arr=self.to_numpy(out.GetPointData().GetScalars()).reshape(H,W,3)[::-1].copy()
        return Image.fromarray(arr)
    def close(self):self.w.Finalize()

def overlay(im, source, idx, count, s):
    fontpath=s["font"]; switch=s["switch"]-s["start"]
    # Identical synchronized presenter/caption/typography for both new routes.
    d=ImageDraw.Draw(im,'RGBA');d.rectangle((0,0,W,100),fill=(6,15,23,220));d.rectangle((0,825,W,H),fill=(6,12,20,230))
    title=ImageFont.truetype(fontpath,32); small=ImageFont.truetype(fontpath,21);sub=ImageFont.truetype(fontpath,31)
    d.text((22,20),s["title"],font=title,fill='white');d.text((24,64),'概念示意 · 非真实设备结构',font=small,fill=(155,210,221))
    # Source inset crop around presenter, same frame index in both competitors.
    raw=Image.fromarray(cv2.cvtColor(source,cv2.COLOR_BGR2RGB));a,b=raw.size;raw=raw.crop((int(a*.11),int(b*.26),int(a*.89),int(b*.88)))
    pip=cover(raw,135,168);im.paste(pip,(389,110));d.rectangle((388,109,524,278),outline=(151,210,222,255),width=2)
    # No additional factual claims beyond source draft. Switch at original cue.
    d.text((18,133),s["upper_label"],font=small,fill='white',stroke_width=2,stroke_fill=(8,16,24))
    if idx>=switch: d.text((25,725),s["lower_label"],font=title,fill=(218,250,255),stroke_width=3,stroke_fill=(4,15,24))
    text=[c["text"] for c in s["captions"] if c["start"]<=s["start"]+idx][-1]; lines=[text[i:i+14] for i in range(0,len(text),14)]
    for j,l in enumerate(lines):
        d.text((W/2,850+j*39),l,font=sub,anchor='mt',fill='white',stroke_width=1,stroke_fill=(0,0,0))
    return im

def run(s):
    started=time.monotonic();mode=s['route'];start=s['start'];end=s['end'];n=end-start;out=Path(s['output']);out.mkdir(mode=0o700)
    for k in ('source','baseline','asset','reference','caption_file'):
        if digest(s[k])!=s['caption_sha256' if k=='caption_file' else k+'_sha256']:raise ValueError(k+' hash mismatch')
    if not 90<=n<=150 or start<0 or not start<s['switch']<end:raise ValueError('bounded beat required')
    import re
    def frame(ts):
        h,m,se,ms=map(int,re.split('[:,]',ts));return round((h*3600+m*60+se+ms/1000)*FPS)
    cues=[]
    for block in Path(s['caption_file']).read_text(encoding='utf-8-sig').strip().split('\n\n'):
        lines=block.splitlines()
        if len(lines)<3 or ' --> ' not in lines[1]:continue
        a,b=map(frame,lines[1].split(' --> '));text=''.join(lines[2:])
        if a<end and b>start:cues.append({'start':max(a,start),'text':text})
    if cues!=s['captions']:raise ValueError('caption text or timing does not match source draft')
    if mode=='hyperframes' or (mode.startswith('hf-agent-') and len(mode)==33 and all(c in '0123456789abcdef' for c in mode[9:]) and 'hf_program' in s):
        # Import only a trusted sibling; -I excludes ambient modules.
        import importlib.util
        spec=importlib.util.spec_from_file_location('director_hf_route',Path(__file__).with_name('director_hf_route.py'))
        hf=importlib.util.module_from_spec(spec);spec.loader.exec_module(hf)
        compiled=hf.render(s,out)
        for k in ('source','baseline','asset','reference','caption_file'):
            if digest(s[k])!=s['caption_sha256' if k=='caption_file' else k+'_sha256']:raise ValueError(k+' changed')
        if compiled is not None:return compiled
        return {'schema':'director-route-render/v1','route':mode,'frames':n,'video_sha256':digest(out/'candidate.mp4'),'elapsed_ms':round((time.monotonic()-started)*1000),'promotion_allowed':False}
    path=out/'candidate.mp4';cmd=['ffmpeg','-nostdin','-v','error','-threads','1','-f','rawvideo','-pix_fmt','rgb24','-s',f'{W}x{H}','-r','30','-i','pipe:0','-ss',str(start/FPS),'-i',s['source'],'-map','0:v:0','-map','1:a:0','-t',str(n/FPS),'-c:v','libx264','-threads','2','-preset','fast','-crf','20','-pix_fmt','yuv420p','-c:a','aac','-b:a','128k','-movflags','+faststart',str(path)]
    cap=cv2.VideoCapture(s['baseline'] if mode=='baseline' else s['source']);cap.set(cv2.CAP_PROP_POS_FRAMES,start)
    r=Layered(s['asset'],s['scene']) if mode=='layered' else Integrated() if mode=='integrated' else CausalStoryboard(s['asset'],s['scene'],s['program'],s['switch']-start) if mode in ('story-staged','story-linked') else None
    if mode!='baseline' and r is None:raise ValueError('unknown route')
    p=subprocess.Popen(cmd,stdin=subprocess.PIPE)
    try:
        for i in range(n):
            ok,f=cap.read()
            if not ok:raise ValueError('source decode incomplete')
            if r is None:im=Image.fromarray(cv2.cvtColor(cv2.resize(f,(W,H)),cv2.COLOR_BGR2RGB))
            else:im=overlay(r.frame(i,n),f,i,n,s)
            p.stdin.write(np.asarray(im,dtype=np.uint8).tobytes())
        p.stdin.close()
        if p.wait()!=0:raise RuntimeError('encode failed')
    finally:
        cap.release()
        if p.poll() is None:p.kill();p.wait()
        if isinstance(r,Integrated):r.close()
    for k in ('source','baseline','asset','reference','caption_file'):
        if digest(s[k])!=s['caption_sha256' if k=='caption_file' else k+'_sha256']:raise ValueError(k+' changed')
    return {'schema':'director-route-render/v1','route':mode,'frames':n,'video_sha256':digest(path),'elapsed_ms':round((time.monotonic()-started)*1000),'promotion_allowed':False}

if __name__=='__main__':print(json.dumps(run(json.load(sys.stdin)),sort_keys=True))
