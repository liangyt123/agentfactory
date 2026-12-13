#!/usr/bin/env python3
"""Trusted offline director provider: immutable inputs, content-addressed chunks,
actual decode/audio checks and bounded repair. Never promotes a candidate as a skill.
Linux profile, requires Python with OpenCV, NumPy, Pillow and FFmpeg.
"""
import argparse
import concurrent.futures
import copy
import fcntl
import json
import multiprocessing
import os
from pathlib import Path
import platform
import shutil
import subprocess
import sys
import tempfile
import cv2
import numpy as np
import PIL
from director_cache import validated, require, sha, digest, keys, chunk_receipt, reusable_chunk, sample_gate, read, frame, inside
import director_render as render
import layer_program
import spatial_plan
import verify_layers
import verify_spatial
from director_audit import audit


def atomic(path, value):
    path = Path(path)
    fd, tmp = tempfile.mkstemp(prefix='.record-', dir=path.parent)
    try:
        with os.fdopen(fd, 'w', encoding='utf-8') as f:
            json.dump(value, f, ensure_ascii=False, allow_nan=False, indent=2)
            f.flush(); os.fsync(f.fileno())
        os.replace(tmp, path)
    finally:
        Path(tmp).unlink(missing_ok=True)


def tool(args, timeout=120):
    return subprocess.check_output(args, timeout=timeout)


def runtime_identity(font):
    files = ('director_cache.py', 'director_render.py', 'director_audit.py', 'director_runtime.py', 'layer_program.py', 'verify_layers.py', 'spatial_layers.py', 'spatial_plan.py', 'verify_spatial.py', 'template_migration.py', 'world_scene.py')
    binaries = {n: {'sha256': sha(shutil.which(n)), 'version': tool([n, '-version']).decode()} for n in ('ffmpeg','ffprobe')}
    return digest({'schema':'director-runtime/v1', 'scripts':{n:sha(Path(__file__).parent/n) for n in files},
        'python':sys.version, 'platform':platform.platform(), 'opencv':cv2.getBuildInformation(),
        'numpy':np.__version__, 'pillow':PIL.__version__, 'font':sha(font), 'tools':binaries})


def probe(path):
    return json.loads(tool(['ffprobe','-v','error','-protocol_whitelist','file,pipe','-show_streams','-of','json',str(path)]))['streams']


def check_source(source, plan):
    streams=probe(source)
    video=[s for s in streams if s['codec_type']=='video']; audio=[s for s in streams if s['codec_type']=='audio']
    require(len(video)==len(audio)==1,'exactly one video and audio stream required')
    v,a=video[0],audio[0]
    require(v['r_frame_rate']=='30/1' and int(v['nb_frames'])==plan['frames'] and
        abs(float(v['start_time']))<.001 and abs(float(a['start_time']))<.001 and
        abs(float(v['duration'])-plan['frames']/30)<.001 and abs(float(a['duration'])-float(v['duration']))<.001,
        'source must already be normalized 30fps, with aligned tracks')


def check_edit_semantics(plan,cues):
    import template_migration
    template_migration.brand_contract(plan,cues)
    for s in plan['shots']:
        template_migration.card_contract(plan,s,cues)
        require(s.get('collage_style') is None or (s.get('collage') and s['collage_style']=='paper'),'invalid collage style')
        require(spatial_plan.valid(s,plan['assets']), 'invalid collage evidence')
        require(layer_program.valid(s), 'invalid source-bound scene program')
        i=s['cue']; require(type(i) is int and 1<=i<=len(cues),'invalid shot cue')
        c=cues[i-1]
        require(s['source_excerpt']==c['text'] and frame(c['start_ms'])<s['end'] and frame(c['end_ms'])>s['start'], 'shot cue is not source-bound')
        require(isinstance(s['label'],str) and len(s['label'])<=40 and isinstance(s['number'],str) and len(s['number'])<=32, 'invalid shot label')
        require(not s['number'] or s['number'] in c['text'], 'unsupported numeric overlay')
        if s['mode']!='person':
            a=plan['assets'][s['mode'].removesuffix('_pip')]
            if a['kind']=='photo':
                require(s.get('photo_layout') in ('full','layered','fit') and isinstance(s.get('photo_note'),str) and a.get('author') and a.get('license'),'photo provenance/layout missing')
            if a['kind']=='generated':
                require(s.get('generated_layout') in ('immersive','layered'),'unknown generated layout')


def stage_plan(workspace, original, source, captions, output):
    plan,cues=validated(workspace,original,source,captions)
    check_edit_semantics(plan,cues); check_source(source,plan)
    output.mkdir(mode=0o700,exist_ok=False)
    (output/'assets').mkdir(); (output/'public').mkdir()
    for name, a in plan['assets'].items():
        old=inside(workspace,original.parent/a['path']); new=output/'assets'/f'{name}.jpg'
        shutil.copyfile(old,new);require(sha(new)==a['sha256'],'asset changed while copying');a['path']=f'assets/{name}.jpg'
    shutil.copyfile(original.parent/'public/manifest.json',output/'public/manifest.json')
    atomic(output/'director.json',plan)
    return output/'director.json'


def audio_hash(path):
    return tool(['ffmpeg','-v','error','-protocol_whitelist','file,pipe','-i',str(path),'-map','0:a:0','-c','copy','-f','hash','-hash','sha256','-']).decode().strip()


def finalize(plan, source, output, cache, runtime):
    planhash=sha(plan); p=read(plan); lines=[]; records=[]
    for stem,key in keys(p,runtime).items():
        path=cache/f'{stem}-{key}.mp4'; record=read(path.with_suffix('.json'))
        require(reusable_chunk(path,record,stem,key),'chunk receipt invalid at finalization')
        records.append(record); lines.extend([f"file '{path.name}'", f"duration {(record['end']-record['start'])/30:.9f}"])
    playlist=cache/'concat.txt';playlist.write_text('\n'.join(lines)+'\n')
    temp=output.with_suffix('.partial.mp4');temp.unlink(missing_ok=True)
    subprocess.run(['ffmpeg','-v','error','-nostdin','-y','-protocol_whitelist','file,pipe','-f','concat','-safe','1','-i',str(playlist),'-i',str(source),'-map','0:v:0','-map','1:a:0','-c','copy','-bsf:v','setts=pts=N*3000:dts=N*3000:duration=3000:time_base=1/90000','-video_track_timescale','90000','-movflags','+faststart',str(temp)],check=True,timeout=120)
    streams=probe(temp); v=next(s for s in streams if s['codec_type']=='video'); a=next(s for s in streams if s['codec_type']=='audio')
    n=p['frames']; require(int(v['nb_frames'])==n and abs(float(v['duration'])-n/30)<.001 and abs(float(v['duration'])-float(a['duration']))<.001,'final track duration mismatch')
    packets=json.loads(tool(['ffprobe','-v','error','-protocol_whitelist','file,pipe','-select_streams','v:0','-show_packets','-show_entries','packet=pts,dts,duration','-of','json',str(temp)]))['packets']
    require(len(packets)==n and all(x['pts']==x['dts']==i*3000 and x['duration']==3000 for i,x in enumerate(packets)),'final frame clock mismatch')
    sound=audio_hash(source);require(sound==audio_hash(temp),'audio changed')
    subprocess.run(['ffmpeg','-v','error','-xerror','-nostdin','-threads','2','-protocol_whitelist','file,pipe','-i',str(temp),'-map','0:v:0','-map','0:a:0','-f','null','-'],check=True,timeout=600)
    require(sha(plan)==planhash and sha(source)==p['source_sha256'],'input changed during finalize')
    os.replace(temp,output)
    return {'schema':'director-technical/v1','plan_sha256':planhash,'source_sha256':p['source_sha256'],'video_sha256':sha(output),'audio_sha256':sound,'frames':n,'runtime_sha256':runtime,'chunks':records}


def safe_repair(plan, failures):
    """Only failed non-presenter shots may fall back to source presentation.
    Never repair words, evidence, numeric facts or timelines by guessing.
    """
    p=copy.deepcopy(plan);changed=[]
    for f in failures:
        if f['kind']!='shots':continue
        i=f['id']-1;s=p['shots'][i]
        if s['mode']=='person' or s.get('scene_program') or s.get('collage'):continue
        fixed={k:s[k] for k in ('start','end','cue','source_excerpt','shot_id')}
        fixed.update(mode='person',label='',number='',transition='cut')
        p['shots'][i]=fixed;changed.append(i+1)
    return p,changed


def run(args):
    workspace=Path(args.workspace).resolve(strict=True);original=inside(workspace,args.plan);source=inside(workspace,args.source);captions=inside(workspace,args.captions)
    font=Path(args.font).resolve(strict=True);out=Path(args.output).resolve()
    require(out.is_relative_to(workspace) and out!=workspace,'output must be inside workspace')
    out.mkdir(mode=0o700,exist_ok=False)
    with (out/'.lock').open('x') as lock:
        fcntl.flock(lock,fcntl.LOCK_EX|fcntl.LOCK_NB)
        initial=stage_plan(workspace,original,source,captions,out/'inputs');current=initial
        cache=out/'cache';cache.mkdir(mode=0o700)
        runtime=runtime_identity(font);history=[]
        for round_no in range(args.rounds):
            p,cues=validated(workspace,current,source,captions);check_edit_semantics(p,cues)
            render.configure(current,source,captions,cache,font,runtime)
            jobs=[(a,min(a+450,p['frames'])) for a in range(0,p['frames'],450)]
            with concurrent.futures.ProcessPoolExecutor(max_workers=args.workers,mp_context=multiprocessing.get_context('fork')) as pool:
                results=[]
                for result in pool.map(render.worker,jobs):
                    results.append(result);print('round',round_no+1,result,flush=True)
            # Recheck all plan inputs, including bytes of every asset, before publication.
            validated(workspace,current,source,captions);require(runtime_identity(font)==runtime,'runtime changed')
            candidate=out/f'round-{round_no+1}.mp4'
            technical=finalize(current,source,candidate,cache,runtime)
            observations=audit(current,source,captions,candidate)
            gate=sample_gate(p,cues,sha(current),sha(candidate),observations)
            if any(s.get('scene_program') for s in p['shots']):
                lg=verify_layers.verify(current,candidate)
                atomic(out/f'round-{round_no+1}-layers.json',lg)
                if lg['status']!='passed':
                    gate['failures'].extend(dict(kind='scene_program',id=i+1) for i,s in enumerate(p['shots']) if s.get('scene_program') and any(x['shot']==s['shot_id'] and x['status']!='passed' for x in lg['records']))
                    gate['status']='review_required'
            if any(s.get('collage') for s in p['shots']):
                sg=verify_spatial.verify(current,candidate)
                atomic(out/f'round-{round_no+1}-spatial.json',sg)
                if sg['status']!='passed':
                    gate['failures'].append(dict(kind='spatial_layer',id=0))
                    gate['status']='review_required'
            if any(s.get('card_timing') for s in p['shots']):
                import template_migration
                cg=template_migration.verify_cards(current,candidate,cues,source);atomic(out/f'round-{round_no+1}-cards.json',cg)
                if cg['status']!='passed':gate['failures'].extend(template_migration.card_failures(cg));gate['status']='review_required'
            atomic(out/f'round-{round_no+1}-technical.json',technical);atomic(out/f'round-{round_no+1}-audit.json',observations)
            record={'round':round_no+1,'plan_sha256':sha(current),'video_sha256':sha(candidate),'gate':gate,'rendered':sum(x[2]=='rendered' for x in results),'reused':sum(x[2]=='cached' for x in results)}
            history.append(record);atomic(out/'history.json',history)
            if not gate['failures']:
                report={'status':'technical_and_sampled_checks_passed_editorial_review_pending','candidate':candidate.name,'history':history,'promotion_allowed':False,'limitations':['No independent OCR/semantic/VLM acceptance; not a published final.']}
                atomic(out/'run.json',report);return 0
            new,changed=safe_repair(p,gate['failures']);record['repair_shots']=changed;atomic(out/'history.json',history)
            if not changed or round_no+1==args.rounds:break
            current=current.parent/f'director-round-{round_no+2}.json';atomic(current,new)
        atomic(out/'run.json',{'status':'review_required','candidate':candidate.name,'history':history,'promotion_allowed':False});return 2


def main():
    p=argparse.ArgumentParser(description=__doc__)
    for f in ('workspace','plan','source','captions','font','output'):p.add_argument('--'+f,required=True)
    p.add_argument('--rounds',type=int,choices=(1,2,3),default=2);p.add_argument('--workers',type=int,choices=(1,2,3),default=2)
    raise SystemExit(run(p.parse_args()))

if __name__=='__main__':main()
