#!/usr/bin/env python3
"""Bounded, source-bound diagnostic experiments. StepHarbor schedules this node.
Never interprets a diagnostic as a skill qualification or changes a gate.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import sys

MAX_SHOTS = 8
MIN_INLIERS = 8


def classify(target_count, control, crop, whole):
    # Counts describe this detector, not semantic correctness. The self-control
    # isolates a detector observability limit without claiming the asset is bad.
    if target_count < MIN_INLIERS:
        return 'source_feature_limit', ['source_feature_limit_observed', 'other_causes_unresolved']
    if control < MIN_INLIERS:
        return 'control_inconclusive', ['detector_control_failed', 'all_causes_unresolved']
    if crop < MIN_INLIERS <= whole:
        return 'crop_sensitive_measurement', ['crop_region_effect_observed', 'semantic_match_unresolved']
    return 'unresolved', ['no_discriminating_result', 'asset_mismatch_unresolved']


def measure(target, actual):
    import cv2
    from director_audit import feature_tools
    from director_cache import require
    cv2.setNumThreads(1)
    feat, compare = feature_tools()
    base = feat(target)
    # Positive control: identical target through a JPEG encode/decode round trip.
    # This is not a candidate production rendering or an independent holdout.
    ok, enc = cv2.imencode('.jpg', target, [cv2.IMWRITE_JPEG_QUALITY, 95])
    require(ok, 'control encoding failed')
    control = cv2.imdecode(enc, cv2.IMREAD_COLOR)
    def match(im):
        cv2.setRNGSeed(0)
        m, i = compare(base, feat(im))
        return {'matches': m, 'inliers': i}
    ctl, crop, whole = match(control), match(actual[:740]), match(actual)
    category, findings = classify(len(base[0]), ctl['inliers'], crop['inliers'], whole['inliers'])
    return dict(target_keypoints=len(base[0]), positive_control=ctl, audit_crop=crop,
                full_frame=whole, category=category, findings=findings,
                candidate_allowed=False, promotion_allowed=False)


def frame_at(path, number):
    import cv2
    from director_cache import require
    cap = cv2.VideoCapture(str(path))
    try:
        require(cap.set(cv2.CAP_PROP_POS_FRAMES, number), 'diagnostic seek failed')
        ok, im = cap.read()
        require(ok and im is not None, 'diagnostic decode failed')
        return im
    finally:
        cap.release()


def run_stage(stage, s):
    import cv2
    from director_cache import inside, read, require, sha, validated
    from director_runtime import check_edit_semantics
    m = re.fullmatch(r'auto-experiment-([1-3])', stage)
    require(m is not None, 'invalid diagnostic stage')
    r = int(m[1]); root = Path(s['workspace']).resolve(strict=True)
    out = Path(s['output']).resolve(strict=True)
    require(out.is_dir() and out != root and out.is_relative_to(root), 'invalid output directory')
    require(s['promotion_allowed'] is False and type(s['round']) is int, 'invalid state')
    if r > s['round'] and s['status'] in ('auto_blocked','auto_candidate_review_pending'):
        return s
    require(r == s['round'] and s['status'] in ('auto_repair_pending','auto_blocked','auto_candidate_review_pending'), 'assessment required')
    keys = ('assessment','audit','plan','video','technical','research_requests')
    paths = {k: inside(root,s[k]) for k in keys}
    hashes = {k: sha(p) for k,p in paths.items()}
    require(all(hashes[k] == s[k+'_sha256'] for k in keys), 'experiment evidence mismatch')
    request = read(paths['research_requests'])
    require(request['schema']=='director-rea-research-requests/v1' and request['round']==r and
            request['promotion_allowed'] is False and request['approved_suite_created'] is False and
            all(request['evidence'][k]==hashes[k] for k in keys if k!='research_requests'), 'request binding mismatch')
    source, captions = (inside(root,s[k]) for k in ('source','captions'))
    plan,cues = validated(root,paths['plan'],source,captions);check_edit_semantics(plan,cues)
    require(sha(source)==s['input_hashes']['source'] and sha(captions)==s['input_hashes']['captions'], 'source changed')
    audit=read(paths['audit']);assessment=read(paths['assessment'])
    require(audit['video_sha256']==hashes['video'] and audit['plan_sha256']==hashes['plan'] and
            assessment['video_sha256']==hashes['video'] and assessment['plan_sha256']==hashes['plan'], 'audit identity mismatch')
    expected={(x['kind'],x['id'],x.get('frame')) for x in assessment['failures']}
    defects=[x for x in request['requests'] if x['status']=='experiment_required']
    require({(x['kind'],x['sample'],x.get('frame')) for x in defects}==expected and len(defects)==len(expected), 'defect coverage mismatch')
    rows=[]; attempted=0; blocked=[]
    for gap in request['requests']:
        item={'id':gap['id'],'kind':gap['kind'],'sample':gap['sample'],'candidate_allowed':False}
        if gap['status']!='experiment_required':
            item['status']='awaiting_independent_evidence'
        elif gap['kind']!='shots':
            item['status']='no_registered_experiment'
        elif attempted>=MAX_SHOTS:
            item['status']='budget_exhausted'
        else:
            attempted+=1; i=gap['sample']; f=gap['frame']; shot=plan['shots'][i-1]
            require(1<=i<=len(plan['shots']) and shot['start']<=f<shot['end'], 'invalid shot scope')
            obs=next(x for x in audit['shots'] if x['shot']==i)
            require(obs['frame']==f and obs['inliers']<MIN_INLIERS, 'invalid failure observation')
            k=shot['mode'].removesuffix('_pip')
            target=frame_at(source,f) if k=='person' else cv2.imread(str(inside(root,paths['plan'].parent/plan['assets'][k]['path'])))
            require(target is not None, 'target unavailable')
            actual=frame_at(paths['video'],f)
            result=measure(target,actual)
            # Reproduction must agree with the original failed threshold; don't
            # use unstable measurements to select a repair.
            if result['audit_crop']['inliers']>=MIN_INLIERS:
                result['category']='baseline_not_reproduced';result['findings']=['detector_instability_requires_review']
            if result['category']=='source_feature_limit':
                blocked.append(i)
            item.update(status='diagnostic_measured',frame=f,measurement=result)
        rows.append(item)
    require(all(sha(paths[k])==hashes[k] for k in keys), 'experiment evidence changed')
    validated(root,paths['plan'],source,captions)
    report=dict(schema='director-rea-diagnostics/v1',round=r,evidence=hashes,shot_budget=MAX_SHOTS,
                attempted_shots=attempted,results=rows,skip_motion_only_repair=blocked,
                approved_suite_created=False,promotion_allowed=False,production_approved=False,
                limitations=['JPEG self-control and full-frame crop ablation diagnose observability only.',
                             'No semantic cause proven; no independent reference or holdout created.'])
    path=out/(stage+'-diagnostics.json'); data=json.dumps(report,sort_keys=True,ensure_ascii=False,allow_nan=False,separators=(',',':')).encode()
    if path.exists():
        require(path.read_bytes()==data,'diagnostic replay conflict')
    else:
        # Exclusive, immutable receipt. A partial write is never an accepted checkpoint.
        import tempfile
        fd,tmp=tempfile.mkstemp(prefix='.diagnostics-',dir=out)
        try:
            with os.fdopen(fd,'wb') as file:
                file.write(data);file.flush();os.fsync(file.fileno())
            os.link(tmp,path)
            d=os.open(out,os.O_RDONLY)
            try:os.fsync(d)
            finally:os.close(d)
        finally:Path(tmp).unlink(missing_ok=True)
    s['diagnostics']=str(path);s['diagnostics_sha256']=hashlib.sha256(data).hexdigest()
    return s


def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument('stage');p.add_argument('--provider',required=True,type=Path);a=p.parse_args()
    sys.path.insert(0,str(a.provider.resolve(strict=True)))
    raw=sys.stdin.buffer.read(32769)
    if len(raw)>32768:raise ValueError('state exceeds limit')
    print(json.dumps(run_stage(a.stage,json.loads(raw)),ensure_ascii=False,allow_nan=False))

if __name__=='__main__':main()
