import json
import os
import subprocess
import sys
from pathlib import Path

from aiohttp.test_utils import TestClient, TestServer

sys.path.insert(0, str(Path(__file__).parent))
from capri.agent import Agent, payload  # noqa: E402
from capri.archive import ArchiveError, read_folder, write_files  # noqa: E402
from capri.web import build, build_share, token  # noqa: E402
from mock_host import MockHost  # noqa: E402


async def test_web_auth_csrf_and_actions(tmp_path):
    a = Agent(tmp_path / "pi")
    tok = token(tmp_path / "pi")
    async with TestClient(TestServer(build(a))) as client:
        # Unauthenticated requests are blocked
        r = await client.get("/api/state")
        assert r.status == 403

        r = await client.get("/?t=wrong-token")
        assert r.status == 403

        # Valid link token sets cookie and redirects to /
        r = await client.get(f"/?t={tok}", allow_redirects=False)
        assert r.status == 303
        assert "capri" in r.cookies

        # Cookie alone cannot POST without X-Capri and matching Origin (CSRF guard)
        r = await client.post("/api/do", json={"action": "metrics", "on": True})
        assert r.status == 403

        # Cookie + X-Capri + matching Origin succeeds
        origin = str(client.make_url("/")).rstrip("/")
        r = await client.post(
            "/api/do",
            json={"action": "metrics", "on": True},
            headers={"X-Capri": "1", "Origin": origin},
        )
        assert r.status == 200

        # Bearer token works for state and rule-based task creation
        auth = {"Authorization": f"Bearer {tok}"}
        r = await client.post("/api/do", json={"action": "remember", "text": "prefer numpy", "shareable": False}, headers=auth)
        assert r.status == 200

        r = await client.post("/api/do", json={"action": "ask", "text": "train a digit classifier for 3 epochs"}, headers=auth)
        assert r.status == 200
        body = await r.json()
        assert len(body["tasks"]) == 1

        r = await client.get("/api/state", headers=auth)
        assert r.status == 200
        state = await r.json()
        assert state["metrics"] is True
        assert state["memory"][0]["text"] == "prefer numpy"
        assert state["tasks"][0]["params"]["epochs"] == 3
        assert isinstance(state["addresses"], list)

        r = await client.get("/capri.js", headers=auth)
        assert r.status == 200
        assert "data:" in r.headers.get("Content-Security-Policy", "")
        js = await r.text()
        assert "CapriRig" in js and "capri-character" in js

        r = await client.get("/app.css", headers=auth)
        assert r.status == 200
        assert ".phone" in await r.text()
        r = await client.get("/world.js", headers=auth)
        assert r.status == 200 and "CapriWorld" in await r.text()

        r = await client.get("/", headers=auth)
        assert r.status == 200
        page = await r.text()
        assert 'id="showConnect"' in page and 'id="connectPanel"' in page

        r = await client.get("/api/qr?u=http://192.168.1.25:47801", headers=auth)
        assert r.status == 200
        assert r.content_type == "image/svg+xml"
        assert "<svg" in await r.text()

        r = await client.post(
            "/api/do",
            json={
                "action": "run_files",
                "files": [{"name": "hello.py", "data": "print('hi')\n", "encoding": "utf-8"}],
                "command": "python3 in/hello.py",
                "gpu": True,
            },
            headers=auth,
        )
        assert r.status == 200
        tid = (await r.json())["tasks"][0]
        t = a.store.task(tid)
        assert t["kind"] == "run" and t["params"]["argv"] == ["python3", "in/hello.py"] and t["params"]["gpu"] is True
        assert (a.store.folder / "inputs" / t["params"]["stage"] / "hello.py").read_text(encoding="utf-8") == "print('hi')\n"

        r = await client.post(
            "/api/do",
            json={
                "action": "run_files",
                "files": [{"name": "../evil.py", "data": "x", "encoding": "utf-8"}],
                "command": "python3 in/evil.py",
            },
            headers=auth,
        )
        assert r.status == 400


def test_archive_read_folder_and_write_files(tmp_path):
    src = tmp_path / "src"
    (src / ".git").mkdir(parents=True)
    (src / ".git" / "config").write_text("ignored")
    (src / "__pycache__").mkdir()
    (src / "__pycache__" / "x.pyc").write_bytes(b"ignored")
    (src / "sub").mkdir()
    (src / "sub" / "hello.py").write_text("print('hi')\n")

    packed = read_folder(src)
    assert list(packed.keys()) == ["in/sub/hello.py"]

    dst = tmp_path / "dst"
    write_files({"ok/file.txt": b"data"}, dst)
    assert (dst / "ok" / "file.txt").read_bytes() == b"data"

    try:
        write_files({"../../escape.txt": b"bad"}, dst)
        raise AssertionError("expected ArchiveError")
    except ArchiveError:
        pass


def test_project_runner_applies_safe_edits_and_runs_tests(tmp_path):
    for d in ("in", "out", "ckpt", "repo/tests"):
        (tmp_path / d).mkdir(parents=True, exist_ok=True)
    (tmp_path / "in" / "project.py").write_bytes(payload("project.py"))
    (tmp_path / "repo" / "app.py").write_text("def add(a, b):\n    return a - b\n", encoding="utf-8")
    (tmp_path / "repo" / "tests" / "test_app.py").write_text(
        "from app import add\n\ndef test_add():\n    assert add(2, 3) == 5\n",
        encoding="utf-8",
    )
    (tmp_path / "in" / "edits.json").write_text(
        json.dumps({
            "app.py": "def add(a, b):\n    return a + b\n",
            "../outside.txt": "blocked",
        }),
        encoding="utf-8",
    )

    env = dict(os.environ, CAPRI_JOB_TEST=json.dumps([sys.executable, "-m", "pytest", "-q", "-p", "no:cacheprovider"]))
    subprocess.run([sys.executable, "in/project.py"], cwd=tmp_path, env=env, check=True, capture_output=True)

    report = json.loads((tmp_path / "out" / "report.json").read_text(encoding="utf-8"))
    assert report["applied"] == ["app.py"]
    assert any("../outside.txt" in r for r in report["refused"])
    assert report["test_exit"] == 0
    assert not (tmp_path / "outside.txt").exists()


async def test_cable_auto_confirms_but_wifi_waits(tmp_path):
    import asyncio
    from capri import __version__
    from capri.link import Session
    from capri.wire import MAX_BLOB, Msg, read_msg

    assert __version__ == "0.9.0"
    a = Agent(tmp_path / "pi")

    class FakeWriter:
        def __init__(self):
            self.reader = asyncio.StreamReader()
            self.transport = type("T", (), {"abort": lambda self: None})()

        def write(self, data: bytes) -> None:
            self.reader.feed_data(data)

        async def drain(self) -> None:
            pass

    async def sent_types(w):
        w.reader.feed_eof()
        out = []
        while not w.reader.at_eof():
            try:
                out.append((await read_msg(w.reader, MAX_BLOB)).type)
            except asyncio.IncompleteReadError:
                break
        return out

    # Wi-Fi / routed LAN address: must wait for local confirmation
    w_wifi = FakeWriter()
    s_wifi = Session(a.link, asyncio.StreamReader(), w_wifi, "fp-wifi", "192.168.1.50")
    await s_wifi._pairing(Msg("pair.invite", {}))
    await s_wifi._pairing(Msg("pair.nonce", {"nonce": ("05" * 32)}))
    assert s_wifi.pair["code"] and not s_wifi.pair["mine"] and not s_wifi.paired
    await s_wifi._pairing(Msg("pair.confirm", {}))
    assert not s_wifi.paired, "Wi-Fi host must not pair before local Connect click"
    assert await sent_types(w_wifi) == ["pair.start", "pair.reveal"]

    # Direct cable (169.254.x.x): auto-confirms local side; host's Allow completes pairing
    w_cable = FakeWriter()
    s_cable = Session(a.link, asyncio.StreamReader(), w_cable, "fp-cable", "169.254.10.2")
    await s_cable._pairing(Msg("pair.invite", {}))
    await s_cable._pairing(Msg("pair.nonce", {"nonce": ("05" * 32)}))
    assert s_cable.pair["code"] and s_cable.pair["mine"] and not s_cable.paired
    await s_cable._pairing(Msg("pair.confirm", {}))
    assert s_cable.paired and a.store.trusted("fp-cable")
    assert await sent_types(w_cable) == ["pair.start", "pair.reveal", "pair.confirm"]


async def test_share_page_only_serves_allowlisted_host_binaries(tmp_path):
    dist = tmp_path / "dist"
    dist.mkdir()
    (dist / "capri-host-windows-amd64.exe").write_bytes(b"MZ-fake-exe")
    (dist / "secret.txt").write_bytes(b"do-not-serve")
    async with TestClient(TestServer(build_share(dist, 47800))) as client:
        r = await client.get("/get", headers={"User-Agent": "Mozilla/5.0 (Windows NT 10.0)"})
        assert r.status == 200
        body = await r.text()
        assert "/download/capri-host-windows-amd64.exe" in body
        assert "secret.txt" not in body

        r = await client.get("/download/capri-host-windows-amd64.exe")
        assert r.status == 200 and await r.read() == b"MZ-fake-exe"

        assert (await client.get("/download/secret.txt")).status == 404
        assert (await client.get("/api/state")).status == 404


async def test_chat_with_host_ollama(tmp_path):
    import asyncio
    a = Agent(tmp_path / "pi")
    await a.link.listen("127.0.0.1", 0)
    loop = asyncio.ensure_future(a.run())
    h = MockHost(tmp_path / "host", a.identity.cert_path)
    try:
        await h.connect(a.link.port)
        await h.pair(a)
        a.store.remember("private secret", shareable=False)
        a.store.remember("always answer briefly", shareable=True)
        tid = a.add("chat", "Say hi", {"prompt": "Say hi in one word"})
        req = await h.next("grant.request")
        assert req.body["limits"]["model"] is True
        await h.send(
            "grant.result",
            {"status": "approved", "grant_id": "g-chat", "expires_at": 9e9, "limits": req.body["limits"], "models": ["llama3.2"]},
            req.id,
        )
        m = await h.next("model.chat")
        joined = json.dumps(m.body["messages"])
        assert "always answer briefly" in joined and "private secret" not in joined
        await h.send("model.result", {"content": "Hello!"}, m.id)
        await h.next("grant.release")
        for _ in range(50):
            t = a.store.task(tid)
            if t["state"] == "done":
                break
            await asyncio.sleep(0.05)
        t = a.store.task(tid)
        assert t["state"] == "done"
        assert t["result"]["answer"] == "Hello!" and t["result"]["model"] == "llama3.2"
        assert (a.store.result_dir(tid) / "answer.md").read_text(encoding="utf-8") == "Hello!"
    finally:
        loop.cancel()
        await a.link.close()


async def test_delete_and_clear_tasks(tmp_path):
    a = Agent(tmp_path / "pi")
    tok = token(tmp_path / "pi")
    auth = {"Authorization": f"Bearer {tok}"}

    async with TestClient(TestServer(build(a))) as client:
        # Stage a run task and mark it done with a result file, log, and save
        r = await client.post(
            "/api/do",
            json={
                "action": "run_files",
                "files": [{"name": "a.py", "data": "print(1)\n", "encoding": "utf-8"}],
                "command": "python3 in/a.py",
            },
            headers=auth,
        )
        t_done = (await r.json())["tasks"][0]
        stage = a.store.task(t_done)["params"]["stage"]
        res_dir = a.store.result_dir(t_done)
        (res_dir / "out.txt").write_text("ok", encoding="utf-8")
        log_file = a.store.folder / "results" / f"{t_done}.log"
        log_file.write_text("log", encoding="utf-8")
        a.store.update(t_done, state="done")

        t_running = a.add("train", "busy", {"epochs": 1})
        a.store.update(t_running, state="running")
        t_queued = a.add("train", "waiting", {"epochs": 2})

        # Cannot delete a running task
        assert (await client.post("/api/do", json={"action": "delete", "id": t_running}, headers=auth)).status == 400

        # Deleting finished task removes DB row, stage folder, results, and log
        assert (await client.post("/api/do", json={"action": "delete", "id": t_done}, headers=auth)).status == 200
        assert a.store.task(t_done) is None
        assert not (a.store.folder / "inputs" / stage).exists()
        assert not res_dir.exists()
        assert not log_file.exists()

        # Clear finished removes cancelled/failed/done tasks but keeps queued/running
        t_failed = a.add("train", "oops", {"epochs": 1})
        a.store.update(t_failed, state="failed")
        assert (await client.post("/api/do", json={"action": "clear_tasks"}, headers=auth)).status == 200
        assert a.store.task(t_failed) is None
        assert a.store.task(t_running) is not None
        assert a.store.task(t_queued) is not None


def test_programs_only_report_numbers():
    """The host drops a whole message, finished files included, when a metric isn't a number."""
    import ast
    folder = Path(__file__).parents[1] / "capri" / "payload"
    for f in folder.glob("*.py"):
        for call in ast.walk(ast.parse(f.read_text("utf-8"))):
            if isinstance(call, ast.Call) and getattr(call.func, "id", "") == "say":
                for k in call.keywords:
                    if k.arg == "metrics" and isinstance(k.value, ast.Call):
                        assert not {x.arg for x in k.value.keywords} & {"device", "backend", "version", "still"}, f.name
