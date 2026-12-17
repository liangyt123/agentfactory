#!/usr/bin/env python3
"""Run a generator with only a chosen program, inputs and an output directory.

Linux user namespaces / bubblewrap are required. Reference and review media
are not mountable by path from the child; select inputs before running.
A successful exit is an isolation receipt, not an editorial acceptance.
"""
import argparse
import errno
import fcntl
import hashlib
import json
import os
from pathlib import Path
import re
import socket
import stat
import struct
import subprocess
import sys

FILE_ID = re.compile(r"[A-Za-z0-9][A-Za-z0-9_.-]{0,95}")


def file_sha(path):
    with path.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def exact_files(options):
    result = {}
    for x in options:
        key, sep, name = x.partition("=")
        if not sep or not FILE_ID.fullmatch(key) or key in result:
            raise ValueError("mount arguments must be unique simple-name=/path/file pairs")
        path = Path(name).resolve(strict=True)
        if not path.is_file():
            raise ValueError("a mount must name a regular file, not a directory")
        result[key] = path
    return result


def bring_up_verified_loopback():
    with open("/proc/net/dev", encoding="ascii") as f:
        interfaces = [line.split(":",1)[0].strip() for line in f.readlines()[2:]]
    with open("/proc/net/route", encoding="ascii") as f:
        routes = f.readlines()[1:]
    if interfaces != ["lo"] or any(line.strip() for line in routes):
        raise RuntimeError("not an isolated network namespace")
    with socket.socket(socket.AF_INET,socket.SOCK_DGRAM) as s:
        old = fcntl.ioctl(s,0x8913,struct.pack("16sh22x",b"lo",0))
        flags = struct.unpack_from("h",old,16)[0]
        fcntl.ioctl(s,0x8914,struct.pack("16sh22x",b"lo",flags|1))
    with socket.socket() as s:
        s.settimeout(.4)
        try:
            s.connect(("192.0.2.20",443))
        except OSError as exc:
            if exc.errno != errno.ENETUNREACH:
                raise
        else:
            raise RuntimeError("non-loopback access was not blocked")
    return os.readlink("/proc/self/ns/net")


def isolated(config):
    net = bring_up_verified_loopback()
    b = ["bwrap","--unshare-pid","--die-with-parent","--new-session",
         "--ro-bind","/usr","/usr","--symlink","usr/bin","/bin",
         "--symlink","usr/lib","/lib","--symlink","usr/lib64","/lib64",
         "--proc","/proc","--dev","/dev","--tmpfs","/tmp","--dir","/etc",
         "--dir","/in","--dir","/code","--chdir","/out","--clearenv",
         "--setenv","PATH","/runtime/bin:/usr/bin:/bin","--setenv","HOME","/tmp",
         "--setenv","PYTHONDONTWRITEBYTECODE","1","--setenv","OPENBLAS_NUM_THREADS","1",
         "--setenv","LC_ALL","C.UTF-8"]
    for d in ("/etc/fonts","/etc/ld.so.cache","/etc/alternatives"):
        if Path(d).exists():
            b += ["--ro-bind",d,d]
    if config["runtime"]:
        b += ["--ro-bind",config["runtime"],"/runtime"]
    b += ["--bind",config["out"],"/out"]
    for group, dest in (("code","/code"),("inputs","/in")):
        for key, filename in sorted(config[group].items()):
            b += ["--ro-bind",filename,f"{dest}/{key}"]
    py = "/runtime/bin/python3" if config["runtime"] else "/usr/bin/python3"
    test = ("import os,runpy,sys;"
            "assert all(not os.path.lexists(p) for p in ['/workspace','/home/agent','/mnt']),"
            "'shared source namespace was mounted';"
            "print('reference_free_mount_check=ok',flush=True);"
            "sys.path.insert(0,'/code');"
            "sys.argv=sys.argv[1:];runpy.run_path(sys.argv[0],run_name='__main__')")
    print(f"verified_network_namespace={net}",file=sys.stderr,flush=True)
    return subprocess.call(b+["--",py,"-B","-c",test,
                       f"/code/{config['main']}"]+config["argv"])


def main():
    if len(sys.argv)==3 and sys.argv[1]=="--inside":
        return isolated(json.loads(sys.argv[2]))
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("--code",action="append",default=[],required=True)
    p.add_argument("--input",action="append",default=[],required=True)
    p.add_argument("--main",required=True)
    p.add_argument("--runtime-prefix",type=Path)
    p.add_argument("--deny-sha",action="append",default=[])
    p.add_argument("--out",type=Path,required=True)
    p.add_argument("argv",nargs=argparse.REMAINDER)
    a=p.parse_args()
    try:
        code, inputs = exact_files(a.code),exact_files(a.input)
        if a.main not in code:
            raise ValueError("main was not allowlisted as code")
        # Do not bind an arbitrary user directory as a runtime. Only the installed
        # runtime prefix supplied by the trusted host, never a media/workspace tree.
        runtime = a.runtime_prefix.resolve(strict=True) if a.runtime_prefix else None
        runtime_root = Path("/opt/codex/runtimes").resolve()
        if runtime and (not runtime.is_relative_to(runtime_root) or
                        not (runtime/"bin/python3").is_file()):
            raise ValueError("runtime must be an installed Python prefix below /opt/codex/runtimes")
        out=a.out.resolve()
        out.mkdir(parents=True,exist_ok=True)
        if any(out.iterdir()):
            raise ValueError("output location must be new or empty")
        before={k:{name:file_sha(path) for name,path in group.items()}
                for k,group in (("code",code),("inputs",inputs))}
        if any(h in a.deny_sha for group in before.values() for h in group.values()):
            raise ValueError("a forbidden reference digest was selected")
        args=a.argv[1:] if a.argv and a.argv[0]=="--" else a.argv
        config=dict(code={x:str(v) for x,v in code.items()}, inputs={x:str(v) for x,v in inputs.items()},
                    out=str(out),runtime=str(runtime) if runtime else None,main=a.main,argv=args)
        proc=subprocess.run(["unshare","-Urn","--",sys.executable,str(Path(__file__).resolve()),
                             "--inside",json.dumps(config)],text=True,capture_output=True)
        after={k:{name:file_sha(path) for name,path in group.items()}
               for k,group in (("code",code),("inputs",inputs))}
        same=before==after
        isolated_ok="reference_free_mount_check=ok" in proc.stdout and "verified_network_namespace=" in proc.stderr
        outputs={}
        for item in out.rglob("*"):
            if stat.S_ISREG(item.lstat().st_mode):
                outputs[str(item.relative_to(out))]=file_sha(item)
        (out/"_sandbox-proof.json").write_text(json.dumps(
            dict(schema="agentfactory.reference-free-execution/v1",declared_sha256=before,
                 original_digest_denylist=a.deny_sha,isolation_asserted=isolated_ok,
                 read_only_mounts_unchanged=same,exit_code=proc.returncode,
                 outputs_sha256=outputs,scope="reference access isolation, not quality acceptance"),
            ensure_ascii=False,indent=2)+"\n",encoding="utf-8")
        print(proc.stdout,end="")
        print(proc.stderr,end="",file=sys.stderr)
        require_success=isolated_ok and same and proc.returncode==0
        return 0 if require_success else 1
    except (OSError,ValueError) as e:
        p.exit(1,f"isolation refused: {e}\n")


if __name__=="__main__":
    raise SystemExit(main())
