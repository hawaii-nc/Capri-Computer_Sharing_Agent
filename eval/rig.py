"""Starts a real host app and a real Pi agent on this computer and drives both like their owners would.

Nothing is mocked except the owner's clicks (and, where a test says so, the Ollama server).
"""
from __future__ import annotations

import json
import os
import re
import shutil
import signal
import socket
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
_open = urllib.request.build_opener(urllib.request.ProxyHandler({}), urllib.request.HTTPCookieProcessor())


def free_port() -> int:
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


def until(fn, timeout=30.0, what="condition"):
    end = time.time() + timeout
    while time.time() < end:
        if r := fn():
            return r
        time.sleep(.05)
    raise TimeoutError(f"timed out waiting for {what}")


def host_binary() -> Path:
    out = Path(tempfile.gettempdir()) / "capri-host-under-test"
    subprocess.run(["go", "build", "-o", str(out), "."], cwd=ROOT / "capri-host", check=True)
    return out


class Host:
    def __init__(self, binary: Path, pi_port: int, model_url: str = "", home: Path | None = None):
        self.dir = Path(tempfile.mkdtemp(prefix="capri-e2e-host-"))
        cfg = {"addresses": [f"127.0.0.1:{pi_port}"], "model_url": model_url or "http://127.0.0.1:1"}
        (self.dir / "config.json").write_text(json.dumps(cfg))
        self.binary, self.env = binary, dict(os.environ, **({"HOME": str(home)} if home else {}))
        self.start()

    def start(self):
        self.p = subprocess.Popen([str(self.binary), "-data", str(self.dir), "-no-tray", "-no-open", "-no-mdns"], stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, env=self.env)
        for line in self.p.stdout:
            if m := re.search(r"(http://(\S+?)/)\?t=(\w+)", line):
                self.base, self.token = m[1], m[3]
                break
        else:
            raise RuntimeError("host did not start")

    def api(self, path, body=None, headers=None):
        h = {"Cookie": f"capri={self.token}", "Origin": self.base.rstrip("/"), "X-Capri": "1", "Content-Type": "application/json", **(headers or {})}
        r = urllib.request.Request(self.base + path, data=None if body is None else json.dumps(body).encode(), headers=h)
        with _open.open(r, timeout=30) as f:
            return json.load(f)

    def do(self, action, **k):
        return self.api("api/do", {"action": action, **k})

    def state(self):
        return self.api("api/state")

    def approve(self, folder="", reconnect=False, tier="container", timeout=60, **limits):
        """Press Allow with exactly what was asked for, plus overrides."""
        p = until(lambda: self.state()["pending"], timeout, "a permission request")
        lim = {**p["req"]["limits"], "tier": tier, **limits}
        self.do("decide", decision={"id": p["id"], "approve": True, "limits": lim, "folder": str(folder), "reconnect": reconnect, "download": False})
        s = until(lambda: (s := self.state()) and (s["pending"] is None or s["pending"].get("error")) and s, 60, "the approval to go through")
        if s["pending"]:
            raise RuntimeError(s["pending"]["error"])
        return p

    def deny(self):
        p = until(lambda: self.state()["pending"], 30, "a permission request")
        self.do("decide", decision={"id": p["id"], "approve": False})
        return p

    def audit(self) -> list[dict]:
        return [json.loads(x) for x in (self.dir / "audit.jsonl").read_text().splitlines()]

    def unplug(self):
        """As abrupt as pulling the cable: the process vanishes without saying goodbye."""
        self.p.send_signal(signal.SIGKILL)
        self.p.wait()

    def close(self):
        if self.p.poll() is None:
            self.p.send_signal(signal.SIGTERM)
            try:
                self.p.wait(30)
            except subprocess.TimeoutExpired:
                self.p.kill()
        shutil.rmtree(self.dir, ignore_errors=True)


class Pi:
    def __init__(self):
        self.dir = Path(tempfile.mkdtemp(prefix="capri-e2e-pi-"))
        self.port, self.web = free_port(), free_port()
        self.start()

    def start(self):
        env = dict(os.environ, CAPRI_HOME=str(self.dir), PYTHONPATH=str(ROOT / "capri-pi"))
        self.p = subprocess.Popen([sys.executable, "-m", "capri.cli", "--web-port", str(self.web), "serve", "--bind", "127.0.0.1", "--port", str(self.port), "--no-mdns"], env=env, stdout=subprocess.PIPE, stderr=None, text=True)
        if not self.p.stdout.readline():
            raise RuntimeError("Pi agent did not start")
        self.token = (self.dir / "web.token").read_text().strip()

    def api(self, path, body=None):
        r = urllib.request.Request(f"http://127.0.0.1:{self.web}{path}", data=None if body is None else json.dumps(body).encode(), headers={"Authorization": f"Bearer {self.token}"})
        with _open.open(r, timeout=30) as f:
            return json.load(f)

    def do(self, action, **k):
        return self.api("/api/do", {"action": action, **k})

    def state(self):
        return self.api("/api/state")

    def add(self, kind, title="test", **params):
        return self.do("add", kind=kind, title=title, params=params)["tasks"][0]

    def run_folder(self, files: dict[str, str], argv: list[str], **params):
        stage = f"stage-{time.time_ns()}"
        for n, t in files.items():
            f = self.dir / "inputs" / stage / n
            f.parent.mkdir(parents=True, exist_ok=True)
            f.write_text(t)
        return self.add("run", " ".join(argv)[:60], argv=argv, where="host", stage=stage, **params)

    def task(self, i):
        return next(t for t in self.state()["tasks"] if t["id"] == i)

    def wait(self, i, states=("done", "failed", "denied", "cancelled"), timeout=120):
        return until(lambda: (t := self.task(i)) and t["state"] in states and t, timeout, f"task to reach {states}")

    def result(self, i, name) -> bytes:
        return (self.dir / "results" / i / name).read_bytes()

    def log(self, i) -> str:
        p = self.dir / "results" / f"{i}.log"
        return p.read_text() if p.exists() else ""

    def close(self):
        self.p.send_signal(signal.SIGTERM)
        try:
            self.p.wait(10)
        except subprocess.TimeoutExpired:
            self.p.kill()
        shutil.rmtree(self.dir, ignore_errors=True)


def pair(pi: Pi, host: Host) -> str:
    """Both people compare the code. Returns the code."""
    s = until(lambda: next((s for s in host.state()["sessions"] if not s["paired"]), None), 20, "the host to find the Pi")
    host.do("pair", id=s["fp"])
    h = until(lambda: next((x["pairing"]["code"] for x in host.state()["sessions"] if x.get("pairing") and x["pairing"]["code"]), None), 10, "a code on the host")
    ps = until(lambda: next((x for x in pi.state()["sessions"] if x["pairing"] and x["pairing"]["code"]), None), 10, "a code on the Pi")
    assert h == ps["pairing"]["code"], "the two sides show different codes"
    host.do("pair.yes", id=s["fp"])
    pi.do("pair", id=ps["fp"], yes=True)
    until(lambda: any(x["paired"] and x["info"] for x in pi.state()["sessions"]), 10, "pairing to finish")
    return h
