"""Rebind an earlier director plan to a new normalized roughcut and draft captions.
Never reuse frame positions. Transfer only monotonic text matches and recovered assets.
This is candidate preparation, not caption verification or promotion.
"""
import argparse, json, re, difflib, subprocess
from pathlib import Path
from PIL import Image
from director_cache import sha, frame, validated, require
from director_runtime import check_edit_semantics, check_source

def dump(path,obj): path.write_text(json.dumps(obj,ensure_ascii=False,indent=2),encoding='utf-8')
def parse_srt(path):
    def ms(v):
        h,m,s,x=map(int,re.split('[:,]',v));return ((h*60+m)*60+s)*1000+x
    out=[]
    for i,b in enumerate(re.split(r'\n\s*\n',path.read_text(encoding='utf-8-sig').strip())):
        n,clock,*lines=b.splitlines();a,z=clock.split(' --> ')
        require(int(n)==i+1 and lines,'invalid SRT');out.append(dict(start_ms=ms(a),end_ms=ms(z),text=' '.join(lines)))
    return out

def norm(s):return re.sub(r'[^\w%]','',s.lower().replace('储','存').replace('二季度','2季度'))
def score(a,b):
    a,b=norm(a),norm(b)
    if not a or not b:return 0
    if a in b or b in a:
        if min(len(a),len(b))>=6:return .75+.25*min(len(a),len(b))/max(len(a),len(b))
    return difflib.SequenceMatcher(None,a,b,autojunk=False).ratio()
def align(shots,cues):
    # Weighted ordered matching; no timestamps or cue indices from the old plan.
    n,m=len(shots),len(cues);dp=[[0.]*(m+1) for _ in range(n+1)];bt={}
    for i in range(1,n+1):
        for j in range(1,m+1):
            s=score(shots[i-1]['source_excerpt'],cues[j-1]['text']);opts=[(dp[i-1][j],i-1,j,False),(dp[i][j-1],i,j-1,False)]
            if s>=.64:opts.append((dp[i-1][j-1]+s-.45,i-1,j-1,True))
            best=max(opts,key=lambda x:x[0]);dp[i][j]=best[0];bt[i,j]=best[1:]
    out={};i,j=n,m
    while i and j:
        a,b,match=bt[i,j]
        if match:out[j-1]=(shots[i-1],score(shots[i-1]['source_excerpt'],cues[j-1]['text']))
        i,j=a,b
    return out

def main():
    ap=argparse.ArgumentParser();
    for name in ('source','srt','prior','sheet','output'):ap.add_argument('--'+name,required=True,type=Path)
    a=ap.parse_args();out=a.output;out.mkdir(exist_ok=False);(out/'assets').mkdir();(out/'public').mkdir()
    p=json.loads(a.prior.read_text());cues=parse_srt(a.srt);source_sha=sha(a.source)
    caps=out/'captions.json';dump(caps,{'source_sha256':source_sha,'caption_status':'draft_not_approved','original_srt_sha256':sha(a.srt),'cues':cues})
    probe=json.loads(subprocess.check_output(['ffprobe','-v','error','-show_streams','-of','json',str(a.source)]));v=next(x for x in probe['streams'] if x['codec_type']=='video');n=int(v['nb_frames'])
    assets={};sheet_hash=sha(a.sheet)
    with Image.open(a.sheet) as im:
        for name,asset in p['assets'].items():
            if asset.get('kind')!='generated' or asset.get('sheet_sha256')!=sheet_hash:continue
            path=out/'assets'/f'{name}.jpg';im.crop(asset['crop']).convert('RGB').save(path,quality=95,subsampling=0)
            assets[name]={**asset,'path':f'assets/{name}.jpg','sha256':sha(path),'derivation':'crop from verified generation sheet; JPEG quality 95, subsampling 0'}
    manifest=out/'public/manifest.json';dump(manifest,{'assets':[],'note':'No original public photo bytes available; no photo used.'})
    matches=align(p['shots'],cues);shots=[];evidence=[]
    for i,c in enumerate(cues):
        start=frame(c['start_ms']) if i else 0;end=frame(cues[i+1]['start_ms']) if i+1<len(cues) else n
        require(end>start,'nonpositive shot');s=dict(start=start,end=end,mode='person',label='',number='',transition='cut',cue=i+1,source_excerpt=c['text'])
        if i in matches:
            old,confidence=matches[i];mode=old['mode'];base=mode.removesuffix('_pip')
            # Transfer editorial labels only from a strongly text-matched prior decision.
            s['label']=old['label'] if confidence>=.78 else '';s['number']=old['number'] if old['number'] and old['number'] in c['text'] and s['label'] else ''
            if base in assets and end-start>=45 and confidence>=.78:
                s.update(mode=mode,transition=old['transition'],motion=old.get('motion','dolly'),generated_layout=old.get('generated_layout','layered'))
                if 'pip_position' in old:s['pip_position']=old['pip_position']
            evidence.append({'new_cue':i+1,'prior_shot':old['shot_id'],'similarity':round(confidence,3),'prior_mode':mode,'new_mode':s['mode']})
        # Join plain presenter shots; keep all original captions intact.
        if shots and s['mode']=='person' and not s['label'] and shots[-1]['mode']=='person' and not shots[-1]['label']:
            shots[-1]['end']=end
        else:shots.append(s)
    for i,s in enumerate(shots):s['shot_id']=f'shot-{i+1:03d}'
    plan=out/'director.json';dump(plan,dict(schema='agentfactory.experimental.director/v4',source_sha256=source_sha,reference_sha256=p['reference_sha256'],caption_sha256=sha(caps),frames=n,fps=30,width=540,height=960,shots=shots,assets=assets,public_manifest_sha256=sha(manifest),generation_sheet_sha256=sheet_hash,limitations=['Candidate only: caption draft not independently approved or aligned to audio in this run.','Prior semantic decisions transferred by text match; missing actual photos fall back to presenter.','Generated imagery is conceptual, not factual evidence.','No claim of independent editorial quality or full StepHarbor execution.']))
    q,cc=validated(out.parent,plan,a.source,caps);check_edit_semantics(q,cc);check_source(a.source,q)
    dump(out/'rebind-evidence.json',{'prior_plan_sha256':sha(a.prior),'new_plan_sha256':sha(plan),'source_sha256':source_sha,'caption_status':'draft_not_approved','matches':evidence,'shots':len(shots),'asset_shots':sum(s['mode']!='person' for s in shots),'promotion_allowed':False})
    print(len(cues),len(shots),len(matches),sum(s['mode']!='person' for s in shots))
if __name__=='__main__':main()
