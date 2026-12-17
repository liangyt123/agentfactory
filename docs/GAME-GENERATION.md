# Game candidate generation

Generate an untrusted static browser-game candidate from an existing
structurally validated production plan:

```sh
go run . game-generate -from data/production-ref.json -max-calls 1 -artifacts data/artifacts > data/game-ref.json
go run . game-export -from data/game-ref.json -output data/new-game -artifacts data/artifacts
```

The provider uses the existing AF_ENDPOINT, AF_API_KEY and AF_MODEL settings.
The host revalidates the immutable plan, Recipe lineage, original request and
mandatory blockers. It stores a strict GameProject and bounded source files
as content-addressed artifacts. Asset SHA-256 values and PNG dimensions are
verified from bytes. The current prototype profile supports exactly one
player, three fixed browser source files, and flat PNG assets only.

Export requires a new directory; existing files are never overwritten.
An interrupted export may leave a partial directory; choose a new directory
for the next attempt. Generated JavaScript is untrusted. Do not open it in
a normal browser session with private credentials or run it on the host.
The current command does not execute source, certify runtime behavior,
automatically resolve Unknowns, or dispatch arbitrary model-generated DAG
steps. Independent isolated browser verification is described in [RUNTIME-VERIFICATION.md](RUNTIME-VERIFICATION.md); bounded source repair is also available through the game-cycle command, pending live integration acceptance. This is not yet the short-video acceptance run.
