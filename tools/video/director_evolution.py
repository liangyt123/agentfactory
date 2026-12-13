#!/usr/bin/env python3
"""Native bounded local-scene search. Measurements are not artistic approval.
Only the registered camera sweep primitive may change; actual Director rendering
is reused for exact shot ranges. Reference pixels never enter the candidate.
"""
import contextlib, json, os, sys, tempfile, subprocess
from pathlib import Path
sys.path.insert(0,str(Path(__file__).resolve().parent))
import cv2
import numpy as np
import director_render as render
import director_runtime as runtime
import template_migration as migration
import world_scene
import director_resource_space as resource_space
from director_cache import read, sha, require, inside, validated

cv2.setNumThreads(1)

def motion(path,start,end):
    raw=subprocess.check_output(['ffmpeg','-v','error','-threads','1','-ss',str(start),'-i',str(path),'-t',str(end-start),'-an','-vf','fps=5,scale=270:480','-pix_fmt','bgr24','-f','rawvideo','-'],timeout=90)
    frames=np.frombuffer(raw,np.uint8).reshape(-1,480,270,3);vals=[]
    for a,b in zip(frames,frames[1:]):
        a=cv2.cvtColor(a[95:347],cv2.COLOR_BGR2GRAY);b=cv2.cvtColor(b[95:347],cv2.COLOR_BGR2GRAY)
        pts=cv2.goodFeaturesToTrack(a,180,.012,5)
        if pts is None:continue
        nxt,status,_=cv2.calcOpticalFlowPyrLK(a,b,pts,None,winSize=(21,21),maxLevel=3)
        if nxt is None:continue
        x=pts[status.ravel()>0].reshape(-1,2);y=nxt[status.ravel()>0].reshape(-1,2)
        if len(x)>=12:vals.append(float(np.median(np.linalg.norm(y-x,axis=1))))
    require(len(frames)>=10 and len(vals)>=.8*(len(frames)-1),'insufficient tracked evidence')
    return {'flow_milli':round(1000*float(np.median(vals))), 'frames':len(frames),'valid_pairs':len(vals)}

def inputs(req):
    s=req['spec'];required={'workspace','plan','source','captions','font','reference','fit_shot','holdout_shot','fit_reference','holdout_reference'};require(required<=set(s)<=required|{'resource2skill_checkout','resource2skill_wiki','production_state'},'invalid evolution spec')
    root=Path(s['workspace']).resolve(strict=True);out=Path(req['output']).resolve(strict=True)
    require(out.is_relative_to(root) and out!=root,'output outside workspace')
    files={k:inside(root,s[k]) for k in ('plan','source','captions','reference')};files['font']=Path(s['font']).resolve(strict=True)
    identity={k:sha(v) for k,v in files.items()};p,c=validated(root,files['plan'],files['source'],files['captions']);runtime.check_edit_semantics(p,c)
    require(identity['reference']==p['reference_sha256'],'reference mismatch')
    require(s['fit_shot']!=s['holdout_shot'],'holdout shot must differ')
    shots={x['shot_id']:x for x in p['shots']};picked={}
    for role in ('fit','holdout'):
        shot=shots[s[role+'_shot']];asset=p['assets'][shot['mode']];require(asset.get('visual_profile')==world_scene.PROFILE and asset.get('world_camera_milli',1000)==1000 and shot['transition']=='cut' and 60<=shot['end']-shot['start']<=450,'unsupported baseline shot');picked[role]=shot
        r=s[role+'_reference'];require(type(r) is list and len(r)==2 and all(type(x) is int for x in r) and 0<=r[0]<r[1] and 3<=r[1]-r[0]<=15,'invalid reference window')
    require(picked['fit']['mode']!=picked['holdout']['mode'],'holdout must use different asset')
    a,b=s['fit_reference'],s['holdout_reference'];require(a[1]<=b[0] or b[1]<=a[0],'reference windows overlap')
    # Bind every immutable input and actual renderer environment on resume.
    identity['runtime']=runtime.runtime_identity(files['font'])
    if req.get('research_space'):
        identity['research_tools']=resource_space.research_identity(s)
        if 'production_state' in s:identity['production_state']=sha(inside(root,s['production_state']))
    if 'identity' in req:require(identity==req['identity'],'evolution inputs or runtime changed')
    return s,root,out,files,p,c,picked,identity

def mutate(p,shot,scale):
    require(type(scale) is int and 500<=scale<=1800,'camera sweep out of bounds')
    p['assets'][shot['mode']]['world_camera_milli']=scale

def gate(video,shot,asset,starts,scale):
    cap=cv2.VideoCapture(str(video));checks=[];end=shot['end'];offset=shot['start']
    try:
        targets=sorted({f for t in starts for f in (t-4,t+25) if offset<=f<end}|{end-12})
        for f in targets:
            require(cap.set(cv2.CAP_PROP_POS_FRAMES,f-offset),'local seek failed');ok,im=cap.read();require(ok,'local decode failed')
            for k,obs in enumerate(world_scene.measure(im)):
                if starts[k]<=f<starts[k]+20:continue
                visible=f>=starts[k]+20;want=world_scene.expected_x(k,f,starts,end,scale) if visible else None
                passed=obs['pixels']>=140 and obs['center_x'] is not None and abs(obs['center_x']-want)<=42 if visible else obs['pixels']<=90
                checks.append({'frame':f,'object':k+1,'expected_visible':visible,'expected_x':want,**obs,'passed':bool(passed)})
    finally:cap.release()
    require(checks,'missing local gate evidence');return checks

# Registered, bounded mechanism combinations; no arbitrary renderer code.
MECHANISMS={1:(1,1000),2:(0,1800),3:(1,1800),4:(0,1400),5:(1,1400)}

def branch(req,role,scale,mechanism=False,resource=False):
    s,root,out,f,p,c,shots,identity=inputs(req);shot=shots[role];name=f'{role}-resource-{scale}' if resource else f'{role}-mechanism-{scale:02d}' if mechanism else f'{role}-{scale:04d}';dest=out/name
    binding={'identity':identity,'role':role,'scale':scale,'shot':shot['shot_id'],'reference_window':s[role+'_reference']}
    if resource:
        binding['mechanism']=list(resource_space.decode(scale));binding['resource_space_sha256']=sha(out/'resource-space.json')
    elif mechanism:
        require(type(scale) is int and scale in MECHANISMS,'unknown mechanism');binding['mechanism']=list(MECHANISMS[scale])
    if dest.exists():
        record=read(dest/'receipt.json');require(record['binding']==binding and sha(dest/'shot.mp4')==record['video_sha256'] and sha(dest/'plan/director.json')==record['plan_sha256'],'existing branch receipt mismatch')
        return record
    with tempfile.TemporaryDirectory(prefix='.probe-',dir=out) as temp:
        d=Path(temp);plan=runtime.stage_plan(root,f['plan'],f['source'],f['captions'],d/'plan');p=read(plan)
        if mechanism or resource:
            detail,packet=resource_space.decode(scale) if resource else MECHANISMS[scale];p['assets'][shot['mode']].update(world_detail=detail,world_packet_milli=packet)
        else:mutate(p,shot,scale)
        runtime.atomic(plan,p)
        runtime.check_edit_semantics(p,c);render.configure(plan,f['source'],f['captions'],d/'chunks',f['font'],identity['runtime']);video=d/'shot.mp4';render.render_range(shot['start'],shot['end'],video)
        stream=render.probe(video);require(len(stream)==1 and stream[0]['codec_type']=='video' and int(stream[0]['nb_frames'])==shot['end']-shot['start'] and stream[0]['r_frame_rate']=='30/1' and stream[0]['width']==540 and stream[0]['height']==960,'local clip clock mismatch')
        stats=motion(video,0,(shot['end']-shot['start'])/30);target=motion(f['reference'],*s[role+'_reference']);checks=gate(video,shot,p['assets'][shot['mode']],migration.card_contract(p,shot,c),1000 if mechanism or resource else scale)
        require(all(sha(f[k])==identity[k] for k in f),'inputs changed during experiment')
        record={'binding':binding,'role':role,'scale':scale,'error':abs(stats['flow_milli']-target['flow_milli']),'passed':all(x['passed'] for x in checks),'motion':stats,'target':target,'checks':checks,'video_sha256':sha(video),'plan_sha256':sha(plan),'path':str(dest/'shot.mp4'),'promotion_allowed':False}
        runtime.atomic(d/'receipt.json',record);os.rename(d,dest)
    return record

def resource_export(req):
    s,root,out,f,p,c,shots,identity=inputs(req);scale=req['scale'];detail,packet=resource_space.decode(scale)
    dest=out/'resource-candidate-plan'; research=out/'resource-space.json'
    if not dest.exists():
        with tempfile.TemporaryDirectory(prefix='.resource-export-',dir=out) as temp:
            plan=runtime.stage_plan(root,f['plan'],f['source'],f['captions'],Path(temp)/'plan');p=read(plan)
            for shot in shots.values():p['assets'][shot['mode']].update(world_detail=detail,world_packet_milli=packet)
            runtime.check_edit_semantics(p,c);runtime.atomic(plan,p);os.rename(plan.parent,dest)
    plan=dest/'director.json';p,c=validated(root,plan,f['source'],f['captions']);runtime.check_edit_semantics(p,c)
    require(all((p['assets'][x['mode']].get('world_detail'),p['assets'][x['mode']].get('world_packet_milli'))==(detail,packet) for x in shots.values()),'exported resource plan mismatch')
    result={'candidate_plan':str(plan),'candidate_plan_sha256':sha(plan),'promotion_allowed':False}
    if 'production_state' in s:
        seed=inside(root,s['production_state']);require(sha(seed)==identity['production_state'],'production seed changed')
        state=read(seed);require(state['status']=='auto_render_pending' and state['plan_sha256']==identity['plan'] and state['source']==str(f['source']) and state['captions']==str(f['captions']) and state['font']==str(f['font']) and state['workspace']==str(root),'production seed mismatch')
        keep=('workspace','source','captions','font','reference_scan','rules','template_reference','template_labels','editorial_decisions','input_hashes','research','research_sha256')
        state={k:state[k] for k in keep if k in state};state.update(plan=str(plan),plan_sha256=sha(plan),round=1,max_rounds=1,workers=3,status='auto_render_pending',promotion_allowed=False)
        statefile=out/'resource-production-state.json'
        if statefile.exists():require(read(statefile)==state,'production state mismatch')
        else:runtime.atomic(statefile,state)
        result.update(production_state=str(statefile),production_state_sha256=sha(statefile))
    return result

def run(req):
    op=req['operation']
    if op=='prepare':
        *_,identity=inputs(req);return {'identity':identity,'promotion_allowed':False}
    if op=='probe':return branch(req,req['role'],req['scale'])
    if op=='mechanism_probe':return branch(req,req['role'],req['scale'],True)
    if op=='resource_space':return resource_space.research(req,inputs,motion)
    if op=='resource_probe':return branch(req,req['role'],req['scale'],resource=True)
    if op=='resource_export':return resource_export(req)
    if op=='export':
        s,root,out,f,p,c,shots,identity=inputs(req);scale=req['scale'];dest=out/'candidate-plan'
        if not dest.exists():
            with tempfile.TemporaryDirectory(prefix='.export-',dir=out) as temp:
                d=Path(temp);plan=runtime.stage_plan(root,f['plan'],f['source'],f['captions'],d/'plan');p=read(plan)
                for shot in shots.values():mutate(p,shot,scale)
                runtime.check_edit_semantics(p,c);runtime.atomic(plan,p);os.rename(d/'plan',dest)
        plan=dest/'director.json';p,c=validated(root,plan,f['source'],f['captions']);runtime.check_edit_semantics(p,c)
        require(all(p['assets'][x['mode']].get('world_camera_milli')==scale for x in shots.values()),'exported plan mismatch')
        return {'candidate_plan':str(plan),'candidate_plan_sha256':sha(plan),'promotion_allowed':False}
    raise ValueError('unknown operation')

if __name__=='__main__':
    with contextlib.redirect_stdout(sys.stderr):result=run(json.load(sys.stdin))
    print(json.dumps(result,ensure_ascii=False,allow_nan=False,separators=(',',':')))
