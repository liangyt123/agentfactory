"""Reproduce media observations in a trusted host environment, outside agent mounts.

The operator specifies the original source and interval; the report cannot choose
these inputs, execute tools, or direct file reads. Reuse the observation tool,
but execute it independently. No claim of semantic or artistic equivalence.
"""
import argparse
import hashlib
import json
from pathlib import Path
import tempfile

from media_observation import observe, require, sha


KEYS = ('schema', 'source_sha256', 'source_size', 'tool_sha256',
        'frame_interval', 'step', 'preview_size', 'coverage', 'contact_sha256',
        'promotion_allowed')
SAMPLE_KEYS = ('frame', 'decoded_rgb_sha256', 'preview_sha256',
               'mean_luminance', 'mean_absolute_luma_difference')


def canonical(value):
    return json.dumps(value, sort_keys=True, separators=(',', ':'), allow_nan=False)


def verify(source, evidence, start, end, step):
    source = Path(source).resolve(strict=True)
    with Path(evidence).open('rb') as f:
        raw = f.read((1 << 20) + 1)
    require(len(raw) <= 1 << 20, 'evidence exceeds limit')
    claimed = json.loads(raw)
    require(type(claimed) is dict, 'evidence must be an object')
    require(claimed.get('frame_interval') == [start, end] and claimed.get('step') == step,
            'evidence differs from operator-selected interval')
    require(claimed.get('source_sha256') == sha(source), 'source hash mismatch')
    with tempfile.TemporaryDirectory(prefix='af-trusted-replay-') as tmp:
        actual = observe(str(source), start, end, step, input_root=source.parent, work_root=Path(tmp))
        for key in KEYS:
            require(key in claimed and canonical(claimed[key]) == canonical(actual[key]),
                    'observation mismatch: ' + key)
        samples = claimed.get('samples')
        require(type(samples) is list and len(samples) == len(actual['samples']), 'sample count mismatch')
        for got, want in zip(samples, actual['samples']):
            require(type(got) is dict, 'invalid sample')
            for key in SAMPLE_KEYS:
                require(key in got and canonical(got[key]) == canonical(want[key]),
                        'sample mismatch: ' + str(want['frame']) + ' ' + key)
        return dict(schema='agentfactory.media-replay/v1', status='observation_reproduced',
                    source_sha256=actual['source_sha256'], evidence_sha256=hashlib.sha256(raw).hexdigest(),
                    tool_sha256=actual['tool_sha256'], verifier_sha256=sha(Path(__file__)),
                    frame_interval=[start, end], step=step, samples_verified=len(samples),
                    decoded_rgb_hashes=[s['decoded_rgb_sha256'] for s in actual['samples']],
                    promotion_allowed=False,
                    limitations=['Same observation implementation and decoding environment; not independent measurement algorithm.',
                                 'Reproduces preview pixel and encoded preview hashes; does not read reported file paths or certify agent output files.',
                                 'No semantic, motion-mechanism, audio or artistic quality acceptance.'])


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--source', type=Path, required=True)
    p.add_argument('--evidence', type=Path, required=True)
    p.add_argument('--start', type=int, required=True)
    p.add_argument('--end', type=int, required=True)
    p.add_argument('--step', type=int, required=True)
    p.add_argument('--output', type=Path, required=True)
    a = p.parse_args()
    result = verify(a.source, a.evidence, a.start, a.end, a.step)
    with a.output.open('x', encoding='utf-8') as f:
        json.dump(result, f, indent=2, allow_nan=False)
        f.write('\n')
    print(json.dumps(result, indent=2, allow_nan=False))


if __name__ == '__main__':
    main()
