#!/usr/bin/env bash
# Check the same fixed-rule order before creating the run or invoking ASR.
set -euo pipefail
if (( $# < 2 )); then
  echo "usage: start-local-pull.sh /absolute/agentfactory VIDEO_PRODUCE_FLAGS..." >&2
  exit 2
fi
bin="$1"
shift
if [[ "$bin" != /* || ! -x "$bin" ]]; then
  echo "provide an absolute executable AgentFactory binary" >&2
  exit 2
fi
export HF_HUB_OFFLINE=1 TRANSFORMERS_OFFLINE=1 HYPERFRAMES_NO_TELEMETRY=1
shared=(-agent-pull -execute -cuts autonomous "$@")
if [[ "${AF_CHECK_ONLY:-0}" == 1 ]]; then
  exec "$bin" video-produce "${shared[@]}" -check-ready
fi
"$bin" video-produce "${shared[@]}" -check-ready
exec "$bin" video-produce "${shared[@]}"
