"""Read-only REA experiment primitive. All paths derive from the trusted state.
Experiments measure detector observability, not editorial quality or skill fitness.
"""
import json
import sys
from pathlib import Path


def measure_branch(payload):
    import cv2
    from director_cache import inside, read, require, sha, validated
    from director_runtime import check_edit_semantics
    from director_experiment import frame_at, MIN_INLIERS
    from director_audit import feature_tools
    cv2.setNumThreads(1)
    s, b = payload['state'], payload['experiment']
    root = Path(s['workspace']).resolve(strict=True)
    keys = ('assessment','audit','plan','video','technical','research_requests','diagnostics')
    paths = {k: inside(root, s[k]) for k in keys}
    hashes = {k: sha(p) for k,p in paths.items()}
    require(all(hashes[k] == s[k+'_sha256'] for k in keys), 'evidence hash mismatch')
    gaps, diagnostic, assessment, audit = (read(paths[k]) for k in ('research_requests','diagnostics','assessment','audit'))
    require(gaps['schema']=='director-rea-research-requests/v1' and diagnostic['schema']=='director-rea-diagnostics/v1' and
            gaps['round']==diagnostic['round']==s['round'] and gaps['promotion_allowed'] is False and diagnostic['promotion_allowed'] is False and
            all(diagnostic['evidence'][k]==hashes[k] for k in keys if k!='diagnostics') and
            all(gaps['evidence'][k]==hashes[k] for k in ('assessment','audit','plan','video','technical')), 'diagnostic binding mismatch')
    require(assessment['video_sha256']==audit['video_sha256']==hashes['video'] and
            assessment['plan_sha256']==audit['plan_sha256']==hashes['plan'], 'assessment binding mismatch')
    g = next(x for x in gaps['requests'] if x['id']==b['gap_id'])
    require(g['kind']=='shots' and g['status']=='experiment_required', 'unsupported gap')
    n, f = g['sample'], g['frame']
    require(any(x['kind']=='shots' and x['id']==n and x['frame']==f for x in assessment['failures']), 'not an observed failure')
    obs = next(x for x in audit['shots'] if x['shot']==n)
    require(obs['frame']==f and obs['inliers']<MIN_INLIERS, 'not failed audit sample')
    source,captions = (inside(root,s[k]) for k in ('source','captions'))
    require(sha(source)==s['input_hashes']['source'] and sha(captions)==s['input_hashes']['captions'], 'source identity mismatch')
    plan,cues = validated(root,paths['plan'],source,captions); check_edit_semantics(plan,cues)
    require(1<=n<=len(plan['shots']), 'invalid shot')
    shot=plan['shots'][n-1]; require(shot['start']<=f<shot['end'], 'frame out of scope')
    kind,param = b['operation'], b['parameter']
    require(type(param) is int, 'integer parameter required')
    sample = f
    if kind=='temporal_offset':
        require(-12<=param<=12 and param!=0, 'invalid temporal offset')
        sample=f+param
        # An out-of-scope proposal is recorded, never silently clamped.
        if not shot['start']<=sample<shot['end']:
            return dict(status='outside_shot', sample_frame=sample, evidence=hashes, promotion_allowed=False)
    k=shot['mode'].removesuffix('_pip')
    target=frame_at(source,sample) if k=='person' else cv2.imread(str(inside(root,paths['plan'].parent/plan['assets'][k]['path'])))
    require(target is not None,'missing target')
    actual=frame_at(paths['video'],sample)
    feat,compare=feature_tools(); base=feat(target)
    if kind=='crop_fraction':
        require(25<=param<=100,'invalid crop fraction'); image=actual[:max(1, actual.shape[0]*param//100)]
    elif kind=='jpeg_quality':
        require(40<=param<=100,'invalid JPEG quality')
        ok, enc=cv2.imencode('.jpg',target,[cv2.IMWRITE_JPEG_QUALITY,param]);require(ok,'control encode failed')
        image=cv2.imdecode(enc,cv2.IMREAD_COLOR)
    elif kind=='temporal_offset':
        image=actual[:740]
    else: raise ValueError('unsupported operation')
    cv2.setRNGSeed(0); matches,inliers=compare(base,feat(image))
    require(all(sha(paths[k])==hashes[k] for k in keys),'evidence changed')
    validated(root,paths['plan'],source,captions)
    return dict(status='measured',sample_frame=sample,target_keypoints=len(base[0]),matches=matches,inliers=inliers,
                threshold=MIN_INLIERS, observation='threshold_observed' if inliers>=MIN_INLIERS else 'threshold_not_observed',
                evidence=hashes,promotion_allowed=False)


if __name__=='__main__':
    sys.path.insert(0,str(Path(__file__).resolve().parent))
    raw=sys.stdin.buffer.read(65537)
    if len(raw)>65536: raise ValueError('probe input exceeds bounds')
    print(json.dumps(measure_branch(json.loads(raw)),sort_keys=True,allow_nan=False))
