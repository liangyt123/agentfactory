# HyperFrames local provider (experimental)

AgentFactory uses HyperFrames as an external rendering/measurement provider,
not as a replacement scheduler or source of trusted instructions. The
first adapter targets the upstream tag v0.10.30:
https://github.com/heygen-com/hyperframes/tree/v0.10.30

The contracts were reviewed in docs/packages/cli.mdx, docs/reference/html-schema.mdx,
docs/concepts/compositions.mdx and skills/hyperframes/references/format.md at that tag.
We implement only documented local commands and declarative clip timing. No
upstream code was copied. Do not execute upstream Skill telemetry, cloud
upload, sign-in, memory, download or Pro reverse/style sampling workflows.

## Setup (optional, not a Go dependency)

Install Node >=22.19 and FFmpeg/FFprobe, then explicitly install the pinned
release in a separate local directory (requires network once):

```sh
npm install --prefix "$HOME/hf-provider" hyperframes@0.10.30
HF_NODE="$(command -v node)"
HF_ENTRY="$HOME/hf-provider/node_modules/hyperframes/bin/hyperframes.mjs"
```

Resolve the actual package bin entry in node_modules/hyperframes/package.json
if the package layout differs; use absolute trusted paths. In WSL use the
WSL Node installation, not a Windows .cmd shim. On Windows use node.exe and
the installed CLI .mjs entry. Install the supported Chrome build explicitly
using the pinned CLI's browser ensure command if needed. Do not use npx
latest in AgentFactory. The adapter checks the version on each job. It
sets telemetry opt-outs and filters environment credentials/proxies, but
the installed native CLI and local operating system are trusted. This is
**not** OS network/process sandboxing. For private footage use a restricted
network and trusted local package installation; no cloud command is called.

## Initial profile

One source-bound continuous presenter video with its original audio and
frame-timed ASR captions. Choose full or panel layout; optionally provide a
short title. The initial 720x1280 30fps profile is limited to 1..120 seconds,
normalized source streams and bounded captions. Reject invalid input rather
than silently truncate. It is not a reconstruction of the rabbit style.
The plan stores structured data, not arbitrary HTML or model-authored code.
The compiler emits only fixed CSS, escaped text, stable clip IDs and the
local staged presenter.mp4 asset. It uses data-no-timeline for the
timeline-free composition (no GSAP or CDN dependencies).

Run ASR on the **actual** roughcut.mp4, not the uncut original, then:

```sh
go run . hyperframes-compile -source roughcut.mp4 -asr data/roughcut-asr/transcript.json -layout panel -title "财经解说" > data/hf-plan.json
go run . hyperframes-inspect -from data/hf-plan.json > data/preview.html
go run . hyperframes-render -from data/hf-plan.json -source roughcut.mp4 -output data/hf-project -hf-executable "$HF_NODE" -hf-entry "$HF_ENTRY" -execute
```

The inspect HTML is an inspection artifact; the actual project has a staged
assets/presenter.mp4 and is created by the render command. The render runs
lint --json, check --json (must have ok=true and browserSkipped=false), then
render with one worker, low-memory mode, draft quality and no-best-effort.
It actually decodes the finished MP4 and checks frame count, resolution,
audio/video durations and hashes before publishing a scoped receipt. Failed
projects remain on disk for diagnosis, without a successful receipt. Warnings
are recorded, not treated as quality certification. Font availability,
caption legibility, local lip sync and semantic fidelity still require
independent acceptance.

## Measure (learning evidence, not certification)

```sh
go run . hyperframes-measure -source reference.mp4 -kind cuts -hf-executable "$HF_NODE" -hf-entry "$HF_ENTRY" -execute
```

Supported initial measurements: probe, cuts, look. Each report contains
the provider JSON, exact source hash, measurement kind and pinned version.
These are provider observations, not independently verified Knowledge.
No automatic incorporation into Resource2Skill yet. In particular, face,
sync, curve, events and frame diff require more provider contract/quality
tests before admission.

## Shared production registry

The composition host exposes hyperframes_plan (media + output speech +
title + layout -> editing_plan), hyperframes_render (editing_plan -> render)
and hyperframes_measure (authorized source + kind -> measurement) when
operator resources are configured. They are non-replayable external
operations. Use existing typed links from roughcut_render.media and
roughcut_reasr.transcript, and keep roughcut_verify as an independent
required node when assembling a production recipe. No approval is inferred
from a layout or caption plan. Supply identical -allow-effects -output-root
-hf-executable -hf-entry flags to composition planning and execution, plus
-media-source/-asr-model for upstream roughcut production. Operator path
configuration is bound by the pinned composition resource digest. The
final render descriptor identifies the project relative to output root.

This initial integration does not automatically register a learned Recipe,
produce arbitrary motion graphics, perform style reconstruction, or certify
effectful composite skills. The optional real provider smoke test must run
against an explicitly installed local HyperFrames version. Normal unit
tests do not install Node packages or launch Chrome.

Run the optional real provider acceptance test after installing the dependencies:

```sh
AF_HYPERFRAMES_TEST_EXE="$HF_NODE" AF_HYPERFRAMES_TEST_ENTRY="$HF_ENTRY" go test -v ./videoingest -run '^TestHyperFramesRealProvider$' -timeout 12m
```

It generates a synthetic test video and tone, runs actual lint/check/render
and probes the product; its synthetic transcript is a fixture, not an ASR
accuracy measurement. No real provider pass is implied by a skipped test.
