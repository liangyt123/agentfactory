"""Offline installer regression tests. No sudo, network or real package installs."""
import contextlib
import io
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import portrait_setup as setup


class Setup(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name).resolve()
        env = patch.dict(setup.ENV, {"PATH": "/bin"}, clear=True)
        env.start()
        setup.ENV.update(HOME=str(self.root), USERPROFILE=str(self.root))
        self.addCleanup(env.stop)

    @patch("portrait_setup.needs_gh", return_value=True)
    @patch("portrait_setup.python_bin", return_value=None)
    @patch("portrait_setup.shutil.which", return_value=None)
    @patch("portrait_setup.os.access", return_value=False)
    @patch("portrait_setup.browser_bin", return_value="/chrome")
    def test_batch(self, *_):
        self.assertEqual(setup.packages(self.root), sorted([
            "gh", "python3-pip", "python3-venv", "ffmpeg", "fonts-noto-cjk",
            "npm", "golang-go", "coreutils", "git", "util-linux"]))

    @patch("portrait_setup.run", return_value=None)
    def test_optional_and_required(self, execute):
        errors, warnings = [], []
        setup.skillopt(self.root, errors, warnings)
        self.assertEqual((len(errors), len(warnings)), (0, 1))
        setup.ENV["AF_SKILLOPT_MODE"] = "required"
        setup.skillopt(self.root, errors, warnings)
        self.assertEqual(len(errors), 1)
        setup.ENV["AF_SKILLOPT_MODE"] = "off"
        self.assertEqual(setup.skillopt(self.root, errors, warnings), "disabled")
        self.assertEqual(execute.call_count, 2)

    @patch("portrait_setup.apt")
    @patch("portrait_setup.packages", return_value=[])
    @patch("portrait_setup.provision_python", return_value=False)
    @patch("portrait_setup.shutil.which", return_value="/bin/npm")
    @patch("portrait_setup.run", return_value=None)
    def test_aggregate_errors(self, execute, *_):
        out, err = io.StringIO(), io.StringIO()
        setup.ENV["PORTRAIT_FONT"] = str(self.root/"absent")
        with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
            self.assertEqual(setup.install(self.root, None), 1)
        for item in ("Python", "Node", "PORTRAIT_FONT", "Chrome", "Go DAG"):
            self.assertIn(item, err.getvalue())
        self.assertEqual(out.getvalue(), "")
        self.assertTrue(any("node@22" in call.args for call in execute.call_args_list))
        self.assertFalse((self.root/"portrait").exists())

    def test_publish(self):
        video = self.root/"sample.mp4"
        video.write_bytes(b"input")
        out = io.StringIO()
        settings = dict(PORTRAIT_FONT="/a b/font", HYPERFRAMES_BROWSER_PATH="/chrome",
                        AF_SKILLOPT_PYTHON="disabled")
        with contextlib.redirect_stdout(out):
            setup.publish(self.root, self.root, [video, video], settings, "/node/bin")
        server = json.loads(out.getvalue())["mcp"]["servers"]["agentfactory-video"]
        self.assertTrue(server["environment"]["PATH"].startswith("/node/bin"))
        self.assertEqual(server["environment"]["PORTRAIT_FONT"], "/a b/font")
        cfg = json.loads(Path(server["command"][-1]).read_text())
        self.assertNotIn("profile", cfg["templates"]["rabbit"])
        self.assertFalse((self.root/"portrait").exists())
        setup.write_launcher(self.root, settings, "/node/bin")
        self.assertIn("export PORTRAIT_FONT='/a b/font'", (self.root/"portrait").read_text())

    @patch("portrait_setup.apt")
    @patch("portrait_setup.packages", return_value=[])
    @patch("portrait_setup.provision_python", return_value=True)
    @patch("portrait_setup.shutil.which", return_value="/bin/node")
    @patch("portrait_setup.chrome", return_value="/chrome")
    @patch("portrait_setup.node_ok", side_effect=[False, True])
    @patch("portrait_setup.run")
    @patch("portrait_setup.animation_ready", return_value=True)
    def test_existing_runtime_rechecked(self, animation, execute, *_):
        def fake(*cmd, **kw):
            if "--version" in cmd:
                return "0.10.30"
            return "" if kw.get("capture") else True
        execute.side_effect = fake
        font = self.root/"font"
        font.write_bytes(b"x")
        setup.ENV.update(PORTRAIT_FONT=str(font), AF_SKILLOPT_MODE="off")
        (self.root/"portrait").write_text("stale")
        with contextlib.redirect_stdout(io.StringIO()), contextlib.redirect_stderr(io.StringIO()):
            setup.install(self.root, None)
        self.assertIn("export AF_PORTRAIT_DAG", (self.root/"portrait").read_text())
        self.assertTrue(any("node@22" in call.args for call in execute.call_args_list))
        self.assertTrue(any("build" in call.args for call in execute.call_args_list))

    def test_input_combinations(self):
        video = self.root/"sample.mp4"
        video.write_bytes(b"input")
        draft = self.root/"原稿 1.txt"
        draft.write_text("口播", encoding="utf8")
        profile = self.root/"profile.json"
        profile.write_text("{}")

        def provision(runtime, private, files, **options):
            setup.publish(self.root, self.root, files, {}, "/bin", **options)

        for flags, has_script, has_profile in [
            ([], False, False), (["--script", draft], True, False),
            (["--profile", profile], False, True),
            (["--script", draft, "--profile", profile], True, True),
            ([profile, draft], True, True), ([profile, "--script", draft], True, True)
        ]:
            out = io.StringIO()
            argv = list(map(str, ["setup", "--mcp", video, video, *flags]))
            with self.subTest(flags=flags), patch("sys.argv", argv), patch.object(
                    setup, "configure", side_effect=provision), contextlib.redirect_stdout(out):
                setup.main()
                server = json.loads(out.getvalue())["mcp"]["servers"]["agentfactory-video"]
                config = json.loads(Path(server["command"][-1]).read_text(encoding="utf8"))
                self.assertEqual(config["templates"]["rabbit"].get("profile"),
                                 str(profile.resolve()) if has_profile else None)
                self.assertEqual(config.get("paired_scripts"), {"clip":"original"} if has_script else None)
                if has_script:
                    self.assertEqual(config["scripts"]["original"], str(draft.resolve()))

    def test_duplicate_inputs(self):
        for flags in (["p", "--profile", "q"], ["--script", "a", "--script", "b"]):
            with patch("sys.argv", ["setup", "--mcp", "a", "b", *flags]), patch.object(
                    setup, "configure") as install, contextlib.redirect_stderr(io.StringIO()):
                with self.assertRaises(SystemExit):
                    setup.main()
                install.assert_not_called()

    @patch("portrait_setup.run")
    def test_warm_dependencies_and_invalidation(self, execute):
        modules = self.root/"node_modules"
        (modules/".bin").mkdir(parents=True)
        (modules/".bin/hyperframes").touch()
        for name in ("package.json", "package-lock.json"):
            (self.root/name).write_text("{}")
        (self.root/"bin").mkdir()
        (self.root/"bin/python").touch()
        def fake(*args, **kw):
            if "--version" in args:
                return "0.10.30"
            return "" if kw.get("capture") else True
        execute.side_effect = fake
        self.assertTrue(setup.animation_ready(self.root))
        execute.reset_mock()
        self.assertTrue(setup.animation_ready(self.root))
        self.assertTrue(setup.environment(self.root, "requirements-mcp.txt"))
        self.assertTrue(setup.hyperframes_ready(self.root))
        self.assertFalse(any("ci" in c.args or "install" in c.args for c in execute.call_args_list))
        (self.root/"package-lock.json").write_text("changed")
        self.assertTrue(setup.animation_ready(self.root))
        self.assertEqual(sum("ci" in c.args for c in execute.call_args_list), 1)

    @patch("portrait_setup.run", return_value=None)
    def test_optional_failure_retry(self, execute):
        for _ in range(2):
            self.assertEqual(setup.skillopt(self.root, [], []), "unavailable")
        self.assertEqual(execute.call_count, 1)
        setup.ENV["AF_SKILLOPT_MODE"] = "required"
        execute.return_value = "/worker"
        self.assertEqual(setup.skillopt(self.root, [], []), "/worker")
        self.assertFalse((self.root/".skillopt-unavailable").exists())

    @patch("portrait_setup.run", side_effect=AssertionError("external command"))
    @patch("portrait_setup.install", side_effect=AssertionError("unexpected install"))
    def test_run_without_runtime_never_installs(self, install, run):
        with patch("sys.argv", ["setup", "--mcp", "a", "b"]), contextlib.redirect_stderr(io.StringIO()) as err:
            self.assertEqual(setup.main(), 1)
        self.assertIn("--install-mcp", err.getvalue())
        self.assertIn("Unreadable input", err.getvalue())

    @patch("portrait_setup.install")
    def test_install_without_inputs(self, install):
        with patch("sys.argv", ["setup", "--install-mcp"]):
            setup.main()
        install.assert_called_once()
        self.assertEqual(install.call_args.args[1].name, "video-mcp")

    @patch("portrait_setup.run", side_effect=AssertionError("external command"))
    @patch("portrait_setup.shutil.which", return_value="/bin/tool")
    def test_registered_runtime_offline(self, which, run):
        private = self.root/"private"
        private.mkdir(mode=0o700)
        for path in (private/"mcp-env/bin/python", self.root/"venv/bin/python",
                     self.root/"portrait-dag", self.root/"node_modules/.bin/hyperframes"):
            path.parent.mkdir(parents=True, exist_ok=True)
            path.touch(mode=0o700)
        video = self.root/"test.mp4"
        video.touch(mode=0o700)
        env = dict(AF_PORTRAIT_RUNTIME=str(self.root), HYPERFRAMES_BROWSER_PATH=str(video),
                   PORTRAIT_FONT=str(video))
        (private/"runtime.json").write_text(json.dumps(dict(root=str(setup.ROOT), settings=env, prefix="/bin")))
        with patch.object(setup.os, "access", return_value=True), contextlib.redirect_stdout(io.StringIO()) as out:
            setup.configure(self.root, private, [video, video])
        self.assertIn("agentfactory-video", json.loads(out.getvalue())["mcp"]["servers"])
        self.assertFalse((self.root/"portrait").exists())

    @patch("portrait_mcp.launch")
    @patch("portrait_setup.run", side_effect=AssertionError("external command"))
    @patch("portrait_setup.shutil.which", return_value="/bin/tool")
    def test_reusable_server(self, which, run, launch):
        from video_mcp import load_host, call_host, tool_catalog
        from portrait_mcp import read
        private = self.root/"private"
        private.mkdir(mode=0o700)
        inputs = self.root/"media"
        inputs.mkdir()
        source, ref, draft = [inputs/name for name in ("口播 1.mp4", "下载.mp4", "原稿.txt")]
        for path in (source, ref, draft):
            path.write_text(path.name, encoding="utf8")
        env = dict(AF_PORTRAIT_RUNTIME=str(self.root), HYPERFRAMES_BROWSER_PATH=str(ref),
                   PORTRAIT_FONT=str(ref))
        setup.ENV.update(AF_PORTRAIT_HOME=str(private), AF_PORTRAIT_RUNTIME=str(self.root))
        (private/"runtime.json").write_text(json.dumps(dict(root=str(setup.ROOT), settings=env, prefix="/bin")))
        for path in (private/"mcp-env/bin/python", self.root/"venv/bin/python",
                     self.root/"portrait-dag", self.root/"node_modules/.bin/hyperframes"):
            path.parent.mkdir(parents=True, exist_ok=True)
            path.touch(mode=0o700)
        with patch("sys.argv", ["setup","--mcp","--allow-dir",str(inputs)]), contextlib.redirect_stdout(io.StringIO()) as out:
            setup.main()
        server = json.loads(out.getvalue())["mcp"]["servers"]["agentfactory-video"]
        which.return_value = None
        host = load_host(server["command"][-1])
        schema = next(t["inputSchema"] for t in tool_catalog(host.spec) if t["name"]=="video_start")
        self.assertEqual(schema["required"], ["narration_path","reference_path"])
        args = dict(narration_path=str(source),reference_path=str(ref),script_path=str(draft))
        first = call_host(host,"video_start",args)["result"]
        self.assertTrue(call_host(host,"video_start",args)["result"]["reused"])
        self.assertEqual(read(host.root/first["job_id"]/"config.json")["manuscript"],draft.name)
        other = inputs/"next.mp4"
        other.write_bytes(b"other")
        second = call_host(host,"video_start",dict(narration_path=str(other),reference_path=str(ref)))["result"]
        self.assertNotEqual(first["job_id"],second["job_id"])
        self.assertNotIn("manuscript",read(host.root/second["job_id"]/"config.json"))
        outside = self.root/"outside.txt"
        outside.write_text("private")
        for invalid in (dict(script_path=str(inputs/".."/outside.name)), dict(script_path=str(ref)),
                        dict(reference_path="relative.mp4"), dict(upload_id="clip")):
            self.assertIn("error",call_host(host,"video_start",dict(args,**invalid)))
        self.assertEqual(launch.call_count,2)

    @patch("portrait_setup.browser_bin", return_value=None)
    @patch("portrait_setup.shutil.which", return_value="/bin/npm")
    @patch("portrait_setup.run")
    def test_recover_partial_chrome_and_reuse(self, execute, *_):
        build = Path("chrome/linux-159.0.8154.112/chrome-linux64")
        partial = self.root/"browsers"/build
        partial.mkdir(parents=True)
        (partial/"partial").touch()
        def fake(*args, **kwargs):
            if args[0] == "npm":
                # The downloader opens the archive before it creates the build.
                archive = Path(args[-1])/"chrome/159.0.8154.112-chrome-linux64.zip"
                with archive.open("xb") as stream:
                    stream.write(b"fixture")
                dest = Path(args[-1])/build
                self.assertFalse(dest.exists())
                dest.mkdir(parents=True)
                (dest/"chrome").write_bytes(b"complete")
                (dest/"resources.pak").touch()
                return True
            return "Chrome 159" if Path(args[0]).read_bytes() == b"complete" else None
        execute.side_effect = fake
        browser = Path(setup.chrome(self.root))
        self.assertTrue((partial/"partial").exists())
        self.assertTrue((browser.parent/"resources.pak").exists())
        self.assertEqual(setup.chrome(self.root), str(browser))
        self.assertEqual(sum(c.args[0]=="npm" for c in execute.call_args_list), 1)

    @patch("portrait_setup.browser_bin", return_value=None)
    @patch("portrait_setup.shutil.which", return_value="/bin/npm")
    @patch("portrait_setup.run")
    def test_failed_chrome_not_published(self, execute, *_):
        def interrupted(*args, **kwargs):
            partial = Path(args[-1])/"chrome/linux-159/chrome-linux64"
            partial.mkdir(parents=True)
            (partial/"chrome").touch()
            return None
        execute.side_effect = interrupted
        self.assertIsNone(setup.chrome(self.root))
        self.assertFalse(list((self.root/"browsers").rglob("chrome-linux64")))
