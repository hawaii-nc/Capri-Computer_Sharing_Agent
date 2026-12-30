"""Capri's small brain. It reads a request and fills in a short form; everything else is ordinary code.

A small model is good at "which of these is it?" and poor at planning or writing programs, so that is all it is asked.
The form is enforced by the model server, and every value is checked again here because the choice can still be wrong.
"""
from __future__ import annotations

import re
from pathlib import Path

from . import images
from .providers import Provider, ProviderError, parse_json

# name -> what the model is told
RECIPES = {
    "train_pictures": "teach a model to recognise, sort or tell apart things you can see, from photos or images",
    "train_table": "teach a model to predict something from a spreadsheet, CSV or table",
    "tune_text_model": "teach a language model or chatbot to write or talk, from the user's own texts or messages",
    "render_blender": "render a 3D scene, animation or .blend file",
    "subtitles": "turn speech in video or audio into subtitles, captions or a written transcript",
    "convert_media": "compress, resize, cut or change the format of video, audio or picture files",
    "run_program": "run a script, .py file or program the user already has, whatever its name says",
    "edit_code": "write, change, fix or test code in the user's project",
    "something_new": "any other heavy work for a computer that fits none of the above",
    "just_talk": "a question, a greeting or small talk; there is no job to run",
}
NUMBERS = ("first_frame", "last_frame", "rounds")

JOB = {"type": "object", "properties": {"job": {"type": "string", "enum": list(RECIPES)}}, "required": ["job"]}
FRAMES = {"type": "object", "properties": {n: {"type": ["integer", "null"]} for n in NUMBERS[:2]}, "required": list(NUMBERS[:2])}
ROUNDS = {"type": "object", "properties": {"rounds": {"type": ["integer", "null"]}}, "required": ["rounds"]}
PROMPT = ("You sort requests for Capri, which runs jobs on another computer. Choose the one job that matches what the user wants done.\n"
          + "\n".join(f"- {k}: {v}" for k, v in RECIPES.items())
          + "\nfirst_frame and last_frame are only for renders, rounds is only for training (also called epochs or passes). "
            "Use null for every number the user did not say. Reply with JSON only.")

REPLY = {"type": "object", "properties": {"reply": {"type": "string"}}, "required": ["reply"]}


async def understand(text: str, provider: Provider) -> dict:
    """Two short questions beat one long form: most requests need only the first."""
    ask = [{"role": "system", "content": PROMPT}, {"role": "user", "content": text[:2000]}]
    first = await provider.chat(ask, want_json=JOB)
    r = parse_json(first)
    form = FRAMES if r.get("job") == "render_blender" else ROUNDS if str(r.get("job")).startswith(("train", "tune")) else None
    if form and re.search(r"\d", text):
        what = "Which frames did the user ask for?" if form is FRAMES else "How many rounds did the user ask for?"
        r |= parse_json(await provider.chat([*ask, {"role": "assistant", "content": first}, {"role": "user", "content": what + " JSON only, null if not said."}], want_json=form))
    return checked(r, text)


def checked(r: dict, text: str) -> dict:
    if r.get("job") not in RECIPES:
        raise ProviderError("the model chose a job that does not exist")
    said = {int(n) for n in re.findall(r"\d{1,6}", text)}
    out = {"job": r["job"]}
    for n in NUMBERS:
        v = r.get(n)
        # a number the user never wrote is a guess, so it is dropped
        out[n] = v if isinstance(v, int) and not isinstance(v, bool) and v in said else None
    if out["job"] != "render_blender":
        out["first_frame"] = out["last_frame"] = None
    if not out["job"].startswith(("train", "tune")):
        out["rounds"] = None
    return out


# ---- from the form to something Capri can show and do ----
# what a person picks from when Capri misunderstood
CHOICES = {
    "render_blender": "Render a Blender scene",
    "train_pictures": "Train on pictures",
    "run_program": "Run a program",
    "edit_code": "Work on code",
    "train_table": "Learn from a table",
    "tune_text_model": "Learn from my writing",
    "subtitles": "Subtitles or transcript",
    "convert_media": "Convert or shrink files",
}


def corrected(job: str, text: str) -> dict:
    """The person said which job they meant, so the model is not asked again."""
    if job not in CHOICES:
        raise ValueError("pick one of the jobs")
    n = [int(x) for x in re.findall(r"(?<![\\/.\w])\d{1,5}(?![\\/.\w])", re.sub(r'"[^"]*"', "", text))]
    form = {"job": job, "first_frame": n[0] if n else None, "last_frame": n[1] if len(n) > 1 else None, "rounds": n[0] if len(n) == 1 else None}
    return plan(form, text)


# recipe -> (what is still needed, how to ask for it)
NEEDS = {
    "render_blender": ("blend", "Which Blender scene?"),
    "train_pictures": ("folder", "Which folder of pictures? It should hold one folder for each thing to tell apart."),
    "run_program": ("program", "Which Python program?"),
    "edit_code": (None, ""),
}
NOT_YET = {
    "train_table": "train a model on a table",
    "tune_text_model": "teach a language model from your texts",
    "subtitles": "turn speech into text",
    "convert_media": "convert video, audio or pictures",
    "something_new": "do something I have no recipe for",
}


def find_file(text: str, ending: str) -> str:
    """An existing file with this ending, written as a full path in the sentence."""
    e = re.escape(ending)
    m = re.search(rf'"([^"]+{e})"', text, re.I) or re.search(rf"((?:[A-Za-z]:[\\/]|~[\\/]|(?<!\S)/).*?{e})(?!\w)", text, re.I)
    return m[1] if m and Path(m[1]).expanduser().is_file() else ""


def plan(form: dict, text: str) -> dict:
    """What Capri understood, in words, and the one thing it still has to ask for."""
    job = form["job"]
    p = {"job": job, "text": text, "path": "", "need": None, "ask": "", "ready": job in NEEDS}
    if job == "just_talk":
        return p
    if job in NOT_YET:
        return p | {"say": f"You want me to {NOT_YET[job]}. I understand that, but I don’t have a tested way of doing it yet."}
    need, ask = NEEDS[job]
    if job == "render_blender":
        p["path"] = find_file(text, ".blend")
        p["first"] = form["first_frame"] if form["first_frame"] is not None else 1
        p["last"] = form["last_frame"] if form["last_frame"] is not None else p["first"]
        p["frames_said"] = form["first_frame"] is not None or form["last_frame"] is not None
        p["say"] = "Render a Blender scene and bring every frame back. If several computers are connected, they share the work by speed."
    elif job == "train_pictures":
        p["path"] = images.find_folder(text) or ""
        p["rounds"] = form["rounds"] or 30
        p["say"] = "Train a model on your pictures on the connected computer and bring it back."
    elif job == "run_program":
        p["path"] = find_file(text, ".py")
        p["say"] = "Run your Python program on the connected computer. Only that one file is sent."
        p["times"] = max(1, min(2000, int(m[1]))) if (m := re.search(r"\b(\d{1,4})\s*(?:times|x\b|runs\b)", text, re.I)) else 1
    else:
        p["say"] = "Work on your code. The connected computer’s owner picks the project folder and reviews every change."
    if need and not p["path"]:
        p["need"], p["ask"] = need, ask
    return p
