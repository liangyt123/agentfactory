# Optional upstream REA + FreeHand + media extension

Build the separate combined image (the original FreeHand-only image remains
available):

    docker build -t agentfactory-rea -f tools/research/rea-freehand.Dockerfile .
    docker image inspect --format '{{.Id}}' agentfactory-rea

Use the measured immutable image ID with the existing freehand-research
request and StepHarbor entry point. The image installs the published
rea-agents 7.0.0 release (tag rea-agents-7.0.0), and the same pinned
FreeHand commit as before. The upstream REA server is launched directly,
not reimplemented. No setup command changes the operator's real agent
configuration. The wrapper registers `rea` (persistent MCP for related
calls) and `media` (the AgentFactory extension) through FreeHand's own CLI
in the dedicated mounted FREEHAND_HOME on a headless research run.
Conflicting existing entries stop the run. No automatic upgrade.

REA exposes its original tool catalog. Individual providers (Ghidra, IDA,
Hopper, JADX, etc.) still have their own dependencies, licenses, OS and
readiness requirements; this image does not claim that every provider is
installed or verified. REA is for authorized research. Refer to its own
license and third-party notices. The upstream release is distinct from
the later main-branch commit used to inspect documentation.

The separate `media.inspect_video` tool measures an explicitly requested
MP4/MOV frame interval under /input using FFmpeg. It emits RGB preview
hashes, sample frame indexes, mean luma and adjacent sampled-frame luma
differences, PNGs and a JPEG evidence sheet under /work. These are
observations, not inferred layer structure, original edit parameters,
motion causes, or complete visual/audio acceptance. Model-authored
experiments may use these observations and the existing experiment
protocol, but may not promote skills merely from a successful tool call.
Artifacts in /work are model-accessible and therefore untrusted until
independently verified; host-owned receipts and immutable original input
remain separate. This is extension by composition, not a fork of REA.

Local measurement tests passed on synthetic MP4 and on a private reference
interval (11 actual decoded frames). The optional CI exercises published
REA and FreeHand MCP together on a synthetic archive and MP4. Actual
upstream MCP smoke results must be checked before claiming integration
success. No private content or credentials in the workflow. No new model
authentication or real-model autonomous research is performed in this change.

The first joint CI built the image successfully but stopped before the MCP
smoke because the host lacked FFmpeg. Generate the fixture inside the
image instead. The additional combined smoke runs the actual FreeHand
agent loop with a scripted loopback model, invokes both registered MCP
servers from its bash tool, validates the actual evidence files, and resumes
the same session. This remains a protocol fixture, not a real-model study.

## Trusted observation replay

After a research session, execute tools/research/verify_media_observation.py
in a trusted separate environment with the same measured observation code,
FFmpeg, NumPy and Pillow versions. Explicitly supply --source, --evidence,
--start, --end, --step and a new --output path. Use the original source from
the operator and a trusted interval, not parameters selected by the report.
The verifier re-decodes the source and compares all sampled pixel hashes,
measurements and encoded preview hashes. It ignores paths in the report;
it does not certify the contents of files at those paths. Different decoding
or encoding environments may fail replay; do not relax the hash check.
This verifies reproduced observations only, not the correctness of an
inferred mechanism, arbitrary generated code or editorial equivalence.
It never authorizes skill promotion.

Local actual replay of the private reference 11-frame interval matched every
hash and observation. A synthetic regression test rejects changed source,
tool, contact-sheet, pixel and preview hashes, sample positions, luminance,
coverage, promotion flags and operator interval mismatch. No private source
or report in the repository. This verifier is not yet an automatic DAG gate.

The second joint CI reached registration and REA tool enumeration but failed
before media tool enumeration: MCP SDK 1.12.4 imported a Pydantic internal
function removed by the newly resolved Pydantic. Pin the compatible
Pydantic/settings/httpx versions and import FastMCP during image build.
The joint integration still needs a successful CI result.
