import asyncio

from capri.agent import Agent, Denied
from capri.render import Share, frame_number


def make(folder, name):
    f = folder / name
    f.write_bytes(b"x")
    return f


def test_share_balances_and_recovers(tmp_path):
    out, inc = tmp_path / "out", tmp_path / "in"
    out.mkdir(), inc.mkdir()
    make(out, "frame_00001.png")  # already home from an earlier try
    s = Share(range(1, 10), out)
    assert s.take("a") == list(range(2, 10))
    assert s.take("b") == [6, 7, 8, 9] and s.lists["a"] == [2, 3, 4, 5]
    assert s.arrived(make(inc, "frame_00006.png"), "a") and s.arrived(make(inc, "frame_00006.png")) is None  # a second copy changes nothing
    s.give_back("b")  # b was unplugged
    assert s.waiting == [7, 8, 9]
    assert s.take("c") == [7, 8, 9]
    for n in (2, 3, 4, 5, 7, 8, 9):
        s.arrived(make(inc, f"frame_{n:05d}.png"))
    assert s.finished() and s.take("a") == [] and len(list(out.iterdir())) == 9


def test_a_host_cannot_invent_frames(tmp_path):
    s = Share(range(1, 3), tmp_path)
    assert s.arrived(make(tmp_path, "frame_00099.png")) is None
    assert frame_number(tmp_path / "evil.png") is None


async def test_two_jobs_run_at_once_on_two_computers(tmp_path, monkeypatch):
    a = Agent(tmp_path)

    class Host:
        def __init__(self, fp):
            self.fp = self.name = fp
    hosts = [Host("one"), Host("two")]
    monkeypatch.setattr(a.link, "all_ready", lambda: hosts)
    used, both = [], asyncio.Event()

    async def do(t):
        used.append((await a._host(t)).fp)
        if len(used) == 2:
            both.set()
        await both.wait()  # neither can finish until both are running
        a.store.update(t["id"], state="done")
    monkeypatch.setattr(a, "_do", do)
    ids = [a.add("run", f"job {n}", {}) for n in range(3)]
    loop = asyncio.create_task(a.run())
    await asyncio.wait_for(both.wait(), 5)
    assert sorted(used[:2]) == ["one", "two"]
    for _ in range(100):
        if all(a.store.task(i)["state"] == "done" for i in ids):
            break
        await asyncio.sleep(.02)
    assert len(used) == 3 and not a.busy and not a.active
    loop.cancel()
    await asyncio.gather(loop, return_exceptions=True)


def test_the_last_few_frames_are_not_worth_a_restart(tmp_path):
    out, inc, now = tmp_path / "out", tmp_path / "in", [0.0]
    out.mkdir(), inc.mkdir()
    s = Share(range(1, 101), out, clock=lambda: now[0])
    s.take("a")
    now[0] = 20  # getting going took 20 s, then a frame a second
    for n in range(1, 91):
        s.arrived(make(inc, f"frame_{n:05d}.png"), "a")
        now[0] += 1
        if n == 10:
            s.measured("a", 1), s.join("b", 1, 20)
            assert s.take("b", dry=True)  # 90 s left
    assert s.take("b") == []  # 10 s left, and b would need 20 to start
    now[0] += 60  # a has gone quiet, so helping makes sense after all
    assert s.take("b") == list(range(92, 101))  # all but the one a is stuck on


def test_waits_for_allowed_hours_but_notices_new_rules(tmp_path):
    import time
    a = Agent(tmp_path)

    class Host:
        fp, info_at = "one", 0.0
    h, later = Host(), {}
    assert a._due(h, later)
    later["one"] = (time.time() + 3600, "from 22:00")
    assert not a._due(h, later)
    h.info_at = time.time() + 1  # the owner changed something
    assert a._due(h, later)
    h.info_at = 0.0
    later["one"] = (time.time() - 1, "from 22:00")
    assert a._due(h, later)
