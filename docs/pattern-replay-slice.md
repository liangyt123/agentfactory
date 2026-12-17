# Observe, infer, rebuild, compare

AgentFactory's unit of reuse is an evidenced pattern, not a video layout.
The general boundary is **observations → evidence-backed hypothesis → rebuild on new input → compare**. StepHarbor still owns ordering, retries, and persisted stage outputs. CAS retains byte-checked evidence and plans. SQLite is an application registry for versioned rules, not a requirement of the inference or verification contract.

## Existing video responsibilities

`template-opening-evidence` re-extracts and binds reference frames. The narrative binder checks exact approved cue text, time and evidence lifetimes. The host chapter compiler produces actual layer ownership and the preflight checks rights, limits and trigger scope. Independent rendered-candidate review remains downstream; passing structural preflight is not a delivery approval. Layout, phase frame count, subtitles, media and source-asset purpose remain video adapter fields. In a comparison the two conditions come from the input and its approval, not from the normalized rule.

## Small executable experiment

```sh
go run . pattern-replay -experiment examples/pattern-replay/testdata/editorial-and-inventory.json
```

This example adapter is not a second authority for evidence, knowledge, promotion, or research scheduling. It emits the existing `evidence.NewRecord` observations and a linked derivation in the report, and never saves or promotes Knowledge. The local slice takes authored symbolic traces from two independently identified training sources. It learns a shared ordered event-kind sequence and the equivalence groups of subjects. Conflicting training observations cause abstention from learning rather than an invented compromise. The candidate digest binds both the hypothesis and its supporting traces. Rebuild sees the separately supplied first event (checked against the fixture’s observed first event; not an independent approval receipt) and available identities only; it never receives the future comparison trace. Wrong order or replacing an object makes the comparator fail. A missing trigger or object binding abstains. It discovers an order and identity relation from observations; this is not a proof of causal or semantic equivalence.

The report separates **same-task reconstruction** from **held-out transfer**. Reconstruction can reuse a source (flagged in the report, not evidence of transfer); transfer rejects source/evidence overlap. A complete diagnostic needs a positive on each axis and the explicit order, identity, and no-trigger held-out negatives. A correctly expected abstention by itself does not satisfy coverage. The runnable example is authored: two video-shaped training traces, an authored visual reconstruction, and a separately coded museum inventory example that rebuilds the same object relation plus reversed-order, lookalike-object and no-trigger negatives. It does not discover video cuts from pixels in this command, run a museum workflow, or establish a blind real-world transfer rate. The real video pipeline must retain its own source-extraction, compiled-output identity, and visual/audible release review.

The CLI reads a bounded local experiment with supplied provenance digests. In an actual adapter, witness bytes and event/identity assertions must be verified by the case's source stage before normalization; a caller writing a hash or role in a JSON file does not establish real-world provenance. Cross-domain mappings also require approval or separately evaluated extraction. A production adapter would reuse `evidence.NewRecord/Save`, candidate `knowledge.NewFact/Save` and the existing `unknown.Gap` handling, and implement `productioncycle.ResearchCampaignAdapter.Source/Evolve/Transfer` for `RunResearchCampaign`. Compare independently run receipts with `CompareResearchTrials` and call `knowledge.Promote` only after independent scope-aware verification. This example does not register or run a campaign, persist a separate store, accept production adapter observations, or create a second scheduler. See [Adaptive law research](ADAPTIVE-LAW-RESEARCH.md).


## Release boundary

This example does not fill the pending production gaps in [Adaptive law research](ADAPTIVE-LAW-RESEARCH.md). In this parent revision no production invocation of `knowledge.Promote` is present, the `domain_bridge.go` planner-side path turns non-candidates (including verified facts in that path) into gaps, and the older video planner can still emit no layers. It is not safe to interpret fixture coverage as fixing any of those paths or as evidence of output quality.

The replica-specific editorial preflight currently expects both the reaction and comparison families in fixed order. That is a local fixture contract, not a general admission rule; the approved target must eventually select applicable families and dependencies. The real render handoff in `production_registry.go` is the place to verify the host-published compile and asset digests, using one admission path for fixed SQLite rules and video-derived rules. Review the scope of existing resume/repair checks before broadening it. This example adds no production wiring.
