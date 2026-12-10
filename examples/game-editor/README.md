# AgentFactory Game Editor

This directory contains the reusable game-editor architecture and shared content-model foundation for AgentFactory. It is intentionally separate from `examples/shanhai-wendao`: the sample game is the first consumer, not the definition of the editor product.

- [`EDITOR-ARCHITECTURE.md`](./EDITOR-ARCHITECTURE.md) — product boundaries, information architecture, data principles, workflow and delivery gates.
- [`content-model.mjs`](./content-model.mjs) — versioned content document, reusable definitions, scene instances, provenance and validation.
- [`tests/content-model.test.mjs`](./tests/content-model.test.mjs) — schema, reference and normalization tests.

Run the model tests from `examples/shanhai-wendao` with `npm run test:content-model`. The next integration step is to adapt the existing Qinglan Valley map/collider editor to this shared document model, then add system editors incrementally. No video-editing functionality belongs in this editor.
