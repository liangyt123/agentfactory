"""Evidence-to-skill search space for the trusted Director renderer.

Native REA companion observes MP4; optional pinned Resource2Skill Wiki supplies
retrieval hints. No wiki code runs, no evidence alone admits a reusable skill.
"""
import json
import subprocess
import sys
from pathlib import Path
import cv2
import numpy as np
from director_cache import read, sha, require
from director_runtime import atomic

RESEARCH = Path(__file__).resolve().parents[1] / 'research'
FILES = ('media_observation.py','verify_media_observation.py','video_experience.json','resource2skill.py','video_wiki.py','video_wiki_adapter.py','video_capabilities.json')


def research_identity(spec):
    ids = {name: sha(RESEARCH/name) for name in FILES}
    if 'resource2skill_checkout' in spec:
        require('resource2skill_wiki' in spec, 'missing private Resource2Skill wiki')
        sys.path.insert(0, str(RESEARCH))
        from resource2skill import load_upstream, REVISION
        load_upstream(spec['resource2skill_checkout'])
        ids['upstream_revision'] = REVISION
    return ids


def encode(detail, packet):
    require(type(detail) is int and detail in (0,1) and type(packet) is int and 1000<=packet<=1800 and packet%50==0,'invalid resource skill parameters')
    return detail*10000+packet


def decode(value):
    require(type(value) is int, 'invalid resource skill ID')
    detail,packet=divmod(value,10000)
    require(encode(detail,packet)==value and value!=1000, 'invalid resource skill ID')
    return detail,packet


def distill(target, observed, experiences):
    """Typed new search points, derived from actual mismatch, not a list of fixed IDs."""
    require(type(target) is int and type(observed) is int and target>=0 and observed>=0,'invalid evidence')
    ids={x['id'] for x in experiences}
    require('motion_metric_regression' in ids,'missing regression experience')
    # A bounded hypothesis: a larger relative motion deficit warrants faster
    # independent particles; a separate geometry experiment isolates depth.
    ratio=max(0,min(800,round((target-observed)*1000/max(1,observed))))
    packet=1000+max(50,min(800,50*round(ratio/50)))
    result=[]
    if 'depth_and_stack' in ids:
        result.append({'id':encode(1,1000),'mechanism':'depth_and_stack','parameters':{'world_detail':1,'world_packet_milli':1000}})
    if 'persistent_anchor_layers' in ids:
        result.append({'id':encode(0,packet),'mechanism':'persistent_anchor_layers','parameters':{'world_detail':0,'world_packet_milli':packet}})
    require(result,'no retrieved supported mechanism')
    return result


def research(req, inputs, motion):
    spec,root,out,files,plan,cues,shots,identity=inputs(req)
    record=out/'resource-space.json'
    sys.path.insert(0,str(RESEARCH))
    from media_observation import observe
    from verify_media_observation import verify
    start,end=spec['fit_reference']; first,last=start*30,end*30
    baseline=out/'fit-1000'
    before=read(baseline/'receipt.json')
    require(before['binding']['identity']==identity and before['video_sha256']==sha(baseline/'shot.mp4') and before['passed'],'invalid fit baseline')
    observed=motion(baseline/'shot.mp4',0,(shots['fit']['end']-shots['fit']['start'])/30)['flow_milli']
    target=motion(files['reference'],start,end)['flow_milli']
    experiences=read(RESEARCH/'video_experience.json')
    if record.exists():
        old=read(record); evidence=Path(old['observation']); require(evidence.is_relative_to(out) and evidence.resolve()==evidence and sha(evidence)==old['observation_sha256'],'research evidence changed')
        replay=old['replay']; require(replay['evidence_sha256']==sha(evidence) and replay['source_sha256']==identity['reference'],'research replay mismatch')
        retrieval=old['retrieval']
    else:
        observation=observe(str(files['reference']),first,last,15,input_root=root,work_root=out)
        evidence=Path(observation['evidence']); replay=verify(files['reference'],evidence,first,last,15)
        retrieval={'mode':'local_resource2skill_extension_experience','source_sha256':sha(RESEARCH/'video_experience.json'),'upstream_executed':False,'entries':[x['id'] for x in experiences if x['id'] in ('persistent_anchor_layers','depth_and_stack','motion_metric_regression')]}
        if 'resource2skill_checkout' in spec:
            cmd=[sys.executable,'-I',str(RESEARCH/'video_wiki.py'),'--checkout',spec['resource2skill_checkout'],'--wiki',spec['resource2skill_wiki'],'production-context']
            data=json.loads(subprocess.check_output(cmd,timeout=60)); require(data['promotion_allowed'] is False,'invalid wiki receipt')
            # Only built-in capability references can influence the search. No
            # command or parameter from upstream metadata is ever executed.
            retrieved={x.get('skill_id') for x in data['entries']}
            selected=[x for x in retrieval['entries'] if 'experience_'+x in retrieved]
            require('motion_metric_regression' in selected,'wiki did not retrieve required regression guidance')
            retrieval.update(mode='pinned_resource2skill_wiki',upstream_executed=True,entries=selected,receipt=data)
    # Candidate eligibility is controlled by the actual retrieved experience IDs.
    # The trusted local adapter maps them to registered primitives, not wiki code.
    require(retrieval['upstream_executed'] == ('resource2skill_checkout' in spec),'retrieval mode mismatch')
    candidates=distill(target,observed,[x for x in experiences if x['id'] in retrieval['entries']])
    result={'schema':'director-resource-space/v1','identity':identity,'fit_baseline_sha256':before['video_sha256'],'observation':str(evidence),'observation_sha256':sha(evidence),'replay':replay,'retrieval':retrieval,'fit_flow_milli':observed,'reference_flow_milli':target,'candidates':candidates,'promotion_allowed':False,'limitations':['Native REA companion; decoded observations do not recover source editing project.','Declarative candidates within registered rendering primitives.','Previously observed same-topic regression is not a fresh holdout.']}
    if record.exists(): require(read(record)==result,'resource search checkpoint differs')
    else: atomic(record,result)
    return result
