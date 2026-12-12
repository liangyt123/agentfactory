"""Prepare an isolated, operator-owned external media study; never execute it."""
import argparse
import hashlib
import json
from pathlib import Path
import shutil


def prepare(source, root, start, end, step, timeout=900):
    source, root = Path(source), Path(root)
    if not source.is_file() or source.is_symlink() or source.suffix.lower() not in ('.mp4', '.mov'):
        raise ValueError('regular MP4/MOV source required')
    if not 0 < source.stat().st_size <= 2 << 30:
        raise ValueError('unsupported media size')
    mode = dict(backend='external', allow_network=False)
    if not (0 <= start < end <= 54000 and end-start <= 300 and 1 <= step <= 30 and len(range(start, end, step)) <= 120):
        raise ValueError('invalid frame interval')
    if not 10 <= timeout <= 3600:
        raise ValueError('invalid timeout')
    root = root.parent.resolve(strict=True) / root.name
    if ',' in str(root) or '\n' in str(root):
        raise ValueError('ambiguous mount path')
    root.mkdir(mode=0o700, exist_ok=False)
    try:
        for name in ('input', 'work', 'study-home'):
            (root / name).mkdir(mode=0o700)
        name = 'reference' + source.suffix.lower()
        target = root / 'input' / name
        with source.open('rb') as src, target.open('xb') as dst:
            shutil.copyfileobj(src, dst)
        target.chmod(0o400)
        with target.open('rb') as f:
            digest = hashlib.file_digest(f, 'sha256').hexdigest()
        task = f'''Research the authorized reference {target} (SHA256 {digest}). Trusted local tools prepare observations for frames [{start}, {end}) step {step}. Review evidence and preview frames. Distinguish observations, candidate editing mechanisms and unknowns. Propose independent reconstruction and holdout experiments. Return declarative findings only. Do not modify source/evidence or claim skill promotion.
'''
        (root / 'task.txt').write_text(task, encoding='utf-8')
        request = dict(input=str(root/'input'), work=str(root/'work'), home=str(root/'freehand-home'), task=str(root/'task.txt'), output=str(root/'run1'), timeout_seconds=timeout, media_verification=dict(source=name,start=start,end=end,step=step))
        request.update(mode)
        (root / 'request.json').write_text(json.dumps(request, indent=2)+'\n', encoding='utf-8')
        return root / 'request.json'
    except BaseException:
        shutil.rmtree(root)
        raise


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--source', required=True, type=Path)
    p.add_argument('--root', required=True, type=Path)
    for key in ('start', 'end', 'step'):
        p.add_argument('--'+key, required=True, type=int)
    p.add_argument('--timeout', default=900, type=int)
    print(prepare(**vars(p.parse_args())))


if __name__ == '__main__':
    main()
