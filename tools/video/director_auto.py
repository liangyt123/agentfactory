#!/usr/bin/env python3
"""One evidence-bound stage. StepHarbor owns execution order and budget.
No model-generated commands, no new scheduler, no promotion or release.
"""
import argparse
import contextlib
import copy
import json
import re
import sys
from pathlib import Path
from types import SimpleNamespace


def run_stage(stage, s):
    from director_cache import inside, read, require, sha, validated, sample_gate
    from director_runtime import atomic, check_edit_semantics, check_source, stage_plan, run, audio_hash
    from rhythm_research import inspect, compare
    import semantic_transfer
    import program_plan
    import spatial_plan

    m = re.fullmatch(r'auto-(research|compose|render|assess|repair)-([1-3])', stage)
    require(m is not None, 'invalid automatic stage')
    phase, r = m[1], int(m[2])
    root = Path(s['workspace']).resolve(strict=True)
    out = Path(s['output']).resolve(strict=True)
    require(out.is_dir() and out != root and out.is_relative_to(root), 'invalid output directory')
    require(type(s['round']) is int and type(s['max_rounds']) is int and 1 <= s['round'] <= s['max_rounds'] <= 3,
            'invalid round budget')
    require(s['promotion_allowed'] is False, 'promotion forbidden')
    for k in ('source', 'captions', 'plan', 'reference_scan', 'rules'):
        s[k] = str(inside(root, s[k]))
    s['font'] = str(Path(s['font']).resolve(strict=True))
    identity = {k: sha(s[k]) for k in ('source', 'captions', 'font', 'reference_scan', 'rules')}
    if 'template_reference' in s:
        for k in ('template_reference','template_labels','editorial_decisions'):
            s[k]=str(inside(root,s[k]));identity[k]=sha(s[k])
    require(s.get('input_hashes', identity) == identity, 'immutable input changed')
    s['input_hashes'] = identity
    plan, cues = validated(root, s['plan'], s['source'], s['captions'])
    check_edit_semantics(plan, cues)
    require(s.get('plan_sha256', sha(s['plan'])) == sha(s['plan']), 'plan changed')
    s['plan_sha256'] = sha(s['plan'])
    for k in ('research', 'composition', 'assessment', 'render_report', 'technical', 'audit', 'video'):
        if k in s:
            require(sha(inside(root, s[k])) == s[k+'_sha256'], k+' changed')
    if 'technical_skill_pin' in s:
        from director_skill_cycle import pin_profile, check_routed_plan
        require(pin_profile(s)==s['technical_skill_pin'] and plan.get('technical_skill_pin')==s['technical_skill_pin'], 'experimental skill pin changed')
        check_routed_plan(plan,s['technical_skill_pin'])
    if s['status'] in ('auto_candidate_review_pending', 'auto_blocked'):
        return s  # finite remaining DAG nodes do not execute effects
    require(s['round'] == r and s['status'] == f'auto_{phase}_pending', 'unexpected phase')
    d = out / stage
    d.mkdir(mode=0o700, exist_ok=False)
    def bind(key, path):
        s[key] = str(path); s[key+'_sha256'] = sha(path)
    def receipt(key, value):
        path = d / (key+'.json'); atomic(path, value); bind(key, path)
    if phase == 'research':
        scan = read(s['reference_scan'])
        require(scan['source_sha256'] == plan['reference_sha256'], 'template evidence belongs to another reference')
        times = [x['time_ms']/1000 for x in scan['cuts']]; duration = scan['duration_ms']/1000
        research = dict(schema='director-auto-research/v1', reference_sha256=scan['source_sha256'],
                        scan_sha256=identity['reference_scan'], rhythm=inspect(times,duration), comparison=compare(times,duration),
                        limitations=['Stored scan, not freshly decoded original template.', 'Same-reference holdout only.',
                                     'No exact mechanism identification or independent skill admission.'], promotion_allowed=False)
        if 'template_reference' in s:
            import template_migration
            research=template_migration.research(s['template_reference'],s['template_labels'],plan['reference_sha256'],d)
        receipt('research',research); s['status']='auto_compose_pending'
    elif phase == 'compose':
        require('research' in s, 'missing research evidence')
        rules = read(s['rules'])
        require(type(rules) is list and 0 < len(rules) <= 64, 'invalid lexical rules')
        if 'editorial_decisions' in s:
            p,lex,objects,spatial=plan,[],[],[]
        else:
            p, lex = semantic_transfer.transfer(plan,cues,rules)
            p, objects = program_plan.apply(p)
            p, spatial = spatial_plan.apply(p)
        if 'technical_skill_catalog' in s:
            require('editorial_decisions' not in s,'editorial migration requires independently qualified catalog routing')
            from director_skill_cycle import pin_profile, check_routed_plan
            pin=pin_profile(s);s['technical_skill_pin']=pin;p['technical_skill_pin']=pin
            if 'profiles' in pin:
                p.pop('wipe_profile',None);p['wipe_profiles']=pin['profiles'];check_routed_plan(p,pin,initial=True)
            else:
                p['wipe_profile']=pin['profile'];check_routed_plan(p,pin,initial=True)

        check_edit_semantics(p,cues)
        old = s['plan_sha256']
        dest=stage_plan(root,Path(s['plan']),Path(s['source']),Path(s['captions']),d/'plan')
        # stage_plan rewrites the asset paths; preserve those trusted paths.
        p['assets'] = read(dest)['assets']
        if 'editorial_decisions' in s:
            import template_migration
            p,lex=template_migration.build(p,cues,read(s['editorial_decisions']),dest,s['font'],identity['source'],identity['captions'],plan['reference_sha256'])
        atomic(dest,p)
        validated(root,dest,s['source'],s['captions']); check_source(Path(s['source']),p)
        bind('plan',dest)
        receipt('composition',dict(schema='director-auto-composition/v1',baseline_sha256=old, plan_sha256=s['plan_sha256'],
                                   research_sha256=s['research_sha256'], lexical=lex, object_programs=objects,
                                   collages=spatial, promotion_allowed=False))
        s['status']='auto_render_pending'
    elif phase == 'render':
        work=d/'render'
        workers=s.get('workers',2);require(type(workers) is int and 1<=workers<=3,'invalid worker count')
        rc=run(SimpleNamespace(workspace=str(root), plan=s['plan'], source=s['source'], captions=s['captions'],
                               font=s['font'], output=str(work), rounds=1, workers=workers))
        require(rc in (0,2), 'invalid render result')
        for k,name in (('plan','inputs/director.json'),('video','round-1.mp4'),('audit','round-1-audit.json'),
                       ('technical','round-1-technical.json'),('render_report','run.json')):
            bind(k,work/name)
        s['status']='auto_assess_pending'
    elif phase == 'assess':
        require(all(k in s for k in ('render_report','technical','audit','video')), 'missing actual render evidence')
        rr=read(s['render_report']); tech=read(s['technical']); gate=rr['history'][-1]['gate']
        require(rr['promotion_allowed'] is False and tech['plan_sha256']==s['plan_sha256'] and
                tech['video_sha256']==s['video_sha256'] and tech['source_sha256']==identity['source'] and
                tech['frames']==plan['frames'] and tech['audio_sha256']==audio_hash(s['video'])==audio_hash(s['source']),
                'technical receipt does not bind candidate')
        audit_record=read(s['audit'])
        from director_audit import transition_caption_audit
        require(transition_caption_audit(plan,cues,s['video'],s['font'])==audit_record.get('transition_captions'), 'transition caption replay mismatch')
        sampled=sample_gate(plan,cues,s['plan_sha256'],s['video_sha256'],audit_record)
        failures=list(sampled['failures'])
        # Recompute advanced gates independently from actual encoded pixels;
        # fail closed if any earlier receipt disagrees.
        import verify_layers, verify_spatial
        if any(x.get('scene_program') for x in plan['shots']):
            lg=verify_layers.verify(s['plan'],s['video'])
            if lg['status']!='passed':
                failures.extend(dict(kind='scene_program',id=i+1) for i,x in enumerate(plan['shots']) if x.get('scene_program') and any(v['shot']==x['shot_id'] and v['status']!='passed' for v in lg['records']))
            atomic(d/'layers.json',lg)
        if any(x.get('collage') for x in plan['shots']):
            sg=verify_spatial.verify(s['plan'],s['video'])
            if sg['status']!='passed': failures.append(dict(kind='spatial_layer',id=0))
            atomic(d/'spatial.json',sg)
        if any(x.get('card_timing') for x in plan['shots']):
            import template_migration
            cg=template_migration.verify_cards(s['plan'],s['video'],cues,s['source']);atomic(d/'cards.json',cg);failures.extend(template_migration.card_failures(cg))
        require(failures==gate['failures'],'independent gate disagrees with renderer')
        prior={(x['kind'],x['id']) for x in s.get('prior_failures',[])}
        now={(x['kind'],x['id']) for x in failures}
        regression=bool(r>1 and now-prior)
        if 'template_reference' in s:
            import template_migration
            atomic(d/'template-comparison.json',{'reference':read(s['research'])['scene_scan'],'candidate':template_migration.scan(s['video']),'candidate_video_sha256':s['video_sha256'],'plan_roles':{role:sum(x['end']-x['start'] for x in plan['shots'] if x.get('editorial_role','presenter')==role)/30 for role in template_migration.ROLES},'limitations':['Plan roles are not independent recognition. Scene changes alone do not establish quality.'],'promotion_allowed':False})
        receipt('assessment',dict(schema='director-auto-assessment/v1',video_sha256=s['video_sha256'],
                                  plan_sha256=s['plan_sha256'],failures=failures,regression=regression,
                                  sampled_shots=len(plan['shots']),sampled_captions=len(cues),
                                  auxiliary_seconds=sum(x['end']-x['start'] for x in plan['shots'] if x['mode']!='person')/30,
                                  unknowns=['caption semantic approval',*([] if 'template_reference' in s else ['full template re-decode']),'independent theme transfer','editorial quality'],promotion_allowed=False))
        if not failures: s['status']='auto_candidate_review_pending'; s['reason']='machine_gates_passed_editorial_and_holdout_unknown'
        elif regression or r>=s['max_rounds']: s['status']='auto_blocked'; s['reason']='regression' if regression else 'repair_budget_exhausted'
        else: s['status']='auto_repair_pending';s['prior_failures']=failures
    else:
        failures=read(s['assessment'])['failures']
        diagnostic_path=inside(root,s['diagnostics'])
        require(sha(diagnostic_path)==s['diagnostics_sha256'], 'diagnostic evidence changed')
        diagnostic=read(diagnostic_path)
        require(diagnostic['schema']=='director-rea-diagnostics/v1' and diagnostic['round']==r and
                diagnostic['evidence']['assessment']==s['assessment_sha256'] and diagnostic['evidence']['plan']==s['plan_sha256'] and
                diagnostic['evidence']['research_requests']==s['research_requests_sha256'] and diagnostic['promotion_allowed'] is False, 'diagnostic scope mismatch')
        skip=set(diagnostic['skip_motion_only_repair'])
        p=copy.deepcopy(plan); changes=[]
        for f in failures:
            # Preserve source, semantics, asset and advanced skill. A different
            # motion/transition is a new experiment, not a downgraded substitute.
            if f['kind']!='shots' or f['id'] in skip: continue
            x=p['shots'][f['id']-1]
            if x['mode']=='person' or x.get('scene_program') or x.get('collage'): continue
            old={k:x.get(k) for k in ('motion','transition')}
            if old=={'motion':'push','transition':'cut'}:continue
            x.update(motion='push',transition='cut')
            changes.append(dict(shot=x['shot_id'],old=old,new={'motion':'push','transition':'cut'}))
        atomic(d/'repair.json',dict(failures=failures,changes=changes,diagnostic_sha256=s['diagnostics_sha256'],skipped_feature_limited=sorted(skip),promotion_allowed=False))
        if not changes: s['status']='auto_blocked';s['reason']='no_safe_registered_repair'
        else:
            check_edit_semantics(p,cues)
            dest=stage_plan(root,Path(s['plan']),Path(s['source']),Path(s['captions']),d/'plan')
            p['assets']=read(dest)['assets'];atomic(dest,p);validated(root,dest,s['source'],s['captions'])
            bind('plan',dest);s['round']=r+1;s['status']='auto_render_pending'
    require({k:sha(s[k]) for k in identity}==identity,'immutable input changed during stage')
    return s


def main():
    ap=argparse.ArgumentParser(description=__doc__);ap.add_argument('stage');ap.add_argument('--provider',required=True,type=Path);a=ap.parse_args()
    sys.path.insert(0,str(a.provider.resolve(strict=True)))
    raw=sys.stdin.buffer.read(32769)
    if len(raw)>32768:raise ValueError('state exceeds limit')
    with contextlib.redirect_stdout(sys.stderr):
        result=run_stage(a.stage,json.loads(raw))
    print(json.dumps(result,ensure_ascii=False,allow_nan=False))

if __name__=='__main__': main()
