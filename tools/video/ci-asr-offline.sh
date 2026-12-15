#!/usr/bin/env bash
# Public dependencies only. The model is multilingual, never tiny.en.
set -euo pipefail
: "${RUNNER_TEMP:?CI runner only}"
root="$RUNNER_TEMP/af-asr-offline"
mkdir -p "$root/wheels" "$root/archives"
python -m venv "$root/venv"
py="$root/venv/bin/python"
"$py" -m pip download --only-binary=:all: --dest "$root/wheels" -r tools/video/requirements-runtime.txt
"$py" -m pip install --no-index --find-links "$root/wheels" -r tools/video/requirements-runtime.txt
"$py" - "$root/model" "$root/archives/model-revision.txt" <<'PY'
import sys
from pathlib import Path
from huggingface_hub import HfApi, snapshot_download
repo = "Systran/faster-whisper-small"
revision = HfApi().model_info(repo).sha
assert len(revision) == 40
snapshot_download(repo_id=repo, revision=revision, local_dir=sys.argv[1])
Path(sys.argv[2]).write_text(repo + " " + revision + "\n")
PY
espeak-ng -v cmn -s 130 -w "$root/speech.wav" '这是一个中文语音识别测试。今天讨论产业真相。'
HF_HUB_OFFLINE=1 TRANSFORMERS_OFFLINE=1 "$py" - "$root/model" "$root/speech.wav" "$root/archives/asr-smoke.json" <<'PY'
import json, sys
from faster_whisper import WhisperModel
m = WhisperModel(sys.argv[1], device="cpu", compute_type="int8", local_files_only=True)
assert m.model.is_multilingual
segments, info = m.transcribe(sys.argv[2], language="zh", word_timestamps=True, beam_size=3)
rows = [{"start": s.start, "end": s.end, "text": s.text,
         "words": [{"start": w.start, "end": w.end, "word": w.word} for w in (s.words or [])]} for s in segments]
assert rows and any(r["words"] for r in rows), rows
with open(sys.argv[3], "w") as f:
    json.dump({"language": info.language, "segments": rows, "scope":"actual Chinese ASR smoke, not accuracy benchmark"}, f, ensure_ascii=False)
PY
tar -czf "$root/archives/wheels.tar.gz" -C "$root" wheels
tar --exclude='model/.cache' -czf "$root/model.tar.gz" -C "$root" model
# Bound each artifact transfer size. The list in SHA256SUMS is authoritative.
split -b 96M -d -a 2 "$root/model.tar.gz" "$root/archives/asr.part-"
{
  python --version
  uname -m
  ldd --version | sed -n '1p'
  cat "$root/archives/model-revision.txt"
  sha256sum "$root/model/model.bin"
  "$py" -m pip freeze
} > "$root/archives/environment.txt"
(cd "$root/archives" && sha256sum wheels.tar.gz asr.part-* model-revision.txt environment.txt asr-smoke.json > SHA256SUMS)
