"""Source-bound dependency keys and sampled-visual gate for director/v4.

No network, no model calls, no automatic acceptance of legacy receipts.
Keys identify dependencies, not whether a renderer produced a correct image.
"""
import argparse
import hashlib
import json
import math
from pathlib import Path
import re
import subprocess


def require(ok, message):
    if not ok:
        raise ValueError(message)


def sha(path):
    with Path(path).open('rb') as f:
        return hashlib.file_digest(f, 'sha256').hexdigest()


def digest(value):
    return hashlib.sha256(json.dumps(value, sort_keys=True, ensure_ascii=False,
                                    separators=(',', ':'), allow_nan=False).encode()).hexdigest()


def read(path):
    return json.loads(Path(path).read_text(encoding='utf-8'))


def is_sha(value):
    return isinstance(value, str) and re.fullmatch(r'[0-9a-f]{64}', value) is not None


def integer(x):
    return type(x) is int


def inside(root, path):
    path = Path(path).resolve(strict=True)
    require(path.is_relative_to(Path(root).resolve(strict=True)) and path.is_file(),
            'input must be a file within the explicitly trusted workspace')
    return path


def frame(ms):
    return (ms * 30 + 999) // 1000


def validated(root, plan_path, source, captions):
    plan_path, source, captions = [inside(root, x) for x in (plan_path, source, captions)]
    p, c = read(plan_path), read(captions)
    require(p['schema'] == 'agentfactory.experimental.director/v4', 'unknown director schema')
    from spatial_layers import valid_profile
    require(valid_profile(p.get('wipe_profile','smooth-v1')), 'unknown wipe profile')
    if 'caption_order' in p.get('technical_skill_pin',{}):
        from director_skill_cycle import check_routed_plan
        check_routed_plan(p,p['technical_skill_pin'])
    if 'wipe_profiles' in p:
        pin=p.get('technical_skill_pin',{});require(isinstance(p['wipe_profiles'],dict) and pin.get('profiles')==p['wipe_profiles'] and all(valid_profile(x) for x in p['wipe_profiles'].values()),'invalid routed profile map')
        from director_skill_cycle import check_routed_plan
        check_routed_plan(p,pin)
    require(p['fps'] == 30 and p['width'] == 540 and p['height'] == 960 and
            integer(p['frames']) and 30 <= p['frames'] <= 54000, 'unsupported rendering profile')
    require(sha(source) == p['source_sha256'] == c['source_sha256'] and
            sha(captions) == p['caption_sha256'], 'source or caption identity mismatch')
    require(sha(inside(root, plan_path.parent / 'public/manifest.json')) == p['public_manifest_sha256'],
            'public provenance mismatch')
    require(len(p['assets']) <= 128 and 0 < len(p['shots']) <= 6000, 'plan exceeds limits')
    for name, asset in p['assets'].items():
        require(re.fullmatch(r'[a-zA-Z0-9_-]{1,80}', name) and name != 'person' and
                asset['kind'] in ('photo', 'generated', 'illustration'), 'invalid asset')
        require(sha(inside(root, plan_path.parent / asset['path'])) == asset['sha256'], 'asset identity mismatch')
    cursor = 0
    for i, s in enumerate(p['shots']):
        require(s['shot_id'] == f'shot-{i+1:03d}' and integer(s['start']) and integer(s['end']) and
                s['start'] == cursor and cursor < s['end'] <= p['frames'], 'invalid shot coverage')
        require(s['mode'] == 'person' or s['mode'].removesuffix('_pip') in p['assets'], 'unknown shot asset')
        require(s['transition'] in ('cut', 'blur', 'wipe', 'slide', 'fade'), 'unknown transition')
        require(i or s['transition'] == 'cut', 'first shot cannot transition from absent shot')
        cursor = s['end']
    require(cursor == p['frames'], 'incomplete shot coverage')
    cursor = 0
    require(0 < len(c['cues']) <= 6000, 'invalid caption count')
    for cue in c['cues']:
        a, b = cue['start_ms'], cue['end_ms']
        require(integer(a) and integer(b) and 0 <= a < b and cursor <= a and
                frame(a) < frame(b) <= p['frames'] and isinstance(cue['text'], str) and
                0 < len(cue['text'].strip()) <= 256, 'invalid caption coverage')
        cursor = b
    return p, c['cues']


def keys(plan, runtime):
    """runtime must bind the measured renderer, fonts and dependency environment.

    A global caption hash is deliberately conservative: changing any caption
    invalidates all chunks. Outgoing transition dependencies cross chunk edges.
    """
    require(is_sha(runtime), 'measured runtime digest required')
    shared = {k: v for k, v in plan.items() if k not in ('shots', 'assets', 'limitations')}
    shots = plan['shots']
    result = {}
    for start in range(0, plan['frames'], 450):
        end = min(start + 450, plan['frames'])
        touched = set()
        for i, shot in enumerate(shots):
            if start < shot['end'] and end > shot['start']:
                touched.add(i)
            if i and shot['transition'] != 'cut':
                duration = 9 if shot['transition'] in ('blur', 'wipe') else 7
                if start < min(shot['end'], shot['start'] + duration) and end > shot['start']:
                    touched.add(i - 1)
        dependencies = [shots[i] for i in sorted(touched)]
        assets = {s['mode'].removesuffix('_pip') for s in dependencies if s['mode'] != 'person'}
        assets.update(k for s in dependencies for k in s.get('collage', []))
        result[f'{start:05d}-{end:05d}'] = digest(dict(schema='director-cache/v1', start=start, end=end,
            shared=shared, runtime=runtime, shots=dependencies, assets={k: plan['assets'][k] for k in sorted(assets)}))
    return result


def chunk_receipt(path, stem, key, ffprobe='ffprobe'):
    """Measure a freshly rendered chunk. A trusted renderer owns receipt writes.

    Do not use this to convert legacy caches into dependency-verified outputs.
    """
    require(re.fullmatch(r'[0-9]{5}-[0-9]{5}', stem) and is_sha(key), 'invalid chunk identity')
    start, end = map(int, stem.split('-'))
    require(0 <= start < end <= 54000 and start % 450 == 0 and end-start <= 450,
            'invalid chunk interval')
    path = Path(path)
    require(path.is_file() and 0 < path.stat().st_size <= 256 * 1024 * 1024, 'invalid chunk file')
    before = sha(path)
    raw = subprocess.check_output([ffprobe, '-v', 'error', '-protocol_whitelist', 'file,pipe',
        '-show_streams', '-show_packets', '-of', 'json', str(path.resolve())], timeout=30)
    info = json.loads(raw)
    require(len(info['streams']) == 1, 'chunk must be video only')
    s = info['streams'][0]
    require(s['codec_type'] == 'video' and s['codec_name'] == 'h264' and
            s['width'] == 540 and s['height'] == 960 and s['pix_fmt'] == 'yuv420p' and
            s['r_frame_rate'] == '30/1' and s['time_base'] == '1/90000' and
            int(s['nb_frames']) == end-start, 'invalid chunk stream')
    packets = info['packets']
    require(len(packets) == end-start and all(p['pts'] == p['dts'] == i*3000 and
            p['duration'] == 3000 for i, p in enumerate(packets)), 'invalid chunk clock')
    require(sha(path) == before, 'chunk changed while probing')
    return dict(schema='director-chunk/v1', dependency_key=key, start=start, end=end, sha256=before)


def reusable_chunk(path, receipt, stem, key, ffprobe='ffprobe'):
    """Only trusted v1 receipts; changed file, dependency or clock is rejected."""
    try:
        return receipt == chunk_receipt(path, stem, key, ffprobe)
    except (ValueError, KeyError, TypeError, OSError, subprocess.SubprocessError):
        return False


def transition_caption_windows(plan, cues):
    """Every active caption frame in a non-cut transition; no sampling gaps."""
    spans = [(frame(c['start_ms']), frame(c['end_ms'])) for c in cues]
    windows = {}
    cursor = 0
    for i, shot in enumerate(plan['shots']):
        if not i or shot['transition'] == 'cut':
            continue
        n = 9 if shot['transition'] in ('blur', 'wipe') else 7
        rows = []
        for f in range(shot['start'], min(shot['end'], shot['start'] + n)):
            while cursor < len(spans) and spans[cursor][1] <= f:
                cursor += 1
            if cursor < len(spans) and spans[cursor][0] <= f < spans[cursor][1]:
                rows.append((f, cursor + 1))
        if rows:
            windows[i + 1] = rows
    return windows


def transition_caption_failures(plan, cues, records):
    windows = transition_caption_windows(plan, cues)
    require(type(records) is list and len(records) == len(windows), 'missing transition caption windows')
    failures = []
    for (shot, expected), row in zip(windows.items(), records):
        require(type(row) is dict and row.get('shot') == shot and type(row.get('samples')) is list
                and len(row['samples']) == len(expected), 'transition window mismatch')
        worst = None
        for (f, cue), sample in zip(expected, row['samples']):
            n = sample.get('white_pixel_coverage')
            require(sample.get('frame') == f and sample.get('cue') == cue and
                    type(n) in (int, float) and math.isfinite(n) and 0 <= n <= 1, 'invalid transition caption sample')
            if n < .85 and (worst is None or n < worst['white_pixel_coverage']):
                worst = sample
        if worst is not None:
            failures.append(dict(kind='transition_caption', id=shot, frame=worst['frame']))
    return failures


def sample_gate(plan, cues, plan_hash, video_hash, audit):
    require(audit['schema'] == 'agentfactory.experimental.actual-frame-audit/v1' and
            audit['plan_sha256'] == plan_hash and audit['video_sha256'] == video_hash, 'audit identity mismatch')
    failures = []
    for name, seq, id_key in [('shots', plan['shots'], 'shot'), ('captions', cues, 'cue')]:
        seen = set()
        for item in audit[name]:
            i, f = item[id_key], item['frame']
            require(integer(i) and 1 <= i <= len(seq) and i not in seen and integer(f), 'duplicate or invalid sample')
            seen.add(i)
            target = seq[i-1]
            if name == 'shots':
                expected = target['start'] + (target['end']-target['start'])//2
                if target['end']-target['start'] > 20:
                    expected = max(expected, target['start']+10)
                n = item['inliers']
                require(item['mode'] == target['mode'] and integer(n) and 0 <= n <= item['matches'], 'invalid shot observation')
                passed = n >= 8
            else:
                expected = (frame(target['start_ms']) + frame(target['end_ms']) - 1)//2
                n = item['white_pixel_coverage']
                require(type(n) in (int, float) and math.isfinite(n) and 0 <= n <= 1, 'invalid caption observation')
                passed = n >= .85
            require(f == expected and item['status'] == ('matched' if passed else 'review_required'), 'sample or status mismatch')
            if not passed:
                failures.append(dict(kind=name, id=i, frame=f))
        require(len(seen) == len(seq), 'missing sample coverage')
    failures.extend(transition_caption_failures(plan, cues, audit.get('transition_captions')))
    return dict(status='sampled_correspondence_passed' if not failures else 'review_required',
                failures=failures, shots=len(plan['shots']), captions=len(cues),
                limitations=['Checks completeness and identity of sampled pixel evidence, not independent VLM/OCR or editorial quality.',
                             'A matching report is not itself proof of authentic execution; trusted audit producer required.'])


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--workspace', required=True, type=Path)
    parser.add_argument('--plan', required=True, type=Path)
    parser.add_argument('--source', required=True, type=Path)
    parser.add_argument('--captions', required=True, type=Path)
    parser.add_argument('--prior', type=Path)
    parser.add_argument('--runtime-sha256')
    parser.add_argument('--audit', type=Path)
    parser.add_argument('--video', type=Path)
    args = parser.parse_args()
    plan, cues = validated(args.workspace, args.plan, args.source, args.captions)
    result = {}
    if args.prior:
        prior, _ = validated(args.workspace, args.prior, args.source, args.captions)
        old, new = keys(prior, args.runtime_sha256), keys(plan, args.runtime_sha256)
        result['dependency_compatible'] = [k for k in new if old.get(k) == new[k]]
        result['rerender'] = [k for k in new if old.get(k) != new[k]]
        result['keys'] = new
        result['cache_status'] = 'dependency_comparison_only_not_cache_acceptance'
    require(bool(args.audit) == bool(args.video), 'audit and video must be supplied together')
    if args.audit:
        result['sample_gate'] = sample_gate(plan, cues, sha(args.plan), sha(inside(args.workspace, args.video)),
                                            read(inside(args.workspace, args.audit)))
    require(bool(result), 'provide prior or audit/video')
    print(json.dumps(result, ensure_ascii=False, indent=2))
    if result.get('sample_gate', {}).get('failures'):
        raise SystemExit(2)


if __name__ == '__main__':
    main()
