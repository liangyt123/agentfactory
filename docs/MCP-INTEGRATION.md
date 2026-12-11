# AgentFactory × StepHarbor MCP execution

AgentFactory connects to operator-selected MCP servers. StepHarbor owns the
workflow runtime, durable DAG state, retries, dependency ordering and recovery.
The AgentFactory service registers each selected external tool as a typed
StepHarbor capability, then exposes one generic DAG binding through the existing
StepHarbor operator service.

There are two separate MCP directions:

1. AgentFactory is an MCP **client** of configured specialist servers.
2. The StepHarbor MCP bridge is an MCP **server** for the operator or coding
   agent. It forwards calls to the AgentFactory-registered StepHarbor service.

The MCP client adapter lives in AgentFactory, not in StepHarbor core. This
keeps the orchestration framework independent of external protocol clients;
the application owns its chosen integrations.

## 1. Configure the service

Go 1.25+ is required. Copy
[the example configuration](../examples/agentfactory-mcp.config.example.json)
to a private working file and replace the placeholders.

The service configuration contains:

- **listen**: literal loopback IP and port only.
- **service_token_env**: environment variable containing a 32-512 byte token.
- **storage**: explicitly choose **sqlite** or **memory**. SQLite is pure Go and does
  not require CGO. Memory loses graph state on process exit.
- **servers**: exact MCP transport, immutable operator revision, and connection
  settings.
- **tools**: explicit server/tool allowlist and the StepHarbor capability name.

Example HTTP server entry:

~~~json
{
  "name": "reviewed-search",
  "revision": "REPLACE_WITH_IMMUTABLE_SERVER_VERSION",
  "transport": "http",
  "endpoint": "https://mcp.example.org/mcp",
  "token_env": "REVIEWED_MCP_TOKEN"
}
~~~

For HTTP, HTTPS is required except for literal loopback IPs. Redirects are
disabled, credentials are sent only to the exact configured endpoint, and
responses are bounded. For stdio, **command** must be an absolute executable
path; arguments are passed directly without a shell, and only the named
environment variables are inherited. Do not place secrets in this JSON file.

Every server needs an operator-managed **revision**. Changing server behavior,
configuration, dependencies or permissions requires changing that revision.
The capability version also incorporates the selected tool's input schema.
The adapter rejects tools that do not advertise **readOnlyHint** or advertise a
destructive hint. MCP annotations are advisory, not a sandbox or proof of
safety: independently review the server, tool implementation and its actual
permissions before allowing it.

The initial adapter deliberately exposes read-only tools only. Training,
publishing, file-writing, code execution and other side-effecting tools are
not admitted as generic workflow capabilities. Supporting those safely needs
an explicit approval and durable external-effect/idempotency contract; do not
override the read-only check to make such a tool work.

## 2. Start AgentFactory's StepHarbor service

Generate a private service token and prepare the selected storage directory:

~~~sh
export AF_SERVICE_TOKEN="$(openssl rand -hex 32)"
mkdir -p data
go run ./cmd/agentfactory-service -config data/agentfactory-mcp.json
~~~

The example JSON is a template, not a ready-to-run server definition. Replace
its executable path, server revision and tool name with values from the actual
MCP server. The service fails closed if a server cannot connect, a configured
tool is not discovered, or a tool does not satisfy the read-only policy.

At startup AgentFactory:

1. Connects to every explicitly configured MCP server and discovers tools.
2. Registers only the configured tools as version-pinned StepHarbor
   capabilities.
3. Creates one typed DAG with **workflow.BindDAG**.
4. Exposes it with **service.RegisterGraph** and the authenticated
   **service.Handler**.
5. Starts the existing StepHarbor workers and serves only on loopback.

No second scheduler or queue is created. SQLite preserves graph checkpoints
across service restarts; Memory is suitable only for disposable local runs.
The service token is never read from a request body or a tool argument.

## 3. Expose the service through StepHarbor MCP

Build the MCP bridge from the same reviewed StepHarbor revision pinned in
AgentFactory's go.mod:

~~~sh
cd /path/to/stepharbor/plugins/mcp
go build -o stepharbor-mcp .
~~~

In another terminal, launch the bridge in its default stdio mode while the
AgentFactory service remains running:

~~~sh
STEPHARBOR_URL=http://127.0.0.1:8787 \
STEPHARBOR_TOKEN="$AF_SERVICE_TOKEN" \
./stepharbor-mcp
~~~

Configure the chosen MCP host to launch this executable using stdio. Supply
the token through a protected environment or local secret wrapper; do not
commit it to shared MCP configuration, logs or chat. The bridge is a separate
process and does not own workers or graph state.

For remote clients, use the StepHarbor bridge's authenticated Streamable HTTP
mode with its separate remote token and a TLS reverse proxy. Do not expose the
AgentFactory operator port **8787** publicly. Follow the StepHarbor MCP
deployment guide for proxy, tunnel and token boundaries. This setup does not
assume that every external client supports static bearer authentication.

## 4. Discover, validate and run a workflow

Use the StepHarbor MCP tools:

1. **list_workflows**
2. **describe_workflow** with capability **agentfactory-workflow**
3. Inspect **x-step-harbor-capabilities** for the allowlisted capability names,
   versions and input schemas.
4. **save_workflow_definition** with a new immutable workflow ID/version.
5. **compile_workflow_definition**
6. **validate_workflow_definition**
7. **submit_workflow_definition** with a fresh run ID.
8. **get_status**, **get_partial_result** and **get_result** to inspect progress.

A definition can reference only registered capability names and exact
capability versions. It cannot supply an endpoint, MCP tool name, executable,
shell command, package name or Go function. Definitions are immutable; publish
a change under a new workflow version. StepHarbor pins the graph binding so a
changed capability catalog cannot silently reinterpret an existing run.

For evidence-driven interaction, use the lower-level **create_graph**,
**append_nodes**, **get_partial_result** and **seal_graph** tools. Append only
new node IDs whose dependencies refer to earlier nodes. Inspect partial results
before deciding which work to add. Once sealed, the graph cannot be extended.
A disconnected MCP client does not cancel accepted work; reconcile the same
run ID. Explicit cancellation does not undo external effects.

## 5. Boundaries and current limitations

- The generic adapter supports MCP stdio and Streamable HTTP.
- Only explicitly allowlisted, read-only-hinted, non-destructive tools are
  registered. A hint is not a security guarantee.
- Top-level required fields, basic types and additional-property restrictions
  are checked before enqueue. The remote MCP server remains authoritative for
  full JSON Schema validation.
- Direct StepHarbor node outputs are limited to 64 KiB. Large tool results
  should be stored as immutable artifacts and represented by a small reference.
- Server revision strings are operator-managed pins, not hashes of remote
  executable code. Keep the actual server checkout/image/dependencies pinned.
- The generic MCP capability does not automatically map parent-node outputs
  into tool arguments. Use an application-owned typed adapter for explicit
  transformations.
- Side-effecting SkillOpt training, skill publication and game-file writes are
  intentionally not enabled by this first integration. Add them only after a
  reviewed approval and durable idempotency/effect-reconciliation contract.
- The service currently uses one local trust domain and one bearer token. It is
  not a multi-tenant gateway.

The existing gap-driven research command also reuses the shared MCP client
adapter. Its research results remain **external_unverified**; MCP transport
success is not source authentication, semantic verification or certification.
