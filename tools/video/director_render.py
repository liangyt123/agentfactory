import layer_program
import template_migration
import spatial_layers
import cv2,numpy as np, pathlib,json,hashlib,math,subprocess,sys,os,re,bisect,concurrent.futures
from PIL import Image,ImageDraw,ImageFont
# Explicit configuration; never infer the user's workspace.
from director_cache import keys, chunk_receipt, reusable_chunk, require, read, sha
R=V=SOURCE=P=N=W=H=C=CAPTIONS=FONT=KEYS=None

def configure(plan, source, captions, chunks, font_path, runtime):
 global R,SOURCE,P,N,W,H,C,CAPTIONS,FONT,KEYS
 R=pathlib.Path(plan).parent; SOURCE=pathlib.Path(source); CAPTIONS=pathlib.Path(captions)
 P=read(plan); N=P['frames']; W,H=P['width'],P['height']; C=pathlib.Path(chunks); C.mkdir(exist_ok=True)
 FONT=pathlib.Path(font_path); KEYS=keys(P,runtime)

cv2.setNumThreads(1)
def font(size):return ImageFont.truetype(str(FONT),size,index=2)
def smooth(x):x=max(0,min(1,x));return x*x*(3-2*x)
def overlay(text):
 d=ImageDraw.Draw(Image.new('RGB',(1,1)))
 for z in range(31,21,-1):
  f=font(z)
  if d.textlength(text,font=f)<=500:lines=[text];break
  options=[]
  for i in range(1,len(text)):
   if re.match('[A-Za-z0-9.%]',text[i-1]) and re.match('[A-Za-z0-9.%]',text[i]):continue
   if text[i] in '，。、；！？：%）' or text[i-1] in '（':continue
   a,b=text[:i].strip(),text[i:].strip();x,y=d.textlength(a,font=f),d.textlength(b,font=f)
   if max(x,y)<=500:options.append((abs(x-y),a,b))
  if options:_,a,b=min(options);lines=[a,b];break
 else:raise ValueError('caption overflows: '+text)
 im=Image.new('RGBA',(W,100));d=ImageDraw.Draw(im)
 for i,t in enumerate(lines):d.text((W/2,49-(len(lines)-1)*19+i*38),t,font=f,fill='white',stroke_width=3,stroke_fill='#0a0e13',anchor='mm')
 return rgba(im)
def rgba(im):
 a=np.asarray(im);return a[:,:,:3][:,:,::-1].copy(),a[:,:,3:4].astype(np.float32)/255
def title(s):
 im=Image.new('RGBA',(W,190));d=ImageDraw.Draw(im);num=s['number'];text=s['label'];is_person=s['mode']=='person';
 if not text:return None
 if is_person:
  f=font(28 if len(text)<13 else 24);d.rounded_rectangle((24,26,36+int(d.textlength(text,font=f)),70),radius=5,fill=(8,18,28,212));d.rectangle((24,26,28,70),fill='#e9bc74');d.text((40,48),text,font=f,fill='white',anchor='lm')
  if num:d.text((35,125),num,font=font(49),fill='#ffe0a4',stroke_width=3,stroke_fill='#111820',anchor='lm');d.text((35,167),'口播数据 · 未独立核实',font=font(15),fill='white',stroke_width=1,stroke_fill='#111820',anchor='lm')
 else:
  f=font(36 if len(text)<13 else 29);d.text((W/2,46),text,font=f,fill='#eaf2f2',stroke_width=1,stroke_fill='#17212e',anchor='mm');d.line((W/2-32,82,W/2+32,82),fill='#bd9b69',width=2)
  if num:d.text((W/2,136),num,font=font(64),fill='#ffe0a4',stroke_width=2,stroke_fill='#382e22',anchor='mm');d.text((W/2,183),'口播数据 · 未独立核实',font=font(14),fill='#dae1e2',anchor='ms')
 return rgba(im)
def blend(im,o,y=0):
 if o is None:return
 b,a=o;roi=im[y:y+b.shape[0]];roi[:]=(roi*(1-a)+b*a).astype(np.uint8)
def cropzoom(im,z,dx=0,dy=0):
 h,w=im.shape[:2];nw,nh=int(w/z),int(h/z);x=max(0,min(w-nw,int((w-nw)/2+dx)));y=max(0,min(h-nh,int((h-nh)/2+dy)));return cv2.resize(im[y:y+nh,x:x+nw],(W,H))
def fit_cover(im,w,h):
 ih,iw=im.shape[:2];scale=max(w/iw,h/ih);a=cv2.resize(im,(math.ceil(iw*scale),math.ceil(ih*scale)),interpolation=cv2.INTER_AREA if scale<1 else cv2.INTER_LINEAR);y=(a.shape[0]-h)//2;x=(a.shape[1]-w)//2;return a[y:y+h,x:x+w].copy()
def photograph(im):
 # Preserve subject proportions. Background is a soft independent layer.
 bg=fit_cover(im,W,H);bg=cv2.GaussianBlur(bg,(0,0),25);bg=(bg*.34+np.array([16,13,12],np.float32)).clip(0,255).astype(np.uint8)
 h,w=im.shape[:2];scale=min((W-30)/w,450/h);fg=cv2.resize(im,(round(w*scale),round(h*scale)),interpolation=cv2.INTER_AREA);return bg,fg,fit_cover(im,W,H)
def photo_overlay(s,a):
 im=Image.new('RGBA',(W,65));d=ImageDraw.Draw(im);d.rounded_rectangle((10,4,W-10,62),radius=6,fill=(8,13,18,192));d.text((20,17),s['photo_note'],font=font(17),fill='white',anchor='lm');credit=a['author']+' · '+a['license'];d.text((20,44),credit,font=font(13),fill='#dce7e9',anchor='lm');return rgba(im)
def probe(path):return json.loads(subprocess.check_output(['ffprobe','-v','error','-show_entries','stream=codec_type,width,height,nb_frames,r_frame_rate,duration','-of','json',str(path)]))['streams']
def worker(job):
 start,end=job;stem=f'{start:05d}-{end:05d}';key=KEYS[stem];dest=C/f'{stem}-{key}.mp4';receipt=dest.with_suffix('.json')
 if dest.exists() and receipt.exists() and reusable_chunk(dest,read(receipt),stem,key):return (start,end,'cached')
 tmp=dest.with_suffix('.tmp.mp4');tmp.unlink(missing_ok=True)
 render_range(start,end,tmp)
 record=chunk_receipt(tmp,stem,key);os.replace(tmp,dest);pending=receipt.with_suffix('.tmp');pending.write_text(json.dumps(record));os.replace(pending,receipt);return (start,end,'rendered')

def render_range(start,end,tmp):
 require(type(start) is int and type(end) is int and 0<=start<end<=N and end-start<=450,'invalid render range')
 assets={k:cv2.imread(str(R/v['path'])) for k,v in P['assets'].items()};photos={k:photograph(assets[k]) for k,v in P['assets'].items() if v['kind']=='photo'};generated={k:photograph(assets[k]) for k,v in P['assets'].items() if v['kind']=='generated'};cards={k:spatial_layers.card(assets[k]) for k in generated};shots=P['shots'];starts=[s['start'] for s in shots];titles=[title(s) for s in shots];credits=[photo_overlay(s,P['assets'][s['mode'].removesuffix('_pip')]) if s['mode'].removesuffix('_pip') in photos else None for s in shots]
 c=read(CAPTIONS)['cues'];brand_labels=template_migration.brand_contract(P,c);brand_overlay=None
 if brand_labels:
  brand_img=Image.new('RGBA',(W,42));d=ImageDraw.Draw(brand_img);d.rounded_rectangle((W//2-106,5,W//2+106,36),radius=14,fill=(8,25,29,205));d.ellipse((W//2-96,15,W//2-86,25),fill='#80d2cc');d.text((W//2-79,20),'  ·  '.join(brand_labels),font=font(17),fill='#ecf4f3',anchor='lm');brand_overlay=rgba(brand_img)
 card_starts=[template_migration.card_contract(s0,s1,c) for s0,s1 in [(P,x) for x in shots]];cues=[((x['start_ms']*30+999)//1000,(x['end_ms']*30+999)//1000,overlay(x['text'])) for x in c if (x['start_ms']*30+999)//1000<end and (x['end_ms']*30+999)//1000>start];cstarts=[x[0] for x in cues]
 rng=np.random.default_rng(6);particles=rng.uniform([10,180,.3],[W-10,735,1.],(25,3));yy,xx=np.ogrid[:H,:W];wipe=(xx/W*.78+yy/H*.22).astype(np.float32);maskcache={}
 pic=Image.new('RGBA',(W,48));d=ImageDraw.Draw(pic);d.text((20,24),'概念示意 · 非实拍',font=font(17),fill='#d0d9df',anchor='lm');concept=rgba(pic)
 pic=Image.new('RGBA',(W,48));d=ImageDraw.Draw(pic);d.rounded_rectangle((12,6,220,43),radius=4,fill=(5,13,20,215));d.text((20,24),'AI 生成 · 概念示意',font=font(17),fill='#e1e8ec',anchor='lm');ai_credit=rgba(pic)
 def draw(i,f,j):
  s=shots[j];m=s['mode'];t=max(0,min(i-s['start'],s['end']-s['start']-1));u=t/max(1,s['end']-s['start']);q=smooth(t/15)
  if m=='person':im=cropzoom(f,1.01+.055*smooth(u))
  else:
   k=m.removesuffix('_pip');photo=k in photos;ai=k in generated
   if ai:
    bg,fg,full=generated[k];v=smooth(u);direction=1 if s['motion']!='pull' else -1;z=1.02+.13*(v if direction>0 else 1-v)
    if s['generated_layout']=='immersive':
     im=cropzoom(full,z,5*math.sin(math.pi*u),-9*v);fade=np.interp(np.arange(H),[0,130,300,660,830,959],[.65,.45,.02,.04,.55,.78]).astype(np.float32)[:,None,None];im=(im*(1-fade)).astype(np.uint8)
    else:
     im=cropzoom(bg,1.04+.08*v,-9*math.sin(math.pi*u),-5*v)
     scene=assets[k];sw,sh=scene.shape[1],scene.shape[0];ratio=1.06+.12*(v if direction>0 else 1-v);bw=int(650*ratio);bh=int(bw*sh/sw);layer=cv2.resize(scene,(bw,bh));offset=int(25*math.sin(math.pi*u));cx=W//2+offset;cy=430 if not m.endswith('_pip') else 385;cy+=int(12*math.sin(math.pi*u));x=cx-bw//2;y=cy-bh//2;L,T=max(0,x),max(0,y);rr,B=min(W,x+bw),min(H,y+bh);roi=im[T:B,L:rr];a=layer[T-y:B-y,L-x:rr-x];fy=np.arange(T,B)-y;alpha=np.minimum(np.clip(fy/70,0,1),np.clip((bh-1-fy)/70,0,1)).astype(np.float32)[:,None,None];roi[:]=(roi*(1-alpha)+a*alpha).astype(np.uint8)
     if s['motion']=='orbit':
      light=int(W*(.15+.7*v));glow=np.exp(-((np.arange(W)-light)/50)**2).astype(np.float32)[None,:,None]*.055;im=np.minimum(im.astype(np.float32)+glow*np.array([60,115,160],np.float32),255).astype(np.uint8)
   elif photo:
    bg,fg,full=photos[k];v=smooth(u);z=1.0+(.10*v if s['motion']!='pull' else .10*(1-v))
    if s['photo_layout']=='full':
     im=cropzoom(full,z,8*math.sin(u*math.pi),-6*v);fade=np.interp(np.arange(H),[0,100,250,620,790,959],[.58,.47,.06,.08,.44,.70]).astype(np.float32)[:,None,None];im=(im*(1-fade)).astype(np.uint8)
    else:
     im=cropzoom(bg,1.04+.04*v,5*math.sin(u*math.pi),-4*v);fh,fw=fg.shape[:2];scale=1.0+.035*math.sin(u*math.pi);nw=min(W-14,int(fw*scale));nh=int(fh*nw/fw);pic=cv2.resize(fg,(nw,nh));x=(W-nw)//2;cy=430 if s.get('pip_position')!='upper' else 500;y=cy-nh//2+int(10*math.sin(u*math.pi));cv2.rectangle(im,(x-2,y-2),(x+nw+1,y+nh+1),(120,152,170),-1);im[y:y+nh,x:x+nw]=pic
   elif P['assets'][k].get('editorial_card'):
    im=template_migration.progressive_card(assets[k],card_starts[j],i,P['assets'][k],f,FONT);cv2.line(im,(43,688),(497,688),(71,91,96),3,cv2.LINE_AA);cv2.line(im,(43,688),(43+round(454*smooth(u)),688),(188,209,95),3,cv2.LINE_AA)
   else:
    im=cropzoom(assets[k],1.05+.12*smooth(u),14*math.sin(u*math.pi),-10*smooth(u))
    for x,y,v in particles:cv2.circle(im,(int((x+t*v*.12)%W),int((y-t*v*.35)%620+120)),1+int(v>.86),(135,159,166),-1,cv2.LINE_AA)
   if s.get('collage'):
    a,b=s['collage'];(spatial_layers.paper_collage if s.get('collage_style')=='paper' else spatial_layers.collage)(im,cards[a],cards[b],u)
   if s.get('scene_program') == layer_program.PROGRAM:
    layer_program.draw(im,t,s['end']-s['start'],FONT)
   if m.endswith('_pip'):
    r=int(85+21*q);size=2*r;pic=cv2.resize(f[220:680,40:500],(size,size));pic=cv2.warpAffine(pic,cv2.getRotationMatrix2D((r,r),-12*(1-q),1),(size,size),borderMode=cv2.BORDER_REFLECT);cv2.circle(pic,(r,r),r-3,(154,184,203),3,cv2.LINE_AA);cx=int(660*(1-q)+(W//2 if s.get('pip_position')=='upper' else 406)*q);cy=222 if s.get('pip_position')=='upper' else 630;L,T=max(0,cx-r),cy-r;rr,B=min(W,cx+r),cy+r
    if rr>L:
     if r not in maskcache:
      mask=np.zeros((size,size),np.uint8);cv2.circle(mask,(r,r),r-1,255,-1,cv2.LINE_AA);maskcache[r]=mask
     a=L-(cx-r);b=rr-(cx-r);sel=maskcache[r][:,a:b]>0;im[T:B,L:rr][sel]=pic[:,a:b][sel]
   if photo:blend(im,credits[j],y=741)
   elif ai:blend(im,ai_credit,y=742)
   elif not P['assets'][k].get('editorial_card'):blend(im,concept,y=742)
  blend(im,titles[j],y=20 if m!='person' else 0)
  return im
 cap=cv2.VideoCapture(str(SOURCE));require(cap.set(cv2.CAP_PROP_POS_FRAMES,start),'source seek failed')
 proc=subprocess.Popen(['ffmpeg','-v','error','-y','-f','rawvideo','-pix_fmt','bgr24','-s',f'{W}x{H}','-r','30','-i','-','-an','-c:v','libx264','-threads','1','-preset','ultrafast','-crf','22','-pix_fmt','yuv420p','-video_track_timescale','90000',str(tmp)],stdin=subprocess.PIPE)
 try:
  for i in range(start,end):
   ok,f=cap.read();require(ok,'source frame decode failed');f=cv2.resize(f,(W,H));j=bisect.bisect_right(starts,i)-1;s=shots[j];im=draw(i,f,j);t=i-s['start'];tr=s['transition'];n=9 if tr in ('blur','wipe') else 7
   if j and tr!='cut' and t<n:
    q=smooth((t+1)/n);old=draw(i,f,j-1)
    if tr=='blur':im=cv2.blur(cv2.addWeighted(old,1-q,im,q,0),(1+2*int(10*math.sin(math.pi*q)),3))
    elif tr=='wipe':im=spatial_layers.reveal(old,im,(t+1)/n,P.get("wipe_profiles",{}).get(s["shot_id"],P.get("wipe_profile","smooth-v1")))
    elif tr=='slide':
     shift=int(W*q);im=np.concatenate((old[:,shift:],im[:,:shift]),axis=1) if shift<W else im
    else:im=cv2.addWeighted(old,1-q,im,q,0)
   k=bisect.bisect_right(cstarts,i)-1
   if k>=0 and cues[k][0]<=i<cues[k][1]:blend(im,cues[k][2],y=810)
   if brand_overlay is not None:blend(im,brand_overlay,y=918)
   proc.stdin.write(im.tobytes())
  proc.stdin.close();require(proc.wait()==0,'ffmpeg render failed')
 finally:
  cap.release()
  if proc.poll() is None:proc.kill();proc.wait()
