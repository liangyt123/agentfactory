"""Run the actual director chunk renderer, then independently examine encoded pixels.
Preview only: no whole-video technical receipt or production promotion.
"""
import argparse,concurrent.futures,json,multiprocessing,subprocess
from pathlib import Path
import cv2
import director_render as render
from director_cache import read,sha,validated,require
from director_runtime import check_edit_semantics,check_source,runtime_identity
from verify_layers import measure,check_rows,PROGRAM

def main():
    a=argparse.ArgumentParser();
    for name in ('workspace','plan','source','captions','font','baseline','output'):a.add_argument('--'+name,type=Path,required=True)
    q=a.parse_args();p,c=validated(q.workspace,q.plan,q.source,q.captions);check_edit_semantics(p,c);check_source(q.source,p);q.output.mkdir(exist_ok=False);cache=q.output/'chunks';cache.mkdir();runtime=runtime_identity(q.font)
    scenes=[s for s in p['shots'] if s.get('scene_program')==PROGRAM];require(bool(scenes),'no program scenes')
    jobs=sorted({(a,min(a+450,p['frames'])) for s in scenes for a in range(s['start']//450*450,s['end'],450)});render.configure(q.plan,q.source,q.captions,cache,q.font,runtime)
    with concurrent.futures.ProcessPoolExecutor(max_workers=3,mp_context=multiprocessing.get_context('fork')) as pool:
        for result in pool.map(render.worker,jobs):print(result,flush=True)
    baseline=cv2.VideoCapture(str(q.baseline));records=[]
    for s in scenes:
        rows=[];old=[]
        for x in (.22,.40,.58,.82,.94):
            f=s['start']+round((s['end']-s['start']-1)*x);a=f//450*450;b=min(a+450,p['frames']);stem=f'{a:05d}-{b:05d}';chunk=cache/f'{stem}-{render.KEYS[stem]}.mp4';cap=cv2.VideoCapture(str(chunk));cap.set(cv2.CAP_PROP_POS_FRAMES,f-a);ok,im=cap.read();cap.release();rows.append(dict(frame=f,measurement=measure(im) if ok else None));baseline.set(cv2.CAP_PROP_POS_FRAMES,f);ok,im=baseline.read();old.append(dict(frame=f,measurement=measure(im) if ok else None))
        passed,metrics=check_rows(rows);base_pass,base_metrics=check_rows(old)
        # Assemble a short excerpt from actual encoded production chunks; retain corresponding audio, no claim of bit-identical trimmed audio.
        a=s['start']//450*450;b=((s['end']-1)//450+1)*450;lst=q.output/f'{s["shot_id"]}.txt'
        paths=[]
        for x in range(a,b,450):
            stem=f'{x:05d}-{min(x+450,p["frames"]):05d}';paths.append(cache/f'{stem}-{render.KEYS[stem]}.mp4')
        lst.write_text(''.join(f"file '{x.resolve()}'\n" for x in paths));out=q.output/f'{s["shot_id"]}.mp4';dur=(s['end']-s['start'])/30
        subprocess.run(['ffmpeg','-v','error','-y','-ss',str((s['start']-a)/30),'-f','concat','-safe','0','-i',str(lst),'-ss',str(s['start']/30),'-i',str(q.source),'-t',str(dur),'-map','0:v:0','-map','1:a:0','-c:v','libx264','-preset','veryfast','-crf','20','-threads','2','-c:a','aac','-movflags','+faststart',str(out)],check=True)
        records.append(dict(shot=s['shot_id'],cue=s['cue'],excerpt=s['source_excerpt'],samples=rows,metrics=metrics,status='passed' if passed else 'review_required',baseline_samples=old,baseline_metrics=base_metrics,baseline_pass=base_pass,preview_sha256=sha(out)))
    baseline.release();report=dict(schema='experimental.layer-geometry-chunk-test/v1',source_sha256=sha(q.source),plan_sha256=sha(q.plan),runtime_sha256=runtime,baseline_sha256=sha(q.baseline),records=records,status='passed' if all(r['status']=='passed' for r in records) else 'review_required',promotion_allowed=False,limitations=['Same source recording, not held-out thematic transfer. Selected chunks only. Preview audio re-encoded; full output not finalized. The original template is unavailable, no exact mechanism equivalence.']);(q.output/'experiment.json').write_text(json.dumps(report,ensure_ascii=False,indent=2));print(json.dumps(report,ensure_ascii=False,indent=2))
if __name__=='__main__':main()
