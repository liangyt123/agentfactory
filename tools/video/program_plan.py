"""Bind trusted scene program to verbatim cue evidence; never edit audio or captions."""
import argparse,copy,json
from pathlib import Path
from director_cache import sha,read,require,validated
from director_runtime import check_edit_semantics
from layer_program import PROGRAM,valid

def apply(plan):
    p=copy.deepcopy(plan);records=[]
    for s in p['shots']:
        trial=dict(s,scene_program=PROGRAM)
        if valid(trial):
            s.update(scene_program=PROGRAM,generated_layout='immersive')
            # Avoid the inset obscuring the structural diagram; the existing lower inset is retained.
            if s['mode'].endswith('_pip'):s['pip_position']='lower'
            records.append({'shot':s['shot_id'],'cue':s['cue'],'start':s['start'],'end':s['end'],'excerpt':s['source_excerpt'],'program':PROGRAM})
    return p,records

def main():
    ap=argparse.ArgumentParser();ap.add_argument('--workspace',required=True,type=Path);ap.add_argument('--plan',required=True,type=Path);ap.add_argument('--source',required=True,type=Path);ap.add_argument('--captions',required=True,type=Path);a=ap.parse_args()
    plan,cues=validated(a.workspace,a.plan,a.source,a.captions);p,r=apply(plan);check_edit_semantics(p,cues)
    before=sha(a.plan);out=a.plan.with_name('program-plan.json');out.write_text(json.dumps(p,ensure_ascii=False,indent=2));validated(a.workspace,out,a.source,a.captions)
    out.with_name('program-receipt.json').write_text(json.dumps(dict(schema='experimental.scene-program/v1',source_sha256=sha(a.source),baseline_sha256=before,plan_sha256=sha(out),decisions=r,promotion_allowed=False),ensure_ascii=False,indent=2));print(r)
if __name__=='__main__':main()
