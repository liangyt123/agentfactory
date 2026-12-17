#!/usr/bin/env python3
"""Explicitly authorized local HyperFrames render worker. No uploads or approvals.
Run on the owner's normal host, with its authorized browser and pinned CLI.
Only accept jobs from a trusted AgentFactory compiler; HTML is executable content.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile


def digest(path):
    with path.open('rb') as f:
        h = hashlib.sha256()
        for b in iter(lambda: f.read(1024 * 1024), b''):
            h.update(b)
        return h.hexdigest()


def inventory(project):
    files = {}
    for p in project.rglob('*'):
        if p.is_symlink():
            raise ValueError('symlink in project')
        if p.is_file():
            files[p.relative_to(project).as_posix()] = digest(p)
    return files


def _render(job, node, entry, browser):
    job = job.resolve(strict=True)
    req = job / 'render-request.json'
    raw = req.read_bytes()
    q = json.loads(raw)
    if (q.get('schema') != 'director-hf-render-request/v1' or q.get('version') != '0.10.30'
            or type(q.get('frames')) is not int or not 90 <= q['frames'] <= 150):
        raise ValueError('invalid request')
    project = job / 'project'
    if project.is_symlink() or inventory(project) != q['project_files']:
        raise ValueError('project bytes differ from request')
    if (job / 'render-response.json').exists():
        raise ValueError('completed response exists; use original receipt, not overwrite')
    # Work on a copy so the compiled project stays immutable.
    with tempfile.TemporaryDirectory(prefix='hf-render-', dir=job) as temp:
        work = Path(temp)
        shutil.copytree(project, work / 'project')
        home = work / 'home'; home.mkdir()
        env = {k: os.environ[k] for k in ('PATH', 'SystemRoot', 'SYSTEMROOT', 'WINDIR', 'TEMP', 'TMP', 'TMPDIR', 'LANG', 'LC_ALL', 'USERPROFILE', 'APPDATA', 'LOCALAPPDATA') if k in os.environ}
        env.update(HOME=str(home), HYPERFRAMES_NO_TELEMETRY='1', DO_NOT_TRACK='1',
                   HYPERFRAMES_BROWSER_PATH=str(browser), CHROME_PATH=str(browser),
                   PUPPETEER_EXECUTABLE_PATH=str(browser), CI='1')
        def cli(*args):
            return subprocess.run([str(node), str(entry), *args], cwd=work/'project', env=env,
                                  check=True, capture_output=True, timeout=300).stdout
        if cli('--version').decode().strip() != q['version']:
            raise ValueError('wrong HyperFrames version')
        lint_raw = cli('lint', '.', '--json'); lint = json.loads(lint_raw)
        if lint.get('errorCount') != 0 or lint.get('warningCount') != 0:
            raise ValueError('lint failed')
        check_raw = cli('check', '.', '--json'); check = json.loads(check_raw)
        if check.get('ok') is not True or check.get('browserSkipped') is not False:
            raise ValueError('actual browser check failed; no fallback')
        visual = work / 'external-visual.mp4'
        cli('render', '--output', str(visual), '--fps', '30', '--workers', '1',
            '--low-memory-mode', '--no-best-effort', '--quality', 'draft')
        streams = json.loads(subprocess.check_output(['ffprobe', '-v', 'error', '-count_frames',
            '-show_streams', '-of', 'json', str(visual)]))['streams']
        v = next(x for x in streams if x['codec_type'] == 'video')
        if (v['width'], v['height'], int(v['nb_read_frames'])) != (540, 960, q['frames']):
            raise ValueError('invalid visual render')
        if inventory(project) != q['project_files'] or req.read_bytes() != raw:
            raise ValueError('request changed during render')
        (work/'external-lint.json').write_bytes(lint_raw)
        (work/'external-check.json').write_bytes(check_raw)
        receipt = {'schema':'director-hf-render-response/v1', 'request_sha256':hashlib.sha256(raw).hexdigest(),
                   'version':q['version'], 'video_sha256':digest(visual),
                   'lint_sha256':digest(work/'external-lint.json'), 'check_sha256':digest(work/'external-check.json'),
                   'promotion_allowed':False}
        # Publish the response last; no partial job is marked complete.
        (work/'render-response.json').write_text(json.dumps(receipt,indent=2),encoding='utf-8')
        for f in ('external-visual.mp4','external-lint.json','external-check.json','render-response.json'):
            os.replace(work/f,job/f)


def stage_font(job, font):
    # Exported kits never redistribute fonts. The owner's installed font must
    # have exactly the expected digest; do not silently substitute a font.
    q = json.loads((job/'render-request.json').read_bytes())
    target = job/'project/assets/font.ttc'
    if target.exists(): return
    if font is None or digest(font) != q['project_files'].get('assets/font.ttc'):
        raise ValueError('missing original font; supply --font with the exact required SHA-256')
    if target.is_symlink() or target.parent.is_symlink():
        raise ValueError('invalid font path')
    shutil.copyfile(font,target)


def render(job, node, entry, browser, font=None):
    lock = job / '.worker-lock'
    fd = os.open(lock, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600)
    os.close(fd)
    try:
        stage_font(job,font)
        _render(job, node, entry, browser)
    except subprocess.CalledProcessError as e:
        (job/'worker-failure.txt').write_text(str(e) + '\nSTDOUT:\n' + (e.stdout or b'').decode(errors='replace')[-12000:] + '\nSTDERR:\n' + (e.stderr or b'').decode(errors='replace')[-4000:], encoding='utf-8')
        raise
    finally:
        lock.unlink()


if __name__ == '__main__':
    p=argparse.ArgumentParser(description=__doc__)
    group = p.add_mutually_exclusive_group(required=True)
    group.add_argument('--job',type=Path)
    group.add_argument('--round',type=Path)
    for k in ('node','entry','browser'):
        p.add_argument('--'+k, type=Path, required=True)
    p.add_argument('--font',type=Path,help='locally installed original font; exact digest required when absent from project')
    a=p.parse_args()
    jobs = [a.job] if a.job else sorted(p.parent for p in a.round.glob('*/render-request.json'))
    if not jobs: p.error('no render requests found')
    for job in jobs:
        if (job/'render-response.json').exists():
            print(f'{job.name}: response already present; controller will verify it'); continue
        render(job.resolve(strict=True), a.node.resolve(strict=True), a.entry.resolve(strict=True), a.browser.resolve(strict=True), a.font.resolve(strict=True) if a.font else None)
        print(f'{job.name}: rendered; review still required')
