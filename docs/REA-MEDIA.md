# REA and local media evidence

REA is the original optional tool suite (rea-agents 7.0.0), not a video editor.
Use the original native CLI and MCP server directly (rea mcp), through the
existing allowlisted MCP client, or build tools/research/rea.Dockerfile for
an isolated smoke test. The optional Docker image is not a production
dependency. Individual analysis providers have their own prerequisites.
REA is for authorized artifacts; MP4 is not claimed as an upstream target.

For MP4/MOV research use the external local research path in
[RESOURCE2SKILL.md](RESOURCE2SKILL.md). FFmpeg decodes a bounded interval;
the observation includes source and pixel hashes, preview frames and
luminance differences. It does not establish exact edit layers, audio
semantics or mechanism correctness. Source and candidate receipts are
hash-bound, and the independent replay verifies only sampled observations.
Original media stays private. No successful observation permits promotion.
