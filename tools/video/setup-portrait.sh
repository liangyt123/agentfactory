#!/usr/bin/env bash
set -euo pipefail
umask 077
base="$(cd "$(dirname "$0")" && pwd)"
if ! command -v python3 >/dev/null; then
  if command -v apt-get >/dev/null; then
    admin=()
    if (( EUID != 0 )); then admin=(sudo); fi
    "${admin[@]}" apt-get update >&2
    "${admin[@]}" apt-get install -y --no-remove python3 python3-venv python3-pip >&2
  else
    echo "Install Python 3.8+ to bootstrap the Linux installer" >&2
    exit 1
  fi
fi
exec python3 "$base/portrait_setup.py" "$@"
