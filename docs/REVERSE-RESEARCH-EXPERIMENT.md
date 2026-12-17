# Experimental reverse-research protocol

The new tools/research modules provide a narrow evidence-based research
example, not a claim of recovering an original video editor project.
An external agent may design and implement a new experiment locally.
Only trusted operator-selected code is executed; model data cannot supply
shell commands. No private reference media or fitted case parameters are
included in the repository.

The generic comparison module takes measurements, a disjoint training and
holdout partition, candidate predictions, budget and thresholds. Selection
uses training data only. The selected hypothesis must pass a frozen holdout
test before transfer. On failure it requests new research, rather than
lowering the thresholds. Callers must supply measurements from trusted
tools; the ledger does not authenticate observations. Do not reuse a failed
holdout as independent test evidence after tuning.

The circular-inset research example measures a researcher-selected short
interval and ROI using OpenCV, tests linear and alternative motion curves,
then renders two unrelated local inputs with the selected curve. It uses
the 576x1024, 30 FPS experimental profile, fixed two-second demonstrations
and an output-specific circle detector. Both generated transfers are
independently decoded and measured. The sequential composition experiment
stream-copies the two clips and verifies every decoded frame hash plus
geometry. It does not yet combine heterogeneous effects or verify timing,
rotation, sound, blur, scene semantics or aesthetic equivalence.

Install the trusted local Python dependencies (NumPy and OpenCV) and FFmpeg.
Run python tools/research/circle_motion_research.py --help for the explicit
reference, frame interval, ROI, radius, output and two transfer-case inputs.
The source paths must be supplied by the operator. Reports remain local.

The exact committed source was replayed on private media. Six protocol
unit tests passed. The measured motion experiment compared 11 training
and 11 held-out frames from the same interval, with a separate transfer
test on a real oral-presentation input and a synthetic input. An initial
transfer detector failed on background clutter and was calibrated on the
first transfer; a second-material check passed. A re-encoded composition
was ambiguous, so the final experiment used stream-copy and frame hashes.
The final private replay passed both transfers and the 120-frame sequential
composition. These are scoped experiments, not independently certified
production skills. No automatic promotion is allowed. The full template
research, arbitrary new tool authoring by an external agent, durable
dynamic StepHarbor research orchestration, and heterogeneous skill
composition still require further work.
