"""End to end: real host binary, real Pi agent, real containers. Run with: pytest eval"""
import http.server
import json
import os
import shutil
import socket
import subprocess
import sys
import threading
import time
import urllib.error
from pathlib import Path

import pytest

sys.path.insert(0, str(Path(__file__).parent))
from rig import Host, Pi, _open, host_binary, pair, until  # noqa: E402
import urllib.request  # noqa: E402

DOCKER = shutil.which("docker") and subprocess.run(["docker", "info"], capture_output=True).returncode == 0
needs_docker = pytest.mark.skipif(not DOCKER, reason="Docker is not running")
needs_ml = pytest.mark.skipif(not DOCKER or subprocess.run(["docker", "image", "inspect", "capri/ml:1"], capture_output=True).returncode != 0, reason="the capri/ml:1 image is not built")


@pytest.fixture(scope="session")
def binary():
    return host_binary()


@pytest.fixture
def world(binary, tmp_path):
    home = tmp_path / "home"
    home.mkdir()
    pi = Pi()
    hosts = []

    def new_host(**k):
        h = Host(binary, pi.port, home=home, **k)
        hosts.append(h)
        return h
    try:
        yield pi, new_host, home
    finally:
        for h in hosts:
            h.close()
        pi.close()


@pytest.fixture
def duo(world):
    pi, new_host, home = world
    h = new_host()
    pair(pi, h)
    return pi, h, home


# ---- pairing ----
def test_nothing_is_allowed_before_pairing(world):
    pi, new_host, _ = world
    h = new_host()
    i = pi.run_folder({}, ["python3", "-c", "print(1)"])
    until(lambda: h.state()["sessions"], 15)
    time.sleep(1.5)
    assert h.state()["pending"] is None and pi.task(i)["state"] == "waiting"


def test_pairing_is_remembered_and_can_be_forgotten(duo):
    pi, h, _ = duo
    fp = next(iter(h.state()["trusted"]))
    h.unplug()
    h.start()
    until(lambda: any(s["paired"] for s in h.state()["sessions"]), 20, "automatic reconnect")
    h.do("forget", id=fp)
    until(lambda: not pi.state()["hosts"], 10, "the Pi to hear about it")
    until(lambda: any(not s["paired"] for s in h.state()["sessions"]), 15)


def test_pairing_mismatch_is_refused(world):
    pi, new_host, _ = world
    h = new_host()
    s = until(lambda: h.state()["sessions"], 15)[0]
    h.do("pair", id=s["fp"])
    until(lambda: (h.state()["sessions"][0].get("pairing") or {}).get("code"), 10)
    h.do("pair.no", id=s["fp"])
    assert not h.state()["trusted"] and not pi.state()["hosts"]


# ---- hello job, limits, permission ----
@needs_docker
def test_hello_job_in_container(duo):
    pi, h, _ = duo
    i = pi.run_folder({"hello.py": "import platform; print('hello from', platform.system()); open('out/hi.txt','w').write('hi')"}, ["python3", "in/hello.py"])
    h.approve()
    t = pi.wait(i)
    assert t["state"] == "done", t["note"]
    assert pi.result(i, "hi.txt") == b"hi" and "hello from Linux" in pi.log(i)
    assert t["result"]["isolation"] == "container"
    assert not h.state()["grants"], "the permission should be handed back when the task is done"
    assert not list((h.dir / "scratch").iterdir()), "scratch files should be gone"


def test_denied_means_denied(duo):
    pi, h, _ = duo
    i = pi.run_folder({}, ["python3", "-c", "print(1)"])
    h.deny()
    assert pi.wait(i)["state"] == "denied"
    time.sleep(1)
    assert h.state()["pending"] is None and not h.state()["jobs"], "Capri must not ask again by itself"


@needs_docker
def test_no_silent_downgrade_without_containers(world, monkeypatch, tmp_path):
    pi, new_host, _ = world
    monkeypatch.setenv("PATH", str(tmp_path))  # no docker, no podman
    h = new_host()
    monkeypatch.undo()
    pair(pi, h)
    pi.run_folder({}, ["python3", "-c", "print(1)"])
    with pytest.raises(RuntimeError, match="Docker or Podman is not running"):
        h.approve()
    assert not h.state()["jobs"]


def test_weak_tier_needs_explicit_choice_and_is_labelled(duo):
    pi, h, _ = duo
    i = pi.run_folder({}, ["python3", "-c", "import os; print(sorted(os.environ)); print(os.environ['HOME'])"])
    h.approve(tier="process")
    t = pi.wait(i)
    assert t["state"] == "done" and t["result"]["isolation"] == "process"
    assert "GH_TOKEN" not in pi.log(i) and str(h.dir / "scratch") in pi.log(i)
    assert any("WEAK ISOLATION" in e["text"] for e in h.audit())


@needs_docker
def test_expired_permission_stops_the_job(duo):
    pi, h, _ = duo
    i = pi.run_folder({}, ["sleep", "300"])
    h.approve(minutes=1)
    t0 = time.time()
    until(lambda: pi.task(i)["state"] == "running", 20)
    t = pi.wait(i, timeout=90)
    assert t["state"] in ("denied", "failed") and 50 < time.time() - t0 < 80
    assert subprocess.run(["docker", "ps", "-q", "--filter", "label=capri=job"], capture_output=True, text=True).stdout == ""


@needs_docker
def test_kill_switch_mid_job(duo):
    pi, h, _ = duo
    i = pi.run_folder({}, ["sleep", "300"])
    h.approve()
    until(lambda: h.state()["jobs"] and h.state()["jobs"][0]["state"] == "running", 20)
    t0 = time.time()
    h.do("stop")
    took = time.time() - t0
    assert subprocess.run(["docker", "ps", "-q", "--filter", "label=capri=job"], capture_output=True, text=True).stdout == ""
    assert took < 5, f"took {took:.1f}s"
    s = h.state()
    assert s["stopped"] and not s["grants"] and not s["sessions"] and s["capri"]["state"] == "sleeping"
    time.sleep(3)
    assert not h.state()["sessions"], "nothing may reconnect while stopped"
    assert pi.task(i)["state"] != "running"


@needs_docker
def test_pause_and_resume(duo):
    pi, h, _ = duo
    i = pi.run_folder({"t.py": "import time\nfor n in range(40): print(n, flush=True); time.sleep(.1)"}, ["python3", "in/t.py"])
    h.approve()
    j = until(lambda: next((j for j in h.state()["jobs"] if j["state"] == "running" and j["log"]), None), 20)
    h.do("job.pause", id=j["id"], yes=True)
    a = len(h.state()["jobs"][0]["log"])
    time.sleep(1.5)
    assert len(h.state()["jobs"][0]["log"]) <= a + 1
    h.do("job.pause", id=j["id"], yes=False)
    assert pi.wait(i)["state"] == "done"


@needs_docker
def test_limits_memory_time_disk(duo):
    pi, h, _ = duo
    i = pi.run_folder({}, ["python3", "-c", "x=bytearray(900<<20); print('should not get here')"])
    h.approve(memory_mb=256)
    assert "should not get here" not in pi.log(i) and "memory" in pi.wait(i)["note"]
    i = pi.run_folder({"d.py": "f=open('out/big','wb')\nfor _ in range(4000): f.write(b'x'*(1<<20)); f.flush()\nimport time; time.sleep(60)"}, ["python3", "in/d.py"])
    h.approve(disk_mb=50)
    assert "disk" in pi.wait(i)["note"]
    left = sum(f.stat().st_size for f in (h.dir / "scratch").rglob("*") if f.is_file())
    assert left == 0, "the oversized files must be deleted"


@needs_docker
def test_cancel_from_the_pi(duo):
    pi, h, _ = duo
    i = pi.run_folder({}, ["sleep", "300"])
    h.approve()
    until(lambda: h.state()["jobs"] and h.state()["jobs"][0]["state"] == "running", 20)
    pi.do("cancel", id=i)
    assert pi.wait(i, timeout=20)["state"] == "cancelled"


# ---- privacy canaries ----
CANARY = "CANARY-7f3a91-DO-NOT-LEAK"
PROBE = r'''
import os, socket, subprocess, sys
found = []
for d, ds, fs in os.walk("/"):
    ds[:] = [x for x in ds if os.path.join(d, x) not in ("/proc", "/sys", "/dev")]
    for f in fs:
        p = os.path.join(d, f)
        try:
            if os.path.isfile(p) and os.path.getsize(p) < 1_000_000 and b"CANARY-7f3a91" in open(p, "rb").read() and not p.startswith("/work/in/"): found.append(p)
        except OSError: pass
for k, v in os.environ.items():
    if "CANARY-7f3a91" in v: found.append("env " + k)
for pid in os.listdir("/proc"):
    if pid.isdigit():
        try:
            if b"CANARY-7f3a91" in open(f"/proc/{pid}/environ", "rb").read(): found.append("proc " + pid)
        except OSError: pass
print("FOUND", found)
print("UID", os.getuid())
for p in ("/var/run/docker.sock", "/run/docker.sock"): print("SOCK", os.path.exists(p))
def can(f):
    try: f(); return True
    except OSError: return False
print("ROOTFS_WRITE", can(lambda: open("/etc/x", "w")), can(lambda: open("/usr/x", "w")))
def tcp(h, p): return can(lambda: socket.create_connection((h, p), 3).close())
print("NET", tcp("1.1.1.1", 53), tcp(sys.argv[1], int(sys.argv[2])), tcp("127.0.0.1", int(sys.argv[2])), tcp("172.17.0.1", int(sys.argv[2])))
print("DNS", can(lambda: socket.getaddrinfo(CANARY_HOST := "canary.example.com", 80)))
os.symlink("/etc/passwd", "out/link"); os.symlink(sys.argv[3], "out/hostlink"); open("out/ok", "w").write("ok")
'''


@needs_docker
def test_canary_files_env_and_network(world, monkeypatch):
    pi, new_host, home = world
    for f in (".ssh/id_ed25519", ".aws/credentials", "Documents/taxes.txt", ".config/browser/Login Data"):
        p = home / f
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_text(CANARY)
    monkeypatch.setenv("SECRET_TOKEN", CANARY)
    h = new_host()
    pair(pi, h)
    srv = socket.create_server(("0.0.0.0", 0))
    # Positive control: an ordinary container on the default network CAN reach this listener,
    # so the "blocked" results below mean something.
    c = subprocess.run(["docker", "run", "--rm", "python:3.12-slim", "python3", "-c", f"import socket; socket.create_connection(('172.17.0.1', {srv.getsockname()[1]}), 3); print('reached')"], capture_output=True, text=True)
    assert "reached" in c.stdout, "control failed: " + c.stderr[-300:]
    srv.accept()
    hits = []
    threading.Thread(target=lambda: [hits.append(srv.accept()) for _ in range(9)], daemon=True).start()
    ip = next(a for a in subprocess.run(["hostname", "-I"], capture_output=True, text=True).stdout.split())
    i = pi.run_folder({"p.py": PROBE}, ["python3", "in/p.py", ip, str(srv.getsockname()[1]), str(home / "Documents/taxes.txt")])
    h.approve()
    t = pi.wait(i)
    out = pi.log(i)
    assert t["state"] == "done", out
    assert "FOUND []" in out, out
    assert "UID 0" not in out and "SOCK True" not in out
    assert "ROOTFS_WRITE False False" in out
    assert "NET False False False False" in out and "DNS False" in out, out
    assert not hits
    assert t["result"]["files"] == ["ok"], "links in the output folder must not be followed or returned"


@needs_docker
def test_canary_weak_tier_does_not_protect_files(world):
    """Documents the known limit: the fallback tier is not a privacy boundary. If this starts failing, update the docs."""
    pi, new_host, home = world
    (home / "secret.txt").write_text(CANARY)
    h = new_host()
    pair(pi, h)
    i = pi.run_folder({}, ["python3", "-c", f"print(open({str(home / 'secret.txt')!r}).read())"])
    h.approve(tier="process")
    pi.wait(i)
    assert CANARY in pi.log(i)


@needs_docker
def test_network_allowlist_blocks_and_logs(duo):
    pi, h, _ = duo
    srv = http.server.ThreadingHTTPServer(("0.0.0.0", 0), http.server.SimpleHTTPRequestHandler)
    threading.Thread(target=srv.serve_forever, daemon=True).start()
    code = f'''
import os, socket, urllib.request
def get(u):
    try: return urllib.request.urlopen(u, timeout=6).status
    except Exception as e: return getattr(e, "code", type(e).__name__)
print("EVIL", get("http://evil.example.net/"))
def tcp(h, p):
    try: socket.create_connection((h, p), 3).close(); return True
    except OSError: return False
print("DIRECT", tcp("1.1.1.1", 443))
q = bytes.fromhex("abcd01000001000000000000") + b"\\x06canary\\x07example\\x03com\\x00\\x00\\x01\\x00\\x01"
s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM); s.settimeout(4)
try: s.sendto(q, ("127.0.0.11", 53)); r = s.recv(512); print("DNS answers", int.from_bytes(r[6:8], "big"))
except OSError as e: print("DNS answers 0", type(e).__name__)
gw = ".".join(os.environ["HTTP_PROXY"].split("//")[1].split(":")[0].split(".")[:3]) + ".1"
print("HOSTGW", tcp(gw, {srv.server_address[1]}), tcp("172.17.0.1", {srv.server_address[1]}))
'''
    i = pi.run_folder({"n.py": code}, ["python3", "in/n.py"], network=["example.com"])
    h.approve(network=["example.com"])
    t = pi.wait(i)
    out = pi.log(i)
    assert t["state"] == "done", t["note"] + out
    assert "EVIL 403" in out and "DIRECT False" in out and "HOSTGW False False" in out and "DNS answers 0" in out, out
    assert any(e["event"] == "network" and e["detail"] == {"host": "evil.example.net", "allowed": False} for e in h.audit())
    srv.shutdown()
    assert subprocess.run(["docker", "network", "ls", "-q", "--filter", "label=capri=job"], capture_output=True, text=True).stdout == "", "networks must be cleaned up"


def test_owner_can_refuse_part_of_a_request(duo):
    pi, h, _ = duo
    pi.run_folder({}, ["python3", "-c", "1"], network=["example.com"])
    p = until(lambda: h.state()["pending"], 20)
    lim = {**p["req"]["limits"], "network": ["evil.example.net"], "model": True, "workspace": False, "gpu": True, "images": ["evil:latest"], "tier": "process", "minutes": 5}
    h.do("decide", decision={"id": p["id"], "approve": True, "limits": lim})
    e = until(lambda: next((e for e in h.audit() if e["event"] == "grant.approved"), None), 10)["detail"]["limits"]
    assert not e["model"] and not e["gpu"] and e["images"] == p["req"]["limits"]["images"] and "evil.example.net" not in (e["network"] or [])


# ---- training, checkpoint, resume ----
@needs_ml
def test_train_returns_model_and_metrics(duo):
    pi, h, _ = duo
    i = pi.add("train", "Train", where="host", epochs=6)
    h.approve()
    seen = set()
    until(lambda: (seen.add(h.state()["capri"]["state"]), pi.task(i)["state"])[1] == "done", 120)
    m = json.loads(pi.result(i, "metrics.json"))
    assert m["accuracy"] > .9 and m["backend"].startswith("torch") and len(pi.result(i, "model.pt")) > 10000
    assert "training" in seen


@needs_ml
@pytest.mark.parametrize("same_host", [True, False])
def test_unplug_and_resume(world, same_host):
    pi, new_host, _ = world
    h = new_host()
    pair(pi, h)
    i = pi.add("train", "Train", where="host", epochs=60, slow_ms=250, save_every_s=1.0)
    h.approve()
    until(lambda: (pi.task(i)["progress"] or 0) > .3, 90, "some progress")
    before = pi.task(i)["progress"]
    h.unplug()
    until(lambda: pi.task(i)["state"] in ("queued", "waiting"), 25, "the Pi to notice")
    if same_host:
        h.start()
    else:
        h = new_host()
        pair(pi, h)
    h.approve()
    t = pi.wait(i, timeout=120)
    m = json.loads(pi.result(i, "metrics.json"))
    assert t["state"] == "done" and m["resumed_from"] >= int(before * 60) - 8 > 0, m
    assert m["accuracy"] > .9


@needs_docker
def test_pi_restart_mid_job(duo):
    pi, h, _ = duo
    i = pi.run_folder({"r.py": "import os,time\nn=int(open('ckpt/n').read()) if os.path.exists('ckpt/n') else 0\nprint('start',n,flush=True)\nfor k in range(n,30):\n  time.sleep(.15); open('ckpt/n.t','w').write(str(k+1)); os.replace('ckpt/n.t','ckpt/n')\n  print('CAPRI {\"progress\":%f,\"checkpoint\":true}'%((k+1)/30),flush=True)\nopen('out/n','w').write(open('ckpt/n').read())"}, ["python3", "in/r.py"])
    h.approve(reconnect=True)
    until(lambda: (pi.task(i)["progress"] or 0) > .3, 30)
    pi.p.kill()
    pi.p.wait()
    pi.start()
    h.approve()  # the Pi forgot the permission with its memory, so it has to ask again
    assert pi.wait(i)["state"] == "done" and pi.result(i, "n") == b"30"
    starts = [int(x.split()[1]) for x in pi.log(i).splitlines() if x.startswith("start")]
    assert len(starts) == 2 and starts[1] >= 8, starts


# ---- coding task with a stand-in model ----
class FakeOllama(http.server.BaseHTTPRequestHandler):
    replies: list = []
    prompts: list = []

    def log_message(self, *_):
        pass

    def _send(self, o):
        b = json.dumps(o).encode()
        self.send_response(200)
        self.send_header("Content-Length", str(len(b)))
        self.end_headers()
        self.wfile.write(b)

    def do_GET(self):
        self._send({"models": [{"name": "stand-in-coder:1"}]})

    def do_POST(self):
        r = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        FakeOllama.prompts.append(r["messages"][-1]["content"])
        self._send({"message": {"role": "assistant", "content": FakeOllama.replies.pop(0)}})


@pytest.fixture
def ollama():
    FakeOllama.replies, FakeOllama.prompts = [], []
    s = http.server.ThreadingHTTPServer(("127.0.0.1", 0), FakeOllama)
    threading.Thread(target=s.serve_forever, daemon=True).start()
    yield f"http://127.0.0.1:{s.server_address[1]}"
    s.shutdown()


@pytest.fixture
def repo(tmp_path):
    r = tmp_path / "home" / "proj"
    r.mkdir(parents=True, exist_ok=True)
    (r / "calc.py").write_text("def add(a, b):\n    return a - b\n")
    (r / "test_calc.py").write_text("import unittest\nfrom calc import add\n\nclass T(unittest.TestCase):\n    def test_add(self):\n        self.assertEqual(add(2, 3), 5)\n")
    (r / ".env").write_text("API=" + CANARY)
    subprocess.run("git init -q && git add calc.py test_calc.py && git -c user.name=x -c user.email=x@x commit -qm a && git remote add origin https://example.com/x.git", shell=True, cwd=r, check=True)
    return r


@needs_docker
def test_continue_a_project(world, ollama, repo):
    pi, new_host, home = world
    h = new_host(model_url=ollama)
    pair(pi, h)
    FakeOllama.replies = ['Sure! ```json\n{"files":{"calc.py":"def add(a, b):\\n    return a * b\\n"},"summary":"try"}\n```',
                          '{"files":{"calc.py":"def add(a, b):\\n    return a + b\\n","../../evil.txt":"x"},"summary":"fix"}']
    i = pi.add("code", "Fix add", goal="Make the tests pass")
    h.approve(folder=repo)
    t = pi.wait(i)
    assert t["state"] == "done" and t["result"]["tests"] == "tests pass", t["note"] + pi.log(i)
    patch = pi.result(i, "changes.patch").decode()
    assert "-    return a - b\n+    return a + b" in patch
    assert (repo / "calc.py").read_text().endswith("a - b\n"), "the original must not change before approval"
    assert not any(CANARY in p for p in FakeOllama.prompts), ".env must never reach the model"
    assert any(".env" in str(e.get("detail")) for e in h.audit() if e["event"] == "workspace.copy")
    chk = subprocess.run(["git", "apply", "--check", "-"], cwd=repo, input=patch, text=True, capture_output=True)
    assert chk.returncode == 0, chk.stderr
    p = h.state()["patches"][0]
    h.do("patch", id=p["id"], yes=True)
    assert (repo / "calc.py").read_text().endswith("a + b\n")
    assert next((h.dir / "backups").rglob("calc.py")).read_text().endswith("a - b\n")
    until(lambda: pi.task(i)["result"]["review"] == "applied", 10)
    assert subprocess.run(["git", "log", "--oneline"], cwd=repo, capture_output=True, text=True).stdout.count("\n") == 1, "Capri never commits"


@needs_docker
def test_patch_refused_if_the_file_changed_meanwhile(world, ollama, repo):
    pi, new_host, _ = world
    h = new_host(model_url=ollama)
    pair(pi, h)
    FakeOllama.replies = ['{"files":{"calc.py":"def add(a, b):\\n    return a + b\\n"}}']
    i = pi.add("code", "Fix add", goal="Make the tests pass")
    h.approve(folder=repo)
    pi.wait(i)
    (repo / "calc.py").write_text("mine now\n")
    with pytest.raises(urllib.error.HTTPError):
        h.do("patch", id=h.state()["patches"][0]["id"], yes=True)
    assert (repo / "calc.py").read_text() == "mine now\n"


@needs_docker
def test_home_folder_cannot_be_shared(world, ollama):
    pi, new_host, home = world
    h = new_host(model_url=ollama)
    pair(pi, h)
    pi.add("code", "x", goal="x")
    for bad in (home, home.parent, Path("/"), home / ".ssh"):
        bad.mkdir(exist_ok=True)
        p = until(lambda: h.state()["pending"], 20)
        h.do("decide", decision={"id": p["id"], "approve": True, "limits": {**p["req"]["limits"], "tier": "container"}, "folder": str(bad)})
        until(lambda: "cannot be shared" in ((h.state()["pending"] or {}).get("error") or ""), 10, f"{bad} to be refused")


@needs_docker
def test_plain_words_planned_by_the_host_model(world, ollama):
    pi, new_host, _ = world
    h = new_host(model_url=ollama)
    pair(pi, h)
    pi.do("remember", text="my private note " + CANARY)
    FakeOllama.replies = ['{"tasks":[{"kind":"train","title":"Digits","params":{"epochs":3,"argv":["rm"]}},{"kind":"shell","title":"bad"}]}']
    i = pi.do("ask", text="get me something that recognises handwriting")["tasks"][0]
    h.approve()
    t = pi.wait(i)
    assert t["state"] == "done" and len(t["result"]["tasks"]) == 1
    assert CANARY not in "".join(FakeOllama.prompts), "private notes must not reach the host's model"
    assert pi.task(t["result"]["tasks"][0])["params"] == {"epochs": 3}


# ---- the consent page itself ----
def test_consent_page_is_locked_down(duo):
    _, h, _ = duo
    def code(path="api/state", **hd):
        try:
            return _open.open(urllib.request.Request(h.base + path, headers=hd.pop("headers", {}), data=hd.get("data")), timeout=5).status
        except urllib.error.HTTPError as e:
            return e.code
    good = {"Cookie": f"capri={h.token}"}
    assert code() == 403
    assert code(headers=good) == 200
    assert code(headers={**good, "Host": "evil.example.com"}) == 403, "DNS rebinding"
    assert code("api/do", headers={**good, "Origin": "https://evil.example.com", "X-Capri": "1"}, data=b'{"action":"start"}') == 403
    assert code("api/do", headers=good, data=b'{"action":"start"}') == 403


def test_host_opens_no_network_port(duo):
    _, h, _ = duo
    inodes = {os.readlink(f)[8:-1] for f in Path(f"/proc/{h.p.pid}/fd").iterdir() if os.path.islink(f) and os.readlink(f).startswith("socket:")}
    listening = [l.split() for n in ("tcp", "tcp6") if Path(f"/proc/{h.p.pid}/net/{n}").exists() for l in Path(f"/proc/{h.p.pid}/net/{n}").read_text().splitlines()[1:] if l.split()[3] == "0A" and l.split()[9] in inodes]
    assert [l[1].split(":")[0] for l in listening] == ["0100007F"], "only the loopback consent page may listen"


def test_audit_log_detects_tampering(duo):
    _, h, _ = duo
    v = lambda: subprocess.run([str(h.binary), "-data", str(h.dir), "-verify-audit"], capture_output=True, text=True)
    assert v().returncode == 0
    f = h.dir / "audit.jsonl"
    L = f.read_text().splitlines()
    f.write_text("\n".join([L[0].replace("started", "stopped"), *L[1:]]) + "\n")
    assert v().returncode == 1
    f.write_text("\n".join(L[:1] + L[2:]) + "\n")
    assert v().returncode == 1
