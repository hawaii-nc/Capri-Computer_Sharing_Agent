"""Whole jobs on made-up computers: who gets asked, who takes over, and that nothing is lost or done twice."""
import asyncio
import json
import time

import pytest

from capri import crew
from capri.agent import Agent, Denied, TaskFailed
from capri.link import HostGone
from capri.wire import sha

BOX = [{"tier": "container", "ready": True}]
RTX = {"gpus": [{"name": "NVIDIA GeForce RTX 4070"}], "cpus": 16, "memory_mb": 32000, "runtimes": BOX, "transfer": 1}
AMD = {"gpus": [{"name": "AMD Radeon RX 7800 XT"}], "cpus": 24, "memory_mb": 32000, "runtimes": BOX, "transfer": 1}
CPU = {"gpus": [], "cpus": 8, "memory_mb": 8000, "runtimes": BOX, "transfer": 1}


class Host:
    """answer: seconds until the owner says yes, or "no", or "silent". job(spec, files) -> what the program does."""

    def __init__(self, name, info, answer=0.0):
        self.name = self.fp = name
        self.info, self.answer, self.gone, self.addr = info, answer, False, "10.0.0.2"
        self.revoked, self.info_at, self.asked, self.did, self.released, self.paired, self.pair = {}, 0.0, 0, [], 0, True, None


@pytest.fixture
async def world(tmp_path, monkeypatch):
    a, hosts = Agent(tmp_path), []
    monkeypatch.setattr(a.link, "all_ready", lambda: [h for h in hosts if not h.gone])
    monkeypatch.setattr(crew, "COME_BACK", 0)

    async def grant(t, s, limits, purpose, tasks, quiet=False):
        s.asked += 1
        a.asking.add(s.fp)
        try:
            if s.answer == "silent":
                await asyncio.sleep(3600)
            if s.answer == "no":
                raise Denied("the owner said no")
            await asyncio.sleep(s.answer)
        finally:
            a.asking.discard(s.fp)
        return {"grant_id": s.name, "limits": {**limits, "memory_mb": int(min(limits["memory_mb"], s.info["memory_mb"] * .6)), "tier": "container"}, "task": t["id"]}

    async def release(s, g):
        s.released += 1

    async def stop(i, s):
        if s.now:
            s.now.cancel()
    monkeypatch.setattr(a, "_grant", grant), monkeypatch.setattr(a, "_release", release), monkeypatch.setattr(a, "_stop_on", stop)

    async def job(t, s, g, spec, files, resumable=False, scale=(0, 1), on_file=None, on_note=None, save_as=""):
        s.did.append(spec["env"])
        root = tmp_path / "incoming" / f"{s.name}-{len(s.did)}"
        root.mkdir(parents=True)

        def heard(b):  # what the host lets through
            assert all(isinstance(v, (int, float)) for v in (b.get("metrics") or {}).values()), f"the host drops messages like {b}"
            on_note(b)
        s.now = asyncio.ensure_future(a.program(s, g, spec, files, root, on_file, heard))
        try:
            await s.now
        except asyncio.CancelledError:
            raise Denied("stopped on the host: Capri cancelled it") from None
        finally:
            s.now = None
        return (None if on_file else {"answer.txt": b"42"}), {"exit_code": 0, "wall_s": .01, "isolation": "container"}
    monkeypatch.setattr(a, "_job", job)

    async def quick(*x):
        await asyncio.sleep(.01)
    a.program = quick
    loop = asyncio.create_task(a.run())

    async def until(i, *states, seconds=8):
        for _ in range(int(seconds / .02)):
            if (t := a.store.task(i))["state"] in states:
                return t
            await asyncio.sleep(.02)
        raise AssertionError(f"still {t['state']}: {t['note']}")
    a.until, a.hosts = until, hosts
    yield a
    loop.cancel()
    await asyncio.gather(loop, return_exceptions=True)


def add(a, *hosts):
    for h in hosts:
        h.now = None
        a.hosts.append(h)
    return hosts


async def test_a_no_moves_on_to_the_next_computer(world):
    rtx, amd = add(world, Host("rtx", RTX, "no"), Host("amd", AMD))
    t = await world.until(world.add("train", "x", {"where": "host"}), "done", "denied", "failed")
    assert t["state"] == "done" and rtx.asked == 1 and amd.did and t["result"]["split"][0]["name"] == "amd"


async def test_everyone_said_no(world):
    add(world, Host("rtx", RTX, "no"), Host("amd", AMD, "no"))
    assert (await world.until(world.add("train", "x", {"where": "host"}), "done", "denied"))["state"] == "denied"


async def test_silence_moves_on_and_a_late_yes_is_handed_back(world, monkeypatch):
    monkeypatch.setattr(crew, "ASK_NEXT", .1)

    async def slow(*x):
        await asyncio.sleep(3)
    world.program = slow
    rtx, amd = add(world, Host("rtx", RTX, 2.5), Host("amd", AMD))
    await world.until(world.add("train", "x", {"where": "host"}), "done", seconds=12)
    assert amd.did and not rtx.did and rtx.released == 1


async def test_too_little_memory_tries_a_bigger_computer(world):
    async def hungry(s, g, spec, files, root, on_file, on_note):
        if g["limits"]["memory_mb"] < 8000:
            raise TaskFailed("memory limit reached. See `capri log x`.")
    world.program = hungry
    big = {**CPU, "memory_mb": 64000}
    small, large = add(world, Host("small", {**CPU, "cpus": 16}), Host("large", big))
    t = await world.until(world.add("run", "x", {"argv": ["python3", "x.py"], "where": "host"}), "done", "failed")
    assert t["state"] == "done" and small.did and large.did and t["params"].get("memory_mb") is None


async def test_says_so_when_nothing_is_big_enough(world):
    add(world, Host("small", CPU))
    i = world.add("run", "x", {"argv": ["python3", "x.py"], "where": "host", "memory_mb": 16384})
    await world.until(i, "waiting")
    assert "enough memory" in world.store.task(i)["note"]


@pytest.mark.parametrize("order", [("small", "train"), ("train", "small")])
async def test_training_gets_the_card_whatever_the_order(world, order):
    async def slow(*x):
        await asyncio.sleep(.5)
    world.program = slow
    make = {"small": lambda: world.add("run", "small", {"argv": ["python3", "x.py"], "where": "host"}), "train": lambda: world.add("train", "train", {"where": "host"})}
    ids = {k: make[k]() for k in order}
    rtx, amd, cpu = add(world, Host("rtx", RTX), Host("amd", AMD), Host("cpu", CPU))
    world.wake.set()
    done = {k: await world.until(i, "done") for k, i in ids.items()}
    assert done["train"]["result"]["split"][0]["name"] == "rtx" and done["small"]["result"]["split"][0]["name"] == "cpu"


def staged(a, **files):
    for n, b in files.items():
        p = a.store.folder / "inputs" / "stage-x" / n.replace("__", "/").replace("_txt", ".txt")
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_bytes(b)
    return "stage-x"


async def test_many_runs_arrive_once_each_even_if_a_computer_leaves(world):
    async def program(s, g, spec, files, root, on_file, on_note):
        await asyncio.sleep(.05 if s.name == "rtx" else .15)
        if s.name == "amd" and len(s.did) == 2:
            s.gone = True
            raise HostGone()
        (root / "n.txt").write_text(spec["env"]["CAPRI_JOB_NUMBER"])
        on_file(root, "n.txt")
    world.program = program
    rtx, amd, cpu = add(world, Host("rtx", RTX), Host("amd", AMD), Host("cpu", CPU))
    t = await world.until(world.add("run", "x", {"argv": ["python3", "in/x.py"], "where": "host", "times": 12, "gpu": True}), "done", "failed", seconds=15)
    out = world.store.result_dir(t["id"])
    assert t["state"] == "done" and [(out / f"run-{n:03d}" / "n.txt").read_text() for n in range(1, 13)] == [str(n) for n in range(1, 13)]
    assert sum(m["done"] for m in t["result"]["split"]) == 12 and len(rtx.did) > len(cpu.did) and t["result"]["runs"] == 12


async def test_once_for_each_file(world):
    async def program(s, g, spec, files, root, on_file, on_note):
        name = spec["env"]["CAPRI_JOB_FILE"]
        assert [k for k in files if "each" in k] == [name] and "in/x.py" in files
        if "b.txt" in name:
            raise TaskFailed("the program ended with code 1")
        (root / "o.txt").write_bytes(files[name].read_bytes().upper())
        on_file(root, "o.txt")
    world.program = program
    add(world, Host("rtx", RTX), Host("cpu", CPU))
    st = staged(world, **{"x.py": b"", "each__a_txt": b"aa", "each__b_txt": b"bb", "each__c_txt": b"cc"})
    t = await world.until(world.add("run", "x", {"argv": ["python3", "in/x.py"], "where": "host", "each": True, "stage": st}), "done", "failed")
    out = world.store.result_dir(t["id"])
    assert (out / "001 a" / "o.txt").read_text() == "AA" and (out / "003 c" / "o.txt").exists()
    assert "code 1" in (out / "002 b" / "why-it-failed.txt").read_text() and "1 of 3 runs did not work" in t["note"]


async def test_a_broken_program_stops_early(world):
    async def program(*x):
        raise TaskFailed("the program ended with code 1")
    world.program = program
    rtx, = add(world, Host("rtx", RTX))
    t = await world.until(world.add("run", "x", {"argv": ["python3", "in/x.py"], "where": "host", "times": 50}), "done", "failed")
    assert t["state"] == "failed" and "every run failed" in t["note"] and len(rtx.did) == 3


async def test_keeps_the_best_version(world):
    async def program(s, g, spec, files, root, on_file, on_note):
        lr = spec["env"].get("CAPRI_JOB_LR", "0.001")
        (root / "metrics.json").write_text(json.dumps({"pick_accuracy": .9 if lr == "0.003" else .5, "accuracy": .8, "lr": lr}))
        (root / "model.pt").write_text(lr)
        on_file(root, "metrics.json"), on_file(root, "model.pt")
    world.program = program
    rtx, amd = add(world, Host("one", RTX), Host("two", RTX))
    st = staged(world, **{"meta.json": b"{}"})
    i = world.add("train", "x", {"dataset": True, "stage": st, "where": "host", "epochs": 3, "count": 500, "classes": ["a"], "versions": 3})
    t = await world.until(i, "done", "failed")
    out = world.store.result_dir(i)
    assert t["state"] == "done", t["note"]
    assert t["result"]["best"] == 3 and (out / "model.pt").read_text() == "0.003" and not list(out.glob("version-*")) and len(rtx.did) + len(amd.did) == 3


async def test_versions_only_when_they_cost_no_time(world):
    t = {"id": world.add("chat", "x", {"prompt": ""}), "params": {"count": 500}}
    add(world, Host("one", RTX), Host("amd", AMD), Host("cpu", CPU))
    assert world._versions(t) == 1  # the others are far slower at training
    add(world, Host("two", RTX))
    t["params"].pop("versions")
    assert world._versions(t) == 2


# ---- one picture ----
def picture(leaver="", seconds=(1.0, 2.5, 10.0), samples=1024):
    pace = dict(zip(("rtx", "amd", "cpu"), seconds))

    async def program(s, g, spec, files, root, on_file, on_note):
        mode = spec["env"].get("CAPRI_JOB_STILL", "")
        await asyncio.sleep(.02)
        if mode in ("try", "look"):
            return on_note({"metrics": {"still_ok": 1, "still_samples": samples, "still_sample_s": pace[s.name], "still_load_s": 5, "still_version": 50301, "still_pixels": 2e6}})
        if mode == "part":
            if s.name == leaver:
                s.gone = True
                raise HostGone()
            (root / "part.exr").write_text(f"{spec['env']['CAPRI_JOB_OFFSET']}+{spec['env']['CAPRI_JOB_COUNT']}")
            return on_file(root, "part.exr")
        text = "alone"
        if mode == "join":
            info = json.loads(files["in/parts.json"])
            text = " ".join(sorted((files[f"in/{n}"].read_text() for n, _ in info), key=lambda x: int(x.split("+")[0])))
            assert [int(files[f"in/{n}"].read_text().split("+")[1]) for n, _ in info] == [c for _, c in info]
        (root / "frame_00001.png").write_text(text)
        on_file(root, "frame_00001.png")
    return program


def scene(a):
    return a.add("render", "one picture", {"render": True, "stage": staged(a, **{"render.json": b"{}"}), "where": "host", "blend": "a.blend", "start": 1, "end": 1})


@pytest.mark.parametrize("leaver", ["", "amd"])
async def test_one_picture_is_shared_by_speed(world, leaver):
    world.program = picture(leaver)
    add(world, Host("rtx", RTX), Host("amd", AMD), Host("cpu", CPU))
    t = await world.until(scene(world), "done", "failed", seconds=15)
    assert t["state"] == "done", t["note"]
    parts = [tuple(map(int, x.split("+"))) for x in (world.store.result_dir(t["id"]) / "frame_00001.png").read_text().split()]
    at = 0
    for offset, count in parts:  # every sample exactly once
        assert offset == at
        at += count
    assert at == 1024 and len(parts) >= 2 and parts[0][1] > 2 * parts[1][1]


async def test_a_picture_stays_on_one_computer_when_sharing_would_not_help(world):
    world.program = picture(seconds=(1.0, 40.0, 60.0))
    add(world, Host("rtx", RTX), Host("amd", AMD), Host("cpu", CPU))
    t = await world.until(scene(world), "done", "failed", seconds=15)
    assert (world.store.result_dir(t["id"]) / "frame_00001.png").read_text() == "alone" and t["result"]["split"][0]["name"] == "rtx"


async def test_a_long_render_lends_a_computer(world):
    async def program(s, g, spec, files, root, on_file, on_note):
        if spec["kind"] == "run":
            return
        on_note({"metrics": {"frame_s": 100.0}})
        (root / "frame_00001.png").write_text("x")
        on_file(root, "frame_00001.png")
        await asyncio.sleep(3600)
    world.program = program
    rtx, cpu = add(world, Host("rtx", RTX), Host("cpu", CPU))
    st = staged(world, **{"render.json": b"{}"})
    world.add("render", "long", {"render": True, "stage": st, "where": "host", "blend": "a.blend", "start": 1, "end": 400})
    await asyncio.sleep(.3)
    small = world.add("run", "small", {"argv": ["python3", "x.py"], "where": "host"})
    await world.until(small, "waiting")
    world.store.db.execute("UPDATE tasks SET updated=? WHERE id=?", (time.time() - 200, small))
    t = await world.until(small, "done", seconds=10)
    assert t["result"]["split"][0]["name"] == "cpu" and world.crews


async def test_capri_shows_work_while_one_owner_decides(world):
    async def program(s, g, spec, files, root, on_file, on_note):
        on_note({"metrics": {"frame_s": 5.0}})
        await asyncio.sleep(3600)
    world.program = program
    world.link.sessions = {h.fp: h for h in add(world, Host("rtx", RTX), Host("amd", AMD, "silent"))}
    st = staged(world, **{"render.json": b"{}"})
    i = world.add("render", "long", {"render": True, "stage": st, "where": "host", "blend": "a.blend", "start": 1, "end": 400})
    await world.until(i, "running")
    await asyncio.sleep(.2)
    c = world.capri()
    assert c["state"] == "working" and "amd" in c["text"], c
    assert {m["name"]: m["state"] for m in world.split(i)}["amd"] == "asking"
