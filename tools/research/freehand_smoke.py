"""Exercise the real pinned FreeHand CLI without real credentials or internet.

The deterministic loopback model is a protocol fixture, NOT an AI benchmark.
The first reply asks the real harness to create a harmless marker with bash.
The second replies after seeing the tool result; the third resumes the session.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import subprocess
import tempfile
import threading
import shlex
import zipfile
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

from freehand_provider import parse_events


class Fixture(BaseHTTPRequestHandler):
    calls = 0
    command = "printf 'fixture evidence' > experiment.txt"

    def log_message(self, *args):
        pass

    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        assert self.path == "/v1/chat/completions", self.path
        assert self.headers["Authorization"] == "Bearer fixture-only"
        cls = type(self)
        cls.calls += 1
        k = cls.calls
        if k == 1:
            assert any(x.get("function", {}).get("name") == "bash" for x in body["tools"])
            delta = {"role": "assistant", "tool_calls": [{"index": 0, "id": "call_fixture",
                "type": "function", "function": {"name": "bash",
                "arguments": json.dumps({"command": cls.command})}}]}
            finish = "tool_calls"
        elif k == 2:
            assert any(m.get("role") == "tool" for m in body["messages"])
            delta = {"role": "assistant", "content": "Created the experiment marker."}
            finish = "stop"
        else:
            delta = {"role": "assistant", "content": "Resumed the same experiment."}
            finish = "stop"
        usage = {"prompt_tokens": 50, "completion_tokens": 10, "total_tokens": 60}
        if body.get("stream"):
            chunks = [{"choices": [{"index": 0, "delta": delta}]},
                      {"choices": [{"index": 0, "delta": {}, "finish_reason": finish}]},
                      {"choices": [], "usage": usage, "model": body["model"]}]
            payload = ("".join("data: " + json.dumps(x) + "\n\n" for x in chunks)
                       + "data: [DONE]\n\n").encode()
            content_type = "text/event-stream"
        else:
            if "tool_calls" in delta:
                for c in delta["tool_calls"]:
                    c.pop("index", None)
            payload = json.dumps({"model": body["model"], "usage": usage, "choices": [
                {"index": 0, "message": delta, "finish_reason": finish}]}).encode()
            content_type = "application/json"
        self.send_response(200)
        self.send_header("Content-Type", content_type)
        self.send_header("Content-Length", str(len(payload)))
        self.end_headers()
        self.wfile.write(payload)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--combined", action="store_true", help="exercise original REA and media MCP from a real agent shell")
    args = parser.parse_args()
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        home, work = root/"home", root/"work"
        home.mkdir()
        work.mkdir()
        (home/"config.json").write_text(json.dumps({"session_titles": "off", "max_turns": 8}))
        env = {**os.environ, "HOME": str(root), "FREEHAND_HOME": str(home),
               "FREEHAND_FIXTURE_KEY": "fixture-only"}
        if args.combined:
            from research_entrypoint import register
            os.environ["FREEHAND_HOME"] = str(home)
            os.environ["HOME"] = str(root)
            register()
            target = work/"fixture.zip"
            with zipfile.ZipFile(target, "w") as z:
                z.writestr("hello.txt", "public synthetic fixture")
            commands = [
                ["freehand", "mcp", "call", "rea", "open_binary", json.dumps({"path": str(target)})],
                ["freehand", "mcp", "call", "rea", "inspect_artifact", "{}"],
                ["freehand", "mcp", "call", "media", "inspect_video", json.dumps(
                    {"path": "/input/fixture.mp4", "start": 3, "end": 30, "step": 5})],
            ]
            Fixture.command = " && ".join(
                shlex.join(cmd) + " > " + name
                for cmd, name in zip(commands, ["open.json", "rea.json", "media.json"])
            ) + " && printf 'fixture evidence' > experiment.txt"
        server = ThreadingHTTPServer(("127.0.0.1", 0), Fixture)
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        try:
            def turn(flags, message, name, prior=None):
                p = subprocess.run(["freehand", *flags, "--json", "-p", "-"],
                                   input=message, text=True, capture_output=True, env=env,
                                   cwd=work, timeout=90)
                path = root/name
                path.write_text(p.stdout)
                if p.returncode:
                    raise RuntimeError(p.stderr[-4000:] + "\n" + p.stdout[-4000:])
                result = parse_events(path, prior)
                assert result["completed"], result
                return result
            first = turn(["--provider", "openai-chat", "--api-base",
                          f"http://127.0.0.1:{server.server_address[1]}/v1",
                          "--api-key-env", "FREEHAND_FIXTURE_KEY", "--model", "fixture"],
                         "Create the experiment marker.", "first.jsonl")
            assert (work/"experiment.txt").read_text() == "fixture evidence"
            if args.combined:
                rea = json.loads((work/"rea.json").read_text())
                media = json.loads((work/"media.json").read_text())
                assert rea.get("evidence_id") and "normalized_result" in rea
                assert media["schema"] == "agentfactory.media-observation/v1"
                assert [x["frame"] for x in media["samples"]] == [3,8,13,18,23,28]
                assert media["source_sha256"] == hashlib.sha256(Path("/input/fixture.mp4").read_bytes()).hexdigest()
                assert media["promotion_allowed"] is False
            assert first["event_counts"]["tool_start"] >= 1
            second = turn(["--resume", first["session_id"]], "Continue the experiment.",
                          "second.jsonl", first["session_id"])
            assert second["session_id"] == first["session_id"]
            assert Fixture.calls >= 3
            print(json.dumps({"actual_cli": True, "fixture_model": True, "tool_execution": True,
                              "resume": True, "combined_mcp": args.combined, "model_calls": Fixture.calls}))
        finally:
            server.shutdown()
            server.server_close()


if __name__ == "__main__":
    main()
