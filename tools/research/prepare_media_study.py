"""Prepare an isolated, operator-owned FreeHand media study; never execute it."""
import argparse
import hashlib
import json
from pathlib import Path
import re
import shutil


def prepare(source, root, image, start, end, step, timeout=900, allow_network=False,
            backend='docker', native_executable=None, native_sha256=None, allow_native_host_execution=False):
    source, root = Path(source), Path(root)
    if not source.is_file() or source.is_symlink() or source.suffix.lower() not in ('.mp4', '.mov'):
        raise ValueError('regular MP4/MOV source required')
    if not 0 < source.stat().st_size <= 2 << 30:
        raise ValueError('unsupported media size')
    from research_backend import validate_backend
    mode = dict(backend=backend, allow_network=allow_network)
    if backend == 'docker':
        mode['image'] = image
    elif backend == 'native':
        mode.update(native_executable=native_executable, native_sha256=native_sha256,
                    allow_native_host_execution=allow_native_host_execution)
    elif backend == 'external':
        mode['media_verification'] = dict(source='reference'+source.suffix.lower(), start=start, end=end, step=step)
    if backend != 'docker' and image is not None:
        raise ValueError('image applies only to Docker')
    validate_backend(mode)
    if not (0 <= start < end <= 54000 and end-start <= 300 and 1 <= step <= 30 and len(range(start, end, step)) <= 120):
        raise ValueError('invalid frame interval')
    if not 10 <= timeout <= 3600:
        raise ValueError('invalid timeout')
    root = root.parent.resolve(strict=True) / root.name
    if ',' in str(root) or '\n' in str(root):
        raise ValueError('ambiguous mount path')
    root.mkdir(mode=0o700, exist_ok=False)
    try:
        for name in ('input', 'work', 'freehand-home'):
            (root / name).mkdir(mode=0o700)
        name = 'reference' + source.suffix.lower()
        target = root / 'input' / name
        with source.open('rb') as src, target.open('xb') as dst:
            shutil.copyfileobj(src, dst)
        target.chmod(0o400)
        with target.open('rb') as f:
            digest = hashlib.file_digest(f, 'sha256').hexdigest()
        input_path = '/input/'+name if backend == 'docker' else str(target)
        evidence_path = '/work/media-evidence.json' if backend == 'docker' else str(root/'work/media-evidence.json')
        task = f'''Research only the authorized reference {input_path} (SHA256 {digest}).
Use the original FreeHand agent loop and registered media MCP. REA is available for supported artifacts; do not claim it directly reverse-engineers MP4.
Call media.inspect_video for decoded frame indexes [{start}, {end}) with step {step}. Copy the exact evidence.json file returned by the tool to {evidence_path}; do not regenerate or edit it.
Inspect observations and available frames. Identify candidate transitions, text motion, layout and timing only where supported. Distinguish observations, hypotheses and unknowns. Do not infer audio or exact project layers from frame hashes.
Design independent reconstruction experiments with fitting and held-out observations, baseline comparison, and measurable error. Save candidate findings and experiment plans under /work. Do not claim verified skills, run host commands, or promote any skill. Do not send reference material to other services.
'''
        if backend == 'external':
            task = f'''Research the authorized reference {input_path} (SHA256 {digest}). The trusted host prepares observations for frames [{start}, {end}) step {step}. Review the evidence and preview frames. Distinguish observations, candidate editing mechanisms, and unknowns; propose independent reconstruction and holdout experiments. Return declarative findings only. Do not modify the reference or evidence or claim skill promotion.\n'''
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
    p.add_argument('--backend', choices=('docker','native','external'), default='docker')
    p.add_argument('--image')
    p.add_argument('--native-executable')
    p.add_argument('--native-sha256')
    p.add_argument('--allow-native-host-execution', action='store_true')
    for key in ('start', 'end', 'step'):
        p.add_argument('--'+key, required=True, type=int)
    p.add_argument('--timeout', default=900, type=int)
    p.add_argument('--allow-network', action='store_true')
    print(prepare(**vars(p.parse_args())))


if __name__ == '__main__':
    main()
