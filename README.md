# AgentFactory

P0: offline source evidence and coverage contract. This is **not** a semantic
knowledge compiler or a production-ready knowledge base.

## Run

Go 1.25.0 or newer. The project pins StepHarbor, but this first evidence
slice uses only the standard library; workflow execution is not integrated yet.

### Development setup

From the repository root, with Go and Git installed:

```sh
export GOWORK=off
export CGO_ENABLED=0
go mod download github.com/liangyt123/stepharbor
VERSION=$(go list -mod=readonly -m -f '{{.Version}}' github.com/liangyt123/stepharbor)
go install github.com/liangyt123/stepharbor/cmd/stepharbor@$VERSION
export PATH="$(go env GOPATH)/bin:$PATH"
stepharbor init --json
stepharbor check --skill
stepharbor hooks install
stepharbor check
```

The checked-in Skill matches the pinned dependency. The official consumer CI
and the business race-test CI are committed; do not regenerate or overwrite
existing workflow files. Preserve custom Git hooks and team instructions.

### Evidence inventory

    go test ./...
    go run . -srt 'output(1).srt' -json 'output(1).json' -doc companion.md > inventory.json

Use either the matching subtitle pair or a nonempty Markdown document, or both.
Keep source files and inventory private and outside the repository. Each source
is hashed, each cue has a stable ID and time range, every nonblank document line
has an ID, and literal HTTP(S) URLs on those lines get separate entries.
The JSON transcript is checked at segment level, not word level. The document
inventory is lexical, not a complete Markdown AST; images are not inspected,
and escaped/relative references and figure associations remain future work.

Optional candidate validation:

    go run . -doc companion.md -candidate candidate.json > inventory.json

Candidate JSON contains claims (id, statement, origin, evidence array of
object_id and exact quote) and coverage (object_id, status, reason).
Origins: source, inferred, unknown. Status: extracted, irrelevant, conflict,
unknown. Extracted entries require evidence; other dispositions require reasons.
The check rejects missing/duplicate entries and fabricated quotations.
A matching quote does not prove that a claim is semantically supported.
Unknown/conflict and irrelevant dispositions are not acceptance certificates.
There is no promotion to a certified knowledge base.

## Framework boundary

StepHarbor is pinned in go.mod to v0.0.0-20261209135039-d03af54007cc
(commit d03af54007cc8809ce0c22abe1924f322ee511e3). The reusable consumer CI
is pinned to the same commit. Development guidance is installed through the
official CLI. Actual runtime integration is pending; this slice does not
import or replace the engine. Follow the installed consumer Skill for subsequent
work and synchronize it after any reviewed dependency upgrade.
Next: use StepHarbor workflow registry / BindDAG for bounded extraction,
blind source review, reconciliation and validation; artifact for evidence;
knowledge for advisory records. Reuse existing MCP bridge for registered
workflow execution; read-only external research is a separate capability.
Configure a real text provider (e.g. Ark) with explicit credentials, model,
request budget and permission to send tutorial data. No unofficial API.
Keep source-backed statements separate from inferences and experiment status.
No model or tool call is made by P0. No GPU needed.

## Acceptance

Local tests cover missing idle heading, invalid citation ID/quote and
subtitle timestamp mismatch. A real supplied subtitle pair was checked
locally: 3108 matching segments ending at 5905.000 s. Full companion-document
integration, semantic review, held-out generalization, StepHarbor recovery
and real model evaluation remain pending. No third-party tutorial text is
committed to this repository.
