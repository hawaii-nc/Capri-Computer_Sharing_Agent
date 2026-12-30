"""Turns a folder of pictures into something a borrowed computer can train on.

The folder holds one sub-folder per kind of thing ("cats", "dogs"). Pictures are shrunk here, so the
other computer needs no image library and much less is sent to it.
"""
from __future__ import annotations

import gzip
import json
import re
from pathlib import Path

SIZE = 64
KINDS = {".jpg", ".jpeg", ".png", ".bmp", ".gif", ".webp", ".tif", ".tiff"}
MIN_EACH, MAX_TOTAL = 5, 6000
HOW = "Make one folder, put a folder inside it for each thing to tell apart (for example cats and dogs), and put at least 5 pictures in each."


def wants(text: str) -> bool:
    """Is this sentence asking to train on pictures?"""
    t = text.lower()
    return bool(re.search(r"\b(train|teach|fit)\b", t) and re.search(r"\b(images?|photos?|pictures?|pics)\b", t))


def find_folder(text: str) -> str | None:
    """A folder path written in a sentence, with or without quotes around it."""
    tries = re.findall(r'"([^"]+)"', text)
    if m := re.search(r"(?:[A-Za-z]:[\\/]|~[\\/]|(?<!\S)/).*", text):
        words = m[0].split(" ")
        tries += [" ".join(words[:n]) for n in range(len(words), 0, -1)]
    for c in tries:
        c = c.strip().rstrip(".,!?")
        if c and Path(c).expanduser().is_dir():
            return c
    return None


def prepare(folder: str) -> tuple[dict[str, bytes], dict]:
    from PIL import Image, ImageOps

    root = Path(folder.strip().strip('"')).expanduser()
    if not folder.strip() or not root.is_dir():
        raise ValueError(f"I can't find that folder of pictures. {HOW}")
    groups = {}
    for d in sorted(p for p in root.iterdir() if p.is_dir() and not p.name.startswith(".")):
        found = sorted(f for f in d.rglob("*") if f.suffix.lower() in KINDS and f.is_file())
        if found:
            groups[d.name] = found
    if len(groups) < 2:
        raise ValueError(f"I need at least two folders of pictures inside {root.name}. {HOW}")
    if sum(map(len, groups.values())) > MAX_TOTAL:
        raise ValueError(f"That is more than {MAX_TOTAL} pictures. Use fewer for now.")
    pixels, labels, classes, skipped = bytearray(), [], [], 0
    for name, found in groups.items():
        good = []
        for f in found:
            try:
                with Image.open(f) as im:
                    small = ImageOps.fit(ImageOps.exif_transpose(im).convert("RGB"), (SIZE, SIZE))
                good.append(small.tobytes())
            except (OSError, ValueError, Image.DecompressionBombError):
                skipped += 1
        if len(good) < MIN_EACH:
            raise ValueError(f"The folder “{name}” has only {len(good)} pictures I can open. Each needs at least {MIN_EACH}.")
        labels += [len(classes)] * len(good)
        classes.append(name)
        pixels += b"".join(good)
    meta = {"classes": classes, "labels": labels, "size": SIZE}
    info = {"classes": classes, "count": len(labels), "skipped": skipped}
    return {"images.bin.gz": gzip.compress(bytes(pixels), 1), "meta.json": json.dumps(meta).encode()}, info
