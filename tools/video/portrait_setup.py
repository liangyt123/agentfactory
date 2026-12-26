"""Linux/WSL installer. Run only at setup time, never from a production job."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import secrets
import shlex
import shutil
import subprocess
import sys
import tempfile

BASE = Path(__file__).resolve().parent
ROOT = BASE.parents[1]
FONT = "/usr/share/fonts/opentype/noto/NotoSansCJK-Bold.ttc"
ENV = os.environ


def log(*args):
    print(*args, file=sys.stderr, flush=True)


def run(*cmd, capture=False, diagnostics=False, cwd=ROOT, timeout=600):
    try:
        result = subprocess.run(list(map(str, cmd)), cwd=cwd, timeout=timeout,
                                stdout=subprocess.PIPE if capture else sys.stderr,
                                stderr=subprocess.PIPE if capture and not diagnostics else sys.stderr, text=True)
        if result.returncode == 0:
            return result.stdout.strip() if capture else True
    except (OSError, subprocess.TimeoutExpired) as exc:
        log(exc)
    return None


def version(command, args, pattern):
    value = run(command, *args, capture=True, timeout=30) or ""
    match = re.search(pattern, value)
    return tuple(map(int, match.groups())) if match else (0, 0)


def python_bin():
    for name in ("python3", "python3.13", "python3.12", "python3.11"):
        path = shutil.which(name)
        if path and (3, 11) <= version(path, ["-V"], r"Python (\d+)\.(\d+)") <= (3, 13):
            if run(path, "-c", "import venv,ensurepip", capture=True) is not None:
                return path


def node_ok():
    return version("node", ["-v"], r"^v(\d+)\.(\d+)") >= (22, 0)


def browser_bin():
    if ENV.get("HYPERFRAMES_BROWSER_PATH"):
        return ENV["HYPERFRAMES_BROWSER_PATH"]
    for name in ("chromium", "google-chrome", "chromium-browser", "google-chrome-stable"):
        if shutil.which(name):
            return shutil.which(name)


def skip_optional(runtime):
    return ((runtime/".skillopt-unavailable").is_file()
            and (ENV.get("AF_SKILLOPT_MODE") or "auto") == "auto"
            and not any(ENV.get(k) for k in ("AF_SKILLOPT_PYTHON", "AF_SKILLOPT_SOURCE", "AF_GITHUB_CLI")))


def needs_gh(runtime):
    if skip_optional(runtime):
        return False
    if ENV.get("AF_SKILLOPT_MODE") == "off" or any(ENV.get(k) for k in
            ("AF_SKILLOPT_PYTHON", "AF_SKILLOPT_SOURCE", "AF_GITHUB_CLI")):
        return False
    pin = run("python3", BASE/"skillopt_runtime.py", "pin", capture=True)
    return not (pin and (runtime/("skillopt-"+pin)/"bin/python").is_file())


def packages(runtime):
    missing = set()
    for tool, package in (("ffmpeg","ffmpeg"), ("ffprobe","ffmpeg"), ("flock","util-linux"),
                          ("timeout","coreutils"), ("npm","npm"), ("go","golang-go"),
                          ("git","git")):
        if not shutil.which(tool):
            missing.add(package)
    if not ENV.get("PORTRAIT_FONT") and not os.access(FONT, os.R_OK):
        missing.add("fonts-noto-cjk")
    if not python_bin() and not shutil.which("uv"):
        missing.update(["python3-venv", "python3-pip"])
    if not browser_bin() and not list((runtime/"browsers").glob("chrome/*/chrome-linux*/chrome")):
        missing.update(["libnss3", "libatk-bridge2.0-0", "libgbm1", "libxkbcommon0",
                        "libxcomposite1", "libxdamage1", "libxfixes3", "libxrandr2",
                        "libasound2", "libcups2", "libdrm2", "libpango-1.0-0", "libcairo2"])
    if not shutil.which("gh") and needs_gh(runtime):
        missing.add("gh")
    return sorted(missing)


def apt(items):
    if not items:
        return
    log("System packages:", *items)
    if not shutil.which("apt-get"):
        return
    prefix = [] if os.geteuid() == 0 else ["sudo"]
    if prefix and not shutil.which("sudo"):
        return
    if prefix and not sys.stdin.isatty():
        prefix.append("-n")
    if prefix and not run(*prefix, "-v"):
        return
    run(*prefix, "apt-get", "update")
    # A missing optional package must not block the other installs.
    available = []
    ENV["LC_MESSAGES"] = "C"
    for package in items:
        for name in (package, package+"t64"):
            policy = run("apt-cache", "policy", name, capture=True) or ""
            if re.search(r"Candidate: [0-9]", policy):
                available.append(name)
                break
    if available and not run(*prefix, "apt-get", "install", "-y", "--no-remove", *available):
        log("Package installation incomplete. Rechecking installed tools.")


def prepend(path):
    ENV["PATH"] = os.pathsep.join(dict.fromkeys([str(path)] + ENV["PATH"].split(os.pathsep)))


def provision_python(runtime):
    chosen = python_bin()
    if not chosen:
        uv = shutil.which("uv")
        if not uv:
            target = runtime/"bootstrap"
            if run("python3", "-m", "pip", "install", "--target", target, "uv"):
                uv = target/"bin/uv"
        if uv and run(uv, "python", "install", "3.13"):
            chosen = run(uv, "python", "find", "3.13", capture=True)
    if chosen:
        link = runtime/"tools/python3"
        chosen = Path(chosen).resolve()
        if link.is_symlink() and link.resolve() == chosen:
            return True
        if link.is_symlink():
            link.unlink()
        if not link.exists():
            link.symlink_to(Path(chosen).resolve())
        return True
    return False


def verified_env(interpreter, requirements):
    # pip check alone does not detect a completely missing top-level package.
    check = """
import sys
from importlib.metadata import version
from pathlib import Path
for line in Path(sys.argv[1]).read_text().splitlines():
    line = line.split('#', 1)[0].strip()
    if line:
        name, pin = line.split('==')
        if version(name) != pin:
            sys.exit(1)
"""
    return (interpreter.is_file() and
            run(interpreter, "-I", "-c", check, requirements, capture=True) is not None and
            run(interpreter, "-I", "-m", "pip", "check", capture=True) is not None)


def environment(folder, requirements):
    interpreter = folder/"bin/python"
    requirements = BASE/requirements
    if verified_env(interpreter, requirements):
        log("Reusing", folder)
        return True
    if not run("python3", "-m", "venv", "--upgrade" if interpreter.exists() else "--copies", folder):
        return False
    return (run(interpreter, "-m", "pip", "install", "-r", requirements)
            and run(interpreter, "-m", "pip", "check"))


def animation_ready(folder):
    marker = folder/"node_modules/.portrait-lock"
    digest = hashlib.sha256()
    for name in ("package.json", "package-lock.json"):
        digest.update((folder/name).read_bytes())
    pin = digest.hexdigest()
    def test():
        return run("node", "--test", *sorted(folder.glob("*.test.cjs")), cwd=folder)
    if (marker.is_file() and marker.read_bytes() == pin.encode()
            and run("npm", "ls", "--offline", "--depth=0", cwd=folder, capture=True) is not None
            and test()):
        log("Reusing animation dependencies")
        return True
    if not run("npm", "ci", "--prefix", folder, "--ignore-scripts", "--no-audit", "--no-fund") or not test():
        return False
    if marker.parent.is_dir():
        marker.write_bytes(pin.encode())
    return True


def hyperframes_ready(runtime):
    binary = runtime/"node_modules/.bin/hyperframes"
    if binary.is_file() and run(binary, "--version", capture=True) == "0.10.30":
        log("Reusing HyperFrames")
        return True
    return (run("npm", "install", "--prefix", runtime, "--no-audit", "--no-fund",
                "--save-exact", "hyperframes@0.10.30")
            and run(binary, "--version", capture=True) == "0.10.30")


def checked_chrome(cache):
    for binary in sorted(cache.glob("chrome/*/chrome-linux*/chrome"), reverse=True):
        if binary.is_file() and run(binary, "--version", capture=True):
            return binary


def chrome(runtime):
    browser = browser_bin()
    if browser and run(browser, "--version", capture=True):
        return browser
    if ENV.get("HYPERFRAMES_BROWSER_PATH"):
        log("Invalid HYPERFRAMES_BROWSER_PATH:", browser)
        return None
    cache = runtime/"browsers"
    existing = checked_chrome(cache)
    if existing:
        return str(existing)
    if not shutil.which("npm"):
        return None
    # Puppeteer refuses an existing build directory without its executable.
    # Install privately and publish the entire validated build by atomic rename.
    builds = cache/"chrome"
    builds.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(dir=cache, prefix=".install-") as tmp:
        stage = Path(tmp)
        # ZIP downloads go under the staging cache, not the published builds.
        (stage/"chrome").mkdir(mode=0o700)
        if not run("npm", "exec", "--yes", "--package=@puppeteer/browsers@2",
                   "--", "browsers", "install", "chrome@stable", "--path", stage):
            return None
        binary = checked_chrome(stage)
        if not binary:
            log("Chrome download incomplete or not runnable. Check Linux shared libraries.")
            return None
        build = binary.parents[1]
        destination = builds/(build.name + "-" + secrets.token_hex(6))
        build.rename(destination)
        return str(destination/binary.relative_to(build))


def skillopt(runtime, errors, warnings):
    mode = ENV.get("AF_SKILLOPT_MODE") or "auto"
    if mode == "off":
        return "disabled"
    if mode not in ("required", "auto"):
        errors.append("AF_SKILLOPT_MODE must be auto, required or off")
        return "unavailable"
    marker = runtime/".skillopt-unavailable"
    if skip_optional(runtime):
        warnings.append("SkillOpt previously unavailable. Retry with AF_SKILLOPT_MODE=required.")
        return "unavailable"
    worker = run("bash", BASE/"setup-skillopt.sh", runtime, capture=True, diagnostics=True)
    if worker:
        marker.unlink(missing_ok=True)
        return worker
    fatal = mode == "required" or ENV.get("AF_SKILLOPT_SOURCE") or ENV.get("AF_SKILLOPT_PYTHON")
    if not fatal:
        marker.touch()
    (errors if fatal else warnings).append(
        "SkillOpt: check gh auth status / gh auth login and Actions read access, "
        "or set AF_SKILLOPT_SOURCE / AF_SKILLOPT_PYTHON")
    return "unavailable"

def build_dag(runtime):
    # Go 1.21+ selects the toolchain from go.mod. Older distributions
    # can use the official Go downloader without replacing system Go.
    go = "go"
    current = version(go, ["version"], r"go version go(\d+)\.(\d+)")
    if (1, 16) <= current < (1, 21):
        wrapper = runtime/"tools/go1.25.0"
        if not wrapper.exists():
            if not run("env", "GOBIN="+str(runtime/"tools"), go, "install",
                       "golang.org/dl/go1.25.0@latest", cwd=runtime):
                return False
        if not run(wrapper, "version", capture=True) and not run(wrapper, "download"):
            return False
        go = wrapper
    return run(go, "build", "-mod=readonly", "-o", runtime/"portrait-dag", "./cmd/portrait-dag")


def install(runtime, private):
    errors, warnings = [], []
    if private:
        private.mkdir(mode=0o700, parents=True, exist_ok=True)
        if os.name != "nt" and private.stat().st_mode & 0o077:
            errors.append("AF_PORTRAIT_HOME must be private (0700): " + str(private))

    tools = runtime/"tools"
    tools.mkdir(parents=True, exist_ok=True)
    node_bin = runtime/"node_modules/.bin"
    if (node_bin/"node").exists():
        prepend(node_bin)
    if (tools/"python3").exists():
        prepend(tools)
    apt(packages(runtime))
    ready = provision_python(runtime)
    prepend(tools)
    if not ready:
        errors.append("Python 3.11–3.13 with venv required. Install uv or python3-venv.")
    if not node_ok() and shutil.which("npm"):
        run("npm", "install", "--prefix", runtime, "--no-audit", "--no-fund",
            "--save-exact", "node@22", "npm@10")
    prepend(node_bin)
    js = node_ok() and bool(run("npm", "--version", capture=True))
    if not js:
        errors.append("Node >=22 and npm required. Check npm registry access.")
    for tool in ("ffmpeg", "ffprobe", "flock", "timeout", "git"):
        if not shutil.which(tool):
            errors.append("Missing " + tool)
    font = ENV.get("PORTRAIT_FONT") or FONT
    if not Path(font).is_file() or not os.access(font, os.R_OK):
        errors.append("Install fonts-noto-cjk or set PORTRAIT_FONT to a readable font")
    browser = chrome(runtime)
    if not browser:
        errors.append("Chrome/Chromium unavailable. Set HYPERFRAMES_BROWSER_PATH.")
    ENV["GOWORK"] = "off"
    if not build_dag(runtime):
        errors.append("Go DAG build failed. Check Go >=1.25, module access and build log.")
    if ready:
        if not environment(runtime/"venv", "requirements-director.txt"):
            errors.append("Director environment: check pip installation log")
        if private and not private.stat().st_mode & 0o077:
            if not environment(private/"mcp-env", "requirements-mcp.txt"):
                errors.append("MCP environment: check pip installation log")
    if js:
        if not animation_ready(BASE/"animation"):
            errors.append("Animation dependency install or Node tests failed")
        if not hyperframes_ready(runtime):
            errors.append("HyperFrames 0.10.30 installation or version check failed")
    worker = skillopt(runtime, errors, warnings) if ready else "unavailable"
    for warning in warnings:
        log("WARNING:", warning)
    for problem in errors:
        log("ERROR:", problem)
    if errors:
        log("Setup incomplete:", len(errors), "blocking issue(s). Fix and rerun the same command.")
        return 1
    log("Ready: Python, Node, Go DAG, FFmpeg, font, browser, HyperFrames. SkillOpt:", worker)
    paths = [str(runtime/"venv/bin"), str(node_bin), str(tools), str(Path(shutil.which("node")).parent)]
    settings = dict(AF_PORTRAIT_DAG=str(runtime/"portrait-dag"), AF_PORTRAIT_RUNTIME=str(runtime),
                    PORTRAIT_FONT=str(Path(font).resolve()), HYPERFRAMES_BROWSER_PATH=browser,
                    AF_SKILLOPT_PYTHON=worker)
    prefix = os.pathsep.join(dict.fromkeys(paths))
    write_launcher(runtime, settings, prefix)
    if private:
        with tempfile.NamedTemporaryFile("w", dir=private, delete=False) as tmp:
            json.dump(dict(root=str(ROOT), settings=settings, prefix=prefix), tmp)
        os.replace(tmp.name, private/"runtime.json")
    print(runtime/"portrait")


def write_launcher(runtime, settings, prefix):
    launcher = runtime/"portrait"
    with tempfile.NamedTemporaryFile("w", dir=runtime, delete=False) as launcher_file:
        print("#!/usr/bin/env bash", file=launcher_file)
        for key, value in settings.items():
            print("export " + key + "=" + shlex.quote(value), file=launcher_file)
        print("export PATH=" + shlex.quote(prefix) + ':"$PATH"', file=launcher_file)
        print('if [[ "${1:-}" = --check-skillopt ]]; then', file=launcher_file)
        print('  [[ "$AF_SKILLOPT_PYTHON" = /* ]] || { echo "SkillOpt: $AF_SKILLOPT_PYTHON" >&2; exit 2; }', file=launcher_file)
        print('  exec "$AF_SKILLOPT_PYTHON" -E -s', shlex.quote(str(BASE/"skillopt_runtime.py")), "check", file=launcher_file)
        print("fi", file=launcher_file)
        print("exec python", shlex.quote(str(BASE/"portrait_trial.py")), '"$@"', file=launcher_file)
    os.chmod(launcher_file.name, 0o700)
    os.replace(launcher_file.name, launcher)


def configure(runtime, private, files, *, profile=None, script=None, roots=None):
    errors = []
    for path in [*files, profile, script]:
        if path is None:
            continue
        if not path.is_file() or not os.access(path, os.R_OK):
            errors.append("Unreadable input: " + str(path))
    if script:
        try:
            if not script.read_text(encoding="utf-8-sig").strip():
                errors.append("Empty manuscript: " + str(script))
        except UnicodeError:
            errors.append("Manuscript must be UTF-8 text: " + str(script))
        except OSError as exc:
            errors.append(str(exc))
    try:
        if os.name != "nt" and private.stat().st_mode & 0o077:
            raise ValueError("AF_PORTRAIT_HOME must be private (0700)")
        data = json.loads((private/"runtime.json").read_text())
        settings = data["settings"]
        prefix = data["prefix"]
        if data["root"] != str(ROOT) or settings["AF_PORTRAIT_RUNTIME"] != str(runtime):
            raise ValueError("Runtime belongs to another installation")
        for binary in (private/"mcp-env/bin/python", runtime/"venv/bin/python",
                       runtime/"portrait-dag", runtime/"node_modules/.bin/hyperframes",
                       Path(settings["HYPERFRAMES_BROWSER_PATH"])):
            if not binary.is_file() or not os.access(binary, os.X_OK):
                errors.append("Missing executable: " + str(binary))
        if not os.access(settings["PORTRAIT_FONT"], os.R_OK):
            errors.append("Missing font: " + settings["PORTRAIT_FONT"])
        for name in ("node", "ffmpeg", "ffprobe"):
            if not shutil.which(name, path=prefix + os.pathsep + ENV["PATH"]):
                errors.append("Missing " + name)
    except (OSError, ValueError, KeyError, TypeError) as exc:
        errors.append(str(exc))
    if errors:
        for message in errors:
            log("ERROR:", message)
        log("For missing runtime dependencies run: bash tools/video/setup-portrait.sh --install-mcp")
        return 1
    if roots:
        config = dict(workflow="portrait", root=str(private/"workspace"),
                      input_roots=[str(r) for r in roots], portrait=dict(allow_draft_preview=True),
                      worker_python=str(runtime/"venv/bin/python"))
        return emit_server(private, config, settings, prefix)
    return publish(runtime, private, files, settings, prefix, profile=profile, script=script)


def publish(runtime, private, files, settings, prefix, *, profile=None, script=None):
    source, reference = files
    with reference.open("rb") as stream:
        pin = hashlib.sha256()
        for chunk in iter(lambda: stream.read(1024*1024), b""):
            pin.update(chunk)
    template = dict(reference=str(reference), reference_sha256=pin.hexdigest())
    if profile:
        template["profile"] = str(profile)
    config = dict(workflow="portrait", root=str(private/"workspace"), uploads=dict(clip=str(source)),
                  templates=dict(rabbit=template), default_template="rabbit", portrait=dict(allow_draft_preview=True),
                  worker_python=str(runtime/"venv/bin/python"))
    if script:
        config.update(scripts=dict(original=str(script)), paired_scripts=dict(clip="original"))
    return emit_server(private, config, settings, prefix)


def emit_server(private, config, settings, prefix):
    if ENV.get("AF_ALLOW_PUBLIC_SEARCH") == "1":
        config.setdefault("portrait", {})["allow_public_search"] = True
    folder = private/secrets.token_hex(8)
    folder.mkdir(mode=0o700)
    path = folder/"host.json"
    path.write_text(json.dumps(config, ensure_ascii=False), encoding="utf8")
    cmd = [str(private/"mcp-env/bin/python"), str(BASE/"video_mcp.py"), "--config", str(path)]
    settings["PATH"] = os.pathsep.join(dict.fromkeys((prefix + os.pathsep + ENV["PATH"]).split(os.pathsep)))
    server = dict(type="local", command=cmd, codemode=False, cwd=str(ROOT), environment=settings)
    print(json.dumps({"mcp":{"servers":{"agentfactory-video":server}}}, ensure_ascii=False, indent=2))


def main():
    parser = argparse.ArgumentParser()
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--mcp", action="store_true")
    mode.add_argument("--install-mcp", action="store_true")
    parser.add_argument("paths", nargs="*")
    parser.add_argument("--allow-dir", action="append", help="approve an input directory for future jobs")
    parser.add_argument("--script", action="append", metavar="TEXT", help="UTF-8 manuscript for the narration")
    parser.add_argument("--profile", action="append", metavar="JSON", help="existing template profile")
    args = parser.parse_intermixed_args()
    if args.allow_dir:
        if not args.mcp or args.paths or args.script or args.profile:
            parser.error("--allow-dir requires run-portrait-mcp.sh without media arguments")
        roots = [Path(r).resolve() for r in args.allow_dir]
        if any(not Path(r).is_absolute() for r in args.allow_dir) or any(
                not r.is_dir() or r.parent == r for r in roots):
            parser.error("provide absolute input directories, not a filesystem root")
    if not args.mcp and (args.script or args.profile):
        parser.error("--script and --profile require setup-portrait-mcp.sh")
    home = Path.home()/".local/share/agentfactory"
    runtime = Path(ENV.get("AF_PORTRAIT_RUNTIME") or home/"portrait")
    if args.install_mcp:
        if args.paths:
            parser.error("--install-mcp takes no media inputs")
        return install(runtime.resolve(), Path(ENV.get("AF_PORTRAIT_HOME") or home/"video-mcp").resolve())
    if args.mcp:
        if args.allow_dir:
            private = Path(ENV.get("AF_PORTRAIT_HOME") or home/"video-mcp")
            return configure(runtime.resolve(), private.resolve(), [], roots=roots)
        if not 2 <= len(args.paths) <= 4:
            parser.error("narration.mp4 reference.mp4 [profile.json] [script.txt]")
        def optional(name, index):
            values = args.paths[index:index+1] + (getattr(args, name) or [])
            if len(values) > 1:
                parser.error("duplicate --" + name)
            return Path(values[0]).resolve() if values else None

        private = Path(ENV.get("AF_PORTRAIT_HOME") or home/"video-mcp")
        return configure(runtime.resolve(), private.resolve(), [Path(p).resolve() for p in args.paths[:2]],
                       profile=optional("profile", 2), script=optional("script", 3))
    if len(args.paths) > 1:
        parser.error("expected [runtime]")
    return install(Path(args.paths[0] if args.paths else runtime).resolve(), None)


if __name__ == "__main__":
    sys.exit(main())
