"""Candidate-only, evidence-bound semantic overlay planner for existing director/v4.
Lexical cues are a transparent baseline, not LLM semantic understanding. Never
changes captions, audio, numbers, or original assets. Config is topic-local data.
"""
import argparse, copy, json, re, shutil
from pathlib import Path
from director_cache import read, sha, frame, validated, require
from director_runtime import check_edit_semantics, check_source

def choose(text,rules,assets):
    matches=[]
    for r in rules:
        require(r['asset'] in assets and r['terms'] and all(isinstance(x,str) and len(x)>=2 for x in r['terms']),'invalid rule')
        hits=[x for x in r['terms'] if x in text]
        if hits: matches.append((max(map(len,hits)),r['asset'],max(hits,key=len)))
    if not matches:return None
    matches.sort(reverse=True)
    # Abstain on tied competing semantic topics.
    if len(matches)>1 and matches[0][0]==matches[1][0]:return None
    return matches[0][1:]

def transfer(plan,cues,rules,min_frames=60,max_frames=180,cooldown=240):
    p=copy.deepcopy(plan);out=[];decisions=[];last={};previous=-cooldown;uses={}
    for s in p['shots']:
        if s['mode']!='person':
            out.append(s);base=s['mode'].removesuffix('_pip');last[base]=s['end'];previous=s['end'];uses[base]=uses.get(base,0)+1;continue
        if s.get('label') or s.get('number'):
            out.append(s);continue
        starts=[s['start']]+[frame(c['start_ms']) for c in cues if s['start']<frame(c['start_ms'])<s['end']]+[s['end']]
        if any(not any(frame(c['start_ms'])<b and frame(c['end_ms'])>a for c in cues) for a,b in zip(starts,starts[1:])):
            out.append(s);continue
        for a,b in zip(starts,starts[1:]):
            idx=next((i for i,c in enumerate(cues) if frame(c['start_ms'])<=a<frame(c['end_ms'])),None)
            if idx is None:idx=next((i for i,c in enumerate(cues) if frame(c['start_ms'])<b and frame(c['end_ms'])>a),None)
            if idx is None:
                # no overlapping caption: keep original person span intact rather than invent cue binding
                if a==s['start'] and b==s['end']:out.append(s);continue
                if out and out[-1]['mode']=='person' and not out[-1]['label']:out[-1]['end']=b;continue
                raise ValueError('caption-free internal span needs explicit plan review')
            c=cues[idx];piece=dict(start=a,end=b,mode='person',label='',number='',transition='cut',cue=idx+1,source_excerpt=c['text'])
            hit=choose(c['text'],rules,p['assets'])
            if hit and a>0 and min_frames<=b-a<=max_frames and a-previous>=45 and a-last.get(hit[0],-cooldown)>=cooldown:
                base,term=hit;count=uses.get(base,0);mode=base+'_pip' if count%2==0 else base
                piece.update(mode=mode,label=term,motion='orbit' if count%2 else 'dolly',transition='wipe' if count%2 else 'blur',generated_layout='layered',pip_position='upper' if count%2==0 else 'lower')
                last[base]=b;previous=b;uses[base]=count+1;decisions.append({'cue':idx+1,'start_frame':a,'end_frame':b,'matched_text':term,'source_excerpt':c['text'],'asset':base,'mode':mode})
            if out and piece['mode']=='person' and out[-1]['mode']=='person' and not out[-1]['label'] and out[-1]['end']==a:out[-1]['end']=b
            else:out.append(piece)
    for i,s in enumerate(out):s['shot_id']=f'shot-{i+1:03d}'
    p['shots']=out;p['limitations'].append('REA-inspired candidate: lexical topic cues transfer existing illustrative assets; no independent semantic or template mechanism certification.')
    return p,decisions

def main():
    ap=argparse.ArgumentParser();
    for k in ('workspace','plan','source','captions','rules','output'):ap.add_argument('--'+k,required=True,type=Path)
    a=ap.parse_args();p,c=validated(a.workspace,a.plan,a.source,a.captions);check_edit_semantics(p,c);check_source(a.source,p)
    q,ds=transfer(p,c,read(a.rules));a.output.mkdir(exist_ok=False);shutil.copytree(a.plan.parent/'assets',a.output/'assets');shutil.copytree(a.plan.parent/'public',a.output/'public')
    dest=a.output/'director.json';dest.write_text(json.dumps(q,ensure_ascii=False,indent=2));q,c=validated(a.workspace,dest,a.source,a.captions);check_edit_semantics(q,c)
    evidence={'schema':'agentfactory.rea.semantic-transfer/v1','baseline_plan_sha256':sha(a.plan),'candidate_plan_sha256':sha(dest),'source_sha256':sha(a.source),'rules_sha256':sha(a.rules),'decisions':ds,'promotion_allowed':False,'baseline_auxiliary_seconds':sum(x['end']-x['start'] for x in p['shots'] if x['mode']!='person')/30,'candidate_auxiliary_seconds':sum(x['end']-x['start'] for x in q['shots'] if x['mode']!='person')/30}
    (a.output/'transfer-receipt.json').write_text(json.dumps(evidence,ensure_ascii=False,indent=2));print(len(ds),evidence['baseline_auxiliary_seconds'],evidence['candidate_auxiliary_seconds'])
if __name__=='__main__':main()
