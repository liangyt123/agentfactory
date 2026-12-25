"""Offline runtime selection and transport tests, without invoking developer tools."""
from pathlib import Path
from tempfile import TemporaryDirectory
import subprocess
import unittest
from unittest.mock import patch
import portrait_runtime as rt


def ready(fn):
    """Keep rendering doubles independent of workstation dependencies."""
    return patch("portrait_runtime.inspect_runtime",
                 new=lambda *args:dict(renderer="hyperframes",missing=[],native_missing=[]))(fn)


class Runtime(unittest.TestCase):
    def test_voice_does_not_require_node(self):
        with patch.object(rt,"version",side_effect=AssertionError):
            self.assertEqual(rt.inspect_runtime("voice",{},False)["renderer"],"none")

    def test_draft_fallback_and_strict_native(self):
        with TemporaryDirectory() as tmp, patch.object(rt,"version",return_value=""), patch(
                "portrait_hf.portrait_font",side_effect=RuntimeError),patch("PIL.ImageFont.truetype"):
            cfg=dict(preview_font=__file__)
            choice=rt.inspect_runtime("production",cfg,True)
            self.assertEqual(choice["renderer"],"local")
            self.assertIn("hyperframes@0.10.30",choice["native_missing"])
            strict=rt.inspect_runtime("production",dict(cfg,draft_renderer="hyperframes"),True)
            self.assertIn("node>=22",strict["missing"])
            from portrait_trial import produce
            with patch("portrait_input.source_task",side_effect=AssertionError):
                result=produce(dict(cfg,private=tmp,narration="never-open",draft_renderer="local"))
            self.assertEqual(result["status"],"runtime_blocked")
            self.assertFalse(result["release"])

    def test_pinned_install_without_path(self):
        with TemporaryDirectory() as tmp:
            root=Path(tmp)
            exe=root/"node_modules/.bin/hyperframes"
            exe.parent.mkdir(parents=True)
            exe.touch()
            vendor=root/"node_modules/dist/vendor/npm/gsap@3.14.2/dist/gsap.min.js"
            vendor.parent.mkdir(parents=True)
            vendor.touch()
            def which(tool,path=None):
                if tool=="hyperframes":
                    return str(exe) if path==str(exe.parent) else None
                return str(rt.sys.executable)
            with patch.object(rt,"home",return_value=root),patch.object(rt.shutil,"which",which),patch(
                    "portrait_hf.portrait_font",return_value=exe),patch.object(
                    rt,"version",side_effect=["v22.15.0","ok","0.10.30"]):
                result=rt.inspect_runtime("production",{},False)
            self.assertEqual(result["missing"],[])
            self.assertEqual(result["binary"],str(exe))

    def test_wsl_preserves_stdio_and_translates_config(self):
        with patch.dict(rt.os.environ,dict(AF_PORTRAIT_DISTRO="Ubuntu",AF_PORTRAIT_WSL_LAUNCHER="/opt/portrait")), patch.object(
                rt.sp,"run",side_effect=[subprocess.CompletedProcess([],0,b"/mnt/e/a b.json"),subprocess.CompletedProcess([],0,b"")]), patch.object(
                rt.sp,"call",return_value=0) as run,self.assertRaises(SystemExit):
            rt.bridge(Path("a b.json"),["--stdio"])
        run.assert_called_once_with(["wsl.exe","-d","Ubuntu","--exec","/opt/portrait","/mnt/e/a b.json","--stdio"])

    def test_no_scheduler_does_not_start_host(self):
        from portrait_trial import produce
        with TemporaryDirectory() as tmp,patch("portrait_pipeline.binary",side_effect=FileNotFoundError):
            result=produce(dict(private=tmp,narration="missing"),screen_host=self.fail)
        self.assertEqual(result["status"],"runtime_blocked")

    def test_wsl_denied_is_terminal(self):
        with patch.object(rt.sp,"run",side_effect=subprocess.CalledProcessError(
                1,"wsl",output=b"Wsl/E_ACCESSDENIED")),patch.object(rt.sp,"call") as run,patch(
                "builtins.print") as output,self.assertRaises(SystemExit):
            rt.bridge(Path("input.json"),[])
        run.assert_not_called()
        self.assertIn("E_ACCESSDENIED",output.call_args.args[0])
