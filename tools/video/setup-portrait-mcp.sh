#!/usr/bin/env bash
set -euo pipefail
if (( $# == 0 )); then
  exec bash "$(dirname "$0")/setup-portrait.sh" --install-mcp
fi
exec bash "$(dirname "$0")/run-portrait-mcp.sh" "$@"
