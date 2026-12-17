"""Reference-bound editorial migration. Trusted primitive; external decisions are data.
No reference pixels/audio in target, no claims of exact editor recovery or promotion.
"""
import copy, json, re, subprocess
import world_scene
import cv2
import numpy as np
from pathlib import Path
from collections import Counter
from PIL import Image, ImageDraw, ImageFont
from director_cache import require, sha, frame, read
from rhythm_research import inspect, compare

ROLES={'presenter','scene','collage','data','flow'}

def scan(path):
    path=Path(path); before=sha(path)
    duration=float(subprocess.check_output(['ffprobe','-v','error','-show_entries','format=duration','-of','default=nw=1:nk=1',str(path)],timeout=30))
    out=subprocess.check_output(['ffmpeg','-v','error','-threads','2','-i',str(path),'-an','-vf',"scale=160:-2,select='gt(scene,0.30)',metadata=print:file=-",'-f','null','-'],timeout=300).decode()
    times=[float(x) for x in re.findall(r'pts_time:([\d.]+)',out)]
    require(sha(path)==before,'reference changed while decoding')
    return {'source_sha256':before,'duration_ms':round(duration*1000),'cuts':[{'time_ms':round(t*1000)} for t in times],'filter':'scale=160:-2,scene>0.30','rhythm':inspect(times,duration) if len(times)>=2 else None}

def research(reference,labels,expected_hash,stage):
    scan_result=scan(reference); require(scan_result['source_sha256']==expected_hash,'wrong reference')
    annotation=read(labels); require(annotation['reference_sha256']==expected_hash and annotation['sample_period_s']==6,'annotation binding mismatch')
    # Re-decode the actual entire source at the review sampling interval. Each
    # reviewed time bin is tied to the decoded frame bytes, not a copied count.
    sample_dir=stage/'reference-samples';sample_dir.mkdir()
    subprocess.run(['ffmpeg','-v','error','-threads','2','-i',str(reference),'-an','-vf','fps=1/6,scale=144:256','-q:v','3',str(sample_dir/'%04d.jpg')],check=True,timeout=300)
    samples=sorted(sample_dir.glob('*.jpg')); roles=annotation['roles']
    require(len(samples)==len(roles) and all(x in ROLES for x in roles),'annotation coverage mismatch')
    counts=Counter(roles); ts=[x['time_ms']/1000 for x in scan_result['cuts']]
    return {'schema':'director-template-transfer-research/v1','reference_sha256':expected_hash,'fresh_reference_decode':True,'scene_scan':scan_result,'rhythm_comparison':compare(ts,scan_result['duration_ms']/1000), 'sample_period_s':6,'reviewed_samples':len(samples),'visual_roles':dict(counts),'samples':[{'bin_start_s':i*6,'role':role,'sha256':sha(f)} for i,(role,f) in enumerate(zip(roles,samples))],'limitations':['External visual annotations on one frame per six-second bin, not exact shot durations.','Scene-change events are not necessarily cuts.','No original project, independent audio/music identification, exact effect reconstruction, or cross-theme quality certification.'],'promotion_allowed':False}

def _wrap(draw,text,font,width):
    lines=[]; line=''
    for ch in text:
        if line and draw.textlength(line+ch,font=font)>width: lines.append(line);line=ch
        else:line+=ch
    if line:lines.append(line)
    return lines

# Profiles intentionally describe observable mechanisms, not the original editor.
VISUAL_PROFILES={'data-live/v1','flow-illustrated/v1','flow-cinematic/v1','flow-object/v1',world_scene.PROFILE}
PIP_CENTER=(430,143)
PIP_RADIUS=59
GAUGE_X=(102,438)
GAUGE_COLOR=(191,224,117)  # BGR, distinguishable from the row background
GAUGE_TRACK=(85,72,38)

def bounded_ratio(text):
    # Growth, return and relative change percentages are NOT fractions of a whole.
    matches=re.findall(r'(?:毛利率|产能利用率)[^0-9%]{0,10}(\d+(?:\.\d+)?)%',text)
    if len(matches)!=1 or len(re.findall(r'\d+(?:\.\d+)?%',text))!=1:return None
    value=float(matches[0])
    return value if 0<=value<=100 else None

def gauge_geometry(n,index):
    h=min(230,450//n);y=235+index*h
    require(h>=150,'gauge row too short')
    return GAUGE_X[0],GAUGE_X[1],y+h-55

def draw_gauge(image,n,index,value,progress=1.):
    x0,x1,y=gauge_geometry(n,index)
    cv2.rectangle(image,(x0,y),(x1,y+10),GAUGE_TRACK,-1)
    end=x0+round((x1-x0)*value/100*min(1.,max(0.,progress)))
    if end>x0:cv2.rectangle(image,(x0,y),(end-1,y+10),GAUGE_COLOR,-1)
    return image

def icon_kind(text):
    if '晶圆厂' in text:return 'factory'
    for kind,terms in [('server',('AI','推理','算力','数据中心')),('storage',('储存','存储')),('orders',('订单','现金流')),('chip',('闪存','芯片','模组','晶圆')),('expansion',('扩产','产能','资本开支','瓶颈')),('equipment',('设备','材料'))]:
        if any(t in text for t in terms):return kind
    return 'text'

def draw_icon(d,kind,x,y):
    c='#7cded1'; secondary='#95b3b8'
    if kind=='server':
        for i in range(3):
            yy=y-29+i*22;d.rounded_rectangle((x-27,yy,x+27,yy+17),radius=4,outline=c,width=3);d.ellipse((x+14,yy+6,x+19,yy+11),fill=c)
    elif kind=='storage':
        d.rectangle((x-25,y-24,x+25,y+24),outline=c,width=3);d.ellipse((x-25,y-32,x+25,y-16),fill='#153744',outline=c,width=3);d.arc((x-25,y-8,x+25,y+8),0,180,fill=c,width=3);d.arc((x-25,y+16,x+25,y+32),0,180,fill=c,width=3)
    elif kind=='chip':
        d.rounded_rectangle((x-21,y-21,x+21,y+21),radius=4,outline=c,width=3);d.rectangle((x-10,y-10,x+10,y+10),fill=c)
        for t in (-14,0,14):
            d.line((x+t,y-21,x+t,y-31),fill=secondary,width=3);d.line((x+t,y+21,x+t,y+31),fill=secondary,width=3);d.line((x-21,y+t,x-31,y+t),fill=secondary,width=3);d.line((x+21,y+t,x+31,y+t),fill=secondary,width=3)
    elif kind=='orders':
        d.rounded_rectangle((x-24,y-29,x+24,y+29),radius=5,outline=c,width=3)
        for t in (-14,0,14):d.line((x-14,y+t,x+12,y+t),fill=c,width=3)
    elif kind=='factory':
        d.polygon([(x-31,y+23),(x-31,y-13),(x-6,y-2),(x-6,y-21),(x+30,y-5),(x+30,y+23)],outline=c,width=3);d.rectangle((x+11,y-32,x+22,y-9),outline=c,width=3)
    elif kind=='equipment':
        d.ellipse((x-27,y-27,x+27,y+27),outline=c,width=4);d.ellipse((x-10,y-10,x+10,y+10),fill=c)
        for a in range(0,360,45):
            import math
            r=math.radians(a);d.line((x+25*math.cos(r),y+25*math.sin(r),x+34*math.cos(r),y+34*math.sin(r)),fill=c,width=5)
    elif kind=='expansion':
        for i,height in enumerate((20,37,52)):d.rectangle((x-29+i*20,y+26-height,x-17+i*20,y+26),outline=c,width=3)
    else:
        for t in (-12,0,12):d.line((x-22,y+t,x+22,y+t),fill=secondary,width=3)

OBJECT_COLOR=(40,173,246)  # BGR copper accent on independently moving objects

def object_region(n,index):
    h=min(230,450//n);cy=235+index*h+(h-15)//2
    return slice(cy-46,cy+46),slice(55,200)

def object_shift(elapsed):
    u=max(0.,min(1.,(elapsed+1)/18));return -round(36*(1-u*u*(3-2*u)))

def draw_3d_icon(d,kind,x,y):
    teal='#56b9bd';edge='#8be2de';shadow='#0c202a';face='#28626e';side='#1b4854';copper='#f6ad28'
    # All shapes are illustrative, not depictions of measured industrial equipment.
    def box(cx,cy,w,h,depth=13,top=teal,front=face,right=side):
        a,b=cx-w//2,cy-h//2;c,e=a+w,b+h
        d.polygon([(a,b),(a+depth,b-depth//2),(c+depth,b-depth//2),(c,b)],fill=top,outline=edge)
        d.polygon([(c,b),(c+depth,b-depth//2),(c+depth,e-depth//2),(c,e)],fill=right,outline=edge)
        d.rectangle((a,b,c,e),fill=front,outline=edge,width=1)
        return a,b,c,e
    if kind=='server':
        a,b,c,e=box(x-7,y+5,55,68,17)
        for j in range(3):
            yy=b+8+j*20;d.rectangle((a+6,yy,c-7,yy+12),fill=shadow,outline=edge,width=1);d.line((a+10,yy+5,a+27,yy+5),fill=teal,width=2);d.rectangle((c-18,yy+3,c-10,yy+9),fill=copper)
    elif kind=='storage':
        for k in (2,1,0):
            yy=y-20+k*19;d.rectangle((x-34,yy,x+30,yy+19),fill=face,outline=edge);d.ellipse((x-34,yy+8,x+30,yy+28),fill=side,outline=edge);d.ellipse((x-34,yy-9,x+30,yy+11),fill=teal,outline=edge)
        d.rectangle((x-12,y+21,x+13,y+27),fill=copper)
    elif kind=='chip':
        for yy in (y+24,y+12,y):box(x-8,yy,65,13,15,top=teal)
        d.polygon([(x-19,y-9),(x-5,y-17),(x+18,y-17),(x+4,y-9)],fill=copper)
        for j in range(5):d.line((x-34+j*13,y+31,x-34+j*13,y+37),fill=edge,width=2)
    elif kind=='factory':
        box(x-8,y+18,70,35,13);box(x+15,y-12,15,52,8,top=teal)
        for j in range(3):d.rectangle((x-33+j*17,y+12,x-24+j*17,y+23),fill=copper)
    elif kind=='orders':
        for j in (2,1,0):box(x-10+j*4,y+5-j*9,53,57,8)
        for j in range(3):d.line((x-25,y-14+j*12,x+4,y-14+j*12),fill=edge,width=2)
        d.rectangle((x-25,y+22,x-5,y+28),fill=copper)
    elif kind=='equipment':
        box(x-7,y+22,73,21,13);box(x-7,y-6,48,43,12)
        d.ellipse((x-24,y-23,x+12,y+13),fill=shadow,outline=edge,width=2);d.ellipse((x-14,y-13,x+2,y+3),fill=copper)
    else:
        box(x-8,y,63,65,12);d.rectangle((x-24,y-17,x+10,y-5),fill=copper)
        for j in range(2):d.line((x-24,y+8+j*13,x+10,y+8+j*13),fill=edge,width=2)

def move_object(out,original,starts,index,i):
    if i<starts[index]:return
    region=object_region(len(starts),index);src=original[region].copy();h,w=src.shape[:2]
    dx=object_shift(i-starts[index]);u=min(1.,(i-starts[index]+1)/6)
    shifted=cv2.warpAffine(src,np.float32([[1,0,dx],[0,1,0]]),(w,h),borderMode=cv2.BORDER_CONSTANT,borderValue=tuple(int(x) for x in CARD_BG))
    out[region]=np.rint(shifted.astype(np.float32)*u+CARD_BG*(1-u)).astype(np.uint8)

def object_center(image,region):
    a=image[region].astype(np.float32);ys,xs=np.where(np.linalg.norm(a-np.array(OBJECT_COLOR),axis=2)<62)
    return float(xs.mean()) if len(xs)>=18 else None

def presenter_tile(image,source):
    x,y=PIP_CENTER;r=PIP_RADIUS
    h,w=source.shape[:2];crop=source[round(.28*h):round(.68*h),round(.17*w):round(.83*w)]
    face=cv2.resize(crop,(2*r,2*r),interpolation=cv2.INTER_AREA)
    roi=image[y-r:y+r,x-r:x+r]; yy,xx=np.ogrid[:2*r,:2*r];mask=(xx-r)**2+(yy-r)**2<=(r-3)**2
    roi[mask]=face[mask];cv2.circle(image,(x,y),r-2,(191,224,117),3,cv2.LINE_AA)
    return image

def card(path,role,title,rows,font_path,artwork=None,profile=None):
    # Original design: teal data panel / causal reading order, no copied template artwork.
    im=Image.new('RGB',(540,960),'#0b202a'); d=ImageDraw.Draw(im)
    def f(z):return ImageFont.truetype(str(font_path),z,index=2)
    if profile in ('flow-cinematic/v1','flow-object/v1',world_scene.PROFILE):
        require(artwork is not None,'cinematic flow requires a bound concept asset')
        src=cv2.imread(str(artwork));require(src is not None,'unreadable concept asset')
        h,w=src.shape[:2];z=max(540/w,960/h);src=cv2.resize(src,(round(w*z),round(h*z)),interpolation=cv2.INTER_LINEAR);h,w=src.shape[:2];src=src[(h-960)//2:(h-960)//2+960,(w-540)//2:(w-540)//2+540]
        # Use a real scene under the diagram; preserve an uncluttered subtitle safe zone.
        fade=np.interp(np.arange(960),[0,180,330,690,830,959],[.36,.45,.68,.68,.9,.94]).astype(np.float32)[:,None,None];base=(src*(1-fade)+np.array([34,22,11],np.float32)*fade).astype(np.uint8)
        im=Image.fromarray(cv2.cvtColor(base,cv2.COLOR_BGR2RGB));d=ImageDraw.Draw(im)
    elif artwork is None:
        for y in range(0,960,8):
            t=y/960;d.rectangle((0,y,539,y+7),fill=(int(11+5*t),int(29+13*t),int(39+12*t)))
    else:
        # Warm paper and a clearly marked conceptual image, not a fabricated document.
        rng=np.random.default_rng(281);base=np.full((960,540,3),[231,222,203],dtype=np.float32)
        base+=rng.normal(0,1.8,(960,540,1));im=Image.fromarray(np.clip(base,0,255).astype(np.uint8));d=ImageDraw.Draw(im)
        tile=Image.open(artwork).convert('RGB');tile.thumbnail((154,103));im.paste(tile,(342,95));d.rounded_rectangle((338,91,500,202),radius=3,outline='#537766',width=3)
        d.text((419,202),'AI 概念图',font=f(13),fill='#3d5a51',anchor='ms')
        # Maintain dark lower subtitle safe zone rather than copying the reference branding.
        for y in range(760,960):
            t=min(1,(y-760)/75);d.line((0,y,539,y),fill=tuple(int(a*(1-t)+b*t) for a,b in zip((231,222,203),(14,26,30))))
    d.rounded_rectangle((21,34,519,754),radius=20,outline='#6c8779' if artwork and profile not in ('flow-cinematic/v1','flow-object/v1',world_scene.PROFILE) else '#3b6470',width=2)
    d.rounded_rectangle((39,55,183,89),radius=14,fill='#174656');d.text((111,72),'产业解读',font=f(20),fill='#8ce1e4',anchor='mm')
    for i,line in enumerate(_wrap(d,title,f(34),280 if (artwork and profile not in ('flow-cinematic/v1','flow-object/v1',world_scene.PROFILE)) or profile=='data-live/v1' else 454)):
        d.text((43,112+42*i),line,font=f(34),fill='#193e42' if artwork and profile not in ('flow-cinematic/v1','flow-object/v1',world_scene.PROFILE) else '#f0f6f7')
    d.line((43,209,497,209),fill='#6c8779' if artwork and profile not in ('flow-cinematic/v1','flow-object/v1',world_scene.PROFILE) else '#3d6874',width=2)
    n=len(rows); h=min(230,450//n); y=235
    for i,text in enumerate(rows):
        if profile=='flow-object/v1':
            d.rectangle((45,y,495,y+h-15),fill='#153744')
            d.line((45,y+h-16,495,y+h-16),fill='#42727a',width=1)
        else:
            d.rounded_rectangle((45,y,495,y+h-15),radius=13,fill='#153744',outline='#315d69',width=2)
            d.text((65,y+19),f'{i+1:02d}',font=f(20),fill='#73c8cf')
        match=re.search(r'\d+(?:\.\d+)?(?:%|亿美元|倍|年底|年)',text)
        if role=='data' and match:
            value=match.group(); other=text.replace(value,'',1).strip();d.text((270,y+62),value,font=f(47 if len(value)<8 else 37),fill='#72e0df' if i%2==0 else '#f0c16e',anchor='mm')
            for j,line in enumerate(_wrap(d,other,f(22),390)[:2]):d.text((270,y+102+j*27),line,font=f(22),fill='#d2e8e9',anchor='mm')
        else:
            illustrated=profile in ('flow-illustrated/v1','flow-cinematic/v1','flow-object/v1',world_scene.PROFILE)
            if profile=='flow-object/v1':draw_3d_icon(d,icon_kind(text),135,y+(h-15)//2)
            elif illustrated:draw_icon(d,icon_kind(text),110,y+(h-15)//2)
            lines=_wrap(d,text,f(27 if illustrated else 28),270 if profile=='flow-object/v1' else 290 if illustrated else 370); require(len(lines)<=3,'card text too long')
            for j,line in enumerate(lines):d.text((337 if profile=='flow-object/v1' else 312 if illustrated else 270,y+(h-15)/2+31*(j-(len(lines)-1)/2)),line,font=f(27 if illustrated else 28),fill='#e9f3f3',anchor='mm')
        if profile=='data-live/v1' and bounded_ratio(text) is not None:
            _,_,gy=gauge_geometry(n,i)
            d.text((102,gy+19),'0%',font=f(13),fill='#b3ced0',anchor='lm');d.text((438,gy+19),'100%',font=f(13),fill='#b3ced0',anchor='rm')
        if i<n-1 and role=='flow' and profile not in ('flow-cinematic/v1','flow-object/v1',world_scene.PROFILE):d.polygon([(264,y+h-14),(276,y+h-14),(270,y+h-3)],fill='#8ce1e4')
        y+=h
    d.text((43,715),'口播整理 · 数据与观点未独立核实',font=f(18),fill='#3d5a51' if artwork and profile not in ('flow-cinematic/v1','flow-object/v1',world_scene.PROFILE) else '#9bc2c9')
    if profile in ('flow-cinematic/v1','flow-object/v1',world_scene.PROFILE):
        d.text((495,204),'AI 概念示意',font=f(14),fill='#d2e8e9',anchor='rs')
    if profile=='data-live/v1':
        bgr=cv2.cvtColor(np.array(im),cv2.COLOR_RGB2BGR)
        for i,text in enumerate(rows):
            value=bounded_ratio(text)
            if value is not None:draw_gauge(bgr,n,i,value)
        im=Image.fromarray(cv2.cvtColor(bgr,cv2.COLOR_BGR2RGB))
    im.save(path,quality=95,subsampling=0)

def build(plan,cues,decisions,stage_plan,font,source_hash,caption_hash,reference_hash):
    require(decisions['schema']=='director-template-decisions/v1' and decisions['source_sha256']==source_hash and decisions['caption_sha256']==caption_hash and decisions['reference_sha256']==reference_hash,'editorial decision identity mismatch')
    p=copy.deepcopy(plan); shots=[]; records=[]; cursor=0; n=len(cues)
    def start(i):return 0 if i==1 else frame(cues[i-1]['start_ms'])
    def end(i):return p['frames'] if i==n else start(i+1)
    def piece(a,b,anchor=None):
        i=anchor or a;return dict(start=start(a),end=end(b),mode='person',label='',number='',transition='cut',cue=i,source_excerpt=cues[i-1]['text'])
    for d in decisions['segments']:
        a,b=d['start_cue'],d['end_cue'];role=d['role']; require(type(a) is int and type(b) is int and cursor<a<=b<=n and b-a<=5 and role in ROLES-{'presenter'},'invalid editorial segment')
        if cursor+1<a:shots.append(piece(cursor+1,a-1))
        anchor=d.get('anchor',a);require(type(anchor) is int and a<=anchor<=b,'invalid anchor')
        s=piece(a,b,anchor); require(45<=s['end']-s['start']<=600,'invalid auxiliary duration')
        excerpt=' '.join(c['text'] for c in cues[a-1:b]); title=d['title'];require(isinstance(title,str) and 0<len(title)<=24 and title in excerpt,'title not supported by draft')
        s.update(transition=d.get('transition','cut'),editorial_role=role)
        if role in ('data','flow'):
            rows=[]
            for i,text in d['rows']:
                require(type(i) is int and a<=i<=b and isinstance(text,str) and 0<len(text)<=40 and text in cues[i-1]['text'],'card row not supported by draft');rows.append(text)
            require(1<=len(rows)<=3,'invalid row count')
            name=f'card-{a:03d}';path=stage_plan.parent/'assets'/f'{name}.jpg'
            art=d.get('paper_asset'); artwork=None
            if art is not None:
                require(role=='flow' and art in p['assets'] and p['assets'][art]['kind']=='generated','invalid paper artwork')
                artwork=stage_plan.parent/p['assets'][art]['path']
                require(sha(artwork)==p['assets'][art]['sha256'],'paper artwork changed')
            profile=d.get('visual_profile')
            require(profile is None or (profile=='data-live/v1' and role=='data' and artwork is None) or (profile in ('flow-illustrated/v1','flow-cinematic/v1','flow-object/v1',world_scene.PROFILE) and role=='flow' and (profile not in ('flow-cinematic/v1','flow-object/v1',world_scene.PROFILE) or artwork is not None)),'invalid visual profile')
            card(path,role,title,rows,font,artwork=artwork,profile=profile)
            p['assets'][name]={'path':f'assets/{name}.jpg','sha256':sha(path),'kind':'illustration','origin':'original procedural editorial card from unapproved source captions','editorial_card':True,'rows':d['rows'],'title':title,'card_role':role}
            if profile is not None:p['assets'][name]['visual_profile']=profile
            if artwork is not None:p['assets'][name]['artwork_sha256']=p['assets'][art]['sha256'];p['assets'][name]['card_style']='cinematic' if profile in ('flow-cinematic/v1','flow-object/v1',world_scene.PROFILE) else 'paper'
            s.update(mode=name,motion='push',card_timing='progressive/v1')
            if profile==world_scene.PROFILE:
                kinds=[icon_kind(text) for text in rows]
                require(len(kinds)==3 and all(k in world_scene.KINDS for k in kinds),'unsupported world concepts')
                p['assets'][name].update(world_kinds=kinds,world_end=s['end'])
                starts=[frame(cues[i-1]['start_ms']) for i,_ in d['rows']]
                image=cv2.imread(str(path)); image=world_scene.scene(image,starts,(s['start']+s['end'])//2,p['assets'][name],font_path=font)
                require(cv2.imwrite(str(path),image,[cv2.IMWRITE_JPEG_QUALITY,96]),'world authored still failed');p['assets'][name]['sha256']=sha(path)
        else:
            asset=d['asset'];require(asset in p['assets'] and p['assets'][asset]['kind']=='generated','invalid conceptual asset')
            s.update(mode=asset+('_pip' if d.get('pip',False) else ''),label=title,motion=d.get('motion','dolly'),generated_layout=d.get('layout','immersive'),pip_position=d.get('pip_position','upper'))
            if role=='collage':
                pair=d['pair'];require(type(pair) is list and len(pair)==2 and pair[0]==asset and pair[1] in p['assets'] and pair[0]!=pair[1],'invalid collage pair')
                # Existing verifier only admits an explicit dual concept in one cue.
                from spatial_plan import valid
                trial=dict(s,mode=asset,collage=pair,transition='wipe',motion='push',label='')
                require(valid(trial,p['assets']),'collage not supported by anchor cue');s=trial;s['collage_style']='paper';s['label']=title
        if d.get('packaging'):
            from layer_program import PROGRAM,valid
            s['scene_program']=PROGRAM;require(valid(s),'unsupported packaging program')
        shots.append(s);records.append({'role':role,'cue_range':[a,b],'title':title,'anchor':anchor});cursor=b
    if cursor<n:shots.append(piece(cursor+1,n))
    for i,s in enumerate(shots):s['shot_id']=f'shot-{i+1:03d}'
    hook=decisions.get('opening_hook')
    if hook is not None:
        require(shots[0]['mode']=='person' and isinstance(hook,str) and 0<len(hook)<=20 and hook in shots[0]['source_excerpt'],'opening hook not source-bound');shots[0]['label']=hook
    p['shots']=shots
    if 'brand' in decisions:
        p['editorial_brand']=decisions['brand'];brand_contract(p,cues)
    p['limitations'].append('Reference-role migration uses external typed editorial decisions on draft captions; no independent semantic approval. No reference imagery/audio copied.')
    return p,records

CARD_BG=np.array([68,55,21],dtype=np.uint8)  # RGB #153744, BGR canvas

def card_region(n,index):
    h=min(230,450//n);y=235+index*h
    return (slice(y+8,y+h-22),slice(55,485))

def card_contract(plan,shot,cues):
    timing=shot.get('card_timing')
    asset=plan['assets'].get(shot['mode'].removesuffix('_pip'),{})
    if not asset.get('editorial_card'):
        require(timing is None,'non-card timing');return None
    require(timing=='progressive/v1' and shot['mode'] in plan['assets'] and not shot.get('collage') and not shot.get('scene_program'),'invalid card program')
    rows=asset['rows']; require(1<=len(rows)<=3 and asset.get('card_role') in ('data','flow') and asset['card_role']==shot.get('editorial_role'),'invalid card program role')
    profile=asset.get('visual_profile');require(profile is None or profile in VISUAL_PROFILES and ((profile=='data-live/v1')==(asset['card_role']=='data')),'invalid card visual profile')
    prev=0;starts=[]
    for i,text in rows:
        require(type(i) is int and prev<=i<=len(cues) and i>=1 and isinstance(text,str) and text in cues[i-1]['text'],'unbound card text');prev=i
        start=frame(cues[i-1]['start_ms']);end=frame(cues[i-1]['end_ms']);require(shot['start']<=start<shot['end'] and end>start,'card row timing outside shot');starts.append(start)
    if profile in ('flow-cinematic/v1','flow-object/v1',world_scene.PROFILE):
        require(asset.get('card_style')=='cinematic' and len(starts)>=2 and all(b-a>=30 for a,b in zip(starts,starts[1:])) and shot['end']-starts[-1]>=24,'invalid cinematic flow timing')
    if profile==world_scene.PROFILE:
        kinds=[icon_kind(text) for _,text in rows]
        sweep=asset.get('world_camera_milli',1000);require(type(sweep) is int and 500<=sweep<=1800,'invalid world camera sweep')
        detail=asset.get('world_detail',0);packet=asset.get('world_packet_milli',1000);require(type(detail) is int and detail in (0,1) and type(packet) is int and 1000<=packet<=1800 and packet%50==0,'invalid world mechanism')
        finish=asset.get('world_finish_milli',0);require(type(finish) is int and 0<=finish<=1000 and finish%250==0,'invalid world finish')
        require(len(starts)==3 and kinds==asset.get('world_kinds') and all(k in world_scene.KINDS for k in kinds) and asset.get('world_end')==shot['end'],'invalid world scene contract')
    return starts

FLOW_X=32
FLOW_COLOR=(38,176,249)

def flow_center(n,j):
    h=min(230,450//n);return 235+j*h+(h-15)//2

def flow_pulse(image,starts,i):
    # Draw the diagram relationship only when the next spoken concept starts.
    # The actual moving object is independent of background, text and presenter.
    n=len(starts)
    for j in range(1,n):
        if i<starts[j]:continue
        a,b=flow_center(n,j-1),flow_center(n,j)
        cv2.line(image,(FLOW_X,a),(FLOW_X,b),(87,113,126),2,cv2.LINE_AA)
        elapsed=i-starts[j]
        if elapsed<24:
            u=(elapsed+1)/24;v=round(a+(b-a)*u)
            cv2.line(image,(FLOW_X,max(a,v-24)),(FLOW_X,v),FLOW_COLOR,5,cv2.LINE_AA)
            cv2.circle(image,(FLOW_X,v),6,FLOW_COLOR,-1,cv2.LINE_AA)
        else:cv2.circle(image,(FLOW_X,b),3,(133,194,192),-1,cv2.LINE_AA)
    return image

def progressive_card(image,starts,i,asset=None,source=None,font_path=None):
    if asset and asset.get('visual_profile')==world_scene.PROFILE:
        return world_scene.scene(image,starts,i,asset,font_path=font_path)
    out=image.copy();n=len(starts)
    for j,start in enumerate(starts):
        roi=out[card_region(n,j)];u=max(0.,min(1.,(i-start+1)/6));
        if u<1:roi[:]=np.rint(roi.astype(np.float32)*u+CARD_BG*(1-u)).astype(np.uint8)
    active=[j for j,start in enumerate(starts) if i>=start]
    if active:
        h=min(230,450//n);y=235+active[-1]*h;cv2.line(out,(46,y+12),(46,y+h-27),(224,224,114),4,cv2.LINE_AA)
    if asset and asset.get('visual_profile')=='data-live/v1':
        require(source is not None,'live card requires source frame')
        presenter_tile(out,source)
        for j,(_,text) in enumerate(asset['rows']):
            value=bounded_ratio(text)
            if value is not None and i>=starts[j]:draw_gauge(out,n,j,value,(i-starts[j]+1)/18)
    if asset and asset.get('visual_profile') in ('flow-cinematic/v1','flow-object/v1',world_scene.PROFILE):
        flow_pulse(out,starts,i)
        if asset.get('visual_profile')=='flow-object/v1':
            for j in range(len(starts)):move_object(out,image,starts,j,i)
    return out

def verify_cards(plan_path,video,cues,source=None):
    """Independent actual-pixel before/after test of the temporal reveal contract.
    No use of the renderer's frame output. Only decoded file and authored card.
    This is not OCR or audio alignment. A row with no pre-reveal interval in its
    shot gets no before test; a post-reveal sample is mandatory.
    """
    p=read(plan_path);cap=cv2.VideoCapture(str(video));rows=[];vh=sha(video);ph=sha(plan_path);src=cv2.VideoCapture(str(source)) if source else None;source_hash=sha(source) if source else None
    try:
        for j,s in enumerate(p['shots'],1):
            starts=card_contract(p,s,cues)
            if starts is None:continue
            asset=p['assets'][s['mode']];image=cv2.imread(str(Path(plan_path).parent/asset['path']));require(image is not None and image.shape==(960,540,3),'invalid card raster')
            if asset.get('visual_profile')==world_scene.PROFILE:
                measurements=[];end=s['end']
                targets=sorted({f for start in starts for f in (start-4,start+25) if s['start']<=f<end}|{end-12})
                for f in targets:
                    require(cap.set(cv2.CAP_PROP_POS_FRAMES,f),'world seek failed');ok,im=cap.read();require(ok,'world decode failed')
                    for k,obs in enumerate(world_scene.measure(im)):
                        visible=f>=starts[k]+20;want=world_scene.expected_x(k,f,starts,end,asset.get("world_camera_milli",1000)) if visible else None
                        # At these probes, objects either have not appeared or have completed entry.
                        if starts[k]<=f<starts[k]+20:continue
                        passed=obs['pixels']>=140 and obs['center_x'] is not None and abs(obs['center_x']-want)<=42 if visible else obs['pixels']<=90
                        measurements.append({'frame':f,'object':k+1,'expected_visible':visible,'expected_x':round(want,2) if want is not None else None,**obs,'passed':bool(passed)})
                rows.append({'shot':j,'mechanism':'perspective_world_staged_objects','samples':measurements,'status':'passed' if all(x['passed'] for x in measurements) else 'review_required'})
                continue
            for k,start in enumerate(starts):
                region=card_region(len(starts),k);expected=image[region].astype(np.float32);bg=CARD_BG.astype(np.float32)
                mask=(np.abs(expected-bg).mean(axis=2)>35);require(mask.sum()>=100,'insufficient card contrast')
                samples=[];before=max(s['start']+10,start-4);after=max(s['start']+10,start+(21 if asset.get('visual_profile')=='flow-object/v1' or (asset.get('visual_profile')=='data-live/v1' and bounded_ratio(asset['rows'][k][1]) is not None) else 7))
                targets=[]
                if before<start:targets.append(('hidden',before))
                require(after<s['end'],'insufficient post-reveal frames');targets.append(('visible',after))
                for wanted,f in targets:
                    require(cap.set(cv2.CAP_PROP_POS_FRAMES,f),'card seek failed');ok,im=cap.read();require(ok and im.shape==image.shape,'card decode failed')
                    actual=im[region].astype(np.float32);dist_full=np.abs(actual-expected).mean(axis=2);dist_blank=np.abs(actual-bg).mean(axis=2)
                    agreement=float(((dist_full<dist_blank) if wanted=='visible' else (dist_blank<dist_full))[mask].mean());samples.append({'frame':f,'expected':wanted,'agreement':round(agreement,4),'passed':agreement>=.85})
                rows.append({'shot':j,'row':k+1,'reveal_frame':start,'samples':samples,'status':'passed' if all(x['passed'] for x in samples) else 'review_required'})
                if asset.get('visual_profile')=='data-live/v1':
                    value=bounded_ratio(asset['rows'][k][1])
                    if value is not None:
                        measurements=[];x0,x1,y=gauge_geometry(len(starts),k)
                        for elapsed in (5,11,21):
                            f=start+elapsed;require(f<s['end'],'gauge interval truncated');require(cap.set(cv2.CAP_PROP_POS_FRAMES,f),'gauge seek failed');ok,im=cap.read();require(ok,'gauge decode failed')
                            pix=im[y+3:y+8,x0:x1].astype(np.float32);distance=np.linalg.norm(pix-np.array(GAUGE_COLOR),axis=2);actual=float((distance<55).mean());expected=value/100*min(1.,(elapsed+1)/18)
                            measurements.append({'frame':f,'expected_fraction':round(expected,4),'observed_fraction':round(actual,4),'passed':abs(actual-expected)<=.08})
                        rows.append({'shot':j,'row':k+1,'mechanism':'bounded_ratio_animation','samples':measurements,'status':'passed' if all(x['passed'] for x in measurements) else 'review_required'})
            if asset.get('visual_profile')=='flow-object/v1':
                for k,start in enumerate(starts):
                    region=object_region(len(starts),k);baseline=object_center(image,region);require(baseline is not None,'missing object marker in authored asset');measurements=[]
                    for elapsed in ((-4,5,11,21) if start-4>=s['start'] else (5,11,21)):
                        f=start+elapsed;require(f<s['end'],'object sample outside shot');require(cap.set(cv2.CAP_PROP_POS_FRAMES,f),'object seek failed');ok,im=cap.read();require(ok,'object decode failed');obs=object_center(im,region);want=None if elapsed<0 else baseline+object_shift(elapsed);passed=(obs is None) if want is None else (obs is not None and abs(obs-want)<=7)
                        measurements.append({'frame':f,'expected_x':None if want is None else round(want,2),'observed_x':None if obs is None else round(obs,2),'passed':passed})
                    rows.append({'shot':j,'row':k+1,'mechanism':'independent_object_entry','samples':measurements,'status':'passed' if all(x['passed'] for x in measurements) else 'review_required'})
            if asset.get('visual_profile') in ('flow-cinematic/v1','flow-object/v1',world_scene.PROFILE):
                for k in range(1,len(starts)):
                    a,b=flow_center(len(starts),k-1),flow_center(len(starts),k);measurements=[]
                    for elapsed in (-4,5,11,20):
                        f=starts[k]+elapsed;require(f>=s['start'] and f<s['end'],'flow pulse sample out of range');require(cap.set(cv2.CAP_PROP_POS_FRAMES,f),'flow seek failed');ok,im=cap.read();require(ok,'flow decode failed')
                        roi=im[a-4:b+8,FLOW_X-7:FLOW_X+8].astype(np.float32);mask=np.linalg.norm(roi-np.array(FLOW_COLOR),axis=2)<50;ys=np.where(mask)[0];obs=None if len(ys)<8 else float(np.max(ys)+a-4-5)
                        want=None if elapsed<0 else a+(b-a)*(elapsed+1)/24;passed=(obs is None) if want is None else (obs is not None and abs(obs-want)<=9)
                        measurements.append({'frame':f,'expected_y':None if want is None else round(want,2),'observed_y':obs,'passed':passed})
                    rows.append({'shot':j,'row':k+1,'mechanism':'cue_linked_flow_pulse','samples':measurements,'status':'passed' if all(x['passed'] for x in measurements) else 'review_required'})
            if asset.get('visual_profile')=='data-live/v1':
                require(src is not None and src.isOpened(),'missing live card source evidence');measurements=[];x,y=PIP_CENTER;r=PIP_RADIUS
                # Compare actual decoded PIP against independently decoded source at the same time.
                for f in sorted({s['start']+12,(s['start']+s['end'])//2,s['end']-12}):
                    require(cap.set(cv2.CAP_PROP_POS_FRAMES,f) and src.set(cv2.CAP_PROP_POS_FRAMES,f),'live inset seek failed');ok,im=cap.read();ok2,origin=src.read();require(ok and ok2,'live inset decode failed')
                    h,w=origin.shape[:2];crop=origin[round(.28*h):round(.68*h),round(.17*w):round(.83*w)];want=cv2.resize(crop,(2*r,2*r),interpolation=cv2.INTER_AREA).astype(np.float32)
                    got=im[y-r:y+r,x-r:x+r].astype(np.float32);yy,xx=np.ogrid[:2*r,:2*r];mask=(xx-r)**2+(yy-r)**2<(r-8)**2
                    error=float(np.abs(want-got)[mask].mean());measurements.append({'frame':f,'mean_absolute_error':round(error,3),'passed':error<=18})
                rows.append({'shot':j,'mechanism':'live_presenter_inset','samples':measurements,'status':'passed' if all(x['passed'] for x in measurements) else 'review_required'})
    finally:
        cap.release()
        if src is not None:src.release()
    if source:require(sha(source)==source_hash,'source changed during live inset verification')
    require(sha(video)==vh and sha(plan_path)==ph,'card evidence changed')
    return {'schema':'director-editorial-card-review/v1','plan_sha256':ph,'video_sha256':vh,'source_sha256':source_hash,'records':rows,'status':'passed' if all(x['status']=='passed' for x in rows) else 'review_required','limitations':['Actual pixels test row visibility before/after source cue start, not OCR, fact checking, or independent speech alignment.'],'promotion_allowed':False}

def card_failures(review):
    result={}
    for r in review['records']:
        for sample in r['samples']:
            if not sample['passed']:result.setdefault(r['shot'],dict(kind='editorial_card',id=r['shot'],frame=sample['frame']))
    return list(result.values())

def brand_contract(plan,cues):
    brand=plan.get('editorial_brand')
    if brand is None:return None
    require(isinstance(brand,dict) and set(brand)=={'name','tagline'} and all(isinstance(brand[k],list) and len(brand[k])==2 for k in brand),'invalid brand contract')
    labels=[]
    for k in ('name','tagline'):
        i,t=brand[k];require(type(i) is int and 1<=i<=len(cues) and isinstance(t,str) and 1<=len(t)<=12 and t in cues[i-1]['text'],'brand not source-bound');labels.append(t)
    return labels
