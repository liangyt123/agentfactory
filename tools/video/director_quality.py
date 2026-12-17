"""Evidence-bound full-candidate diagnostics and bounded material research.
Never a learned aesthetic judge. Native scores cannot approve art or promotion.
"""
import contextlib,json,sys,tempfile,os,subprocess
from pathlib import Path
sys.path.insert(0,str(Path(__file__).resolve().parent))
import cv2
import numpy as np
import director_render as render
import director_runtime as runtime
import director_evolution as evolution
import template_migration as migration
import world_scene
from director_cache import read,sha,require,inside,validated
cv2.setNumThreads(1)

def frame_metrics(im):
    gray=cv2.cvtColor(cv2.resize(im,(270,480),interpolation=cv2.INTER_AREA)[109:346],cv2.COLOR_BGR2GRAY)
    lo,mid,hi=np.percentile(gray,[10,50,90])
    return [round(float(x)) for x in (lo,mid,hi,1000*np.mean(cv2.Canny(gray,50,120)>0))]

def sample(path,times):
    cap=cv2.VideoCapture(str(path));out=[]
    try:
        for t in times:
            require(cap.set(cv2.CAP_PROP_POS_MSEC,t*1000),'quality seek failed')
            ok,im=cap.read();require(ok and im is not None,'quality decode failed')
            out.append(frame_metrics(im))
    finally:cap.release()
    return [round(float(x)) for x in np.median(out,axis=0)]

def window(path,start,end):
    times=np.linspace(start+(end-start)/12,end-(end-start)/12,11)
    return sample(path,times)

def errors(obs,target):
    # Separate edge and tonal distances. Equal weights are NOT artistic weights.
    return {'tone':sum(abs(a-b) for a,b in zip(obs[:3],target[:3])),'edge':abs(obs[3]-target[3])}

def inputs(req):
    spec=req['spec'];root=Path(spec['workspace']).resolve(strict=True);out=Path(req['output']).resolve(strict=True)
    require(out.is_relative_to(root) and out!=root,'output outside workspace')
    statefile=inside(root,req['state']);state=read(statefile)
    require(state['status']=='auto_candidate_review_pending' and state['promotion_allowed'] is False and state['workspace']==str(root),'requires completed machine-passed candidate')
    f={k:inside(root,state[k]) for k in ('video','plan','assessment','technical','source','captions')}
    f['reference']=inside(root,spec['reference']);f['font']=Path(state['font']).resolve(strict=True)
    ids={k:sha(v) for k,v in f.items()};ids['state']=sha(statefile);ids['runtime']=runtime.runtime_identity(f['font'])
    for k in ('video','plan','assessment','technical'):require(ids[k]==state[k+'_sha256'],'quality state artifact changed: '+k)
    for k in ('source','captions','font'):require(ids[k]==state['input_hashes'][k],'source identity changed: '+k)
    p,c=validated(root,f['plan'],f['source'],f['captions']);runtime.check_edit_semantics(p,c)
    require(ids['reference']==p['reference_sha256'],'reference identity mismatch')
    require(str(f['source'])==str(inside(root,spec['source'])) and str(f['captions'])==str(inside(root,spec['captions'])),'spec and candidate differ')
    shots={x['shot_id']:x for x in p['shots']};picked={}
    for role in ('fit','holdout'):
        shot=shots[spec[role+'_shot']];asset=p['assets'][shot['mode']];require(asset.get('visual_profile')==world_scene.PROFILE and shot['transition']=='cut' and 60<=shot['end']-shot['start']<=450,'unsupported diagnostic shot');picked[role]=shot
        r=spec[role+'_reference'];require(type(r) is list and len(r)==2 and all(type(x) is int for x in r) and 0<=r[0]<r[1] and 3<=r[1]-r[0]<=15,'invalid reference window')
    require(picked['fit']['mode']!=picked['holdout']['mode'],'duplicate diagnostic asset')
    a,b=spec['fit_reference'],spec['holdout_reference'];require(a[1]<=b[0] or b[1]<=a[0],'reference windows overlap')
    if 'identity' in req:require(req['identity']==ids,'quality inputs changed')
    return spec,root,out,state,f,ids,p,c,picked

def audit(req):
    spec,root,out,state,f,ids,p,c,picked=inputs(req)
    rows=[]
    for shot in p['shots']:
        a,b=shot['start']/30,shot['end']/30
        rows.append({'shot':shot['shot_id'],'start_frame':shot['start'],'end_frame':shot['end'],'metrics':sample(f['video'],[(a+b)/2]),'role':shot.get('editorial_role','presenter' if shot['mode']=='person' else 'visual')})
    local={}
    for role,shot in picked.items():
        obs=window(f['video'],shot['start']/30,shot['end']/30);target=window(f['reference'],*spec[role+'_reference'])
        local[role]={'shot':shot['shot_id'],'reference_window':spec[role+'_reference'],'observed':obs,'target':target,'errors':errors(obs,target),'incumbent':p['assets'][shot['mode']].get('world_finish_milli',0)}
    return {'schema':'director-quality-audit/v1','identity':ids,'shots':rows,'local':local,'metric_order':['luma_p10','luma_p50','luma_p90','edge_per_mille'],'artistic_status':'unknown','promotion_allowed':False,'limitations':['One midpoint per full shot; two 11-sample windows with prior human-selected correspondences.','Edge density and tonal distribution are diagnostics, not aesthetic or semantic approval.','Same-topic development and regression; no independent artistic judge.']}

def probe(req):
    spec,root,out,state,f,ids,p,c,picked=inputs(req);role=req['role'];shot=picked[role];value=req['value']
    require(type(value) is int and 0<=value<=1000 and value%250==0,'invalid finish parameter')
    dest=out/f'{role}-finish-{value:04d}';binding={'identity':ids,'role':role,'value':value,'shot':shot['shot_id']}
    if dest.exists():
        record=read(dest/'receipt.json');require(record['binding']==binding and sha(dest/'shot.mp4')==record['video_sha256'] and sha(dest/'plan/director.json')==record['plan_sha256'],'quality clip changed')
    else:
        with tempfile.TemporaryDirectory(prefix='.quality-',dir=out) as tmp:
            d=Path(tmp);plan=runtime.stage_plan(root,f['plan'],f['source'],f['captions'],d/'plan');p=read(plan);asset=p['assets'][shot['mode']];asset['world_finish_milli']=value
            runtime.atomic(plan,p);runtime.check_edit_semantics(p,c);render.configure(plan,f['source'],f['captions'],d/'chunks',f['font'],ids['runtime']);video=d/'shot.mp4';render.render_range(shot['start'],shot['end'],video)
            stream=render.probe(video);require(len(stream)==1 and stream[0]['codec_type']=='video' and int(stream[0]['nb_frames'])==shot['end']-shot['start'] and stream[0]['r_frame_rate']=='30/1','quality clip clock mismatch')
            record={'binding':binding,'video_sha256':sha(video),'plan_sha256':sha(plan)}
            runtime.atomic(d/'receipt.json',record);os.rename(d,dest)
    # Independent decoding on every execution, including resume.
    video=dest/'shot.mp4';plan=read(dest/'plan/director.json');asset=plan['assets'][shot['mode']];require(asset['world_finish_milli']==value,'quality plan mismatch')
    length=(shot['end']-shot['start'])/30;obs=window(video,0,length);target=window(f['reference'],*spec[role+'_reference']);flow=evolution.motion(video,0,length);ref=evolution.motion(f['reference'],*spec[role+'_reference']);checks=evolution.gate(video,shot,asset,migration.card_contract(plan,shot,c),asset.get('world_camera_milli',1000))
    require(all(sha(f[k])==ids[k] for k in f),'quality input changed during probe')
    return {**record,'role':role,'value':value,'path':str(video),'observed':obs,'target':target,'errors':errors(obs,target),'motion_error':abs(flow['flow_milli']-ref['flow_milli']),'passed':all(x['passed'] for x in checks),'checks':checks,'promotion_allowed':False}

def export(req):
    spec,root,out,state,f,ids,p,c,picked=inputs(req);value=req['value'];require(type(value) is int and 0<=value<=1000 and value%250==0,'invalid export value')
    dest=out/'quality-plan'
    if not dest.exists():
        with tempfile.TemporaryDirectory(prefix='.quality-export-',dir=out) as tmp:
            plan=runtime.stage_plan(root,f['plan'],f['source'],f['captions'],Path(tmp)/'plan');p=read(plan)
            for shot in picked.values():p['assets'][shot['mode']]['world_finish_milli']=value
            runtime.atomic(plan,p);runtime.check_edit_semantics(p,c);os.rename(plan.parent,dest)
    plan=dest/'director.json';p,c=validated(root,plan,f['source'],f['captions']);runtime.check_edit_semantics(p,c)
    require(all(p['assets'][x['mode']].get('world_finish_milli')==value for x in picked.values()),'quality export mismatch')
    keep=('workspace','source','captions','font','reference_scan','rules','template_reference','template_labels','editorial_decisions','input_hashes','research','research_sha256')
    seed={k:state[k] for k in keep if k in state};seed.update(plan=str(plan),plan_sha256=sha(plan),round=1,max_rounds=1,workers=3,status='auto_render_pending',promotion_allowed=False)
    path=out/'quality-production-state.json'
    if path.exists():require(read(path)==seed,'quality production seed changed')
    else:runtime.atomic(path,seed)
    return {'production_state':str(path),'production_state_sha256':sha(path),'promotion_allowed':False}

def run(req):
    op=req['operation']
    if op=='audit':return audit(req)
    if op=='probe':return probe(req)
    if op=='export':return export(req)
    raise ValueError('unknown quality operation')

if __name__=='__main__':
    with contextlib.redirect_stdout(sys.stderr):result=run(json.load(sys.stdin))
    print(json.dumps(result,ensure_ascii=False,allow_nan=False,separators=(',',':')))
