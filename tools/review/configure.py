"""Create a separate MCP host config with a pinned StepHarbor reviewer."""
import argparse
import hashlib
import io
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import zipfile

ENTRY = """import json, sys
from pathlib import Path
from stepharbor_subagent import OpenCode
from template_policy import respond

base = Path(sys.argv[0]).resolve().parent
child = OpenCode(sys.argv[1], base, progress_dir=base / "progress")
print(json.dumps(respond(child, json.load(sys.stdin))))
"""


def configure(host, framework, cli):
    config = json.loads(host.read_bytes())
    portrait = config.setdefault("portrait", {})
    if config.get("workflow", "portrait") != "portrait" or "independent_template_review" in portrait:
        raise ValueError("Expected a portrait host without a configured reviewer")
    plugin = framework / "plugins/harness/stepharbor_subagent.py"
    policy = Path(__file__).with_name("template_policy.py")
    buf = io.BytesIO()
    with zipfile.ZipFile(buf, "w") as z:
        for name, content in (("__main__.py", ENTRY.encode()), (plugin.name, plugin.read_bytes()),
                              (policy.name, policy.read_bytes())):
            z.writestr(zipfile.ZipInfo(name), content)
    bundle = buf.getvalue()
    with tempfile.TemporaryDirectory(dir=host.parent) as tmp:
        path = Path(tmp) / (hashlib.sha256(bundle).hexdigest() + ".pyz")
        path.write_bytes(bundle)
        command = [sys.executable, str(path), str(cli)]
        probe = subprocess.run(command, input=b'{"purpose":"capabilities","id":"probe"}',
                               stdout=subprocess.PIPE, timeout=370, check=True)
        reply = json.loads(probe.stdout)
        required = {"script", "images", "continuous_av", "isolated_context"}
        if (reply.get("id") != "probe" or reply.get("blocked") or not reply.get("model")
                or not required.issubset(reply.get("capabilities", []))):
            raise RuntimeError(reply.get("blocked") or "Missing reviewer identity")
        destination = Path(tempfile.mkdtemp(prefix="review-", dir=host.parent))
        final = path.rename(destination / path.name)
        command[1] = str(final)
        portrait["independent_template_review"] = dict(command=command, timeout=1800)
        output = destination / "host.json"
        output.write_text(json.dumps(config, ensure_ascii=False), encoding="utf8")
        return output


if __name__ == "__main__":
    os.umask(0o077)
    parser = argparse.ArgumentParser()
    parser.add_argument("host", type=Path)
    parser.add_argument("framework", type=Path)
    args = parser.parse_args()
    executable = shutil.which("opencode")
    if not executable:
        parser.error("OpenCode missing on PATH")
    print(configure(args.host.resolve(strict=True), args.framework.resolve(strict=True),
                    Path(executable).absolute()))
