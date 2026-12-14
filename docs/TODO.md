# Remaining engineering work

## P0 — External agent decision automation

- [ ] Reuse the existing external decision provider (decision_provider.go), request/response hashes, media manifests and typed validators. Inspect local uncommitted integrations before adding code.
- [ ] Verify the actual Agent Extend/Codex MCP tool contract and host authorization. Evaluate MCP sampling only if negotiated; otherwise use an explicitly configured agent tool through existing StepHarbor MCP integration. No invented endpoint, mandatory nested LLM, or new scheduler.
- [ ] Automatically dispatch pending decisions, transfer authorized media bytes or scoped references, and submit validated responses without manual file copying. Preserve external file mode as fallback.
- [ ] Reuse StepHarbor execution and existing stage checkpoints/journal for durable pause/resume; prevent replay of ambiguous external effects. Test cancellation, timeouts, duplicate/stale responses, crash recovery and bounded parallelism.
- [ ] Route audio review to a genuinely audio-capable reviewer. Unsupported modality must remain uncertain and block release; never infer listening from frames or ASR alone.
- [ ] Acceptance: start video-produce once with a real authorized agent and media; complete all decisions and resume through final acceptance without operator intervention. Record actual evidence; mock tests alone do not certify production.

## P1 — Engineering RSI and performance

- [ ] Connect real paired binary evidence and authenticated CI receipts to existing engineeringcycle evaluator; implement controlled promotion/rollback, independent holdout and repeatable evaluation. No automatic merge authorization from synthetic tests.
- [ ] Investigate observed ~100 ms small-DAG scheduling floor in pinned StepHarbor; profile before changing the framework. Test cancellation/panic in composition memoization and confirm handler concurrency safety.
- [ ] Measure real video workloads and paired end-to-end performance; synthetic parallel speedup is not production evidence.
- [ ] Continue multi-generation RSI with independent transfer evaluation and real agent proposals; retain negative/no-op outcomes.

## Delivery

Batch changes, format and run local tests first, then consolidated CI. Existing engineering branch code passed CI at 2b42fbd4f8dec7760b64b49c6e903244c8f5a7ae; this is not certification of the unfinished items above. Do not claim Agent Extend integration or audio acceptance until verified.
