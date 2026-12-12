# FreeHand and REA integration

FreeHand is an optional upstream agent harness, not a reimplementation.
Source: https://github.com/microsoft/FreeHand/tree/67a968330f376e5b3791e2778caf27cd908c5781
(version 0.1.5, MIT). The upstream CLI owns tool choice, context and session.
StepHarbor invokes one research assignment as one capability; it does not
replace the internal agent loop. Evidence acceptance is a separate activity.

REA is an optional original reverse-engineering tool suite:
https://github.com/morluto/rea/tree/96623cfdb1fcf4fa72675515351e7c886f86f76a
(MIT; third-party providers retain their license obligations). Preserve its
native binary, JavaScript/Electron, .NET, web and other supported analysis.
Do not claim that MP4 is a supported REA target. Extend AgentFactory's own
artifact observation/measurement adapters alongside REA, with a common
evidence contract. The optional combined image registers the original REA MCP and the separate
media adapter; see [REA-MEDIA.md](REA-MEDIA.md). Check its integration CI
before claiming runtime verification.

## Linux/WSL2 setup (optional)
Build the upstream image:
    docker build -t agentfactory-freehand -f tools/research/freehand.Dockerfile .
    docker image inspect --format '{{.Id}}' agentfactory-freehand

Use an ordinary non-root Linux account, local Docker Unix socket, and
Python 3.10+. The image has FFmpeg, NumPy, OpenCV and Pillow. The upstream
commit is pinned; the base image and transitive packages are not locked
at build time, so use the measured immutable image ID for a study.

Sign in with the official FreeHand login flow in a dedicated FREEHAND_HOME,
following upstream docs/container.md. Do not reuse your normal home.
Configure upstream max_turns, max_cost_usd and session_titles in the
dedicated configuration. These are agent budgets, not a hard billing
guarantee; configure provider-side quotas too. ChatGPT login does NOT
connect to the current ChatGPT conversation. No account authentication or
credential acquisition is performed by AgentFactory.

Use three separate dedicated directories: input (copied authorized
reference material), work (generated experiment artifacts), home (only
FreeHand configuration/auth/session data). Put the task text, request,
and new result directory OUTSIDE all mounts. Never mount a repository
with secrets, a real home, SSH agent or Docker socket. The model can read
its mounted credentials and, when network is enabled, can transmit files.
The bridge network is NOT an egress allowlist. Only enable it for material
you are authorized to send to the chosen model; use an externally enforced
network policy for sensitive material. No model commands execute on host.
Review generated code before running it outside the container.

Operator request JSON:
    {
      "input": "/private/study/input",
      "work": "/private/study/work",
      "home": "/private/study/freehand-home",
      "task": "/private/study/task.txt",
      "output": "/private/study/run1",
      "image": "sha256:REPLACE_WITH_FULL_LOCAL_IMAGE_ID",
      "timeout_seconds": 900,
      "allow_network": true
    }

Task text is sent through stdin. Example: research a reference video
in /input, create measurement and reconstruction experiments in /work,
save measurements and test evidence; do not claim equivalence without
an independent comparison. The agent selects tools and experiments.

Run:
    agentfactory freehand-research -execute -python /usr/bin/python3 \
      -runner /absolute/agentfactory/tools/research/freehand_provider.py \
      -request /private/study/request.json

To resume a completed or upstream-stopped session with valid events,
create a new request with the same input/work/home/image identity, new
task and output, and prior_receipt pointing to the previous host-owned
receipt.json. The adapter uses the actual session ID and --resume, not
a guessed "last session". Invalid/incomplete streams fail closed.
Resource controls are 4 GiB memory, 2 CPUs, 256 processes and a bounded
wall-clock duration; timeout triggers removal of the named container.
Log budget is sampled, not a strict disk quota. A completed upstream
reply is a research candidate only. It does not authenticate findings or
promote executable skills. Model output remains in private logs.

CI builds and runs the pinned upstream CLI and tests the adapter contract.
A loopback scripted provider tests actual FreeHand tool execution and session
resume without internet; this is a protocol fixture, not an AI quality test.
No real model credentials or private media are included in CI.

## Backend selection (Linux/WSL)

The legacy request (no backend field) remains Docker. No implicit fallback
from Docker to native is allowed. Native and external use the same StepHarbor
capture/replay gate; neither promotes a skill.

### Native FreeHand

Use an ordinary dedicated Linux user, not root. Install the original pinned
FreeHand in a trusted environment outside study directories, configure its
dedicated FREEHAND_HOME and explicitly register any optional MCP tools there.
Do not use this backend on an account with sensitive files or credentials:
FreeHand can execute arbitrary commands with the user's OS permissions.
There is no filesystem, network or resource sandbox. The adapter sanitizes
ambient environment variables, uses the study work directory, sets a dedicated
HOME and FREEHAND_HOME, enforces wall-clock/log limits, and attempts to stop
the process group. Escaped descendants and host-side changes are NOT covered.
Use Docker or OS-enforced isolation for untrusted inputs. Native still needs a
model configured through FreeHand itself. The executable hash identifies the
launcher, not its entire dependency environment.

Replace the Docker image field with:
    "backend": "native",
    "native_executable": "/absolute/venv/bin/freehand",
    "native_sha256": "<sha256sum of executable>",
    "allow_native_host_execution": true,
    "allow_network": true

Use actual host paths in the task, not /input and /work. For media MCP,
register with the original CLI in the dedicated home, using the trusted
Python and script:
    freehand mcp add media -- /absolute/python /absolute/agentfactory/tools/research/media_observation.py --stdio --input-root /private/study/input --work-root /private/study/work

REA is optional; register its original local executable separately if installed.
The initializer accepts --backend native --native-executable ... --native-sha256 ...
--allow-native-host-execution --allow-network. Native does not auto-install tools.

### External agent (no FreeHand, model API or Docker required)

Use --backend external instead of --image when preparing the study. The
request has "backend": "external", "allow_network": false and a media gate.
Only the local adapter is offline; an external reviewer operates outside it.
A trusted Python environment (3.11+, NumPy, Pillow, FFmpeg) is required.

    python3 -I tools/research/freehand_provider.py --request /private/study/request.json --prepare-external

This creates a real media evidence file, contact sheet and a hash-bound
external-request.json. Give the task, evidence and frames to the external
agent (e.g. ChatGPT, Codex or a human); no automatic model call is made.
It returns work/candidate.json with this contract:
    {
      "schema": "agentfactory.external-research-candidate/v1",
      "request_sha256": "<exact hash printed by prepare>",
      "findings": ["candidate findings, not verified facts"],
      "unknowns": ["unresolved questions"],
      "promotion_allowed": false
    }

Then run the same agentfactory freehand-research command. It captures the
bounded declarative response and frozen observation, then StepHarbor replays
the original media. It executes no candidate code and never launches an
agent. The external receipt is agentfactory.research-run/v1, not a FreeHand
run. Successful replay proves sampled observations only, not stylistic
equivalence or autonomous research. Do not claim a true model run from
an external handoff or from a scripted test. Existing director-cycle can
continue to accept external review decisions for video production.
