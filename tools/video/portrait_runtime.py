"""Runtime discovery for the portrait entry point. Never install during a job."""
import json
import os
from pathlib import Path
import shutil
import subprocess as sp
import sys

BASE=Path(__file__).resolve().parent
VERSION="0.10.30"


def home():
    return Path(os.environ.get("AF_PORTRAIT_RUNTIME") or
                Path.home()/".local/share/agentfactory/portrait").resolve()


def installed():
    root=home()
    return root/("portrait.exe" if os.name=="nt" else "portrait")


def bootstrap():
    """Only the CLI can switch interpreters. Preserve the host's stdio."""
    launcher=installed()
    if os.name=="nt" and len(sys.argv)>1 and not sys.argv[1].startswith("-"):
        config=Path(sys.argv[1]).resolve()
        cfg=json.loads(config.read_bytes())
        if str(cfg.get("private","")).startswith("/"):
            return bridge(config,sys.argv[2:])
    if (os.name!="nt" and launcher.is_file() and os.access(launcher,os.X_OK)
            and not os.environ.get("AF_PORTRAIT_DAG")
            and os.environ.get("AF_PORTRAIT_BOOTSTRAPPED")!="1"):
        # Reject stale launchers pointing at another checkout.
        text=launcher.read_text(encoding="utf8")
        if str(BASE/"portrait_trial.py") in text and "AF_PORTRAIT_DAG" in text:
            os.environ["AF_PORTRAIT_BOOTSTRAPPED"]="1"
            os.execv(str(launcher),[str(launcher),*sys.argv[1:]])


def bridge(config,args):
    """Use Linux paths only with a Linux runtime. No shell interpolation."""
    cmd=["wsl.exe"]
    distro=os.environ.get("AF_PORTRAIT_DISTRO")
    if distro:
        cmd.extend(["-d",distro])
    cmd+=["--exec"]
    target=os.environ.get("AF_PORTRAIT_WSL_LAUNCHER","")
    try:
        def probe(*argv):
            return sp.run(cmd+list(argv),capture_output=True,timeout=12,check=True).stdout.decode().strip()
        if not target:
            target=probe("printenv","HOME")+"/.local/share/agentfactory/portrait/portrait"
        if not target.startswith("/"):
            raise ValueError("absolute Linux launcher required")
        path=probe("wslpath","-a",str(config))
        probe("test","-x",target)
        if "--resume" in args:
            i=args.index("--resume")+1
            if i<len(args) and not args[i].startswith("/"):
                args[i]=probe("wslpath","-a",str(Path(args[i]).resolve()))
        raise SystemExit(sp.call(cmd+[target,path,*args]))
    except (OSError,sp.SubprocessError,ValueError) as error:
        detail=((getattr(error,"stdout",None) or b"")+(getattr(error,"stderr",None) or b""))
        print(json.dumps(dict(status="runtime_blocked",release=False,provider="wsl",
            reason=detail.replace(b"\0",b"").decode(errors="replace")[-240:] or str(error),
            action="Check wsl.exe -l -v, AF_PORTRAIT_DISTRO and AF_PORTRAIT_WSL_LAUNCHER")))
        raise SystemExit(2)


def version(command,cwd=BASE):
    try:
        return sp.run(command,stdout=sp.PIPE,stderr=sp.DEVNULL,check=True,timeout=10,
                      cwd=cwd,text=True,env=dict(os.environ,HYPERFRAMES_TELEMETRY_DISABLED="1",
                                                DO_NOT_TRACK="1")).stdout.strip()
    except (OSError,sp.SubprocessError,UnicodeError):
        return ""


def inspect_runtime(mode,cfg,draft):
    missing=[name for name in ("ffmpeg","ffprobe") if not shutil.which(name)]
    result=dict(platform=sys.platform,missing=missing,renderer="none")
    if mode in ("voice","learn","resume","resumeVoice"):
        return result
    if cfg.get("draft_renderer") not in (None,"local","hyperframes"):
        raise ValueError("unknown draft renderer")
    native=[]
    node=shutil.which("node")
    v=version([node,"--version"]) if node else ""
    result["node"]=v
    major=v.lstrip("v").split(".")[0]
    if not major.isdigit() or int(major)<22:
        native.append("node>=22")
    if not node or version([node,"-e","require('@napi-rs/canvas').createCanvas(1,1);console.log('ok')"],
                           BASE/"animation")!="ok":
        native.append("@napi-rs/canvas")
    paths=[home()/"node_modules/.bin",BASE/"animation/node_modules/.bin"]
    candidates=[shutil.which("hyperframes",path=str(p)) for p in paths]+[shutil.which("hyperframes")]
    found_version=False
    for exe in dict.fromkeys(filter(None,candidates)):
        if version([exe,"--version"])==VERSION:
            found_version=True
            if not (Path(exe).resolve().parents[1]/"dist/vendor/npm/gsap@3.14.2/dist/gsap.min.js").is_file():
                continue
            result["binary"]=str(Path(exe).absolute())
            break
    else:
        native.append("gsap vendor" if found_version else "hyperframes@"+VERSION)
    browser=os.getenv("HYPERFRAMES_BROWSER_PATH") or shutil.which("chromium") or shutil.which("google-chrome")
    if not browser or not Path(browser).is_file() or not os.access(browser,os.X_OK):
        native.append("chrome/chromium")
    else:
        result["browser"]=browser
    if not shutil.which("pyftsubset"):
        native.append("pyftsubset")
    from portrait_hf import portrait_font
    try:
        font=portrait_font()
    except (OSError,RuntimeError,sp.SubprocessError):
        font=None
        native.append("NotoSansCJK-Bold.ttc or PORTRAIT_FONT")
    result.update(renderer="hyperframes",native_missing=native)
    if draft and (cfg.get("draft_renderer")=="local" or
                  (native and cfg.get("draft_renderer") is None)):
        from PIL import ImageFont
        local=cfg.get("preview_font") or font
        if not local and os.name=="nt":
            local=Path(os.environ.get("WINDIR","C:/Windows"))/"Fonts/msyhbd.ttc"
        try:
            if not local:
                raise OSError("font unavailable")
            path=Path(local).resolve(strict=True)
            ImageFont.truetype(str(path),24,index=cfg.get("preview_face",2 if path.name=="NotoSansCJK-Bold.ttc" else 0))
            result.update(renderer="local",preview_font=str(path))
        except (OSError,ValueError):
            missing.append("preview_font")
    else:
        missing.extend(native)
    if native:
        result["action"]="Run bash tools/video/setup-portrait.sh in the selected Linux checkout"
    return result
