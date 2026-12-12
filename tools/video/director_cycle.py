"""One trusted director stage per invocation; StepHarbor owns stage ordering.
An external reviewer is never called by this adapter. Local paths only.
"""
import argparse
import contextlib
import json
from pathlib import Path
import sys
from types import SimpleNamespace


def main():
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument('stage', choices=('apply', 'render', 'request'))
    ap.add_argument('--provider', required=True, type=Path)
    args = ap.parse_args()
    provider = args.provider.resolve(strict=True)
    sys.path.insert(0, str(provider))
    from director_cache import inside, read, require, sha, digest, validated
    from director_runtime import run, check_edit_semantics
    from external_agent import prepare, apply

    raw = sys.stdin.buffer.read(65537)
    require(len(raw) <= 65536, 'stage input too large')
    s = json.loads(raw)
    root = Path(s['workspace']).resolve(strict=True)
    out = Path(s['output']).resolve(strict=True)
    require(out.is_dir() and out != root and out.is_relative_to(root), 'invalid output directory')
    require(type(s['round']) is int and 1 <= s['round'] <= 5, 'round budget exceeded')
    for k in ('source', 'captions', 'plan'):
        s[k] = str(inside(root, s[k]))
    plan, cues = validated(root, s['plan'], s['source'], s['captions'])
    check_edit_semantics(plan, cues)
    s['font'] = str(Path(s['font']).resolve(strict=True))
    require(Path(s['font']).is_file(), 'invalid font')
    identity = {k: sha(s[k]) for k in ('source', 'captions', 'font')}
    require(s.get('input_hashes', identity) == identity, 'immutable source, caption or font changed')
    s['input_hashes'] = identity

    def exchange_args(**extra):
        fields = {k: Path(s[k]) for k in ('workspace', 'plan', 'source', 'captions', 'video', 'audit')}
        return SimpleNamespace(**fields, **extra)

    with contextlib.redirect_stdout(sys.stderr):
        if args.stage == 'apply':
            require(s['status'] == 'awaiting_external_review', 'no pending review')
            req = inside(root, s['request'])
            response = inside(root, s['response'])
            require(sha(req) == s['request_sha256'], 'pending request changed')
            r = read(response)
            repaired = None
            if any(x.get('decision') == 'repair' for x in r['items']):
                repaired = Path(s['plan']).parent / ('director-review-' + digest(str(out))[:24] + '.json')
            receipt_path = out / 'review.json'
            receipt = apply(exchange_args(request=req, response=response, output=receipt_path,
                                          repaired_plan=repaired))
            s.update(review=str(receipt_path), review_sha256=sha(receipt_path))
            if receipt['changed_shots']:
                if s['round'] < 5:
                    s.update(plan=str(repaired), status='render_pending', round=s['round'] + 1)
                else:
                    s['status'] = 'review_required'
            elif receipt['status'] == 'sampled_agent_review_passed_not_release':
                s['status'] = 'sampled_agent_review_passed_not_release'
            else:
                s['status'] = 'review_required'
        elif args.stage == 'render':
            if s['status'] == 'render_pending':
                work = out / 'render'
                rc = run(SimpleNamespace(workspace=str(root), plan=s['plan'], source=s['source'],
                                         captions=s['captions'], font=s['font'], output=str(work), rounds=1, workers=1))
                require(rc in (0, 2), 'unexpected renderer result')
                report = read(work / 'run.json')
                require(report['candidate'] == 'round-1.mp4' and report['promotion_allowed'] is False,
                        'invalid render report')
                s.update(plan=str(work / 'inputs/director.json'), video=str(work / 'round-1.mp4'),
                         audit=str(work / 'round-1-audit.json'), status='request_pending')
            else:
                require(s['status'] in ('sampled_agent_review_passed_not_release', 'review_required'), 'invalid render stage')
        else:
            if s['status'] == 'request_pending':
                request = prepare(exchange_args(output=out / 'request'))
                s.update(request=str(request), request_sha256=sha(request), status='awaiting_external_review')
            else:
                require(s['status'] in ('sampled_agent_review_passed_not_release', 'review_required'), 'invalid request stage')
    s['promotion_allowed'] = False
    require({k: sha(s[k]) for k in ('source', 'captions', 'font')} == identity, 'immutable input changed during stage')
    print(json.dumps(s, ensure_ascii=False, allow_nan=False))


if __name__ == '__main__':
    main()
