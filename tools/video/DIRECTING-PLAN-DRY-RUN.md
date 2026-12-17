# Directing plan dry run

Run `python tools/video/check_directing_plan.py --db <research-v6.sqlite> --plan <proposal.json>`.
The checker opens SQLite read-only. It accepts only the two v6 research rule IDs,
verifies their exact payload digests, action sets and source-scoped observation
digests, then checks the proposed timeline. No renderer or production node runs.

The proposal uses schema `agentfactory.directing-plan/v1`: it names the reference's
`template_sha256`, the exact `rule_digests` (rule ID → payload SHA-256), and the
target `input_sha256`. It contains `duration_frames`, `cues` with source-coordinate
`id/start/end`, `assets` with `id/kind/sha256`, and `shots`. Time ranges are zero-based,
half-open frame intervals on one target clock. `test_check_directing_plan.py`
has a complete fixture, including the same note with a changed holder.

A shot uses `keep_host`, `show` or `source_missing`. A `show` shot states its
explanatory purpose and identifies its object and declared asset. The same
object must keep the `identity` layer; other layers are explicitly kept or
updated. A cited source cannot be replaced with an illustration. A missing
asset is reported as a blocker (exit 2), not accepted as a host-only cut.
Malformed proposals and rulebooks exit 1. A valid dry run exits 0.

This is a structural gate for a supplied proposal, not an automatic shot
selector, ASR verifier, asset downloader, licensing check, or renderer. Cue
times, asset identity and role, and editorial claims are supplied by the caller;
digest-shaped input fields are not proof that any target or asset bytes were
verified. Inspected reference scenes and manual demonstrations should not be
reported as end-to-end factory output.

## Compile a reusable rulebook into a proposal

`python tools/video/compile_directing_plan.py --db <research-v6.sqlite> --beats <semantic-beats.json> --out <plan.json>`

The request fixture in `test_compile_directing_plan.py` shows the
`agentfactory.semantic-beats/v1` input: source-anchored beat ranges,
a purpose, the object identity, the asset and which layer gets new content.
It does **not** supply `keep` or a cut action. The compiler loads the
digest-checked rulebook, derives the keep/update operations, retains the
identity on returning to the same object, and runs the existing plan checker
on its result. Missing assets produce a structured request and exit 2.
This path does not open the reference video. The semantic beat still has
to be supplied by a director or future validated semantic adapter; the
discovery database alone deliberately cannot compile a storyboard.
