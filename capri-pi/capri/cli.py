"""The `capri` command."""
from __future__ import annotations

import argparse
import asyncio
import json
import logging
import os
import shutil
import signal
import sys
import time
import urllib.error
import urllib.request
import uuid
from pathlib import Path

from . import __version__
from .wire import PORT


def folder() -> Path:
    return Path(os.environ.get("CAPRI_HOME", "~/.capri")).expanduser()


class Api:
    def __init__(self, port: int):
        self.base = f"http://127.0.0.1:{port}"

    def call(self, path: str, body: dict | None = None) -> dict:
        try:
            tok = (folder() / "web.token").read_text().strip()
            r = urllib.request.Request(self.base + path, data=None if body is None else json.dumps(body).encode(), headers={"Authorization": f"Bearer {tok}", "Content-Type": "application/json"})
            opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
            with opener.open(r, timeout=60) as f:
                return json.load(f)
        except urllib.error.HTTPError as e:
            try:
                sys.exit("Capri: " + json.load(e).get("error", str(e)))
            except ValueError:
                sys.exit(f"Capri: {e}")
        except (OSError, FileNotFoundError):
            sys.exit("Capri is not running. Start it with the Capri app or `capri serve`.")

    def do(self, **b) -> dict:
        return self.call("/api/do", b)

    def state(self) -> dict:
        return self.call("/api/state")


async def serve(args) -> None:
    from .agent import Agent
    from .link import advertise
    from .web import SHARE_PORT, serve_share, serve_web, token
    a = Agent(folder(), args.name)
    await a.link.listen(args.bind, args.port)
    share_runner = None
    try:
        share_runner = await serve_share(a, args.bind, getattr(args, "share_port", SHARE_PORT))
    except OSError:
        try:
            share_runner = await serve_share(a, args.bind, 0)
        except OSError:
            pass
    runner = await serve_web(a, args.web_bind, args.web_port)
    z = None
    if not args.no_mdns:
        try:
            z = await advertise(a.link.port, args.name)
        except Exception as e:  # discovery is a convenience; the cable and typed addresses still work
            print("Could not announce Capri on the network:", e)
    print(f"Capri {__version__} is listening for hosts on port {a.link.port}. Page: http://{args.web_bind}:{args.web_port}/?t={token(folder())}", flush=True)
    if a.store.get("away", False):
        try:
            a.away.start(a.link.port)
        except ValueError as e:
            print(e)
    stop = asyncio.Event()
    loop = asyncio.get_running_loop()
    for s in (signal.SIGINT, signal.SIGTERM):
        try:
            loop.add_signal_handler(s, stop.set)
        except NotImplementedError:
            pass
    main_ = asyncio.ensure_future(a.run())
    waiter = asyncio.ensure_future(stop.wait())
    await asyncio.wait({main_, waiter}, return_when=asyncio.FIRST_COMPLETED)
    if main_.done():
        main_.result()
    main_.cancel()
    if z:
        await z.async_close()
    await a.away.stop()
    await runner.cleanup()
    if share_runner:
        await share_runner.cleanup()
    await a.link.close()


def show(t: dict) -> str:
    p = f" {t['progress']:.0%}" if t["progress"] is not None and t["state"] == "running" else ""
    return f"{t['id']}  {t['state']:<9}{p:<5} {t['title'][:60]}" + (f"  ({t['note']})" if t["note"] else "")


def follow(api: Api, i: str) -> None:
    last = ""
    while True:
        t = next((x for x in api.state()["tasks"] if x["id"] == i), None)
        if not t:
            return
        line = show(t) + ("  " + ", ".join(f"{k} {v}" for k, v in t["metrics"].items()) if t["metrics"] else "")
        if line != last:
            print(line, flush=True)
            last = line
        if t["state"] in ("done", "failed", "denied", "cancelled"):
            if t["state"] == "done" and t["result"].get("files"):
                print("Results:", folder() / "results" / i)
            sys.exit(0 if t["state"] == "done" else 1)
        time.sleep(.7)


def pair(api: Api) -> None:
    print("On the host, open Capri host and press “Pair with it”. Waiting…")
    seen = {s["fp"] for s in api.state()["sessions"] if s["paired"]}
    end = time.time() + 300
    while time.time() < end:
        ss = api.state()["sessions"]
        if new := [s for s in ss if s["paired"] and s["fp"] not in seen]:
            print("Paired with", new[0]["name"])
            return
        for s in ss:
            if s["pairing"] and s["pairing"]["code"] and not s["pairing"]["mine"]:
                print(f"\n    {s['pairing']['code'][:3]} {s['pairing']['code'][3:]}\n")
                api.do(action="pair", id=s["fp"], yes=input("Does the host show the same number? [y/N] ").strip().lower() == "y")
        time.sleep(.5)
    sys.exit("Nothing paired within 5 minutes.")


def main() -> None:
    ap = argparse.ArgumentParser(prog="capri", description="Capri: an agent on your computer that borrows other computers for heavy work.")
    ap.add_argument("--web-port", type=int, default=int(os.environ.get("CAPRI_WEB_PORT", 8080)))
    ap.add_argument("--version", action="version", version=__version__)
    sp = ap.add_subparsers(dest="cmd", required=True)
    c = lambda n, h: sp.add_parser(n, help=h)
    p = c("serve", "run Capri (normally started by systemd)")
    p.add_argument("--bind", default="0.0.0.0")
    p.add_argument("--port", type=int, default=PORT)
    p.add_argument("--web-bind", default="127.0.0.1", help="0.0.0.0 makes the page reachable from your network over plain HTTP")
    p.add_argument("--name", default="Capri")
    p.add_argument("--no-mdns", action="store_true")
    c("status", "show what Capri is doing")
    c("pair", "pair with a host computer")
    c("link", "print the link to Capri's page")
    c("address", "print the addresses other computers can use, with a QR code")
    p = c("ask", "say what you need in plain words")
    p.add_argument("text", nargs="+")
    p = c("train", "train the digit classifier")
    p.add_argument("--epochs", type=int, default=40)
    p.add_argument("--copies", type=int, default=10, help="augmented copies of the data per epoch")
    p.add_argument("--width", type=int, default=32)
    p.add_argument("--where", choices=["auto", "pi", "host"], default="auto", help="pi = inside Capri on this computer, host = in a connected computer's sandbox")
    p.add_argument("--backend", choices=["auto", "numpy"], default="auto", help="numpy forces the same model on every machine, for fair timing")
    p = c("code", "work on a project folder that the host owner picks")
    p.add_argument("goal", nargs="+")
    p.add_argument("--test", help="test command, e.g. 'npm test'")
    p.add_argument("--image", help="container image with the tools the project needs")
    p = c("run", "run a folder from this computer in a connected computer's sandbox")
    p.add_argument("folder", type=Path)
    p.add_argument("--image")
    p.add_argument("--gpu", action="store_true")
    p.add_argument("--minutes", type=int, default=60)
    p.add_argument("--allow-net", action="append", default=[], metavar="HOST")
    p.add_argument("command", nargs="+", help="command, run next to in/, out/ and ckpt/")
    c("tasks", "list tasks")
    for n, h in (("follow", "watch a task"), ("cancel", "cancel a task"), ("retry", "put a stopped task back in the queue"), ("log", "print a task's output"), ("forget-host", "remove a paired host")):
        c(n, h).add_argument("id")
    p = c("memory", "list, add or remove notes")
    p.add_argument("op", choices=["list", "add", "forget"])
    p.add_argument("text", nargs="*")
    p.add_argument("--shareable", action="store_true", help="allow this note to be sent to a model that isn't yours")
    p = c("provider", "choose where Capri's thinking comes from")
    p.add_argument("kind", choices=["host", "ollama", "openai", "none"])
    p.add_argument("--url", default="")
    p.add_argument("--model", default="")
    c("metrics", "turn local timing measurements on or off").add_argument("on", choices=["on", "off"])
    a = ap.parse_args()
    if a.cmd == "serve":
        logging.basicConfig(level=os.environ.get("CAPRI_LOG", "WARNING"))
        return asyncio.run(serve(a))
    api = Api(a.web_port)
    if a.cmd == "status":
        s = api.state()
        print(s["capri"]["text"])
        for x in s["sessions"]:
            i = x["info"]
            print(f"  {x['name']} at {x['addr']}: " + (f"{i.get('os')}, {i.get('cpus')} cores, {', '.join(g['name'] for g in i.get('gpus', [])) or 'no usable GPU'}" if x["paired"] else "not paired"))
        for t in [t for t in s["tasks"] if t["state"] in ("queued", "waiting", "asking", "running")]:
            print("  " + show(t))
    elif a.cmd == "pair":
        pair(api)
    elif a.cmd == "link":
        print(f"http://127.0.0.1:{a.web_port}/?t={(folder() / 'web.token').read_text().strip()}")
    elif a.cmd == "address":
        import segno
        from .link import local_addresses
        port = api.state()["port"]
        for ip in local_addresses():
            print(f"{ip}:{port}")
            segno.make(f"capri://{ip}:{port}").terminal(compact=True)
    elif a.cmd == "ask":
        for i in api.do(action="ask", text=" ".join(a.text))["tasks"]:
            print("Added", i)
    elif a.cmd == "train":
        follow(api, api.do(action="add", kind="train", title="Train a digit classifier", params={"epochs": a.epochs, "copies": a.copies, "width": a.width, "where": a.where, "backend": a.backend})["tasks"][0])
    elif a.cmd == "code":
        g, prm = " ".join(a.goal), {}
        if a.test:
            import shlex
            prm["test"] = shlex.split(a.test)
        if a.image:
            prm["image"] = a.image
        follow(api, api.do(action="add", kind="code", title=g[:80], params={"goal": g, **prm})["tasks"][0])
    elif a.cmd == "run":
        if not a.folder.is_dir():
            sys.exit(f"{a.folder} is not a folder")
        # Copy first, add second: the task must never start before its files are in place.
        stage = folder() / "inputs" / f"stage-{uuid.uuid4().hex}"
        shutil.copytree(a.folder, stage, ignore=shutil.ignore_patterns(".git", "__pycache__", ".venv", "node_modules"), symlinks=True)
        prm = {"argv": a.command, "where": "host", "minutes": a.minutes, "network": a.allow_net, "gpu": a.gpu, "stage": stage.name, **({"image": a.image} if a.image else {})}
        follow(api, api.do(action="add", kind="run", title=" ".join(a.command)[:80], params=prm)["tasks"][0])
    elif a.cmd == "tasks":
        for t in api.state()["tasks"]:
            print(show(t))
    elif a.cmd == "follow":
        follow(api, a.id)
    elif a.cmd in ("cancel", "retry"):
        api.do(action=a.cmd, id=a.id)
    elif a.cmd == "log":
        p = folder() / "results" / f"{Path(a.id).name}.log"
        print(p.read_text() if p.exists() else "No output yet.")
    elif a.cmd == "forget-host":
        m = [h for h in api.state()["hosts"] if h["fp"].startswith(a.id) or h["name"] == a.id]
        if len(m) != 1:
            sys.exit("Give the name or the start of the key of one host. Known: " + ", ".join(f"{h['name']} ({h['fp'][:12]})" for h in api.state()["hosts"]))
        api.do(action="forget_host", id=m[0]["fp"])
    elif a.cmd == "memory":
        if a.op == "add":
            api.do(action="remember", text=" ".join(a.text), shareable=a.shareable)
        elif a.op == "forget":
            api.do(action="forget", id=a.text[0])
        for m in api.state()["memory"]:
            print(f"{m['id']}  {m['text']}" + ("  [may be shared with a model]" if m["shareable"] else ""))
    elif a.cmd == "provider":
        api.do(action="provider", kind=a.kind, url=a.url, model=a.model)
    elif a.cmd == "metrics":
        api.do(action="metrics", on=a.on == "on")


if __name__ == "__main__":
    main()
