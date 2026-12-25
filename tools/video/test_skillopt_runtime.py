"""Hermetic tests of package identity and setup failure paths; no network."""
import os
from pathlib import Path
import subprocess
from tempfile import TemporaryDirectory
from unittest import TestCase
from unittest.mock import patch
import sys

import skillopt_runtime as rt


class Runtime(TestCase):
    def setUp(self):
        folder=TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.root=Path(folder.name)
        self.base=Path(rt.__file__).parent

    def test_wrong_build_rejected_before_import(self):
        for name in rt.PINS:
            path=self.root/name
            path.parent.mkdir()
            path.write_text("raise AssertionError('never import me')")
        with self.assertRaisesRegex(ValueError,"differs"):
            rt.verify_modules(self.root)

    def test_required_install_blocks_bad_interpreter(self):
        env=dict(os.environ,AF_SKILLOPT_MODE="required",AF_SKILLOPT_PYTHON="/missing/af/python")
        result=subprocess.run(["bash",self.base/"setup-skillopt.sh",self.root],env=env,
                              capture_output=True,timeout=10)
        self.assertNotEqual(result.returncode,0)
        self.assertEqual(result.stdout,b"")

    def test_unauthorized_cli_never_downloads_or_prints_auth(self):
        cli=self.root/"gh"
        cli.write_text('#!/bin/sh\ncase "$1" in\n--version) echo "gh version 2.0";;\nauth) echo private-auth-detail >&2; exit 1;;\n*) touch "$0.called";;\nesac\n')
        cli.chmod(0o700)
        env=dict(os.environ,AF_GITHUB_CLI=str(cli),AF_SKILLOPT_SOURCE="",AF_SKILLOPT_PYTHON="")
        result=subprocess.run(["bash",self.base/"setup-skillopt.sh",self.root],env=env,
                              capture_output=True,timeout=10)
        self.assertEqual(result.returncode,2)
        self.assertIn(b"authorization unavailable",result.stderr)
        self.assertNotIn(b"private-auth-detail",result.stderr)
        self.assertFalse((self.root/"gh.called").exists())

    def test_pack_content_and_commit(self):
        src=self.root/"repo"
        dest=self.root/"source"
        src.mkdir()
        def git(*args):
            return subprocess.check_output(["git","-c","user.name=Fixture","-c","user.email=test@localhost",
                                            *args],cwd=src,text=True).strip()
        git("init","-q")
        git("commit","--allow-empty","-qm","parent omitted from shallow source")
        for name in rt.PINS:
            path=src/"skillopt"/name
            path.parent.mkdir(parents=True)
            path.write_bytes(b"fixture")
        git("add",".")
        git("commit","-qm","fixture")
        commit=git("rev-parse","HEAD")
        tool=self.root/"pack-skillopt.sh"
        tool.write_bytes((self.base/tool.name).read_bytes())
        (self.root/"skillopt_runtime.py").write_text(f"print('{commit}')")
        subprocess.run(["bash",tool,src,dest],check=True)
        with self.assertRaisesRegex(ValueError,"commit"):
            rt.unpack(dest,self.root/"not-created")
        with patch.object(rt,"UPSTREAM",commit),patch.object(rt,"PINS",{k:rt.sha(b"fixture") for k in rt.PINS}):
            rt.unpack(dest,self.root/"clean")
            (dest/"skillopt.pack").write_bytes(b"damaged")
            with self.assertRaisesRegex(ValueError,"damaged"):
                rt.unpack(dest,self.root/"damaged")
