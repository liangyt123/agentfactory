#!/usr/bin/env bash
# Used only by the source artifact job. No third-party build runs in this step.
set -euo pipefail
base="$(cd "$(dirname "$0")" && pwd)"
pin="$(python3 -E -s "$base/skillopt_runtime.py" pin)"
repo="${1:?usage: pack-skillopt.sh CHECKOUT NEW_DIRECTORY}"
dest="${2:?missing destination}"
test "$(git -C "$repo" rev-parse HEAD)" = "$pin"
mkdir "$dest"
printf '%s\n' "$pin" >"$dest/commit"
{
  git -C "$repo" rev-parse HEAD HEAD^{tree}
  # Git 2.25 has no ls-tree --format. Default records put the OID before
  # the tab-delimited, quoted path (including names containing newlines).
  git -C "$repo" ls-tree -rt HEAD | awk '{print $3}'
} | sort -u | git -C "$repo" pack-objects --stdout >"$dest/skillopt.pack"
sha256sum "$dest/skillopt.pack" | cut -d ' ' -f1 >"$dest/skillopt.sha256"
