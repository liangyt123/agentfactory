"""Scoped synthetic transition skill governance. StepHarbor owns stage order.
The private catalog is trusted, immutable snapshots + atomic head; no production approval.
"""
import sys,json,os,subprocess,hashlib,shutil
from pathlib import Path
sys.path.insert(0,str(Path(__file__).resolve().parent))
from director_cache import sha,digest,read,require,is_sha
from director_runtime import atomic
from director_skill_probe import patterns,render,measure
from spatial_layers import curve_profile,valid_profile
import cv2,numpy as np

SCOPE='synthetic-wipe-timing/v1'
PROFILES=('smooth-v1','linear-v1')
ROUTED_SCOPE='synthetic-wipe-context/v1'
JOINT_SCOPE='synthetic-wipe-caption-joint/v1'
CONTEXTS=('linear','eased','slow_ease')

def seed_route():
    return dict(active=0,versions=[dict(profile=PROFILES[0],parent=-1)],qualified=False)

def suite_context(suite):
    if 'context' not in suite:return None
    ctx=suite['context'];require(ctx in CONTEXTS,'unknown skill context')
    require(all(x.get('pace')==ctx for x in suite['development']+suite['holdout']),'cross-context suite')
    return ctx

def route(c,context):
    return c if context is None else c['routes'][context]


def put(root,obj):
    key=digest(obj);p=root/'objects'/(key+'.json')
    if p.exists():require(digest(read(p))==key,'corrupt immutable record')
    else:
        atomic(p,obj)
    return key

def get(root,key):
    require(isinstance(key,str) and len(key)==64 and all(c in '0123456789abcdef' for c in key),'bad record hash')
    obj=read(root/'objects'/(key+'.json'));require(digest(obj)==key,'record hash mismatch');return obj

def head(root):
    key=read(root/'head.json')['sha256'];return key,get(root,key)

def syncdir(p):
    fd=os.open(p,os.O_DIRECTORY)
    try:os.fsync(fd)
    finally:os.close(fd)

def publish(root,expected,c):
    current=head(root)[0] if (root/'head.json').exists() else None
    require(current==expected,'stale catalog')
    c=dict(c,previous=expected);key=put(root,c);syncdir(root/'objects');atomic(root/'head.json',{'sha256':key});syncdir(root);return key

def identity(s):
    ff=shutil.which('ffmpeg');return digest(dict(provider=s['provider_sha256'],python=sha(sys.executable),version=sys.version,opencv=cv2.getBuildInformation(),numpy=np.__version__,ffmpeg=sha(ff),ffversion=subprocess.check_output([ff,'-version']).decode()))

def scoped_identity(s,scope):
    runtime=identity(s)
    if scope==JOINT_SCOPE:
        font=Path(s.get('font',''))
        require(font.is_absolute() and font.is_file(),'joint qualification requires trusted font')
        return digest([runtime,sha(font),'post-caption/v1'])
    return runtime


def pin_profile(s):
    # Only opt-in experimental composition; one immutable snapshot across all shots.
    root=Path(s['technical_skill_catalog']).resolve(strict=True)
    old=s.get('technical_skill_pin')
    if old is not None:
        key=old['catalog_sha256'];c=get(root,key)
    else:key,c=head(root)
    require(c['runtime']==scoped_identity(s,c['scope']) and c['pending'] is None,'catalog pin not qualified for this runtime')
    if c['scope']==JOINT_SCOPE:
        require('technical_skill_contexts' not in s,'joint scope is a separate experimental catalog')
        require(c.get('qualified') and is_sha(c.get('qualification_evidence')),'joint skill not qualified')
        ev=get(root,c['qualification_evidence']);profile=c['versions'][c['active']]['profile']
        require(ev['scope']==JOINT_SCOPE and ev['runtime']==c['runtime'] and ev.get('caption_order')=='post' and ev['decision'] in ('promote','rollback') and profile==ev['candidate' if ev['decision']=='promote' else 'baseline'] and valid_profile(profile),'joint qualification mismatch')
        pin=dict(catalog_sha256=key,profile=profile,caption_order='post',qualification_evidence=c['qualification_evidence'])
    elif c['scope']==SCOPE:
        require('technical_skill_contexts' not in s,'global catalog cannot route contexts')
        profile=c['versions'][c['active']]['profile'];require(valid_profile(profile),'invalid profile')
        pin=dict(catalog_sha256=key,profile=profile)
    else:
        require(c['scope']==ROUTED_SCOPE,'unknown catalog scope')
        contexts=s.get('technical_skill_contexts')
        require(isinstance(contexts,dict) and 0<len(contexts)<=6000,'explicit shot contexts required')
        import re
        profiles={}
        for shot,ctx in contexts.items():
            require(re.fullmatch(r'shot-[0-9]{3,4}',shot) and ctx in CONTEXTS,'invalid shot context')
            r=c['routes'][ctx];require(r['qualified'] and is_sha(r.get('qualification_evidence')),'context not independently qualified')
            ev=get(root,r['qualification_evidence']);require(ev['scope']==ROUTED_SCOPE and ev['context']==ctx and ev['runtime']==c['runtime'] and ev['decision'] in ('promote','rollback'),'qualification evidence mismatch')
            profile=r['versions'][r['active']]['profile'];require(valid_profile(profile) and profile==ev['candidate' if ev['decision']=='promote' else 'baseline'],'invalid routed profile')
            profiles[shot]=profile
        pin=dict(catalog_sha256=key,contexts=dict(contexts),profiles=profiles)
    require(old is None or old==pin,'catalog pin changed');return pin


def check_routed_plan(plan,pin,initial=False):
    if 'caption_order' in pin:
        require(pin['caption_order']=='post' and plan.get('wipe_profile')==pin['profile'] and 'wipe_profiles' not in plan,'joint mechanism changed')
    if 'profiles' not in pin:return
    shots={x['shot_id']:x for x in plan['shots']}
    require(set(pin['profiles'])<=set(shots),'unknown routed shot')
    wipes={k for k,x in shots.items() if x['transition']=='wipe'}
    require(wipes<=set(pin['profiles']) and (not initial or wipes==set(pin['profiles'])),'unclassified or non-wipe shot')
    require(plan.get('wipe_profiles')==pin['profiles'],'routed profile map changed')

def proposed_profile(suite,baseline,rollback):
    # The operator-approved suite is frozen at reservation, including proposal.
    # basis_sha256 is declared provenance only; decoded pairs authorize decisions.
    if 'proposal' not in suite:return PROFILES[1] if baseline==PROFILES[0] else PROFILES[0]
    p=suite['proposal']
    require(not rollback and isinstance(p,dict) and set(p)=={'schema','baseline','hypothesis','basis_sha256','control_points'},'invalid candidate proposal')
    require(p['schema']=='agentfactory.transition-proposal/v1' and p['baseline']==baseline and
            is_sha(p['basis_sha256']) and isinstance(p['hypothesis'],str) and 0<len(p['hypothesis'].strip())<=512,'stale or invalid candidate proposal')
    child=curve_profile(p['control_points']);require(child!=baseline,'candidate equals baseline')
    return child

def validate_suite(suite,rollback,used):
    require('joint' not in suite or (suite['joint'] is True and 'context' not in suite),'invalid joint scope')
    require(set(suite)-{'context','joint'} in ({'development','holdout'},{'development','holdout','proposal'}) and not (rollback and 'proposal' in suite),'invalid suite')
    d,h=suite['development'],suite['holdout'];require(type(d) is list and type(h) is list and 2<=len(h)<=8 and (not d if rollback else 2<=len(d)<=8),'invalid suite sizes')
    suite_context(suite)
    seen=set(used)
    for c in d+h:
        require(set(c)=={'seed','pace'} and type(c['seed']) is int and 0<=c['seed']<2**31 and c['seed'] not in seen and c['pace'] in ('linear','eased','slow_ease'),'invalid/reused fixture')
        seen.add(c['seed'])
    require(len(seen)<=4096,'fixture budget exhausted')
    return sorted(seen)

def pairs(out,group,cases,base,child,render_new,font=None):
    folder=out/group
    if render_new:folder.mkdir(mode=0o700,exist_ok=False)
    result=[]
    for c in cases:
        r={'id':str(c['seed']),'case':c}
        for side,profile in [('baseline',base),('candidate',child)]:
            p=folder/f"{side}-{c['seed']}.mp4"
            if font is None:
                if render_new:render(p,c['seed'],profile)
                r[side]=measure(p,c['seed'],c['pace'])
            else:
                from director_joint_probe import render_profile,measure as measure_joint
                if render_new:render_profile(p,c['seed'],profile,font)
                v=measure_joint(p,c['seed'],font,c['pace'])
                r[side]=dict(video_sha256=v['video_sha256'],frames=v['frames'],passed=v['passed'],loss=v['loss'],min_caption=min(v['glyph_coverage']),max_old_glyph=max(v['old_glyph_fraction']),geometry_passed=v['geometry_passed'],caption_passed=v['caption_passed'])
        result.append(r)
    return result

def run(stage,s):
    root=Path(s['catalog']);out=Path(s['output']);suite=read(s['suite']);suitehash=digest(suite)
    require(s['promotion_allowed'] is False,'production promotion prohibited')
    require('joint' not in suite or (suite['joint'] is True and 'context' not in suite),'invalid joint scope')
    context=suite_context(suite);scope=JOINT_SCOPE if suite.get('joint') is True else SCOPE if context is None else ROUTED_SCOPE
    require(scope!=JOINT_SCOPE or context is None,'joint scope cannot use routed contexts')
    runtime=scoped_identity(s,scope);font=s['font'] if scope==JOINT_SCOPE else None
    require(s.get('runtime_sha256',runtime)==runtime,'runtime changed during experiment')
    runid=digest([str(out),suitehash,runtime,s['rollback']]);s.update(run=runid,scope=scope,context=context,runtime_sha256=runtime,suite_sha256=suitehash)
    if stage=='skill-reserve':
        (root/'objects').mkdir(exist_ok=True,mode=0o700)
        if not (root/'head.json').exists():
            c=dict(scope=scope,runtime=runtime,used=[],pending=None,last_run=None,last_action='seed')
            if context is None:c.update(active=0,versions=seed_route()['versions'],qualified=False)
            else:c['routes']={k:seed_route() for k in CONTEXTS}
            publish(root,None,c)
        key,c=head(root);require(c['scope']==scope and c['runtime']==runtime,'runtime or scope changed; requalification required')
        r=route(c,context);require(0<=r['active']<len(r['versions'])<=256,'bad catalog')
        if s['resume'] and c['last_run']==runid and c['pending'] is None:
            return dict(s,terminal=True,decision=c['last_action'],catalog_sha256=key,evidence_sha256=c['last_evidence'],active=r['versions'][r['active']]['profile'])
        if s['resume']:
            require(c['pending'] and c['pending']['run']==runid,'no matching reserved run')
        else:
            require(c['pending'] is None,'unfinished reservation; resume it')
            used=validate_suite(suite,s['rollback'],c['used']);base=r['active'];child=proposed_profile(suite,r['versions'][base]['profile'],s['rollback'])
            if s['rollback']:
                child=r['versions'][base]['profile'];base=r['versions'][base]['parent'];require(base>=0,'seed has no parent')
            require(len(r['versions'])<256,'version budget exhausted')
            c.update(used=used,pending=dict(run=runid,suite=put(root,suite),base=base,child=child,rollback=s['rollback'],context=context));key=publish(root,key,c)
        s.update(reservation=key)
        return s
    if s.get('terminal'):return s
    key,c=head(root);require(key==s['reservation'] and c['pending']['run']==runid and c['runtime']==runtime,'reservation changed')
    p=c['pending'];require(get(root,p['suite'])==suite and p.get('context')==context and c['scope']==scope,'suite/context changed');r=route(c,context);base=r['versions'][p['base']]['profile'];child=p['child']
    if stage in ('skill-develop','skill-holdout','skill-reconcile'):
        checkpoint=out/(stage+'.json')
        if stage=='skill-develop':
            if checkpoint.exists():require(s['resume'],'duplicate stage');v=read(checkpoint);require(v['run']==runid and v['reservation']==key,'checkpoint mismatch');d=v['pairs']
            else:
                d=[] if s['rollback'] else pairs(out,'development',suite['development'],base,child,True,font);atomic(checkpoint,dict(run=runid,reservation=key,pairs=d))
            s['development']=d;return s
        if stage=='skill-holdout':
            eligible=s['rollback'] or s.get('development_decision')=='promote'
            if checkpoint.exists():require(s['resume'],'duplicate stage');v=read(checkpoint);require(v['run']==runid and v['reservation']==key,'checkpoint mismatch');h=v['pairs']
            else:
                h=pairs(out,'holdout',suite['holdout'],base,child,True,font) if eligible else [];atomic(checkpoint,dict(run=runid,reservation=key,pairs=h))
            require(bool(h)==eligible,'holdout eligibility changed');s['holdout']=h;return s
        # Never authorize catalog changes from checkpoint scores alone.
        d=[] if s['rollback'] else pairs(out,'development',suite['development'],base,child,False,font)
        h=pairs(out,'holdout',suite['holdout'],base,child,False,font) if s['rollback'] or s.get('development_decision')=='promote' else []
        require(d==s['development'] and h==s['holdout'],'checkpoint differs from decoded evidence')
        return dict(s,development=d,holdout=h,replayed=True)
    if stage=='skill-publish':
        require(s.get('replayed') and s['decision'] in ('promote','rollback','retain_active','retain_active_development'),'missing decision')
        ev=dict(scope=scope,context=context,runtime=runtime,reservation=key,run=runid,suite=p['suite'],baseline=base,candidate=child,development=s['development'],holdout=s['holdout'],decision=s['decision'],production_approved=False)
        if 'proposal' in suite:ev['proposal']=suite['proposal']
        if scope==JOINT_SCOPE:ev['caption_order']='post'
        evhash=put(root,ev)
        if s['decision']=='promote':
            require(not s['rollback'],'invalid promotion mode');r['versions'].append(dict(profile=child,parent=r['active'],evidence=evhash));r['active']=len(r['versions'])-1
            if context is not None or scope==JOINT_SCOPE:r.update(qualified=True,qualification_evidence=evhash)
        elif s['decision']=='rollback':
            require(s['rollback'] and r['versions'][r['active']]['parent']==p['base'],'invalid parent');r['active']=p['base']
            if context is not None or scope==JOINT_SCOPE:r.update(qualified=True,qualification_evidence=evhash)
        c.update(pending=None,last_run=runid,last_action=s['decision'],last_evidence=evhash);key=publish(root,key,c)
        return dict(s,terminal=True,catalog_sha256=key,evidence_sha256=evhash,active=r['versions'][r['active']]['profile'])
    raise ValueError('unknown stage')

if __name__=='__main__':
    raw=sys.stdin.buffer.read(32769);require(len(raw)<=32768,'oversized state');s=json.loads(raw);print(json.dumps(run(sys.argv[1],s),allow_nan=False))
