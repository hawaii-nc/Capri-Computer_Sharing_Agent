"""Builds dist/CapriSetup.exe. Run with the project's Python:  .venv\\Scripts\\python.exe capri-setup\\build.py"""
import os, shutil, subprocess, sys, zipfile
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parent
PYTHON = Path(sys.base_prefix).resolve()
SITE = ROOT / ".venv" / "Lib" / "site-packages"
# what Capri imports when it runs; test tools and this folder's own editable install stay behind
LIBS = ["aiohappyeyeballs", "aiohttp", "aiosignal", "attr", "attrs", "cffi", "cryptography", "frozenlist", "idna", "ifaddr",
        "multidict", "numpy", "PIL", "pillow", "propcache", "pycparser", "segno", "yarl", "zeroconf"]
SKIP_DIRS = {"__pycache__", "site-packages", "test", "tests", "idlelib", "turtledemo", "include", "Scripts"}
HOSTS = ["windows-amd64.exe", "darwin-arm64", "darwin-amd64", "linux-amd64", "linux-arm64"]


def files(top, skip):
    for folder, dirs, names in os.walk(top):
        dirs[:] = [d for d in dirs if d not in skip]
        for n in names:
            if not n.endswith((".pyc", ".pdb")):
                yield Path(folder) / n


def main():
    subprocess.run(["go", "build", "-trimpath", "-ldflags", "-s -w -H=windowsgui", "-o", str(ROOT / "dist" / "Capri-package.exe"), "."],
                   cwd=ROOT / "capri-app", check=True)
    with zipfile.ZipFile(HERE / "payload.zip", "w", zipfile.ZIP_DEFLATED, compresslevel=9) as z:
        z.write(ROOT / "dist" / "Capri-package.exe", "Capri.exe")
        z.write(HERE / "Uninstall.cmd", "Uninstall.cmd")
        for f in files(PYTHON, SKIP_DIRS):
            z.write(f, "python/" + f.relative_to(PYTHON).as_posix())
        for item in SITE.iterdir():
            name = item.name.split("-")[0]
            if name.removesuffix(".libs") not in LIBS and item.stem not in ("_cffi_backend",) and not item.name.startswith("_cffi_backend"):
                continue
            for f in ([item] if item.is_file() else files(item, {"__pycache__", "tests"})):
                if f.name != "direct_url.json":
                    z.write(f, "python/Lib/site-packages/" + f.relative_to(SITE).as_posix())
        pi = ROOT / "capri-pi" / "capri"
        for f in files(pi, {"__pycache__"}):
            z.write(f, "capri-pi/capri/" + f.relative_to(pi).as_posix())
        for h in HOSTS:
            z.write(ROOT / "dist" / f"capri-host-{h}", f"dist/capri-host-{h}")
    env = {**os.environ, "CGO_ENABLED": "0"}
    subprocess.run(["go", "build", "-trimpath", "-ldflags", "-s -w -H=windowsgui", "-o", str(ROOT / "dist" / "CapriSetup.exe"), "."], cwd=HERE, check=True, env=env)
    (HERE / "payload.zip").unlink()
    (ROOT / "dist" / "Capri-package.exe").unlink()
    print("built", ROOT / "dist" / "CapriSetup.exe", (ROOT / "dist" / "CapriSetup.exe").stat().st_size >> 20, "MB")


if __name__ == "__main__":
    main()
