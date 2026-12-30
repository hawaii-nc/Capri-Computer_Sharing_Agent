"""How work is divided between unequal computers. No network and no files here, so every rule can be tested with a fake clock.

Speeds are relative (a plain laptop processor is 1). They start as a guess from the hardware, and the first finished
piece of work replaces the guess.
"""
from __future__ import annotations

import re
import time

FIRST_GUESS = 60.0  # seconds a speed-1 computer is taken to need for one item, until something has been measured
READY = 30.0  # seconds to get going, until measured

# These share the processor's memory and are far slower than a separate card.
BUILT_IN = re.compile(r"intel\(r\) (u?hd |iris|graphics)|radeon\(tm\) graphics|radeon graphics|vega \d+ graphics|radeon(\(tm\))? \d{3}m\b|adreno|microsoft basic", re.I)


def cards(info: dict) -> list[dict]:
    """The separate graphics cards in a computer."""
    return [g for g in info.get("gpus") or [] if not BUILT_IN.search(str(g.get("name")))]


def is_nvidia(g: dict) -> bool:
    return bool(re.search(r"nvidia|geforce|rtx|gtx|quadro|tesla", str(g.get("name")), re.I))


def cpu_speed(info: dict) -> float:
    return max(.25, min(4.0, (info.get("cpus") or 1) / 12))


def guess(info: dict, kind: str) -> float:
    """Relative speed for a kind of work, before anything has been measured. Rough on purpose."""
    cpu, own = cpu_speed(info), cards(info)
    if kind == "render":
        best = max([10 if is_nvidia(g) and re.search(r"rtx", g["name"], re.I) else 6 if is_nvidia(g) else 5 for g in own], default=2 if info.get("gpus") else 0)
        return max(cpu, best)
    return max(cpu, 10) if trains_on_card(info) else cpu


def trains_on_card(info: dict) -> bool:
    """Training and Python programs can use NVIDIA cards only: in a container, or in the safety box once the host says the card can."""
    ways = [r.get("tier") for r in info.get("runtimes") or [] if r.get("ready")]
    return any(is_nvidia(g) and ("container" in ways or g.get("train")) for g in cards(info))


def hardware(info: dict) -> str:
    """What to call this computer's hardware on the page."""
    own = cards(info)
    if any(is_nvidia(g) for g in own):
        return "NVIDIA graphics"
    if any(re.search(r"amd|radeon", str(g.get("name")), re.I) for g in own):
        return "AMD graphics"
    if own:
        return "Intel graphics"
    return "Built-in graphics" if info.get("gpus") else "No graphics card"


class Split:
    """Who does which items. A computer that joins takes from the ends of the others' lists, just enough that all finish together."""

    def __init__(self, items, clock=time.monotonic):
        self.clock, self.items = clock, list(items)
        self.done: dict = {}  # item -> who finished it
        self.waiting = list(self.items)  # nobody has these
        self.lists: dict[str, list] = {}  # computer -> what it still owes, in the order it works
        self.speed: dict[str, float] = {}
        self.ready: dict[str, float] = {}
        self.began: dict[str, float] = {}
        self.last: dict[str, float] = {}  # when it last finished something, since it was given its list
        self.took: dict[str, list[float]] = {}  # measured seconds per item

    def join(self, who: str, speed: float, ready: float = READY) -> None:
        self.speed[who] = speed
        self.ready.setdefault(who, ready)

    def finished(self) -> bool:
        return len(self.done) == len(self.items)

    def count(self, who: str) -> int:
        return sum(w == who for w in self.done.values())

    def measured(self, who: str, seconds: float) -> None:
        self.took[who] = [*self.took.get(who, []), max(.001, seconds)][-5:]

    def pace(self, who: str) -> float:
        """Seconds this computer needs for one item."""
        if t := self.took.get(who):
            return sum(t) / len(t)
        known = sorted(sum(t) / len(t) * self.speed.get(w, 1) for w, t in self.took.items())
        return (known[len(known) // 2] if known else FIRST_GUESS) / self.speed.get(who, 1)

    def _load(self, who: str) -> tuple[float, float]:
        """Seconds until it is through its list, and seconds per item. One that has gone quiet counts as slower and slower."""
        todo, p, now = self.lists.get(who) or [], self.pace(who), self.clock()
        if not todo:
            return 0.0, p
        quiet = now - (self.last[who] if who in self.last else self.began.get(who, now) + self.ready.get(who, READY))
        if quiet > p:
            p = quiet
            return p * len(todo), p
        return p - quiet + p * (len(todo) - 1), p

    def left(self) -> float:
        """Seconds until everything handed out is finished."""
        return max((self._load(w)[0] for w in self.lists), default=0.0)

    def take(self, who: str, dry: bool = False) -> list:
        """What this computer should do next. Empty means it would not speed anything up. `dry` only asks."""
        if self.waiting:
            mine, steal = list(self.waiting), None
        else:
            mine, steal = self._help(who)
        if mine and not dry:
            if steal is None:
                self.waiting = []
            else:
                for v, n in steal.items():
                    del self.lists[v][len(self.lists[v]) - n:]
            self.lists[who], self.began[who] = list(mine), self.clock()
            self.last.pop(who, None)
        return mine

    def _help(self, who: str) -> tuple[list, dict]:
        ready, p = self.ready.get(who, READY), self.pace(who)
        state = {v: self._load(v) for v, todo in self.lists.items() if v != who and todo}
        load, keep, mine = {v: x[0] for v, x in state.items()}, {v: len(self.lists[v]) for v in state}, []
        steal: dict[str, int] = {}
        while able := [v for v in load if keep[v] > 1]:  # the first item is already being worked on
            v = max(able, key=load.get)
            if ready + (len(mine) + 1) * p >= load[v]:
                break
            keep[v] -= 1
            mine.append(self.lists[v][keep[v]])
            load[v] -= state[v][1]
            steal[v] = steal.get(v, 0) + 1
        if mine:
            before, after = max(state[v][0] for v in steal), max(ready + len(mine) * p, *(load[v] for v in steal))
            if before - after > max(2, .03 * before):
                return sorted(mine, key=self.items.index), steal
        for v in sorted(state, key=lambda v: -state[v][0]):  # a slow computer's current item may be quicker done again here
            head = self.lists[v][0]
            if ready + p < .7 * state[v][0] and not any(head in todo for w, todo in self.lists.items() if w != v):
                return [head], {}
        return [], {}

    def finish(self, item, who: str) -> bool:
        """False if someone else got there first, or it was never part of this job."""
        now = self.clock()
        if who in self.began and item in self.items:
            if who not in self.last and self.took.get(who):
                self.ready[who] = max(0.0, now - self.began[who] - self.took[who][-1])
            self.last[who] = now
        if item in self.done or item not in self.items:
            return False
        self.done[item] = who
        self.waiting = [x for x in self.waiting if x != item]
        for todo in self.lists.values():
            if item in todo:
                todo.remove(item)
        return True

    def give_back(self, who: str) -> None:
        mine = self.lists.pop(who, [])
        elsewhere = {x for todo in self.lists.values() for x in todo}
        back = {*self.waiting, *(x for x in mine if x not in elsewhere)}
        self.waiting = [x for x in self.items if x in back]

    def learned(self) -> dict[str, float]:
        """Relative speeds as this job showed them, once two computers can be compared."""
        seen = {w: sum(t) / len(t) for w, t in self.took.items() if w in self.speed}
        if len(seen) < 2:
            return {}
        scale = 1.0
        for w, p in seen.items():
            scale *= (p * self.speed[w]) ** (1 / len(seen))
        return {w: scale / p for w, p in seen.items()}


def pour(total: int, ready: dict[str, float], pace: dict[str, float], step: int = 1) -> dict[str, int]:
    """Divide `total` equal bits so that everyone finishes together. A computer that would only hold things up gets none."""
    n = {w: 0 for w in ready}
    while total > 0:
        k = min(step, total)
        w = min(n, key=lambda w: ready[w] + (n[w] + k) * pace[w])
        n[w] += k
        total -= k
    return {w: k for w, k in n.items() if k}
