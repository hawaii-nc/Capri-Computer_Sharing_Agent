import asyncio
import io
import json
import sys
import tarfile
import types
from pathlib import Path

import pytest
import pytest_asyncio

sys.path.insert(0, str(Path(__file__).parent))
from capri import planner  # noqa: E402
from capri.agent import Agent  # noqa: E402
from capri.archive import ArchiveError, pack, unpack  # noqa: E402
from capri.providers import ProviderError, own_provider, parse_json, pick_model  # noqa: E402
from capri.store import Store  # noqa: E402
from capri.wire import MAX_BLOB, ProtocolError, encode, pair_code, pair_commit, read_msg, sha  # noqa: E402
from mock_host import MockHost  # noqa: E402

ROOT = Path(__file__).resolve().parents[2]
V = json.loads((ROOT / "capri-protocol/vectors/v1.json").read_text(encoding="utf-8"))


async def parse(raw: bytes, limit=MAX_BLOB):
    r = asyncio.StreamReader()
    r.feed_data(raw)
    r.feed_eof()
    return await read_msg(r, limit)


async def test_vectors():
    for p in V["pairing"]:
        a, b = bytes.fromhex(p["nonce_pi"]), bytes.fromhex(p["nonce_host"])
        assert pair_commit(p["fp_pi"], p["fp_host"], a) == p["commit"] and pair_code(p["fp_pi"], p["fp_host"], a, b) == p["code"]
    for f in V["frames_ok"]:
        m = await parse(bytes.fromhex(f["hex"]))
        assert (m.type, m.id, m.body, sha(m.blob)) == (f["type"], f["id"], f["body"], f["blob_sha256"])
    for f in V["frames_bad"]:
        with pytest.raises((ProtocolError, asyncio.IncompleteReadError)):
            await parse(bytes.fromhex(f["hex"]))
    for p in V["unsafe_paths"]:
        with pytest.raises(ArchiveError):
            unpack(pack({p: b"x"}))


def test_archive_refuses_links():
    b = io.BytesIO()
    with tarfile.open(fileobj=b, mode="w") as t:
        i = tarfile.TarInfo("l")
        i.type, i.linkname = tarfile.SYMTYPE, "/etc/passwd"
        t.addfile(i)
    with pytest.raises(ArchiveError):
        unpack(b.getvalue())
    with pytest.raises(ArchiveError):
        unpack(b"not a tar" * 100)


def test_saves_survive_damage(tmp_path):
    s = Store(tmp_path)
    for n in range(1, 6):
        d = pack({"n": str(n).encode()})
        assert s.add_save("t", n, d, sha(d), n / 10)
    assert not s.add_save("t", 6, b"x", "wrong hash", 1)
    (s.save_dir("t") / "5.tar").write_bytes(b"torn write")
    seq, data, _ = s.last_save("t")
    assert seq == 4 and unpack(data)["n"] == b"4"
    assert len(list(s.save_dir("t").glob("*.tar"))) == 3


def test_work_survives_a_power_cut(tmp_path):
    s = Store(tmp_path)
    i = s.add_task("train", "x", {})
    s.update(i, state="running")
    assert Store(tmp_path).task(i)["state"] == "queued"


def test_planner_places_work():
    assert planner.place("train", {"epochs": 1}).where == "pi"
    assert planner.place("train", {"epochs": 500, "copies": 20}).where == "host"
    assert planner.place("code", {}).where == "host"
    assert planner.place("run", {"where": "pi"}).where == "pi"
    assert planner.by_rules("train a digit classifier for 12 epochs")[0]["params"]["epochs"] == 12
    assert planner.by_rules("what's the weather") is None


def test_model_output_is_untrusted():
    assert planner.checked([{"kind": "train", "params": {"epochs": 10**9, "argv": ["rm"]}}]) == [{"kind": "train", "title": "train", "params": {"epochs": 1000}}]
    for bad in (None, [], [{"kind": "run", "params": {"argv": ["rm"]}}], "x", [{"kind": "code", "params": {}, "title": ""}]):
        with pytest.raises(ProviderError):
            planner.checked(bad)
    assert parse_json('Sure:\n```json\n{"a":1}\n```') == {"a": 1}
    for bad in ("none", "{broken", "}{"):
        with pytest.raises(ProviderError):
            parse_json(bad)
    assert pick_model(["nomic-embed-text", "llama3:8b", "qwen2.5-coder:7b"]) == "qwen2.5-coder:7b"
    assert pick_model([]) is None


def test_api_key_is_never_stored(monkeypatch):
    monkeypatch.delenv("CAPRI_API_KEY", raising=False)
    with pytest.raises(ProviderError):
        own_provider({"kind": "openai", "url": "http://x", "model": "m"})


@pytest_asyncio.fixture
async def duo(tmp_path):
    a = Agent(tmp_path / "pi")
    await a.link.listen("127.0.0.1", 0)
    loop = asyncio.ensure_future(a.run())
    h = MockHost(tmp_path / "host", a.identity.cert_path)
    yield a, h
    loop.cancel()
    await a.link.close()


async def test_pair_then_run_unplug_and_resume(duo):
    a, h = duo
    await h.connect(a.link.port)
    i = a.add("train", "t", {"where": "host", "epochs": 5})
    await asyncio.sleep(.2)
    assert a.store.task(i)["state"] == "waiting", "an unpaired host gets no work"
    await h.pair(a)
    r = await h.next("grant.request")
    lim = {**r.body["limits"]}
    await h.send("grant.result", {"status": "approved", "grant_id": "g", "expires_at": 9e9, "limits": lim}, r.id)
    j = await h.next("job.submit")
    assert "in/train.py" in unpack(j.blob) and sha(j.blob) == j.body["sha256"]
    await h.send("job.accepted", {"job_id": j.body["job_id"]}, j.id)
    ck = pack({"state.json": b"half way"})
    await h.send("job.checkpoint", {"job_id": j.body["job_id"], "seq": 1, "sha256": sha(ck), "progress": .5}, blob=ck)
    await asyncio.sleep(.2)
    h.drop()
    await asyncio.sleep(.3)
    assert a.store.task(i)["state"] in ("queued", "waiting")
    assert a.store.q("SELECT status, lost_s FROM attempts")[0]["status"] == "interrupted"
    await h.connect(a.link.port, paired=True)
    r = await h.next("grant.request")  # permission did not survive the unplug, so it asks again
    await h.send("grant.result", {"status": "approved", "grant_id": "g2", "expires_at": 9e9, "limits": lim}, r.id)
    j = await h.next("job.submit")
    assert j.body["resume_seq"] == 1 and unpack(j.blob)["ckpt/state.json"] == b"half way"
    await h.send("job.accepted", {"job_id": j.body["job_id"]}, j.id)
    out = pack({"metrics.json": b'{"accuracy":0.9}'})
    await h.send("job.result", {"job_id": j.body["job_id"], "status": "ok", "exit_code": 0, "sha256": sha(out)}, blob=out)
    await h.next("grant.release")
    assert a.store.task(i)["state"] == "done"


async def test_stranger_cannot_push_messages(duo):
    a, h = duo
    await h.connect(a.link.port, paired=True)  # claims to be paired, but the Pi doesn't know it
    await asyncio.sleep(.2)
    assert a.link.ready() is None and not a.link.sessions[h.id.fp].paired


async def test_a_second_dial_to_the_same_capri_does_not_cost_the_first(duo, tmp_path):
    # A host that can reach Capri at two addresses dials both, then hangs up on the second without answering.
    a, h = duo
    await h.connect(a.link.port)
    await h.pair(a)
    first = a.link.sessions[h.id.fp]
    again = MockHost(tmp_path / "host", a.identity.cert_path)
    await again.connect(a.link.port, answer=False)
    await asyncio.sleep(.2)
    again.drop()
    await asyncio.sleep(.2)
    assert a.link.ready() is first and not first.gone
    await again.connect(a.link.port, paired=True)  # one that does answer, such as after a host restart, takes over
    await asyncio.sleep(.2)
    assert first.gone and a.link.ready() is not first and a.link.ready() is not None


async def test_owner_ending_permission_stops_the_task(duo):
    a, h = duo
    await h.connect(a.link.port)
    await h.pair(a)
    i = a.add("run", "t", {"argv": ["true"], "where": "host"})
    r = await h.next("grant.request")
    await h.send("grant.result", {"status": "approved", "grant_id": "g", "expires_at": 9e9, "limits": r.body["limits"]}, r.id)
    j = await h.next("job.submit")
    await h.send("job.accepted", {"job_id": j.body["job_id"]}, j.id)
    await h.send("grant.revoked", {"grant_id": "g", "reason": "you ended it"})
    await h.send("job.result", {"job_id": j.body["job_id"], "status": "stopped", "reason": "you ended it"})
    await asyncio.sleep(.3)
    assert a.store.task(i)["state"] == "denied"
    with pytest.raises(asyncio.TimeoutError):
        await asyncio.wait_for(h.next("grant.request"), 1)  # and it does not nag


async def test_training_on_the_pi_itself(tmp_path):
    pytest.importorskip("numpy")
    a = Agent(tmp_path)
    loop = asyncio.ensure_future(a.run())
    i = a.add("train", "t", {"where": "pi", "epochs": 5, "backend": "numpy"})
    for _ in range(300):
        if (t := a.store.task(i))["state"] in ("done", "failed"):
            break
        await asyncio.sleep(.1)
    loop.cancel()
    assert t["state"] == "done", t["note"]
    assert t["result"]["metrics"]["accuracy"] > .85


async def test_training_resume_matches_an_unbroken_run(tmp_path):
    """Resuming must not change the answer: same data order, same optimiser state."""
    np = pytest.importorskip("numpy")
    from capri.agent import payload
    import os, subprocess
    def run(d, **env):
        for x in ("in", "out", "ckpt"):
            (d / x).mkdir(parents=True, exist_ok=True)
        for n in ("train.py", "digits.csv.gz"):
            (d / "in" / n).write_bytes(payload(n))
        subprocess.run([sys.executable, "in/train.py"], cwd=d, env={"PATH": os.environ["PATH"], "CAPRI_JOB_BACKEND": "numpy", "CAPRI_JOB_SAVE_EVERY_S": "0.0", **env}, check=True, capture_output=True)
    a, b = tmp_path / "a", tmp_path / "b"
    run(a, CAPRI_JOB_EPOCHS="8")
    run(b, CAPRI_JOB_EPOCHS="4")
    # the 4-epoch run saved after epoch 3; carry on to 8 from there
    run(b, CAPRI_JOB_EPOCHS="8")
    assert json.loads((b / "out/metrics.json").read_text(encoding="utf-8"))["resumed_from"] == 3
    x, y = np.load(a / "out/model.npz"), np.load(b / "out/model.npz")
    assert all(np.array_equal(x[k], y[k]) for k in x.files)


# ---- the allowlisting proxy that runs beside a job ----
@pytest.fixture
def proxy(monkeypatch):
    m = types.ModuleType("netproxy")
    exec(compile((ROOT / "capri-host/assets/netproxy.py").read_text(encoding="utf-8"), "netproxy", "exec"), m.__dict__)
    m.ALLOW = ["ok.example"]
    return m


def test_proxy_rules(proxy, monkeypatch):
    assert proxy.allowed("OK.example.") and not proxy.allowed("ok.example.evil.com") and not proxy.allowed("xok.example")
    for ip, good in (("93.184.215.14", True), ("127.0.0.1", False), ("192.168.1.1", False), ("169.254.169.254", False), ("::1", False), ("10.0.0.1", False)):
        monkeypatch.setattr(proxy.socket, "getaddrinfo", lambda *a, ip=ip, **k: [(0, 0, 0, "", (ip, 80))])
        assert bool(proxy.public_ip("ok.example", 80)) == good, ip


def test_proxy_forwards_allowed_and_blocks_the_rest(proxy, monkeypatch, capsys):
    import http.server, socket, threading
    class H(http.server.BaseHTTPRequestHandler):
        def do_GET(self):
            self.send_response(200); self.send_header("Content-Length", "2"); self.end_headers(); self.wfile.write(b"hi")
        def log_message(self, *a): pass
    up = http.server.HTTPServer(("127.0.0.1", 0), H)
    threading.Thread(target=up.serve_forever, daemon=True).start()
    real = socket.create_connection
    monkeypatch.setattr(proxy, "public_ip", lambda h, p: "127.0.0.1")
    monkeypatch.setattr(proxy.socket, "create_connection", lambda a, *k: real(("127.0.0.1", up.server_port), *k))
    def ask(raw):
        a, b = socket.socketpair()
        threading.Thread(target=proxy.guard, args=(b,), daemon=True).start()
        a.sendall(raw); a.settimeout(5); out = b""
        while d := a.recv(4096): out += d
        return out
    assert ask(b"GET http://ok.example/x HTTP/1.1\r\nHost: ok.example\r\n\r\n").endswith(b"hi")
    assert b"403" in ask(b"GET http://no.example/x HTTP/1.1\r\nHost: ok.example\r\n\r\n")
    assert b"403" in ask(b"CONNECT ok.example:22 HTTP/1.1\r\n\r\n")
    assert b"403" in ask(b"CONNECT no.example:443 HTTP/1.1\r\n\r\n")
    up.shutdown()


def test_ui_copies_match_the_source():
    for f in ("capri.js", "world.js"):
        src = (ROOT / "capri-ui" / f).read_bytes()
        assert (ROOT / "capri-pi/capri/ui" / f).read_bytes() == src and (ROOT / "capri-host/ui" / f).read_bytes() == src, "run make sync"


def test_only_tailscales_own_page_becomes_a_sign_in_button(monkeypatch):
    from capri.away import sign_in_link
    monkeypatch.delenv("TS_CONTROL_URL", raising=False)
    assert sign_in_link("https://login.tailscale.com/a/123") == "https://login.tailscale.com/a/123"
    for bad in ("https://login.tailscale.com.evil.example/a", "http://login.tailscale.com/a", "javascript:alert(1)", "https://evil.example/login.tailscale.com/", None, 5):
        assert sign_in_link(bad) == ""


async def test_messages_match_the_schema(duo):
    jsonschema = pytest.importorskip("jsonschema")
    sch = json.loads((ROOT / "capri-protocol/schema.json").read_text(encoding="utf-8"))
    ok = lambda m: jsonschema.validate(m.body, {**sch["messages"][m.type], "$defs": sch["$defs"]})
    a, h = duo
    await h.connect(a.link.port)
    await h.pair(a)
    a.add("train", "t", {"where": "host"})
    m = await h.next("grant.request")
    ok(m)
    await h.send("grant.result", {"status": "approved", "grant_id": "g", "expires_at": 9e9, "limits": m.body["limits"]}, m.id)
    ok(await h.next("job.submit"))
