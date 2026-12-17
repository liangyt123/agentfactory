#!/usr/bin/env bash
# Source this file to select and validate the FFmpeg toolchain for this shell.
# AF_FFMPEG_BIN may be either the ffmpeg executable or its containing directory.
set -euo pipefail

_af_ffmpeg_candidate="${AF_FFMPEG_BIN:-}"
if [[ -n "$_af_ffmpeg_candidate" && -d "$_af_ffmpeg_candidate" ]]; then
  _af_ffmpeg_candidate="$_af_ffmpeg_candidate/ffmpeg"
fi

if [[ -z "$_af_ffmpeg_candidate" ]]; then
  _af_ffmpeg_candidate="$(command -v ffmpeg || true)"
fi
if [[ -z "$_af_ffmpeg_candidate" || ! -x "$_af_ffmpeg_candidate" ]]; then
  echo "FFmpeg executable not found. Set AF_FFMPEG_BIN to its executable or bin directory." >&2
  return 1 2>/dev/null || exit 1
fi

_af_ffmpeg_candidate="$(realpath "$_af_ffmpeg_candidate")"
_af_ffmpeg_dir="$(dirname "$_af_ffmpeg_candidate")"
_af_ffprobe_candidate="$_af_ffmpeg_dir/ffprobe"
if [[ ! -x "$_af_ffprobe_candidate" ]]; then
  _af_ffprobe_candidate="$(command -v ffprobe || true)"
fi
if [[ -z "$_af_ffprobe_candidate" || ! -x "$_af_ffprobe_candidate" ]]; then
  echo "Matching ffprobe executable not found beside FFmpeg or on PATH." >&2
  return 1 2>/dev/null || exit 1
fi

_af_ffmpeg_encoders="$("$_af_ffmpeg_candidate" -hide_banner -encoders 2>&1)"
if ! grep -Eq '(^|[[:space:]])libx264([[:space:]]|$)' <<<"$_af_ffmpeg_encoders"; then
  echo "Selected FFmpeg does not provide libx264: $_af_ffmpeg_candidate" >&2
  return 1 2>/dev/null || exit 1
fi

export AF_FFMPEG_BIN="$_af_ffmpeg_candidate"
export AF_FFPROBE_BIN="$(realpath "$_af_ffprobe_candidate")"
export PATH="$_af_ffmpeg_dir:$PATH"
printf 'FFmpeg: %s\nFFprobe: %s\nlibx264: available\n' "$AF_FFMPEG_BIN" "$AF_FFPROBE_BIN"
unset _af_ffmpeg_candidate _af_ffmpeg_dir _af_ffprobe_candidate _af_ffmpeg_encoders
