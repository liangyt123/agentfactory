# Optional research-method campaign execution

This slice connects earlier research-method RSI contracts into a finite,
source-only Tier-1 campaign. It is not the repository-level engineering RSI
objective; see [ENGINEERING-RSI.md](ENGINEERING-RSI.md). It is not a second
scheduler or a new skill catalog.

## Execution

`productioncycle.RunResearchCampaign(ctx, root, spec, adapter)` binds three
dependent nodes through the existing StepHarbor workflow registry and DAG:
source -> evolve -> transfer. The trusted adapter runs the actual research,
resolves the researcher component hashes, authenticates evidence and verifies
fresh target workspaces. The API deliberately does not accept candidate code,
commands, evaluator changes or promotion requests.

The source phase uses the original frozen researcher and sends only
development observations to the evolution callback. The child must pass
CheckMethodRevision before transfer starts. The transfer phase runs both
versions against the same frozen task/seed/target/evaluator/budget conditions.
The comparison retains signed improvements and never promotes.

The campaign freezes a deadline, trial set and a dispatch-unit budget, reserves
before every adapter call, and uses immutable local phase start/result files.
The output directory must be new. There is no automatic replay or resume of
an ambiguous external effect. A new run requires a separately authorized
budget; it must not be represented as a continuation of a failed campaign.
The budget tracks reserved units, not actual tokens or GPU time. Actual
operation limits, separate workspaces, sandbox isolation and trusted source
evidence selection are adapter responsibilities, not guarantees of the Go
interface. A no-change evolution is currently rejected rather than counted
as zero improvement. Source evidence is capped at 64 KiB per trial and 128 KiB
in total; phases run sequentially as a conservative initial execution policy.

## Actual test results

Local Go 1.23.2: gofmt on all new Go files, race tests and vet on the
standard-library research file subset excluding research_campaign_dag.go
and research_campaign_dag_test.go passed. GitHub file blobs for the core,
DAG binding and core test match local Git object hashes.

The core campaign phase test executes actual lower-bound and upper-bound
binary searches with a linear oracle. A deliberately deterministic evolution
callback consumes one source development packet and changes the search
configuration. The fresh transfer trial yields 24/32 (75%) for the baseline,
32/32 (100%) for the candidate, with ten reserved units across both loops.
This is the existing narrow synthetic algorithm domain, not a new independent
benchmark, statistical evidence, or autonomous model evolution.

Negative tests reject model changes and mismatched budget receipts, retain
the consumed reservations, and stop before further calls. The valid test
checks source/evolution/transfer ordering and that a callback cannot mutate
archived development bytes.

The full StepHarbor integration test is committed but NOT run: the local
environment has Go 1.23.2, the module requires Go 1.25 and GitHub is not
resolvable from this container. On a full checkout with pinned dependencies:

    go test -race ./productioncycle -run 'TestResearchCampaign'
    bash tools/dev/preflight.sh

No CI was triggered for these skip-ci commits. Do not merge until the full
build and regression tests pass. No production/video execution path has been
changed, and no actual external agent or official RSI-Compass task was run.

## Remaining

Wire the real domain adapter to existing director experiment and
decision-provider functions. Validate actual component bytes and budget
accounting, keep final transfer data inaccessible to the optimizer, and run
fresh source/transfer workspaces. The present trusted callback fixture and
unverified StepHarbor binding are not that acceptance result. Then build
the controlled two-branch Tier-2 campaign on top of these same phases;
do not duplicate the scheduler or weaken the existing promotion gates.
