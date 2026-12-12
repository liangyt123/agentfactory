# Source pinned; the built image ID is pinned at execution time.
FROM python:3.12-slim
RUN apt-get update && apt-get install -y --no-install-recommends git ca-certificates curl ffmpeg \
    && rm -rf /var/lib/apt/lists/*
RUN pip install --no-cache-dir 'git+https://github.com/microsoft/FreeHand.git@67a968330f376e5b3791e2778caf27cd908c5781' numpy opencv-python-headless Pillow
RUN freehand --version
ENV FREEHAND_HOME=/freehand-home HOME=/tmp
WORKDIR /work
ENTRYPOINT ["freehand"]
