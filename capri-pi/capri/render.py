"""Gets a Blender scene ready to be rendered on a borrowed computer."""
from __future__ import annotations

import json
import re
import shutil
import time
from pathlib import Path

from .sharing import Split
from .transfer import SKIP, size_of, tree

MAX_BYTES, MAX_FRAMES = 20 << 30, 10000


def find_blend(text: str) -> str | None:
    """A .blend path written in a sentence, with or without quotes."""
    m = re.search(r'"([^"]+\.blend)"', text, re.I) or re.search(r"((?:[A-Za-z]:[\\/]|~[\\/]|(?<!\S)/).*?\.blend)\b", text, re.I)
    return m[1] if m else None


def stage(blend: str, start: int, end: int, with_folder: bool, stage_dir: Path) -> dict:
    src = Path(blend.strip().strip('"')).expanduser()
    if src.suffix.lower() != ".blend" or not src.is_file():
        raise ValueError("Pick a Blender file (it ends in .blend).")
    if not 0 <= start <= end or end - start >= MAX_FRAMES:
        raise ValueError(f"Give a first and last frame, at most {MAX_FRAMES} frames apart.")
    scene = stage_dir / "scene"
    if with_folder:
        home, folder = Path.home().resolve(), src.parent.resolve()
        if folder == home or folder in home.parents or (folder.parent == home and folder.name.lower() in ("desktop", "documents", "downloads", "pictures", "videos")):
            raise ValueError("Put the scene and its textures in their own folder first, so Capri doesn't send everything else.")
        if size_of(tree(folder)) > MAX_BYTES:
            raise ValueError("That folder is larger than 20 GB.")
        shutil.copytree(folder, scene, ignore=shutil.ignore_patterns(*SKIP, "*.blend1", "*.blend2"))
    else:
        if src.stat().st_size > MAX_BYTES:
            raise ValueError("That scene is larger than 20 GB.")
        scene.mkdir(parents=True)
        shutil.copy2(src, scene / src.name)
    info = {"blend": src.name, "start": start, "end": end}
    (stage_dir / "render.json").write_text(json.dumps(info), encoding="utf-8")
    return info


class Share(Split):
    """The frames of one render. The first copy of a frame to arrive counts; later ones are dropped."""

    def __init__(self, frames, folder: Path, clock=time.monotonic):
        super().__init__(frames, clock)
        self.folder, self.total = folder, len(self.items)
        self.home: dict[int, Path] = {}
        for f in folder.glob("frame_*"):
            if f.suffix != ".part" and (n := frame_number(f)) in self.items:
                self.home[n] = f
                self.finish(n, "")

    def arrived(self, path: Path, who: str = "") -> Path | None:
        n = frame_number(path)
        if not self.finish(n, who):
            return None
        self.home[n] = Path(shutil.move(path, self.folder / path.name))
        return self.home[n]


def frame_number(path: Path) -> int | None:
    m = re.fullmatch(r"frame_(\d{5,})\.\w+", path.name)
    return int(m[1]) if m else None
