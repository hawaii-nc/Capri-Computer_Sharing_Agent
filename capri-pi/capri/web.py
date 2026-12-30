"""Capri's own small page, the local API that the command line uses, and the LAN host-app download page."""
from __future__ import annotations

import asyncio
import base64
import html
import hmac
import io
import json
import os
import re
import secrets
import shlex
import shutil
import subprocess
import sys
import time
import uuid
from importlib import resources
from pathlib import Path, PurePosixPath

import segno
from aiohttp import web

from . import brain
from .agent import ML_IMAGE, Agent
from .archive import ArchiveError, write_files
from .link import HostError, connect_addresses
from .providers import ProviderError
from .sharing import hardware

KEY = web.AppKey("agent", Agent)
SHARE_PORT = 47801
HOST_BINARIES = (
    ("capri-host-windows-amd64.exe", "Windows (64-bit)"),
    ("capri-host-darwin-arm64", "macOS (Apple Silicon)"),
    ("capri-host-darwin-amd64", "macOS (Intel)"),
    ("capri-host-linux-amd64", "Linux (x64)"),
    ("capri-host-linux-arm64", "Linux (ARM64)"),
)
HOST_NAMES = {n for n, _ in HOST_BINARIES}


def token(folder: Path) -> str:
    p = folder / "web.token"
    if not p.exists():
        p.touch(0o600)
        p.write_text(secrets.token_hex(24))
    return p.read_text().strip()


def host_apps() -> str | None:
    """The folder holding the host app to copy to other computers, when Capri runs from its source folder."""
    d = Path(__file__).resolve().parents[2] / "dist"
    return str(d) if (d / "capri-host-windows-amd64.exe").exists() else None


def snapshot(a: Agent) -> dict:
    ss = [{"fp": s.fp, "name": s.name, "addr": s.addr, "away": s.away, "busy": bool(a.busy.get(s.fp)), "remote": s.addr == "127.0.0.1" and a.away.status["state"] == "on", "paired": s.paired, "info": s.info, "hardware": hardware(s.info), "pairing": s.pair and {"code": s.pair["code"], "mine": s.pair["mine"], "their": s.pair["their"]}} for s in a.link.sessions.values()]
    return {"capri": a.capri(), "tasks": [{**t, "split": a.split(t["id"]) or t["result"].get("split") or []} for t in a.store.tasks(30)], "sessions": ss, "hosts": a.store.q("SELECT * FROM hosts"), "memory": a.store.memories(), "events": a.store.events(30),
            "provider": a.store.get("provider", {"kind": "host"}), "jobs": brain.CHOICES, "metrics": a.store.get("metrics", False), "port": a.link.port, "share_port": a.share_port, "addresses": connect_addresses(), "key": a.identity.fp, "local_only": a.link.local_only, "host_apps": host_apps(), "away": a.away.status}


MAX_RUNS = 2000


def _needs(source: str) -> dict:
    """Ask for a graphics card, and the kit with PyTorch and NumPy, only for a program that uses them."""
    uses = lambda names: bool(re.search(rf"^\s*(import|from)\s+({names})\b", source, re.M))
    return {"gpu": uses("torch|cupy|tensorflow|jax"), **({"image": ML_IMAGE} if uses("torch|numpy") else {})}


def _stage_run(a: Agent, b: dict) -> str:
    raw_cmd = b.get("command")
    argv = [str(x) for x in raw_cmd] if isinstance(raw_cmd, list) else shlex.split(str(raw_cmd or ""), posix=True)
    if not argv:
        raise ValueError("enter a command to run, e.g. python3 in/script.py")
    folder_str = str(b.get("folder") or "").strip()
    raw_files = b.get("files") or []
    if not folder_str and not raw_files:
        raise ValueError("pick a folder or at least one file to send")
    stage = a.store.folder / "inputs" / f"stage-{uuid.uuid4().hex}"
    staged: dict[str, bytes] = {}
    if isinstance(raw_files, dict):
        items = [{"name": k, "data": v, "encoding": "utf-8"} for k, v in raw_files.items()]
    elif isinstance(raw_files, list):
        items = raw_files
    else:
        raise ValueError("invalid files payload")
    for item in items:
        name = str(item.get("name") or "").replace("\\", "/").lstrip("/")
        p = PurePosixPath(name)
        if not name or p.is_absolute() or ".." in p.parts or ":" in name:
            raise ArchiveError(f"unsafe filename {name!r}")
        enc = item.get("encoding", "utf-8")
        raw = item.get("data", "")
        staged[str(p)] = base64.b64decode(raw) if enc == "base64" else str(raw).encode("utf-8")
    try:
        if folder_str:
            src = Path(folder_str).expanduser()
            if not src.is_dir():
                raise ValueError(f"{folder_str} is not a folder")
            shutil.copytree(src, stage, ignore=shutil.ignore_patterns(".git", "__pycache__", ".venv", "node_modules"), symlinks=False)
        if staged:
            write_files(staged, stage)
        prm = {"argv": argv, "where": "host", "minutes": max(1, min(1440, int(b.get("minutes") or 60))),
               "network": [str(x) for x in (b.get("network") or []) if str(x).strip()], "gpu": bool(b.get("gpu")), "stage": stage.name}
        if each := str(b.get("each") or "").strip().strip('"'):
            src = Path(each).expanduser()
            found = [f for f in sorted(src.glob("*")) if f.is_file() and not f.name.startswith(".")] if src.is_dir() else []
            if not found or len(found) > MAX_RUNS:
                raise ValueError(f"Pick a folder that holds 1 to {MAX_RUNS} files.")
            (stage / "each").mkdir()
            for f in found:
                shutil.copy2(f, stage / "each" / f.name)
            prm["each"] = True
        elif (times := int(b.get("times") or 1)) > 1:
            if times > MAX_RUNS:
                raise ValueError(f"Capri runs a program at most {MAX_RUNS} times.")
            prm["times"] = times
        if b.get("image"):
            prm["image"] = str(b["image"])
        return a.add("run", str(b.get("title") or " ".join(argv))[:80], prm)
    except Exception:
        shutil.rmtree(stage, ignore_errors=True)
        raise


def _pick_folder(ask: str = "askdirectory(parent=r,title='Choose a folder')") -> str:
    """The normal Windows/macOS "choose a folder" window. It runs on its own because Tk wants a main thread."""
    code = "import tkinter,tkinter.filedialog as f;r=tkinter.Tk();r.withdraw();r.attributes('-topmost',1);print(f." + ask + ")"
    out = subprocess.run([sys.executable, "-c", code], capture_output=True, text=True, encoding="utf-8", timeout=600, env={**os.environ, "PYTHONUTF8": "1"},
                         creationflags=getattr(subprocess, "CREATE_NO_WINDOW", 0))
    if out.returncode:
        raise ValueError("I could not open the folder window. Type the folder path instead.")
    return out.stdout.strip()


async def act(a: Agent, b: dict) -> dict:
    k = b.get("action")
    if k == "ask":
        text = str(b.get("text", "")).strip()
        if not text:
            raise ValueError("write what you need done")
        return {"tasks": await a.request(text[:4000])}
    if k == "think":
        text = str(b.get("text", "")).strip()[:4000]
        if not text:
            raise ValueError("write what you need done")
        if b.get("job"):
            return {"plan": brain.corrected(str(b["job"]), text)}
        try:
            return {"plan": await a.think(text)}
        except ProviderError as e:  # no small model here: clear requests still work by fixed rules
            a.store.event(f"Capri's small model did not answer ({e}), so it used its fixed rules.")
            return {"tasks": await a.request(text)}
    if k == "go":
        job, path = b.get("job"), str(b.get("path") or "").strip()
        if job == "render_blender":
            first = int(b.get("first") or 0)
            return {"tasks": [await a.add_render(path, first, int(b.get("last") or first), "", bool(b.get("with_folder")))]}
        if job == "train_pictures":
            return {"tasks": [await a.add_images(path, int(b.get("rounds") or 30), versions=int(b.get("versions") or 0))]}
        if job == "edit_code":
            text = str(b.get("text") or "")[:2000]
            return {"tasks": [a.add("code", text[:80], {"goal": text})]}
        if job == "run_program":
            f = Path(path.strip('"')).expanduser()
            if f.suffix.lower() != ".py" or not f.is_file():
                raise ValueError("Pick a Python program (it ends in .py).")
            return {"tasks": [_stage_run(a, {"command": ["python3", f"in/{f.name}"], "files": [{"name": f.name, "data": base64.b64encode(f.read_bytes()).decode(), "encoding": "base64"}], **_needs(f.read_text("utf-8", "replace")), "title": f"Run {f.name}", "times": b.get("times"), "each": b.get("each")})]}
        raise ValueError("Capri has no recipe for that yet")
    if k == "render":
        return {"tasks": [await a.add_render(str(b.get("blend") or ""), int(b.get("start") or 1), int(b.get("end") or b.get("start") or 1), str(b.get("save_to") or ""), bool(b.get("with_folder")))]}
    if k == "pick_program":
        return {"folder": await asyncio.to_thread(_pick_folder, "askopenfilename(parent=r,title='Choose a Python program',filetypes=[('Python','*.py')])")}
    if k == "pick_file":
        return {"folder": await asyncio.to_thread(_pick_folder, "askopenfilename(parent=r,title='Choose a Blender file',filetypes=[('Blender','*.blend')])")}
    if k == "train_images":
        return {"tasks": [await a.add_images(str(b.get("folder") or ""), int(b.get("epochs") or 30), str(b.get("save_to") or ""), int(b.get("versions") or 0))]}
    if k == "pick_folder":
        return {"folder": await asyncio.to_thread(_pick_folder)}
    if k == "chat":
        prompt = str(b.get("prompt", "")).strip()
        if not prompt:
            raise ValueError("write a prompt to send")
        prm = {"prompt": prompt[:8000]}
        if b.get("model"):
            prm["model"] = str(b["model"])[:120]
        return {"tasks": [a.add("chat", prompt[:80], prm)]}
    if k == "run_files":
        return {"tasks": [_stage_run(a, b)]}
    if k == "add":
        return {"tasks": [a.add(str(b["kind"]), str(b["title"]), dict(b.get("params") or {}))]}
    if k == "cancel":
        await a.cancel(str(b["id"]))
    elif k == "retry":
        a.retry(str(b["id"]))
    elif k == "delete":
        a.delete(str(b["id"]))
    elif k == "clear_tasks":
        a.clear_finished()
    elif k == "pair":
        s = a.link.sessions.get(str(b["id"]))
        if not s:
            raise ValueError("that computer is not connected")
        await s.confirm_pair(bool(b.get("yes")))
    elif k == "away":
        if b.get("on"):
            a.away.start(a.link.port)
            a.store.set("away", True)
        else:
            a.store.set("away", False)
            await a.away.stop(forget=True)
            a.store.event("Switched off reaching computers on other Wi-Fi.")
    elif k == "forget_host":
        fp = str(b["id"])
        a.store.forget_host(fp)
        a.grants.pop(fp, None)
        if s := a.link.sessions.get(fp):
            await s.send("pair.forgotten")
            s.close()
        a.store.event("Removed a paired computer.")
    elif k == "remember":
        a.store.remember(str(b["text"]), bool(b.get("shareable")))
    elif k == "forget":
        a.store.forget(int(b["id"]))
    elif k == "provider":
        p = {x: str(b.get(x) or "") for x in ("kind", "url", "model")}
        if p["kind"] not in ("host", "ollama", "openai", "none"):
            raise ValueError("unknown provider")
        a.store.set("provider", p)
    elif k == "metrics":
        a.store.set("metrics", bool(b.get("on")))
    else:
        raise ValueError("unknown action")
    return {}


def build(a: Agent) -> web.Application:
    tok = token(a.store.folder)
    ok = lambda s: hmac.compare_digest(s.encode(), tok.encode())

    @web.middleware
    async def guard(req: web.Request, handler):
        if t := req.query.get("t"):
            if not ok(t):
                raise web.HTTPForbidden(text="That link is not valid. Open Capri from the Capri app, or run `capri link`.")
            r = web.HTTPSeeOther("/")
            r.set_cookie("capri", tok, httponly=True, samesite="Strict", max_age=30 * 86400)
            return r
        bearer = req.headers.get("Authorization", "").removeprefix("Bearer ")
        if not (ok(bearer) or ok(req.cookies.get("capri", ""))):
            raise web.HTTPForbidden(text="Open Capri from the Capri app, or run `capri link` and open the link it prints.")
        if req.method == "POST" and not ok(bearer) and (req.headers.get("X-Capri") != "1" or req.headers.get("Origin", "").split("//")[-1] != req.host):
            raise web.HTTPForbidden(text="blocked")
        r = await handler(req)
        if not r.prepared:
            r.headers.update({"Content-Security-Policy": "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'; base-uri 'none'", "X-Content-Type-Options": "nosniff", "Referrer-Policy": "no-referrer", "Cache-Control": "no-store"})
        return r

    async def do(req):
        try:
            return web.json_response(await act(a, await req.json()))
        except (ValueError, KeyError, TypeError, HostError, ProviderError, ArchiveError, OSError) as e:
            return web.json_response({"error": str(e) or type(e).__name__}, status=400)

    async def state(_):
        return web.json_response(snapshot(a))

    async def qr(req):
        u = str(req.query.get("u") or "")[:300]
        if not u:
            raise web.HTTPBadRequest(text="missing u")
        buf = io.BytesIO()
        segno.make(u, error="L").save(buf, kind="svg", scale=4, border=2, dark="#01ff6b", light="#151d26")
        return web.Response(body=buf.getvalue(), content_type="image/svg+xml")

    async def events(req):
        r = web.StreamResponse(headers={"Content-Type": "text/event-stream", "Cache-Control": "no-store"})
        await r.prepare(req)
        ev = asyncio.Event()
        ev.set()
        a.listeners.append(ev.set)
        try:
            while True:
                try:
                    await asyncio.wait_for(ev.wait(), 15)
                    ev.clear()
                    await r.write(b"data: " + json.dumps(snapshot(a)).encode() + b"\n\n")
                    await asyncio.sleep(.15)
                except asyncio.TimeoutError:
                    await r.write(b": keepalive\n\n")
        except (ConnectionResetError, asyncio.CancelledError):
            pass
        finally:
            a.listeners.remove(ev.set) if ev.set in a.listeners else None
        return r

    async def result(req):
        t = a.store.task(req.match_info["id"])
        name = req.match_info["name"]
        if not t or name not in (t["result"].get("files") or []):
            raise web.HTTPNotFound()
        return web.FileResponse(a.store.folder / "results" / t["id"] / name, headers={"Content-Disposition": "attachment"})

    ui = resources.files("capri").joinpath("ui")

    async def static(req):
        n = req.match_info.get("f") or "index.html"
        types = {"index.html": "text/html", "app.js": "text/javascript", "app.css": "text/css", "capri.js": "text/javascript", "world.js": "text/javascript", "favicon.png": "image/png"}
        if n not in types:
            raise web.HTTPNotFound()
        return web.Response(body=ui.joinpath(n).read_bytes(), content_type=types[n], charset=None if n.endswith(".png") else "utf-8")

    app = web.Application(middlewares=[guard], client_max_size=16 << 20)
    app[KEY] = a
    app.add_routes([web.post("/api/do", do), web.get("/api/state", state), web.get("/api/events", events), web.get("/api/qr", qr), web.get("/api/result/{id}/{name:.+}", result), web.get("/", static), web.get("/{f}", static)])
    return app


def _guess_binary(ua: str) -> str:
    u = ua.lower()
    if "windows" in u:
        return "capri-host-windows-amd64.exe"
    if "mac os" in u or "macintosh" in u:
        return "capri-host-darwin-arm64"
    if "aarch64" in u or "arm64" in u:
        return "capri-host-linux-arm64"
    if "linux" in u:
        return "capri-host-linux-amd64"
    return "capri-host-windows-amd64.exe"


def build_share(dist_dir: Path, link_port: int = 47800) -> web.Application:
    """Read-only download page for the borrowed computer; exposes no Capri state or token."""
    async def index(req: web.Request):
        pick = _guess_binary(req.headers.get("User-Agent", ""))
        avail = [(n, label) for n, label in HOST_BINARIES if (dist_dir / n).is_file()]
        if not any(n == pick for n, _ in avail) and avail:
            pick = avail[0][0]
        pick_label = dict(avail).get(pick, pick)
        host_ip = req.host.split(":")[0]
        links = "".join(
            f'<li><a href="/download/{html.escape(n)}">{html.escape(label)}</a> <span class="dim">({html.escape(n)})</span></li>'
            for n, label in avail
        )
        page = f"""<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Capri host download</title>
<style>body{{margin:0;padding:32px 20px;background:#151d26;color:#eef2f4;font:16px/1.5 system-ui,"Segoe UI",sans-serif;max-width:680px;margin-inline:auto}}
h1{{margin:0 0 10px}}a.btn{{display:inline-block;margin:14px 0;padding:12px 20px;background:#01ff6b;color:#07040d;font-weight:700;text-decoration:none}}
a{{color:#01ff6b}}.dim{{color:#a9b6c1}}ol,ul{{padding-left:20px}}li{{margin:6px 0}}code{{background:#0c1117;padding:2px 6px}}</style>
<h1>Connect this computer to Capri</h1>
<p>Download and run <b>Capri host</b> on this computer. It asks your permission before running anything, and nothing is installed permanently.</p>
<p><a class="btn" href="/download/{html.escape(pick)}">Download for {html.escape(pick_label)}</a></p>
<ol><li>Open the downloaded file (on macOS/Linux run <code>chmod +x {html.escape(pick)} && ./{html.escape(pick)}</code>).</li>
<li>When <b>Do you want to connect?</b> appears, click <b>Allow</b> (if it doesn’t find Capri by itself, enter <code>{html.escape(host_ip)}:{link_port}</code> under Connect).</li>
<li>Approve what Capri asks to run. Close it anytime to stop and delete temporary files.</li></ol>
<p class="dim">All builds:</p><ul>{links}</ul></html>"""
        return web.Response(
            text=page,
            content_type="text/html",
            charset="utf-8",
            headers={"Content-Security-Policy": "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'", "X-Content-Type-Options": "nosniff", "Cache-Control": "no-store"},
        )

    async def download(req: web.Request):
        name = req.match_info["name"]
        if name not in HOST_NAMES:
            raise web.HTTPNotFound()
        path = dist_dir / name
        if not path.is_file():
            raise web.HTTPNotFound()
        return web.FileResponse(path, headers={"Content-Disposition": f'attachment; filename="{name}"', "X-Content-Type-Options": "nosniff"})

    app = web.Application()
    app.add_routes([web.get("/", index), web.get("/get", index), web.get("/download/{name}", download)])
    return app


async def serve_web(a: Agent, bind: str, port: int) -> web.AppRunner:
    r = web.AppRunner(build(a), access_log=None)
    await r.setup()
    await web.TCPSite(r, bind, port).start()
    a.web_started = time.time()
    return r


async def serve_share(a: Agent, bind: str, port: int = SHARE_PORT) -> web.AppRunner | None:
    d = host_apps()
    if not d:
        return None
    r = web.AppRunner(build_share(Path(d), a.link.port), access_log=None)
    await r.setup()
    site = web.TCPSite(r, bind, port)
    await site.start()
    a.share_port = site._server.sockets[0].getsockname()[1]
    return r
