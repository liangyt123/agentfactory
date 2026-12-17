# Optional original REA CLI and MCP only; no agent harness.
FROM node:22.23.4-bookworm-slim AS node
FROM python:3.12-slim-bookworm
COPY --from=node /usr/local/ /usr/local/
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates ffmpeg && rm -rf /var/lib/apt/lists/*
RUN npm install --global --engine-strict rea-agents@7.0.0 && rea --version
RUN pip install --no-cache-dir 'mcp==1.12.4' 'pydantic==2.11.7' 'pydantic-settings==2.10.1' 'httpx==0.28.1' numpy Pillow
WORKDIR /work
