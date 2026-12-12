#!/usr/bin/env python3
"""Independent, source-bound ASR hypotheses for suspicious original word spans."""
import argparse
import json
import os
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
import tempfile
import wave
from faster_whisper_asr import sha256, probe, run, normalize_segments


def recognize_windows(source, model_dir, base, windows, language):
    from faster_whisper import WhisperModel
    import numpy as np
    source_hash = sha256(source)
    model_hash = sha256(model_dir / 'model.bin')
    duration = probe(source, 'ffprobe')
    if (base['source_sha256'] != source_hash or base['duration_ms'] != duration
            or base['model'] != 'sha256:' + model_hash or base['language'] != language):
        raise ValueError('ASR review input identity mismatch')
    if not 1 <= len(windows) <= 64:
        raise ValueError('window budget exceeded')
    workers = int(os.environ.get("AF_ASR_WINDOW_WORKERS", "1"))
    if not 1 <= workers <= 2:
        raise ValueError("ASR window workers must be 1 or 2")
    workers = min(workers, len(windows))
    with tempfile.TemporaryDirectory(prefix='af-asr-window-') as tmp:
        audio = Path(tmp) / 'audio.wav'
        run(['ffmpeg', '-v', 'error', '-nostdin', '-protocol_whitelist', 'file,pipe',
             '-copyts', '-start_at_zero', '-i', str(source), '-map', '0:a:0', '-vn',
             '-af', 'aresample=16000:async=1:first_pts=0', '-ac', '1', '-c:a', 'pcm_s16le', str(audio)])
        model = WhisperModel(str(model_dir), device='cpu', compute_type='int8', local_files_only=True,
                             cpu_threads=2, num_workers=workers)
        # Read bounded windows once from a single normalized PCM timeline.
        # Independent jobs share the loaded model, not a mutable WAV cursor.
        def recognize(w):
            a, b = w['start_ms'], w['end_ms']
            if not 0 <= a < b <= duration or b - a > 30000:
                raise ValueError('invalid review window')
            with wave.open(str(audio), 'rb') as wav:
                if wav.getframerate() != 16000 or wav.getnchannels() != 1 or wav.getsampwidth() != 2:
                    raise ValueError('invalid normalized PCM')
                wav.setpos(min(a * 16, wav.getnframes()))
                pcm = wav.readframes((b - a) * 16)
            samples = np.frombuffer(pcm, dtype='<i2').astype(np.float32) / 32768
            segs, _ = model.transcribe(samples, language=language, word_timestamps=True,
                                       vad_filter=False, condition_on_previous_text=False, beam_size=5)
            try:
                alternative = normalize_segments(segs, b - a)
            except ValueError:
                alternative = []
            for seg in alternative:
                for item in [seg, *seg['words']]:
                    for key in ('start', 'end'):
                        item[key] = round(item[key] + a / 1000, 3)
            print(f"ASR review window {w['first_segment']}..{w['end_segment']}: {len(alternative)} segments", flush=True)
            return dict(window=w, alternative=alternative)

        if workers == 1:
            results = [recognize(w) for w in windows]
        else:
            # map preserves input order, even if jobs complete out of order.
            with ThreadPoolExecutor(max_workers=workers) as executor:
                results = list(executor.map(recognize, windows))
    if sha256(source) != source_hash or sha256(model_dir / 'model.bin') != model_hash:
        raise ValueError('ASR review source or model changed')
    return results


def main():
    p = argparse.ArgumentParser(description=__doc__)
    for flag in ('source', 'model-dir', 'base', 'windows', 'output'):
        p.add_argument('--' + flag, required=True, type=Path)
    p.add_argument('--language', required=True)
    args = p.parse_args()
    base = json.loads(args.base.read_text(encoding='utf-8'))
    windows = json.loads(args.windows.read_text(encoding='utf-8'))
    results = recognize_windows(args.source, args.model_dir, base, windows, args.language)
    with args.output.open('x', encoding='utf-8') as f:
        json.dump(results, f, ensure_ascii=False, allow_nan=False)


if __name__ == '__main__':
    main()
