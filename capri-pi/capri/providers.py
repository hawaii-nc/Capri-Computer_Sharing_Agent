"""Where Capri's thinking comes from. No vendor is built in: pick one in settings, or none.

  host    the host owner's local model (Ollama), used only when the owner allows it
  ollama  an Ollama server you run yourself, on the Pi or elsewhere on your network
  openai  any server with an OpenAI-style /chat/completions endpoint, with your key
  none    fixed rules only
"""
from __future__ import annotations

import json
import os
from typing import Protocol

import aiohttp


class ProviderError(Exception):
    pass


class Provider(Protocol):
    name: str
    private: bool  # True when text stays on hardware you own

    async def chat(self, messages: list[dict], want_json: bool | dict = False) -> str: ...  # a dict is a JSON schema


def pick_model(installed: list[str], preferred: str = "") -> str | None:
    if preferred in installed:
        return preferred
    text = [m for m in installed if "embed" not in m]
    return next((m for m in text if "coder" in m or "code" in m), text[0] if text else None)


class HostModel:
    name, private = "host", False

    def __init__(self, session, grant: dict, preferred: str = ""):
        self.session, self.grant = session, grant
        self.model = pick_model(grant.get("models") or [], preferred)
        if not self.model:
            raise ProviderError("the host has no language model installed in Ollama")

    async def chat(self, messages, want_json=False):
        r = await self.session.ask("model.chat", {"grant_id": self.grant["grant_id"], "model": self.model, "messages": messages, "json": bool(want_json)}, timeout=620)
        return str(r.body.get("content", ""))


async def _post(url: str, body: dict, headers: dict | None = None) -> dict:
    try:
        async with aiohttp.ClientSession(timeout=aiohttp.ClientTimeout(total=600)) as s, s.post(url, json=body, headers=headers or {}) as r:
            if r.status != 200:
                raise ProviderError(f"the model server answered {r.status}")
            return await r.json()
    except (aiohttp.ClientError, TimeoutError) as e:
        raise ProviderError(f"the model server could not be reached: {type(e).__name__}") from e


class OllamaModel:
    name, private = "ollama", True

    def __init__(self, url: str, model: str):
        self.url, self.model = url.rstrip("/"), model

    async def chat(self, messages, want_json=False):
        b = {"model": self.model, "messages": messages, "stream": False, "options": {"temperature": 0.1}}
        if isinstance(want_json, dict):  # a short form to fill in: no thinking aloud, no rambling, and stay loaded for the next one
            b |= {"format": want_json, "think": False, "keep_alive": "10m", "options": {"temperature": 0, "num_predict": 120, "num_ctx": 4096}}
        elif want_json:
            b["format"] = "json"
        return (await _post(self.url + "/api/chat", b)).get("message", {}).get("content", "")


class OpenAIStyle:
    name, private = "openai", False

    def __init__(self, url: str, model: str, key: str):
        self.url, self.model, self.key = url.rstrip("/"), model, key

    async def chat(self, messages, want_json=False):
        b = {"model": self.model, "messages": messages}
        if want_json:
            b["response_format"] = {"type": "json_object"}
        r = await _post(self.url + "/chat/completions", b, {"Authorization": f"Bearer {self.key}"})
        try:
            return r["choices"][0]["message"]["content"] or ""
        except (KeyError, IndexError, TypeError) as e:
            raise ProviderError("the model server sent an unexpected answer") from e


def own_provider(settings: dict) -> Provider | None:
    """A provider that works without a host. The key is read from the environment, never from the database."""
    kind = settings.get("kind", "host")
    if kind == "ollama" and settings.get("model"):
        return OllamaModel(settings.get("url") or "http://127.0.0.1:11434", settings["model"])
    if kind == "openai" and settings.get("model") and settings.get("url"):
        key = os.environ.get("CAPRI_API_KEY", "")
        if not key:
            raise ProviderError("set CAPRI_API_KEY to use this provider")
        return OpenAIStyle(settings["url"], settings["model"], key)
    return None


def parse_json(text: str) -> dict:
    """Small models wrap JSON in prose or code fences. Take the outermost object."""
    a, b = text.find("{"), text.rfind("}")
    if a < 0 or b < a:
        raise ProviderError("the model did not return JSON")
    try:
        out = json.loads(text[a:b + 1])
    except ValueError as e:
        raise ProviderError("the model returned broken JSON") from e
    if not isinstance(out, dict):
        raise ProviderError("the model returned the wrong shape")
    return out
