"""Install an isolated, per-user macOS launch agent without editing existing jobs."""
import os
from pathlib import Path
import plistlib
import subprocess
import sys

os.umask(0o077)
directory = Path(__file__).resolve().parent
label = "org.yima.dot-wake"
target = Path.home() / "Library/LaunchAgents" / (label + ".plist")
env = {k: os.environ[k] for k in ("YIMA_ROOT","YIMA_GRANTS","YIMA_GMAIL_FROM","YIMA_DOT_TO")}
if sys.platform != "darwin" or directory.stat().st_mode & 0o077 or os.getuid() == 0:
    sys.exit("Run as the login user from a private macOS directory (0700)")
for k in ("YIMA_ROOT","YIMA_GRANTS"):
    if not Path(env[k]).is_absolute() or not Path(env[k]).is_dir():
        sys.exit("Check absolute directory paths")
job = dict(Label=label, ProgramArguments=["/usr/bin/python3","-B",str(directory/"dot.py")],
           RunAtLoad=True, KeepAlive=True, ThrottleInterval=30, Umask=0o077,
           EnvironmentVariables=env, StandardOutPath=str(directory/"dot.log"),
           StandardErrorPath=str(directory/"dot-error.log"))
target.parent.mkdir(exist_ok=True, parents=True)
with target.open("xb") as f:
    plistlib.dump(job,f)
subprocess.run(["launchctl","bootstrap","gui/"+str(os.getuid()),str(target)],check=True)
