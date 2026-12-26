# Independent template review for future jobs

Use the original MCP runtime environment and a trusted StepHarbor checkout with
the opencode-subagent capability. From the AgentFactory root run

```sh
"$AF_PORTRAIT_HOME/mcp-env/bin/python" tools/review/configure.py \
  "$ORIGINAL_HOST_JSON" "$STEPHARBOR_ROOT"
```

The command exercises the installed OpenCode CLI on a randomized four-second
FFmpeg sample. This checks tool-assisted audiovisual analysis, not model-native
media support or full film coverage. A failure leaves the original host intact.
Success prints the absolute path of a new private host.json with a separate
content-named Python zip application. Only the selected plugin and review policy
are bundled. Use this path as the --config argument of a new video_mcp.py
instance with the existing MCP runtime environment. Keep existing hosts and all
job snapshots unchanged. Do not switch a running job. The new host inherits
the original input roots and private workspace. Retain the bundle until every
dependent job finishes. To revert for future jobs use the original host path.

The OpenCode CLI and its configured model and tools must be trusted to access
the reference and manifests. Use only an authorized provider. Child isolation
is contextual and the ticket binds a response, not a security sandbox. Final
movie review remains separately configured. The existing learning pipeline
validates evidence after the review. A blocked response is never a pass.

Run the integration tests with the framework plugin on PYTHONPATH.

```sh
PYTHONPATH="$STEPHARBOR_ROOT/plugins/harness" python3 -m unittest discover -s tools/review
```

New host bundles enable live status under progress/ next to their host.json.
From that host directory run the following in a separate WSL terminal.

```sh
watch -n 2 'ls -t progress/*.json | head -5 | xargs -r -n1 python3 -m json.tool'
```

Each file tracks one invocation. Check updated_at and pid for a stale monitor.
reply_present_waiting_exit means the reply path exists while the CLI is running.
completed reports transport success only. Use video_status for the actual job.
Previous jobs retain their original command and do not emit these snapshots.
