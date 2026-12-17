# Cloud video acceptance

This is a synthetic-only GitHub Actions production job, not a private-media
upload service. It uses the existing StepHarbor video-produce DAG and actual
local ASR and HyperFrames rendering on the GitHub-hosted runner. No LLM or paid
service is required. No credentials, external user input, or private footage
are passed to the job. The source is a short eSpeak English narration with
a geometric stand-in for a presenter, not a real person. Keep-mode exercises
the rough-cut pipeline without claiming pause removal or retake accuracy.
The selected layout requests automatic concept assets and motion; the matcher
may abstain, so inspect the receipt before claiming any assets were displayed.

The workflow runs when its workflow or smoke script changes on the current
review branch, avoiding an expensive media job on every source edit.
Workflow dispatch becomes available under GitHub's normal default-branch
requirements. Existing run/job rerun, logs and artifact retrieval can be used
by an authorized GitHub integration. A custom AgentFactory MCP production
server and arbitrary remote job dispatch are not implemented by this workflow.

Provider installation pins the top-level HyperFrames and faster-whisper
versions, plus the public ASR model revision; transitive npm/pip dependencies,
runner image and system packages are not yet fully locked. Record the installed
environment and model digest. Downloads and browser setup need network access.
Failure does not publish an accepted MP4. Always retain bounded synthetic
diagnostics for three days. No private input or user keys in Git.

For later private production, use a trusted local runner or a separately
authorized encrypted input store with immutable source digests, scoped job
credentials, output access controls and explicit retention. Do not enable
arbitrary URL, shell or untrusted PR execution on a self-hosted runner.

## Cloud execution backend and reusable dependencies

The runner now downloads the entire exact Whisper snapshot (including its vocabulary) and loads the model offline before rendering. It caches the public model directory, Python wheels, installed HyperFrames package tree and browser cache. Cache misses reinstall dependencies; caches are not portable releases and can be evicted. The runner still provides Linux system packages, Python and Node. No private recordings or keys enter caches. The environment is not fully reproducible until transitive versions and the runner image are pinned.

The job compiles one Linux executable with `go build -trimpath`, uploads a small tar archive containing it, its SHA-256 checksum and environment manifest, and executes that same binary for the actual synthetic raw-to-final job. It does not require the operator's local computer or an MCP server. The application binary and dependency cache serve distinct purposes: no claim that the binary archive alone is a standalone offline installer. A verified final MP4 is a separate artifact. The authorized GitHub integration can retrieve logs and artifacts; current synthetic inputs remain fixed in the repository. Real private input requires a separately authorized ingestion/storage path and is not yet enabled.

## Offline execution in a separate Linux sandbox

The `Offline video runtime bundle` workflow additionally packages a Linux x86-64 executable, CPython 3.13 wheels (including the pinned PyAV 15.1.0 compatibility fix), a multilingual tiny Whisper model, HyperFrames 0.10.30 with installed Node dependencies, and its browser cache as separate archives, plus SHA-256 checksums and an environment manifest. The public model revision is resolved once per build and recorded before download; it is not a globally fixed model revision. The job actually loads the model and decodes a local WAV offline before packaging. This intentionally small model is for the first end-to-end test, not a quality guarantee for Chinese speech. The target still requires compatible Linux system libraries, Python 3.13, Node 22 and FFmpeg; cross-distribution/browser compatibility and artifact transfer limits must be checked after download. No raw user video is included. The older smoke job now also pins PyAV 15.1.0 after the observed metadata_errors incompatibility with 19.0.2.

The executable archive now includes the exact Node 22.19.0 binary used by the pinned renderer. The ASR adapter merges zero-duration words only into adjacent positive intervals sharing an existing timestamp boundary, preserving text order and the minimum observed confidence; unanchored zero-duration words, reversed timestamps and nonmonotonic results still fail. No user footage or transcripts are committed. This does not certify subtitle recognition accuracy or independently verify timing.
