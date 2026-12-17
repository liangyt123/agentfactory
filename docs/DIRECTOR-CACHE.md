# Experimental director cache and visual evidence gate

The portable helper tools/video/director_cache.py validates the existing
director/v4 experimental profile (540x960, 30 fps, 450-frame chunks). It
accepts only files within an explicitly trusted local workspace and checks
source, caption, asset and public-provenance hashes. It does not send data
to a model or network service.

Use --workspace, --plan, --source and --captions. For a dependency comparison
also provide --prior and --runtime-sha256. The runtime digest is supplied by
the trusted caller and must bind the actual renderer, font, binaries and
environment. The comparison assumes the same runtime and source/captions for
both plans; a changed global input requires a new comparison or invalidates
all chunks. Chunks include all overlapping shots, their assets and the
previous shot when an incoming transition crosses a chunk boundary. Unused
assets do not invalidate a chunk; any caption change is conservatively global.

For new trusted renderer outputs, chunk_receipt measures the actual H264
video-only stream and per-packet 90 kHz CFR clock. reusable_chunk compares
the measured receipt with the expected dependency key and trusted previous
receipt. Receipt writers must be trusted. Do not retroactively create a
receipt for an old chunk whose runtime/dependency identity was not recorded.
The final video still needs full decode, audio identity and visual checks.

To check a sampled audit, provide --audit and --video together. The helper
checks the actual file hash, plan hash, exact sample positions, complete
shot/caption coverage and threshold consistency. Exit code 2 means a valid
report contains review-required samples. Invalid evidence fails separately.
This is NOT independent execution of pixel analysis or a VLM/OCR service.
A trusted producer must supply observations; structural acceptance is not
editorial or semantic acceptance.

Local tests included an actual FFmpeg-generated chunk and dependency/key
tampering, missing/duplicate samples, wrong hashes, frame and threshold
mismatches. The private experiment independently reproduced the 17 compatible
and 4 changed chunk dependencies and the 3 before-repair flagged shots.
No private footage, scripts containing private input paths, transcripts or
generated assets are committed. This helper is not yet wired to the Go
production DAG or the experimental renderer, and does not autonomously
repair or promote skills. Full CI is required before integration.
