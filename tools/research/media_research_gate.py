"""Trusted evidence capture and replay for the optional FreeHand media gate.

The agent may write media-evidence.json in its work mount; it cannot choose
which original source or interval is accepted. A passing gate is observation
reproduction only, never mechanism validation or skill promotion.
"""
import hashlib
import json
import os
from pathlib import Path
import re
import stat

NAME = 'media-evidence.json'
LIMIT = 1 << 20


def require(ok, message):
    if not ok:
        raise ValueError(message)


def sha(path):
    with Path(path).open('rb') as f:
        return hashlib.file_digest(f, 'sha256').hexdigest()


def validate_spec(spec, root):
    require(type(spec) is dict and set(spec) == {'source', 'start', 'end', 'step'}, 'invalid media gate spec')
    name = spec['source']
    require(type(name) is str and re.fullmatch(r'[A-Za-z0-9_.-]{1,180}', name) and
            Path(name).suffix.lower() in ('.mp4', '.mov'), 'source must be a direct MP4/MOV input filename')
    p = root / name
    require(p.is_file() and p == p.resolve(strict=True), 'invalid media source')
    a, b, s = (spec[k] for k in ('start', 'end', 'step'))
    require(all(type(x) is int for x in (a, b, s)) and 0 <= a < b <= 54000 and
            b-a <= 300 and 1 <= s <= 30 and len(range(a, b, s)) <= 120, 'invalid media gate interval')
    return p


def read_regular(parent, name):
    # No agent-selected path or symlink is followed. Nonblocking open rejects
    # FIFOs without waiting. The enclosing provider owns the work lock.
    d = os.open(parent, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
    try:
        fd = os.open(name, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=d)
        with os.fdopen(fd, 'rb') as f:
            before = os.fstat(f.fileno())
            require(stat.S_ISREG(before.st_mode) and before.st_nlink == 1 and 0 < before.st_size <= LIMIT,
                    'invalid evidence file')
            raw = f.read(LIMIT+1)
            after = os.fstat(f.fileno())
            require(len(raw) == before.st_size == after.st_size and before.st_mtime_ns == after.st_mtime_ns,
                    'evidence changed during capture')
            return raw
    finally:
        os.close(d)


def prepare(spec, inp, work):
    source = validate_spec(spec, inp)
    require(not os.path.lexists(work / NAME), 'remove or archive stale media evidence before starting a new turn')
    return dict(spec=spec, source_sha256=sha(source))


def capture(prepared, inp, work, out):
    source = validate_spec(prepared['spec'], inp)
    require(sha(source) == prepared['source_sha256'], 'source changed during research')
    raw = read_regular(work, NAME)
    value = json.loads(raw)
    spec = prepared['spec']
    require(type(value) is dict and value.get('schema') == 'agentfactory.media-observation/v1' and
            value.get('source_sha256') == prepared['source_sha256'] and
            value.get('frame_interval') == [spec['start'], spec['end']] and value.get('step') == spec['step'] and
            value.get('promotion_allowed') is False, 'evidence does not match operator gate')
    with (out / NAME).open('xb') as f:
        f.write(raw)
    return dict(**prepared, evidence_sha256=hashlib.sha256(raw).hexdigest())


def replay(receipt, spec, inp, out):
    from verify_media_observation import verify
    require(receipt.get('schema') in ('agentfactory.freehand-run/v1', 'agentfactory.research-run/v1') and receipt.get('status') == 'completed_candidate' and
            receipt.get('cleanup_confirmed') is True and receipt.get('promotion_allowed') is False,
            'research did not produce an eligible candidate')
    captured = receipt.get('media_verification')
    require(type(captured) is dict and captured.get('spec') == spec, 'missing or mismatched captured evidence')
    source = validate_spec(spec, inp)
    require(sha(source) == captured['source_sha256'], 'source changed before replay')
    evidence = out / NAME
    require(hashlib.sha256(read_regular(out, NAME)).hexdigest() == captured['evidence_sha256'], 'captured evidence changed')
    result = verify(source, evidence, spec['start'], spec['end'], spec['step'])
    require(result['source_sha256'] == captured['source_sha256'] and result['evidence_sha256'] == captured['evidence_sha256'],
            'source or evidence changed during replay')
    result['research_receipt_sha256'] = sha(out / 'receipt.json')
    result['session_id'] = receipt['session_id']
    with (out / 'media-replay.json').open('x', encoding='utf-8') as f:
        json.dump(result, f, indent=2, allow_nan=False)
        f.write('\n')
    return result
