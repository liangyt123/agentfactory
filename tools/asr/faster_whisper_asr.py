#!/usr/bin/env python3
"""Offline, source-bound faster-whisper adapter. No implicit model downloads."""
import argparse
import hashlib
import json
import math
from pathlib import Path
import subprocess
import tempfile
import wave


def sha256(path):
    h = hashlib.sha256()
    with path.open("rb") as stream:
        for block in iter(lambda: stream.read(1 << 20), b""):
            h.update(block)
    return h.hexdigest()


def run(argv):
    return subprocess.run(argv, check=True, capture_output=True, timeout=1800).stdout


def probe(source, ffprobe):
    raw = run([ffprobe, "-v", "error", "-protocol_whitelist", "file,pipe",
               "-show_entries", "format=duration:stream=codec_type", "-of", "json", str(source)])
    info = json.loads(raw)
    duration = math.ceil(float(info["format"]["duration"]) * 1000)
    if not 0 < duration <= 24 * 3600 * 1000 or not any(
        stream.get("codec_type") == "audio" for stream in info["streams"]
    ):
        raise ValueError("source must contain a bounded audio stream")
    return duration


def stamp(ms):
    hours, ms = divmod(ms, 3600000)
    minutes, ms = divmod(ms, 60000)
    seconds, ms = divmod(ms, 1000)
    return f"{hours:02d}:{minutes:02d}:{seconds:02d},{ms:03d}"


def normalize_segments(segments, duration_ms):
    """Keep model timestamps; reject malformed or overlapping results."""
    result = []
    last_end = 0
    for segment in segments:
        text = " ".join(segment.text.split())
        if not text:
            continue
        a = round(segment.start * 1000)
        b = round(segment.end * 1000)
        if not last_end <= a < b <= duration_ms:
            raise ValueError("ASR returned invalid or overlapping segment timestamps")
        words = []
        last_a, last_b = a, a
        pending = []
        word_timing_fallback = False
        for word in segment.words or []:
            wa, wb = round(word.start * 1000), round(word.end * 1000)
            probability = float(word.probability)
            if not (a - 50 <= wa <= wb <= b + 50 and wa >= last_a - 50
                    and wb >= last_b - 50 and 0 <= probability <= 1
                    and word.word.strip()):
                raise ValueError("ASR returned invalid word timing or probability")
            if wa < last_a or wb < last_b:
                raise ValueError("ASR returned nonmonotonic word timing")
            last_a, last_b = wa, wb
            if wa == wb:
                # Preserve the text and existing measured boundaries. A zero
                # duration token can only join a positive interval touching it.
                if not pending and words and round(words[-1]["end"] * 1000) == wa:
                    words[-1]["text"] += word.word
                    words[-1]["probability"] = min(words[-1]["probability"], probability)
                else:
                    if pending and pending[-1][0] != wa:
                        word_timing_fallback = True
                        pending.clear()
                    pending.append((wa, word.word, probability))
                continue
            if pending and pending[-1][0] != wa:
                # Keep measured segment text/timing; never invent a word
                # interval for a token the model did not anchor.
                word_timing_fallback = True
                pending.clear()
            combined = "".join(item[1] for item in pending) + word.word
            probability = min([probability] + [item[2] for item in pending])
            pending.clear()
            words.append({"start": wa / 1000, "end": wb / 1000,
                          "text": combined, "probability": probability})
        if pending:
            word_timing_fallback = True
        if word_timing_fallback:
            words = []
            print("ASR word timing unavailable for one segment; retained measured segment text and timing")
        result.append({"start": a / 1000, "end": b / 1000, "text": text, "words": words,
                       "word_timing_fallback": word_timing_fallback})
        last_end = b
    return result


def to_srt(segments):
    return "\n\n".join(
        f"{i}\n{stamp(round(s['start'] * 1000))} --> {stamp(round(s['end'] * 1000))}\n{s['text']}"
        for i, s in enumerate(segments, 1)
    ) + "\n"


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--source", required=True, type=Path)
    parser.add_argument("--model-dir", required=True, type=Path)
    parser.add_argument("--output", required=True, type=Path, help="new private output directory")
    parser.add_argument("--language", default="zh")
    parser.add_argument("--device", choices=["cpu", "cuda"], default="cpu")
    parser.add_argument("--compute-type", default="int8")
    parser.add_argument("--ffmpeg", default="ffmpeg")
    parser.add_argument("--ffprobe", default="ffprobe")
    args = parser.parse_args()
    source = args.source.resolve(strict=True)
    model_dir = args.model_dir.resolve(strict=True)
    if not source.is_file() or not 0 < source.stat().st_size <= 512 << 20:
        parser.error("source must be a regular file within 512 MiB")
    if not (model_dir / "model.bin").is_file():
        parser.error("provide an already downloaded faster-whisper CTranslate2 model directory")
    if args.output.exists():
        parser.error("output directory already exists")
    from faster_whisper import WhisperModel
    from importlib.metadata import version

    source_hash = sha256(source)
    duration = probe(source, args.ffprobe)
    model_hash = sha256(model_dir / "model.bin")
    with tempfile.TemporaryDirectory(prefix="agentfactory-asr-") as tmp:
        audio = Path(tmp) / "audio.wav"
        # Same normalized container origin as the scene detector. Preserve
        # stream offsets/gaps using timestamp-aware resampling.
        run([args.ffmpeg, "-hide_banner", "-loglevel", "error", "-nostdin",
             "-protocol_whitelist", "file,pipe", "-copyts", "-start_at_zero",
             "-i", str(source), "-map", "0:a:0", "-vn",
             "-af", "aresample=16000:async=1:first_pts=0", "-ac", "1",
             "-c:a", "pcm_s16le", str(audio)])
        with wave.open(str(audio), "rb") as wav:
            audio_duration = wav.getnframes() / wav.getframerate()
            if not 0 < audio_duration <= duration / 1000 + 0.1:
                raise ValueError("normalized audio duration is inconsistent with media duration")
        model = WhisperModel(str(model_dir), device=args.device,
                             compute_type=args.compute_type, local_files_only=True)
        segments, info = model.transcribe(str(audio), language=args.language or None,
                                         word_timestamps=True, vad_filter=True)
        result = normalize_segments(segments, duration)
    if sha256(source) != source_hash or sha256(model_dir / "model.bin") != model_hash:
        raise ValueError("source or model changed during ASR")
    if not result:
        raise ValueError("no speech recognized; do not fabricate subtitle cues")
    output = {
        "schema_version": "agentfactory.asr/v1",
        "source_sha256": source_hash,
        "provider": "faster-whisper/" + version("faster-whisper"),
        "model": "sha256:" + model_hash,
        "language": info.language,
        "duration_ms": duration,
        "segments": result,
    }
    args.output.mkdir(mode=0o700, parents=True, exist_ok=False)
    (args.output / "transcript.json").write_text(
        json.dumps(output, ensure_ascii=False, allow_nan=False, indent=2), encoding="utf-8")
    (args.output / "transcript.srt").write_text(to_srt(result), encoding="utf-8")
    print(f"ASR complete: {len(result)} segments; timestamps are model estimates")


if __name__ == "__main__":
    main()
