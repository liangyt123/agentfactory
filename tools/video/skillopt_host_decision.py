"""The native SkillOpt analyst's text step over AgentFactory's host file envelope."""
import hashlib
import json
import os
from pathlib import Path
import re
import stat
import tempfile
from unittest.mock import patch

PURPOSE = "skillopt-editorial-reflection"
REQUEST = "agentfactory.external-decision-request/v1"
RESPONSE = "agentfactory.external-decision-response/v1"
LIMIT = 96 * 1024


def encode(obj):
    return (json.dumps(obj, ensure_ascii=False, indent=2) + "\n").encode()


def digest(data):
    return hashlib.sha256(data).hexdigest()


def fail_duplicate(pairs):
    out = {}
    for key, value in pairs:
        if key in out:
            raise ValueError("duplicate field in decision response")
        out[key] = value
    return out


def read_packet(path):
    if not stat.S_ISREG(path.lstat().st_mode):
        raise ValueError("decision packet must be a regular file")
    with path.open("rb") as f:
        b = f.read(LIMIT + 1)
    if not 0 < len(b) <= LIMIT:
        raise ValueError("decision packet is empty or exceeds its bound")
    return b


def write_once(path, raw):
    if len(raw) > LIMIT:
        raise ValueError("decision packet exceeds its bound")
    fd, name = tempfile.mkstemp(dir=path.parent, prefix=".skillopt-")
    try:
        with os.fdopen(fd, "wb") as f:
            f.write(raw)
            f.flush()
            os.fsync(f.fileno())
        os.link(name, path)
    finally:
        os.unlink(name)


def obj(required, properties):
    return dict(type="object", required=required, properties=properties, additionalProperties=False)


SHAPE = obj(["patch"], {"patch": obj(["reasoning", "edits"], {
    "reasoning": {"type": "string", "maxLength": 1200},
    "edits": {
        "type": "array", "maxItems": 1,
        "items": obj(["op", "content"], {
            "op": {"type": "string", "enum": ["append"]},
            "content": {"type": "string", "minLength": 5, "maxLength": 800},
        }),
    },
})})


class HostDecision:
    """One digest-bound request per private directory; rerun after response.json."""
    def __init__(self, directory):
        self.directory = Path(directory).absolute()
        if not re.fullmatch(r"[a-z0-9][a-z0-9-]{0,95}", self.directory.name):
            raise ValueError("invalid decision directory name")
        self.request = self.directory / "request.json"
        self.response = self.directory / "response.json"
        self.pending = False

    def exchange(self, system, user):
        self.directory.mkdir(mode=0o700, exist_ok=True)
        if self.directory.is_symlink() or (self.directory.stat().st_mode & 0o077):
            raise ValueError("host decision directory must be private and not a symlink")
        packet = dict(schema=REQUEST, id=self.directory.name, purpose=PURPOSE,
                      prompt=system+"\n\n--- TRAINING DATA ONLY ---\n"+user,
                      output_specification=dict(schema="agentfactory.go-output-shape/v1",
                                                shape=SHAPE, status="available",
                                                note="Planning advisory only; separate holdout and render review required."))
        raw = encode(packet)
        try:
            write_once(self.request, raw)
        except FileExistsError:
            if read_packet(self.request) != raw:
                raise ValueError("request changed; use a new decision directory")
        try:
            value = json.loads(read_packet(self.response), object_pairs_hook=fail_duplicate)
        except FileNotFoundError:
            self.pending = True
            # End this upstream invocation without an edit. The adapter reports
            # pending separately; it never treats the sentinel as a real answer.
            return '{"patch":{"reasoning":"","edits":[]}}', {}
        if (not isinstance(value, dict) or set(value) != {"schema", "request_sha256", "reviewer", "result"}
                or value["schema"] != RESPONSE or value["request_sha256"] != digest(raw)
                or not isinstance(value["reviewer"], str) or not 0 < len(value["reviewer"].strip()) <= 128):
            raise ValueError("host response does not bind this request")
        result = value["result"]
        p = result.get("patch") if isinstance(result, dict) else None
        if (not isinstance(p, dict) or set(result) != {"patch"} or set(p) != {"reasoning", "edits"}
                or not isinstance(p["reasoning"], str) or len(p["reasoning"]) > 1200
                or not isinstance(p["edits"], list) or len(p["edits"]) > 1):
            raise ValueError("invalid host advisory patch shape")
        for e in p["edits"]:
            if (not isinstance(e, dict) or set(e) != {"op", "content"} or e["op"] != "append"
                    or not isinstance(e["content"], str) or not 5 <= len(e["content"]) <= 800):
                raise ValueError("invalid host advisory edit")
        return encode(result).decode(), {}

    def reflect(self, module, *args, **kwargs):
        calls, errors = 0, []

        def transport(*, system, user, **_):
            nonlocal calls
            calls += 1
            try:
                if calls != 1:
                    raise ValueError("expected exactly one native analyst request")
                return self.exchange(system, user)
            except (OSError, ValueError) as exc:
                # Upstream catches transport exceptions. Preserve the failure
                # separately without letting it fall back or issue a retry.
                errors.append(exc)
                return '{"patch":{"reasoning":"","edits":[]}}', {}

        # This CLI runs a single analyst in a dedicated process. Restore the
        # upstream transport afterwards. No hosted/local backend is invoked.
        with patch.object(module, "chat_optimizer", transport):
            result = module.run_error_analyst_minibatch(*args, **kwargs)
        if errors:
            raise errors[0]
        if calls != 1:
            raise ValueError("native SkillOpt did not issue an analyst request")
        return result
