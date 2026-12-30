"""The computers working on one job: who is asked, who does what, and what happens when one says no, leaves or is too slow.

`Crew` holds what every job shares. Each kind of job below only says how a computer's part is run.
"""
from __future__ import annotations

import asyncio
import json
import shutil
import time
from pathlib import Path

from . import render, sharing, transfer
from .archive import ArchiveError
from .link import HostError, HostGone, Session

ASK_NEXT = 60  # seconds one owner gets before the next computer is asked as well (jobs for one computer)
COME_BACK = 20  # seconds a computer that dropped out gets to return before another takes over
NO_ANSWER = "no answer from the owner"


class Denied(Exception):
    """The owner said no, ended the permission, or stopped the job. Capri must not simply ask again."""


class Later(Denied):
    """That computer's rules don't allow it right now, but they will."""

    def __init__(self, why: str, at: float = 0):
        super().__init__(why)
        self.at = at or time.time() + 30


class TaskFailed(Exception):
    pass


class Crew:
    unit = "frame"
    team = True  # more than one computer may work on it

    def __init__(self, agent, t: dict, spec: dict, files: dict, limits: dict, what: str):
        self.a, self.t, self.spec, self.files, self.limits, self.what = agent, t, spec, files, limits, what
        self.id, self.size, self.t0 = t["id"], transfer.size_of(files), time.time()
        self.workers: dict[str, asyncio.Task] = {}
        self.hosts: dict[str, Session] = {}
        self.members: dict[str, dict] = {}  # what the page shows about each computer
        self.later: dict[str, tuple[float, str]] = {}  # computer -> when to ask again, and why
        self.refused: dict[str, Exception] = {}
        self.lent: set[str] = set()  # computers handed to a job that had waited long enough
        self.lost: dict[str, float] = {}
        self.asked_at: dict[str, float] = {}
        self.how: set[str] = set()
        self.given: dict[str, dict] = {}  # limits each owner allowed
        self.said = ""
        self.out = agent.store.result_dir(self.id)

    # ---- what each kind of job fills in ----
    async def work(self, s: Session, g: dict) -> None:
        raise NotImplementedError

    def finished(self) -> bool:
        raise NotImplementedError

    def helps(self, s: Session) -> bool:
        return True

    def left(self) -> float:
        return 0.0

    def progress(self) -> tuple[float | None, str]:
        return None, ""

    def give_back(self, fp: str) -> None:
        pass

    # ---- shared ----
    def show(self, fp: str, state: str, **kw) -> None:
        m = self.members.setdefault(fp, {"fp": fp, "name": self.hosts[fp].name, "hardware": sharing.hardware(self.hosts[fp].info), "done": 0, "unit": self.unit})
        if m.get("state") != state:
            m["since"] = time.time()
        m.update(state=state, **kw)
        self.a._changed()

    def ready_time(self, s: Session) -> float:
        """Seconds before this computer can start: sending the files, then opening them."""
        return self.size / self.a.upload_speed(s) + self.a.speeds(s.fp).get("ready", sharing.READY)

    def tell(self) -> None:
        if self.finished() or self.id in self.a.cancelled:
            return
        on = [m for fp, m in self.members.items() if fp in self.workers]
        waiting = [m["name"] for m in on if m["state"] == "asking"]
        state = "running" if any(m["state"] in ("sending", "starting", "working") for m in on) else "asking" if waiting else "waiting"
        done, note = self.progress()
        if state != "running":
            hours = [f"{m['name']}: {m['why']}" for fp, m in self.members.items() if m["state"] == "later" and self.later.get(fp, (0, ''))[0] > time.time()]
            note += f"Waiting for {' and '.join(waiting)}'s owner to approve" if waiting else "; ".join(hours) if hours else "Waiting for a computer to be free." if self.a.busy and not self.workers else self.a.why_none(self.t, self.spec) if not on else "Getting ready"
        if self.said != (now := f"{state}{done}{note}"):
            self.said = now
            self.a.store.update(self.id, state=state, note=note[:300], **({} if done is None else {"progress": done}))

    def candidates(self) -> list[Session]:
        """Free computers worth asking now, the best for this job first."""
        now, asking = time.time(), [fp for fp in self.workers if fp in self.a.asking]
        if not self.team:
            if len(asking) < len(self.workers) or any(now - self.asked_at[fp] < ASK_NEXT for fp in asking):
                return []
        quiet = {fp for fp, (at, why) in self.later.items() if why == NO_ANSWER and now < at}  # asking again would nag
        ok = [s for s in self.a._free() if s.fp not in quiet and s.fp not in self.refused and s.fp not in self.workers and self.a.fits(self.t, self.spec, s) and self.a._due(s, self.later)]
        if self.lent and not self.a.kept_waiting(self.id):
            self.lent.clear()
        ok = [s for s in ok if s.fp not in self.lent and not (not self.workers and self.a.claimed(self, s))]
        if not self.team and self.lost and not any(s.fp in self.lost for s in ok) and now - max(self.lost.values()) < COME_BACK:
            return []
        ok = self.a.ranked(self.t, self.spec, ok)
        return [s for s in ok if self.helps(s)] if self.team else ok[:1]

    async def _one(self, s: Session) -> None:
        g = None
        try:
            g = await self.a._grant(self.t, s, dict(self.limits), self.t["title"], [self.what], quiet=True)
            self.how.add(str(g["limits"].get("tier")))
            self.given[s.fp] = g["limits"]
            if self.t["params"].get("gpu") == "required" and not g["limits"].get("gpu"):
                raise Denied("this job needs a graphics card, and it may not or cannot use the one there")
            await self.work(s, g)
        finally:
            self.give_back(s.fp)
            if g and not (s.gone and g.get("reconnect")):
                await self.a._release(s, g)
            self.a.busy.pop(s.fp, None)
            self.a._changed()

    def _ended(self, fp: str, e: BaseException | None) -> None:
        name, m = self.members[fp]["name"], self.members[fp]
        if fp in self.lent and (e is None or isinstance(e, Denied)):
            self.show(fp, "lent")
        elif e is None:
            if m["state"] != "done":
                self.show(fp, "done" if m["done"] else "ready")
        elif isinstance(e, HostGone):
            self.lost[fp] = time.time()
            self.show(fp, "left")
            self.a.store.event(f"{name} went away. Its part goes to the others, or waits for it to come back.", self.id)
        elif isinstance(e, Later):
            at = time.localtime(e.at)
            day = "" if at.tm_yday == time.localtime().tm_yday else time.strftime("%a ", at)
            why = f"from {day}{time.strftime('%H:%M', at)}" if "hours" in str(e) and e.at > time.time() + 60 else str(e)
            self.later[fp] = (e.at, why)
            self.show(fp, "later", why=why)
        elif isinstance(e, Denied) and str(e) == NO_ANSWER and not m.get("again"):
            self.later[fp] = (time.time() + 1800, NO_ANSWER)
            self.show(fp, "later", why="no answer yet", again=True)
        elif isinstance(e, (Denied, HostError, ArchiveError, OSError, ValueError)) or isinstance(e, TaskFailed) and self.can_go_on(fp, e):
            self.refused[fp] = e
            self.show(fp, "no", why=str(e)[:200])
            self.a.store.event(f"{name} is not helping with this: {e}.", self.id)
        else:
            raise e

    def can_go_on(self, fp: str, e: TaskFailed) -> bool:
        """After the program itself failed on one computer: is it worth trying the others?"""
        return self.team

    async def run(self) -> tuple[None, dict]:
        a = self.a
        a.crews[self.id] = self
        try:
            while not self.finished():
                if self.id in a.cancelled:
                    raise Denied("cancelled")
                for s in self.candidates():
                    a.busy[s.fp], self.hosts[s.fp], self.asked_at[s.fp] = self.id, s, time.time()
                    if s.fp not in self.later:
                        a.store.event(f"Asking {s.name} to help with “{self.t['title']}”.", self.id)
                    self.show(s.fp, "asking")
                    self.workers[s.fp] = asyncio.create_task(self._one(s))
                    if not self.team:
                        break
                self.make_room()
                self.tell()
                if self.workers:
                    a.resting.discard(self.id)
                elif self.id not in a.resting:
                    a.resting.add(self.id)  # other work may start meanwhile
                    a.wake.set()
                await asyncio.wait([*self.workers.values(), nap := asyncio.create_task(asyncio.sleep(1))], return_when=asyncio.FIRST_COMPLETED)
                nap.cancel()
                for fp, w in [x for x in self.workers.items() if x[1].done()]:
                    del self.workers[fp]
                    self._ended(fp, w.exception())
                if self.refused and not self.workers and not self.later and not self.finished() and not [s for s in a.link.all_ready() if s.fp not in self.refused]:
                    raise next(iter(self.refused.values()))
        except asyncio.CancelledError:  # Capri is closing
            for w in self.workers.values():
                w.cancel()
            raise
        finally:
            await a._stop_jobs(self.id)
            # A question still on someone's screen cannot be taken back; their worker hands the permission straight back if they say yes.
            left = [w for fp, w in self.workers.items() if fp not in a.asking]
            if left:
                await asyncio.wait(left, timeout=20)
            for w in self.workers.values():
                w.add_done_callback(lambda w: w.cancelled() or w.exception())
            a.crews.pop(self.id, None)
        for m in self.members.values():
            if m["done"]:
                m["state"] = "left" if m["state"] == "left" else "done"
        return None, {"exit_code": 0, "wall_s": time.time() - self.t0, "isolation": ", ".join(sorted(self.how)) or None, "split": [m for m in self.members.values() if m["done"]], **self.extra()}

    def extra(self) -> dict:
        return {}

    def make_room(self) -> None:
        """A long job lends its slowest suitable computer to another job that has waited a while."""
        on = [fp for fp in self.workers if self.members[fp]["state"] in ("starting", "working")]
        if not self.team or self.lent or len(on) < 2 or self.left() < 600:
            return
        for crew in self.a.kept_waiting(self.id):
            if fit := [fp for fp in on if self.a.fits(crew.t, crew.spec, self.hosts[fp]) and fp not in crew.refused]:
                fp = min(fit, key=lambda fp: self.a.speed(self.hosts[fp], self.t["kind"]))
                self.lent.add(fp)
                self.a.store.event(f"Lending {self.members[fp]['name']} to “{crew.t['title']}”.", self.id)
                self.a.link.spawn(self.a._stop_on(self.id, self.hosts[fp]))
                return

    async def idle(self, s: Session) -> bool:
        """Nothing to do right now. Stay ready in case someone drops out, without asking the owner twice. False: let the computer go."""
        if self.a.others_waiting(self.id) or s.fp in self.lent:
            return False
        if self.members[s.fp]["state"] != "done":
            self.show(s.fp, "done" if self.members[s.fp]["done"] else "ready")
        await asyncio.sleep(1)
        if s.gone:
            raise HostGone()
        return True

    def alive(self, s: Session) -> bool:
        return not self.finished() and self.id not in self.a.cancelled and s.fp not in self.lent


class Solo(Crew):
    """One computer does all of it: the most suitable one that says yes. The next takes over from the last save if it can't."""
    unit, team = "part", False

    def __init__(self, *x):
        super().__init__(*x)
        self.holder, self.res = "", None

    def finished(self) -> bool:
        return self.res is not None

    async def work(self, s: Session, g: dict) -> None:
        if self.holder or self.finished():
            return  # another owner said yes first
        self.holder = s.fp
        try:
            self.show(s.fp, "starting")
            out = await self.a._job(self.t, s, g, self.spec, self.files, resumable=True, on_note=lambda b: self.note(s, b))
            self.show(s.fp, "done", done=1)
            self.res = out
        finally:
            self.holder = ""

    def note(self, s: Session, b: dict) -> None:
        self.show(s.fp, "sending" if b.get("sending") else "working")

    def tell(self) -> None:
        if not self.holder:
            super().tell()

    def can_go_on(self, fp: str, e: TaskFailed) -> bool:
        if "memory limit" not in str(e):
            return False  # the program itself is wrong; it would fail anywhere
        self.t["params"]["memory_mb"] = 2 * int(self.given.get(fp, {}).get("memory_mb", 4096))
        self.limits["memory_mb"] = self.t["params"]["memory_mb"]
        return True

    async def run(self):
        _, res = await super().run()
        return None if self.res[0] is None else self.res[0], {**res, **self.res[1]}


class Render(Crew):
    """Frames, shared by speed."""

    def __init__(self, *x):
        super().__init__(*x)
        p = self.t["params"]
        self.share = render.Share(range(p["start"], p["end"] + 1), self.out)
        for f in self.share.home.values():
            self.a._save_frame(self.t, f)

    def finished(self) -> bool:
        return self.share.finished()

    def left(self) -> float:
        return self.share.left()

    def give_back(self, fp: str) -> None:
        self.share.give_back(fp)

    def helps(self, s: Session) -> bool:
        self.share.join(s.fp, self.a.speed(s, "render"), self.ready_time(s))
        return bool(self.share.take(s.fp, dry=True))

    def progress(self) -> tuple[float, str]:
        return len(self.share.home) / self.share.total, f"{len(self.share.home)} of {self.share.total} frames done. "

    async def work(self, s: Session, g: dict) -> None:
        while self.alive(s):
            if not (mine := self.share.take(s.fp)):
                if not await self.idle(s):
                    return
                continue
            self.show(s.fp, "starting")

            def frame(root: Path, name: str) -> None:
                if new := self.share.arrived(root / name, s.fp):
                    self.a._save_frame(self.t, new)
                    self.show(s.fp, "working", done=self.share.count(s.fp))
                    self.tell()
                for fp in list(self.workers):  # stop anyone whose list has been finished by someone else
                    if self.finished() or fp in self.share.lists and not self.share.lists[fp]:
                        self.a.link.spawn(self.a._stop_on(self.id, self.hosts[fp]))

            def note(b: dict) -> None:
                if b.get("sending"):
                    return self.show(s.fp, "sending")
                if self.members[s.fp]["state"] == "sending":
                    self.show(s.fp, "starting")
                if isinstance(v := (b.get("metrics") or {}).get("frame_s"), (int, float)):
                    self.share.measured(s.fp, v)

            skip = json.dumps([f"frame_{f:05d}" for f in self.share.items if f not in mine]).encode()
            try:
                await self.a._job(self.t, s, g, self.spec, {**self.files, "in/done.json": skip}, resumable=True, on_file=frame, on_note=note)
                if self.share.lists.get(s.fp):
                    raise TaskFailed("Blender finished without sending every frame")
            except Denied:
                if s.fp in self.lent:
                    return
                if self.share.lists.get(s.fp) or self.id in self.a.cancelled:  # really stopped, not just told that its share is done
                    raise

    def extra(self) -> dict:
        self.a.learn("render", self.share.learned())
        for fp, r in self.share.ready.items():
            if self.share.count(fp) and fp in self.hosts:
                self.a.learn_ready(fp, max(1.0, r - self.size / self.a.upload_speed(self.hosts[fp])))
        return {}


class Still(Crew):
    """One picture. Every computer first times a few samples of the real scene; then each gets as many samples as its speed
    allows, and the parts are added up. Falls back to one computer when that is quicker or the scene can't be split."""
    unit = "part"
    WORTH, WAIT = .8, 60

    def __init__(self, *x):
        super().__init__(*x)
        p = self.t["params"]
        self.frame, self.found, self.plan = p["start"], {}, None  # plan: list of parts still to do, once decided
        self.first = 0.0
        self.parts: dict[tuple, Path] = {}
        self.doing: dict[str, tuple] = {}
        self.owed: list[tuple] = []
        self.hold = self.a.store.folder / "incoming" / f"parts-{self.id}"
        self.merging = False
        self.alone = self.version = ""
        self.file: Path | None = next((f for f in self.out.glob("frame_*") if f.suffix != ".part"), None)

    def finished(self) -> bool:
        return self.file is not None

    def helps(self, s: Session) -> bool:
        return self.plan is None or bool(self.owed)

    def progress(self) -> tuple[float | None, str]:
        if not self.plan:
            return None, "Working out the best way to share this picture. " if len(self.found) and not self.alone else "Rendering the picture. "
        return .9 * len(self.parts) / len(self.plan), "Putting the parts together. " if self.merging else f"{len(self.parts)} of {len(self.plan)} parts of the picture are back. "

    def give_back(self, fp: str) -> None:
        if (part := self.doing.pop(fp, None)) and part not in self.parts and part not in self.doing.values():
            self.owed.append(part)
        if self.alone == fp:
            self.alone = ""
        self.found.pop(fp, None)

    async def _run(self, s, g, env: dict, files: dict, take) -> None:
        def note(b: dict) -> None:
            self.show(s.fp, "sending" if b.get("sending") else "working")
            m = b.get("metrics") or {}
            if "still_samples" in m:
                self.found[s.fp] = {k[6:]: v for k, v in m.items() if k.startswith("still_")}
        await self.a._job(self.t, s, g, {**self.spec, "env": {**self.spec["env"], **env}}, files, resumable=True, on_file=take, on_note=note)

    def _final(self, s):
        def take(root: Path, name: str) -> None:
            f = root / name
            if render.frame_number(f) == self.frame and not self.finished():
                self.file = Path(shutil.move(f, self.out / f.name))
                self.a._save_frame(self.t, self.file)
        return take

    async def work(self, s: Session, g: dict) -> None:
        files = {**self.files, "in/done.json": b"[]"}
        if not self.alone and s.fp not in self.found:
            self.show(s.fp, "starting")
            lead = not self.first
            self.first = self.first or time.time()
            await self._run(s, g, {"CAPRI_JOB_STILL": "try" if lead else "look"}, files, self._final(s))
            if self.plan and self.found.get(s.fp, {}).get("version") != self.version:
                raise HostError("it has a different version of Blender")
        while self.alive(s):
            if self.plan is None and not self.alone:
                self.decide()
            part = None
            if self.alone == s.fp:
                self.show(s.fp, "working", done=1)
                await self._run(s, g, {}, files, self._final(s))
                if not self.finished():
                    raise TaskFailed("Blender finished without sending the picture")
                return
            if self.plan:
                mine = [x for x in self.owed if x[2] == s.fp] or [x for x in self.owed if x[2] not in self.workers or x[2] in self.refused]
                late = [x for fp, x in self.doing.items() if fp != s.fp and x not in self.parts and time.time() > x[3] * 2 + x[4] and list(self.doing.values()).count(x) < 2]
                part = (mine or late or [None])[0]
                if not part and len(self.parts) == len(self.plan) and not self.merging:
                    self.merging = True
                    try:
                        await self.merge(s, g)
                    finally:
                        self.merging = False
                    return
            if part:
                await self.render_part(s, g, part, files)
            elif not await self.idle(s):
                return

    def decide(self) -> None:
        """Once the computers that said yes have been timed: split, or leave it to the fastest."""
        ok = {fp: f for fp, f in self.found.items() if f.get("ok") and fp in self.workers}
        if not self.found:
            return
        pending = [fp for fp in self.workers if fp not in self.found]
        if not ok:
            if not pending:
                self.alone = max(self.workers, key=lambda fp: self.a.speed(self.hosts[fp], "render"))
            return
        total = next(iter(ok.values()))["samples"]
        ready = {fp: f["load_s"] + self.back(fp) for fp, f in ok.items()}
        pace = {fp: f["sample_s"] for fp, f in ok.items()}
        best = min(ok, key=lambda fp: ready[fp] + total * pace[fp])
        alone = ready[best] + total * pace[best]
        if pending and time.time() - self.first < min(self.WAIT, .15 * alone) + ok[best]["load_s"]:
            return
        same = {fp for fp, f in ok.items() if f.get("version") == ok[best].get("version")}
        n = sharing.pour(total, {fp: ready[fp] for fp in same}, {fp: pace[fp] for fp in same}, max(1, total // 256))
        merge = 5 + ok[best]["load_s"] + sum(self.back(best) for _ in n)
        shared = max(ready[fp] + k * pace[fp] for fp, k in n.items()) + merge
        if len(n) < 2 or shared > self.WORTH * alone:
            self.alone = best
            if len(ok) > 1:
                self.a.store.event(f"{self.members[best]['name']} renders this picture alone: sharing it would not be much quicker.", self.id)
            return
        at, self.plan, self.version = 0, [], ok[best].get("version", "")
        for fp, k in sorted(n.items(), key=lambda x: -x[1]):
            self.plan.append((at, k, fp, ready[fp] + k * pace[fp], time.time()))
            at += k
        self.owed = list(self.plan)
        self.a.store.event("Sharing one picture: " + ", ".join(f"{self.members[fp]['name']} {k * 100 // total}%" for _, k, fp, *_ in self.plan) + f". About {shared / 60:.1f} min instead of {alone / 60:.1f}.", self.id)

    def back(self, fp: str) -> float:
        """Seconds for one part to travel: about 16 bytes a pixel for colour, and as much again for denoising."""
        return self.found[fp].get("pixels", 2e6) * 24 / self.a.upload_speed(self.hosts[fp])

    async def render_part(self, s, g, part: tuple, files: dict) -> None:
        if part in self.owed:
            self.owed.remove(part)
        self.doing[s.fp] = part

        def take(root: Path, name: str) -> None:
            if part not in self.parts and name.endswith(".exr"):
                self.hold.mkdir(parents=True, exist_ok=True)
                self.parts[part] = Path(shutil.move(root / name, self.hold / f"{part[0]}.exr"))
                total = sum(x[1] for x in self.plan)
                self.show(s.fp, "working", done=self.members[s.fp]["done"] + round(100 * part[1] / total), unit="percent")
        await self._run(s, g, {"CAPRI_JOB_STILL": "part", "CAPRI_JOB_OFFSET": str(part[0]), "CAPRI_JOB_COUNT": str(part[1])}, files, take)
        if part not in self.parts:
            raise TaskFailed("Blender finished without sending its part")
        self.doing.pop(s.fp, None)

    async def merge(self, s, g) -> None:
        self.tell()
        info = [[f"part{i}.exr", part[1]] for i, part in enumerate(self.plan)]
        files = {**self.files, "in/done.json": b"[]", "in/parts.json": json.dumps(info).encode(), **{f"in/part{i}.exr": self.parts[part] for i, part in enumerate(self.plan)}}
        await self._run(s, g, {"CAPRI_JOB_STILL": "join"}, files, self._final(s))
        if not self.finished():
            raise TaskFailed("the parts could not be put together")

    async def run(self):
        try:
            return await super().run()
        finally:
            shutil.rmtree(self.hold, ignore_errors=True)


class Repeat(Crew):
    """The same program many times, each time with its own number (or file). Runs don't depend on each other."""
    unit = "run"

    def __init__(self, agent, t, spec, files, limits, what, runs: list[dict]):
        super().__init__(agent, t, spec, files, limits, what)
        self.runs = runs  # [{"env": {...}, "files": {...}, "name": "run-001"}]
        self.split = sharing.Split(range(len(runs)))
        self.bad: dict[int, str] = {}
        self.kept: dict[int, Path] = {}
        for i, r in enumerate(runs):  # finished before a restart
            if (self.out / r["name"] / ".done").exists():
                self.split.finish(i, "")
        self.seconds: dict[int, float] = {}

    def finished(self) -> bool:
        return self.split.finished()

    def left(self) -> float:
        return self.split.left()

    def give_back(self, fp: str) -> None:
        self.split.give_back(fp)

    def helps(self, s: Session) -> bool:
        self.split.join(s.fp, self.a.speed(s, self.t["kind"] if self.spec["gpu"] else "cpu"), self.ready_time(s))
        return bool(self.split.take(s.fp, dry=True))

    def progress(self) -> tuple[float, str]:
        n = len(self.split.done)
        word = {"run": "runs", "version": "versions"}[self.unit]
        return n / len(self.runs), f"{n} of {len(self.runs)} {word} done. " + (f"{len(self.bad)} did not work. " if self.bad else "")

    async def work(self, s: Session, g: dict) -> None:
        while self.alive(s):
            if not self.split.take(s.fp):
                if not await self.idle(s):
                    return
                continue
            while self.alive(s) and (todo := self.split.lists.get(s.fp)):
                await self.one(s, g, todo[0])

    async def one(self, s: Session, g: dict, i: int) -> None:
        r, t0 = self.runs[i], time.time()
        hold = self.a.store.folder / "incoming" / f"run-{self.id}-{i}-{s.fp[:8]}"
        shutil.rmtree(hold, ignore_errors=True)
        hold.mkdir(parents=True)
        self.show(s.fp, "starting" if not self.members[s.fp]["done"] else "working")

        def take(root: Path, name: str) -> None:
            to = hold / name
            to.parent.mkdir(parents=True, exist_ok=True)
            shutil.move(root / name, to)

        began = [0.0]

        def note(b: dict) -> None:
            if b.get("sending"):
                return self.show(s.fp, "sending")
            began[0] = began[0] or time.time()
            self.show(s.fp, "working")
            p = b.get("progress")
            if isinstance(p, (int, float)) and p > .1 and not self.split.took.get(s.fp):
                self.split.took[s.fp] = [(time.time() - began[0]) / p]  # enough to plan with, long before the first run ends
        why = ""
        try:
            spec = {**self.spec, "title": f"{self.t['title']} ({i + 1} of {len(self.runs)})", "env": {**self.spec["env"], **r["env"]}}
            _, res = await self.a._job(self.t, s, g, spec, {**self.files, **r.get("files", {})}, resumable=True, on_file=take, on_note=note, save_as=f"{self.id}-{i}")
            self.split.measured(s.fp, max(.01, res.get("wall_s") or time.time() - t0))
        except TaskFailed as e:
            why = str(e)
        except Denied:
            shutil.rmtree(hold, ignore_errors=True)
            if s.fp in self.lent or i in self.split.done and self.id not in self.a.cancelled:
                return  # someone else finished this one first
            raise
        except BaseException:
            shutil.rmtree(hold, ignore_errors=True)
            raise
        if self.split.finish(i, s.fp):
            to = self.out / r["name"]
            shutil.rmtree(to, ignore_errors=True)
            shutil.move(hold, to)
            self.a.store.drop_saves(f"{self.id}-{i}")
            if why:
                self.bad[i] = why
                (to / "why-it-failed.txt").write_text(why, encoding="utf-8")
                if len(self.bad) >= min(3, len(self.runs)) and len(self.bad) == len(self.split.done):
                    raise GiveUp(f"every run failed the same way: {why}")
            else:
                (to / ".done").write_bytes(b"")
                self.show(s.fp, "working", done=self.members[s.fp]["done"] + 1)
            self.tell()
            for fp in list(self.workers):
                if fp != s.fp and fp in self.split.lists and not self.split.lists[fp]:
                    self.a.link.spawn(self.a._stop_on(self.id, self.hosts[fp]))
        else:
            shutil.rmtree(hold, ignore_errors=True)

    def _ended(self, fp, e):
        if isinstance(e, GiveUp):
            raise TaskFailed(str(e))
        super()._ended(fp, e)

    def extra(self) -> dict:
        if self.spec["gpu"]:
            self.a.learn(self.t["kind"], self.split.learned())
        for f in self.out.rglob(".done"):
            f.unlink()
        return {"runs": len(self.runs), "failed_runs": len(self.bad)}


class GiveUp(Exception):
    pass


class Versions(Repeat):
    """Train the same pictures with different settings and keep the model that does best on pictures it did not learn from."""
    unit = "version"
    SETTINGS = [{}, {"LR": "0.0003"}, {"LR": "0.003"}, {"SEED": "11"}, {"SEED": "11", "LR": "0.0003"}, {"SEED": "23", "LR": "0.001", "BATCH": "64"},
                {"SEED": "23", "LR": "0.0006"}, {"SEED": "31", "LR": "0.002"}]

    @classmethod
    def plans(cls, n: int) -> list[dict]:
        return [{"name": f"version-{i + 1}", "env": {"CAPRI_JOB_PICK": "1", **{f"CAPRI_JOB_{k}": v for k, v in cls.SETTINGS[i].items()}}} for i in range(min(n, len(cls.SETTINGS)))]

    def extra(self) -> dict:
        res, best = super().extra(), None
        for i, r in enumerate(self.runs):
            try:
                m = json.loads((self.out / r["name"] / "metrics.json").read_bytes())
            except (OSError, ValueError):
                continue
            if best is None or m.get("pick_accuracy", 0) > best[1].get("pick_accuracy", 0):
                best = (r["name"], m, i)
        if not best:
            raise TaskFailed("none of the versions produced a model")
        for f in (self.out / best[0]).iterdir():
            if f.is_file():
                shutil.copy2(f, self.out / f.name)
        for r in self.runs:
            shutil.rmtree(self.out / r["name"], ignore_errors=True)
        self.a.store.event(f"Kept version {best[2] + 1} of {len(self.runs)}: it did best on pictures it had not learned from.", self.id)
        return {**res, "best": best[2] + 1}
