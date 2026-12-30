"""Decides what a request means and where each task should run."""
from __future__ import annotations

import re
from dataclasses import dataclass

from .providers import Provider, ProviderError, parse_json

KINDS = ("train", "code", "run", "chat", "render")
PI_OK_SECONDS = 20.0  # work the Pi finishes in this time is not worth asking an owner for


@dataclass
class Place:
    where: str  # "pi" or "host"
    why: str


def train_cost_s(params: dict, pi_rate: float) -> float:
    """Rough seconds on the Pi. pi_rate is samples per second, measured by `capri bench` when available."""
    return params.get("epochs", 10) * params.get("samples", 1437) * params.get("copies", 1) * (params.get("width", 32) / 32) ** 2 / pi_rate


def place(kind: str, params: dict, pi_rate: float = 4000.0) -> Place:
    want = params.get("where", "auto")
    if kind == "code":
        return Place("host", "it needs a project folder that the host owner picks")
    if kind == "chat":
        return Place("host", "it uses the connected computer's local AI model")
    if kind == "render":
        return Place("host", "it renders in Blender on that computer")
    if want in ("pi", "host"):
        return Place(want, "you chose it")
    if params.get("gpu") == "required":
        return Place("host", "it needs a GPU")
    if kind == "train":
        s = train_cost_s(params, pi_rate)
        return Place("pi", f"it should take about {human(max(1, s))} here") if s <= PI_OK_SECONDS else Place("host", f"it would take about {human(s)} here")
    return Place("host", "Capri can't tell how heavy this program is, and programs run in the host's sandbox")


def human(s: float) -> str:
    return f"{round(s)} s" if s < 120 else f"{round(s / 60)} min" if s < 7200 else f"{s / 3600:.1f} h"


def by_rules(text: str) -> list[dict] | None:
    """Clear requests need no model."""
    t = text.lower()
    if re.search(r"\b(train|fit)\b", t) and re.search(r"\b(model|classifier|network|digits?)\b", t):
        p: dict = {}
        if m := re.search(r"(\d+)\s*epochs?", t):
            p["epochs"] = max(1, min(1000, int(m[1])))
        return [{"kind": "train", "title": "Train a digit classifier", "params": p}]
    if re.search(r"\b(fix|implement|refactor|add|continue|finish|write)\b", t) and re.search(r"\b(code|repo|project|tests?|function|bug|module|class|script)\b", t):
        return [{"kind": "code", "title": text[:80], "params": {"goal": text}}]
    return None


PROMPT = """You split a request into tasks for a small agent. Reply with JSON only: {"tasks":[{"kind":"train"|"code","title":"short title","params":{}}]}
"train" trains the built-in digit classifier; params may hold "epochs" (integer). "code" edits a project folder the user will pick; params must hold "goal" (a full sentence).
Use at most 4 tasks, in order. If nothing fits, reply {"tasks":[]}."""


async def by_model(text: str, provider: Provider, notes: list[str]) -> list[dict]:
    extra = "\nNotes from the user:\n" + "\n".join(f"- {n}" for n in notes) if notes else ""
    r = parse_json(await provider.chat([{"role": "system", "content": PROMPT}, {"role": "user", "content": text + extra}], want_json=True))
    return checked(r.get("tasks"))


def checked(raw) -> list[dict]:
    """Model output is untrusted. Keep only known kinds with known, bounded parameters."""
    out = []
    for t in raw if isinstance(raw, list) else []:
        if not isinstance(t, dict) or t.get("kind") not in ("train", "code"):
            continue
        p, clean = t.get("params") if isinstance(t.get("params"), dict) else {}, {}
        if t["kind"] == "train" and isinstance(p.get("epochs"), int):
            clean["epochs"] = max(1, min(1000, p["epochs"]))
        if t["kind"] == "code":
            goal = str(p.get("goal") or t.get("title") or "").strip()
            if not goal:
                continue
            clean["goal"] = goal[:2000]
        out.append({"kind": t["kind"], "title": str(t.get("title") or t["kind"])[:120], "params": clean})
    if not out:
        raise ProviderError("Capri could not turn that into a task it knows how to do")
    return out[:4]
