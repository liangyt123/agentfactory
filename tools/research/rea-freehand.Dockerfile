# Optional combined image. Original REA and FreeHand are unmodified.
FROM node:22.23.4-bookworm-slim AS node
FROM python:3.12-slim-bookworm
COPY --from=node /usr/local/ /usr/local/
RUN apt-get update && apt-get install -y --no-install-recommends git ca-certificates curl ffmpeg \
    && rm -rf /var/lib/apt/lists/*
RUN npm install --global --engine-strict rea-agents@7.0.0 && rea --version
RUN pip install --no-cache-dir 'git+https://github.com/microsoft/FreeHand.git@67a968330f376e5b3791e2778caf27cd908c5781' numpy opencv-python-headless Pillow 'mcp==1.12.4' 'pydantic==2.11.7' 'pydantic-settings==2.10.1' 'httpx==0.28.1'
COPY tools/research/media_observation.py tools/research/research_entrypoint.py /opt/agentfactory/
RUN python -c 'from mcp.server.fastmcp import FastMCP; FastMCP("build-smoke")' && freehand --version
ENV FREEHAND_HOME=/freehand-home HOME=/tmp
WORKDIR /work
ENTRYPOINT ["/usr/local/bin/python", "/opt/agentfactory/research_entrypoint.py"]
