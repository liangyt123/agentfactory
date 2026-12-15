#!/usr/bin/env bash
set -euo pipefail
mode=${1:-all}
if [[ "$mode" != all && "$mode" != --format-only ]]; then
  echo 'usage: tools/dev/preflight.sh [--format-only]' >&2
  exit 2
fi
cd "$(git rev-parse --show-toplevel)"
if [[ -n "${AF_FFMPEG_BIN:-}" ]]; then
  # Ensure every package test and child process sees the selected encoder.
  # shellcheck disable=SC1091
  source tools/video/activate-ffmpeg.sh
fi
if [[ "$mode" == --format-only ]]; then
  formatter=$(command -v gofmt)
else
  formatter="$(go env GOROOT)/bin/gofmt"
fi
[[ -x "$formatter" ]]
mapfile -d '' -t sources < <(git ls-files -z --cached --others --exclude-standard -- '*.go' ':(exclude)vendor/**')
for source in "${sources[@]}"; do
  if [[ -f "$source" ]]; then
    "$formatter" -w "$source"
    if [[ -n $("$formatter" -l "$source") ]]; then
      echo "formatting verification failed: $source" >&2
      exit 1
    fi
  fi
done
printf 'Local formatting passed (%s Go paths).\n' "${#sources[@]}"
if [[ "$mode" == --format-only ]]; then
  exit 0
fi
export GOWORK=off CGO_ENABLED=0
go test ./...
go build ./...
