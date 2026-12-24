#!/usr/bin/env bash
set -euo pipefail
umask 077
cd "${AF_COMMERCE_ROOT:-$(dirname "$0")}"
: "${AF_TRIAL_CONFIG:?provide trusted host configuration}"
gate="${AF_VIDEO_TOOLS:-$PWD/gate}/trial_review.py"
test -f "$gate"
stage=$(mktemp -d)
trap 'rm -rf -- "$stage"' EXIT
tools=$(dirname "$gate")
python "$tools/template_direction.py" prepare "$AF_TRIAL_CONFIG" "$stage"
export PLAN="$stage/plan.json" CLIPS="$stage"
if [[ -n "${PROOF:-}" ]]; then
    node "$tools/commerce.cjs"
    exit 0
fi
node "$tools/commerce.cjs" | ffmpeg -v error -y -f image2pipe -framerate 30 -vcodec mjpeg -threads 2 -i - -f f32le -ar 48000 -ac 1 -i "${1:-/tmp/mix.raw}" -vf scale=1280:720:flags=lanczos,format=yuv420p -c:v libx264 -preset veryfast -threads 3 -crf 17 -c:a aac -b:a 192k -movflags +faststart "$stage/base.mp4"
ffmpeg -v error -y -threads 3 -i "$stage/base.mp4" -f f32le -ar 48000 -ac 1 -i "${1:-/tmp/mix.raw}" -map 0:v -map 1:a -vf 'trim=end_frame=1871,tpad=stop_mode=clone:stop=21,fade=out:st=62.65:d=0.41' -af 'afade=t=out:st=62.40:d=0.065,apad=pad_len=28800,loudnorm=I=-17:TP=-1.5:LRA=9' -ar 48000 -c:v libx264 -crf 16 -preset veryfast -threads 3 -c:a aac -b:a 192k -movflags +faststart "$stage/candidate.mp4"
python "$tools/template_direction.py" bind "$AF_TRIAL_CONFIG" "$stage"
python "$gate" "$stage/candidate.mp4" "$AF_TRIAL_CONFIG"
