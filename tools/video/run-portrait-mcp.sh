#!/usr/bin/env bash
set -euo pipefail
umask 077
base="$(cd "$(dirname "$0")" && pwd)"
exec python3 "$base/portrait_setup.py" --mcp "$@"
