"""Lets paired computers on other Wi-Fi reach Capri, over the owner's own private Tailscale network.

The network part is inside the host program (capri-host/tailnet.go), run here as a helper that passes connections to
Capri. Nothing is installed on this computer and nothing is opened to the internet."""
from __future__ import annotations

import asyncio
import json
import os
import subprocess
import sys
from pathlib import Path
from typing import Callable

from .wire import PORT


def helper() -> Path | None:
    if p := os.environ.get("CAPRI_HOST_EXE"):
        return Path(p)
    import platform
    arch = {"x86_64": "amd64", "amd64": "amd64", "aarch64": "arm64", "arm64": "arm64"}.get(platform.machine().lower(), "")
    kind = {"win32": "windows", "darwin": "darwin"}.get(sys.platform, "linux")
    p = Path(__file__).resolve().parents[2] / "dist" / f"capri-host-{kind}-{arch}{'.exe' if kind == 'windows' else ''}"
    return p if p.is_file() else None


def sign_in_link(url) -> str:
    """Only Tailscale's own sign-in page may become a button: a link can come from another computer."""
    allowed = os.environ.get("TS_CONTROL_URL", "").rstrip("/") or "https://login.tailscale.com"
    return url if isinstance(url, str) and len(url) < 300 and url.startswith(allowed + "/") else ""


class Away:
    def __init__(self, folder: Path, changed: Callable[[], None]):
        self.folder, self.changed = folder / "tailscale", changed
        self.status: dict = {"state": "off"}
        self.to = PORT
        self._task: asyncio.Task | None = None
        self._proc: asyncio.subprocess.Process | None = None

    @property
    def address(self) -> str:
        return f"{self.status['addr']}:{PORT}" if self.status.get("state") == "on" and self.status.get("addr") else ""

    def start(self, port: int) -> None:
        if self._task and not self._task.done():
            return
        if not helper():
            raise ValueError("The Capri host program is missing from the dist folder, so this can't start.")
        self.to = port
        self._task = asyncio.ensure_future(self._run())

    def _set(self, s: dict) -> None:
        if s != self.status:
            self.status = s
            self.changed()

    async def _run(self) -> None:
        while True:
            try:
                self._proc = p = await asyncio.create_subprocess_exec(
                    str(helper()), "-data", str(self.folder), "-gateway", f"127.0.0.1:{self.to}", stdin=asyncio.subprocess.PIPE,
                    stdout=asyncio.subprocess.PIPE, stderr=asyncio.subprocess.DEVNULL, creationflags=getattr(subprocess, "CREATE_NO_WINDOW", 0))
                while line := await p.stdout.readline():
                    try:
                        b = json.loads(line)
                    except ValueError:
                        continue
                    self._set({"state": str(b.get("state")), "url": sign_in_link(b.get("url")), "addr": str(b.get("addr") or ""),
                               "expires": int(b.get("expires") or 0), "error": str(b.get("error") or "")[:300]})
                await p.wait()
            except OSError as e:
                self._set({"state": "problem", "error": str(e)})
            await asyncio.sleep(10)
            self._set({"state": "starting"})

    async def stop(self, forget: bool = False) -> None:
        """Closing its input ends the helper. With forget it also signs this computer out of the network."""
        if self._task:
            self._task.cancel()
            await asyncio.gather(self._task, return_exceptions=True)
            self._task = None
        if (p := self._proc) and p.returncode is None:
            try:
                if forget:
                    p.stdin.write(b"forget\n")
                p.stdin.close()
                await asyncio.wait_for(p.wait(), 15)
            except (OSError, asyncio.TimeoutError):
                if p.returncode is None:
                    p.kill()
        self._proc = None
        self._set({"state": "off"})
