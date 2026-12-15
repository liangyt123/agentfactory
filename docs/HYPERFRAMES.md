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
frame-timed ASR captions. Choose full, panel or explain layout; optionally provide a
short title. The 720x1280 30fps profile accepts up to 30 minutes (long renders are experimental),
normalized source streams and bounded captions. Reject invalid input rather
than silently truncate. It is not a reconstruction of the rabbit style.
The plan stores structured data, not arbitrary HTML or model-authored code.
The explain layout adds a circular presenter and timed verbatim transcript cards; it never invents data. The compiler emits only fixed CSS, escaped text, stable clip IDs and the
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

## Local raw-video production

Use the host-authored StepHarbor graph to generate a presentation from a
single original video. The Windows setup below installs the Python ASR
runtime, multilingual model and HyperFrames package. Go 1.25, FFmpeg/FFprobe,
Node 22.19.0 and an NVIDIA driver remain machine prerequisites. If Node 22 is
installed outside `PATH`, pass its `node.exe` using `-NodePath`. No local LLM
or vector server is required.

Windows PowerShell, from repository root (Windows Go, FFmpeg/FFprobe, Node
22, NVIDIA driver/`nvidia-smi` must already be installed):

If more than one FFmpeg is installed, select the full build explicitly. The
setup and production scripts put its directory first on `PATH`, export
`AF_FFMPEG_BIN`/`AF_FFPROBE_BIN`, and stop before production if `libx264` is
missing:

```powershell
.\tools\video\setup-environment.ps1 -FFmpegPath "C:\tools\ffmpeg\bin"
```

Linux/WSL shells can apply the same check for the current shell by sourcing
`tools/video/activate-ffmpeg.sh`; set `AF_FFMPEG_BIN` to the executable or its
`bin` directory first when system FFmpeg is not the desired build.

```powershell
.\tools\video\setup-environment.ps1 -Install -NodePath "E:\agentfactory-win-hf\node-v22.19.0-win-x64\node.exe" -ACPConfig "C:\path\to\acp.json"
.\tools\video\setup-environment.ps1 -NodePath "E:\agentfactory-win-hf\node-v22.19.0-win-x64\node.exe" -ACPConfig "C:\path\to\acp.json"
```

The first command creates `data/video-runtime/`, installs pinned Python and
HyperFrames dependencies, downloads the multilingual small model at a
resolved immutable commit, records its commit, checks offline model loading,
CUDA availability, NVIDIA GPU visibility, `libx264`, and the HyperFrames browser.
The second command repeats the checks without reinstalling. Pass `-RuntimeRoot`
if the runtime needs to live elsewhere. The setup requires the NVIDIA
CUDA/cuDNN runtime needed by CTranslate2; it stops before production if CUDA
is unavailable.

Produce or resume from a prior durable run (always choose a fresh output):

```powershell
.\tools\video\produce.ps1 -NodePath "E:\agentfactory-win-hf\node-v22.19.0-win-x64\node.exe" -Source "D:\videos\raw.mp4" -Template "D:\videos\template.mp4" -Output "data\outputs\video-r1" -Title "财经解说" -Layout explain-semantic -Cuts autonomous -DecisionProvider external -ACPConfig "C:\path\to\acp.json" -SkipCaptionAudioReview -AllowUnverifiedASRCandidate
.\tools\video\produce.ps1 -NodePath "E:\agentfactory-win-hf\node-v22.19.0-win-x64\node.exe" -Source "D:\videos\raw.mp4" -Template "D:\videos\template.mp4" -Output "data\outputs\video-r2" -Title "财经解说" -Layout explain-semantic -Cuts keep -DecisionProvider external -ACPConfig "C:\path\to\acp.json" -ResumeFrom "data\outputs\video-r1" -SkipCaptionAudioReview -AllowUnverifiedASRCandidate
```

Add `-FFmpegPath "C:\tools\ffmpeg\bin"` to either production command when
the selected FFmpeg is not already the one on `PATH`.

`-SkipCaptionAudioReview` and `-AllowUnverifiedASRCandidate` keep the result
candidate-only. The setup script checks only that the ACP config path exists;
it never prints or copies its contents. The GitHub runtime bundles are
Linux-targeted, short-lived CI artifacts and do not contain private ACP
credentials, Windows GPU drivers, or user media. They are not a replacement
for this local Windows setup. Keep source media private and review the
result's independent acceptance status before treating it as deliverable.

Cross-platform direct CLI:

```sh
go run . video-produce -source raw.mp4 -output data/outputs/run-1 -model-dir /local/faster-whisper-small -python python3 -hf-executable "$HF_NODE" -hf-entry "$HF_ENTRY" -layout explain -cuts pauses -execute
```

Use an unused output directory for each run. The default pause mode only
automatically approves measured pause candidates that pass the existing
EDL safety gates. It never approves retakes, filler, semantic candidates or
content deletion. Skipped pause IDs are recorded. Use -cuts keep to preserve
all content, or -cuts runtime for an already promoted local runtime policy.

To remove actual mistakes and repeated takes on the first sample:

```powershell
.\tools\video\produce.ps1 -Source "D:\videos\raw.mp4" -Output data/review1 -PrepareOnly
go run . roughcut-editor -source "D:\videos\raw.mp4" -from data/review1/plan-ref.json
# Review candidates, download approval.json locally.
.\tools\video\produce.ps1 -Source "D:\videos\raw.mp4" -Output data/outputs/reviewed1 -Cuts reviewed -Plan data/review1/plan-ref.json -Approval "$HOME\Downloads\approval.json"
```

The output includes plan-ref.json, plan.json, approval.json, run.json,
source ASR logs, roughcut files and editable HyperFrames project directories.
A structurally checked render is retained as a candidate. Only after the
independent roughcut text/seam check and final MP4 re-ASR text comparison
pass is a copy published as the run root final.mp4. Exact ASR matching is
conservative and can fail on harmless recognition variation; the candidate
and recorded reason remain available, not silently certified. The review
mode reuses the original plan artifact from the same repository store.
The graph is fixed host-authored, not an automatically learned composite
skill. It reuses registered capabilities and the existing StepHarbor
executor, with no extra scheduler. Long clips remain limited by existing
512 MiB bounds and unmeasured rendering time/resources.

This is a first local production path, not complete P1 certification.
Style reconstruction from the reference video, validated asset selection,
perceptual sync/fidelity tests, automatic fine-edit repair and runtime
promotion still require implementation and real held-out experiments.
