## Public footage discovery

New hosts opt in at setup with AF_ALLOW_PUBLIC_SEARCH=1. Existing hosts
and queued jobs retain their own settings. Without stock API keys, Commons
remains available. With keys, configured providers also receive public queries.
Inspect the director's generic terms before submitting decisions. Do not submit
captions, private names, numbers or credentials as queries. Application rules
supply cue-scoped search terms for recognized actions when the director omits
a query. Results still require the existing license, source and visual checks.
A public search can yield no suitable footage. Report unresolved shot windows.

For a blocked job on the original runtime, run the maintenance script from
a separate checkout before installing any production changes.

```sh
"$AF_PORTRAIT_HOME/mcp-env/bin/python" tools/maintenance/resume_public_motion.py \
  "$JOB_ID" --host "$ORIGINAL_HOST_JSON" --enable-public-search-and-resume
```

Omit the final flag for a status check. Enabled migration backs up the original
job configuration, verifies the registered input fingerprint, adds a director
preference and restarts through video_resume. It does not change review authority
or global settings. It needs a connected host to service portrait_direct,
portrait_replan and motion_next. Reuse the original job ID. Keep the backup
private. Never replace the configuration of an active job or invalidate another
job's fingerprint by applying source changes while it is in progress.
