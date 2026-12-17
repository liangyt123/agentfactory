"""Typed evidence-bound collage selection, not an LLM or universal semantic parser."""
import copy
# Conservative aliases identify two *different* visual concepts explicitly mentioned.
CONCEPTS={'ai-chip':('储存','闪存','存储'), 'ai-wafer':('晶圆','代工'), 'ai-stack':('先进封装','堆叠'), 'ai-server':('算力','数据中心')}
def match(s):
    return [k for k,terms in CONCEPTS.items() if any(t in s['source_excerpt'] for t in terms)]
def valid(s,assets):
    pair=s.get('collage')
    if pair is None:return True
    return (type(pair) is list and len(pair)==2 and len(set(pair))==2 and all(k in match(s) and k in assets and assets[k]['kind']=='generated' for k in pair) and s['mode']==pair[0] and s['end']-s['start']>=75 and s.get('scene_program') is None and s['transition']=='wipe')
def apply(p):
    out=copy.deepcopy(p); records=[]
    for s in out['shots']:
        if s.get('scene_program') or s['end']-s['start']<75:continue
        pair=match(s)[:2]
        if len(pair)!=2:continue
        trial=dict(s,mode=pair[0],collage=pair,generated_layout='immersive',motion='push',transition='wipe',label='',number='')
        if valid(trial,out['assets']):
            s.update(trial);records.append(dict(shot=s['shot_id'],cue=s['cue'],excerpt=s['source_excerpt'],assets=pair))
    return out,records
