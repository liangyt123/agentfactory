"""Private, noninteractive reviewer transport. One isolated inference per decision."""
import hashlib
import json
from pathlib import Path
import secrets
import subprocess
from release_verified import checksum
from review_scope import AXES


class ReviewUnavailable(RuntimeError):
    """No usable host decision was received."""


class CommandReviewer:
    def __init__(self, command, timeout=1800):
        if (not isinstance(command, list) or not command or
                not all(isinstance(s, str) and s for s in command) or
                not Path(command[0]).is_absolute() or
                type(timeout) is not int or timeout <= 0):
            raise ValueError("trusted absolute reviewer command and timeout required")
        self.command = command
        self.timeout = timeout
        self.model = None

    def request(self, payload):
        payload["id"] = secrets.token_hex(24)
        try:
            proc = subprocess.run(self.command, input=json.dumps(payload).encode(),
                                  stdout=subprocess.PIPE, stderr=subprocess.DEVNULL,
                                  timeout=self.timeout, check=True, shell=False)
            reply = json.loads(proc.stdout)
        except (OSError, subprocess.SubprocessError, ValueError) as err:
            raise ReviewUnavailable("reviewer failed; delivery blocked") from err
        if not isinstance(reply, dict) or reply.get("id") != payload["id"]:
            raise ValueError("stale model reply")
        return reply

    def preflight(self):
        reply = self.request(dict(purpose="capabilities"))
        model = reply.get("model")
        required = {"script", "images", "continuous_av", "isolated_context"}
        if (not isinstance(model,str) or not model.strip() or
                not required.issubset(reply.get("capabilities", []))):
            raise ReviewUnavailable("missing full audiovisual review capability")
        self.model = model
        return self

    def __call__(self, purpose, prompt, images):
        if self.model is None:
            self.preflight()
        files = {}
        expected = {}
        if purpose in {"auto-"+r+"-av" for r in AXES}:
            req = json.loads(prompt)
            files = req.pop("files")
            required = {"candidate"}
            if purpose == "auto-template-av":
                required.add("reference")
            if images or set(files) != required or set(req["media"]) != required:
                raise ValueError("invalid AV scope")
            for name, path in files.items():
                pin = checksum(Path(path))
                if pin != req["media"][name]["sha"]:
                    raise ValueError("substituted media")
                expected[name] = dict(sha=pin, video_ms=req["media"][name]["ms"],
                                      audio=True, continuous=True)
            prompt = json.dumps(req, ensure_ascii=False)
        elif purpose == "auto-visual-review":
            if not 1 <= len(images) <= 16:
                raise ValueError("missing review sheets")
        elif purpose != "auto-script-review" or images:
            raise ValueError("invalid review purpose")
        pins = [hashlib.sha256(image.encode()).hexdigest() for image in images]
        reply = self.request(dict(purpose=purpose, model=self.model, prompt=prompt,
                                  images=images, files=files, fresh_context=True))
        if (reply.get("model") != self.model or reply.get("image_digests", []) != pins
                or reply.get("playback", {}) != expected
                or not isinstance(reply.get("result"), dict)):
            raise ValueError("incomplete or mismatched model evidence")
        return reply["result"]


class HostDisconnected(ReviewUnavailable):
    """The trusted JSON-lines channel closed before a reply."""


class HostReviewer(CommandReviewer):
    """Use the existing trusted function-call host, never the rendering process."""
    def __init__(self):
        self.model = None

    def request(self, payload):
        payload["id"] = secrets.token_hex(24)
        print(json.dumps(payload, ensure_ascii=False), flush=True)
        try:
            reply = json.loads(read_host_line())
        except EOFError as exc:
            raise HostDisconnected("review host disconnected") from exc
        except ValueError as exc:
            raise ReviewUnavailable("invalid review host reply") from exc
        if not isinstance(reply, dict) or reply.get("id") != payload["id"]:
            raise ValueError("stale host reply")
        return reply


def read_host_line(timeout=120):
    """A timed out CLI session must exit; resume in a fresh process."""
    from queue import Empty, Queue
    from threading import Thread
    responses = Queue(maxsize=1)

    def read():
        try:
            responses.put(input())
        except (EOFError, OSError) as exc:
            responses.put(exc)

    Thread(target=read, daemon=True).start()
    try:
        line = responses.get(timeout=timeout)
    except Empty as exc:
        raise HostDisconnected("review host timeout") from exc
    if isinstance(line, Exception):
        raise HostDisconnected("review host disconnected") from line
    return line
