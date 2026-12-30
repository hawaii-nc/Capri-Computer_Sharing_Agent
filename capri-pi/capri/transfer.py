"""Big files. Inputs go to the host in pieces straight from disk and carry on where they stopped;
results come back one file at a time. The other half is capri-host/transfer.go."""
from __future__ import annotations

import asyncio
import hashlib
import os
from pathlib import Path, PurePosixPath
from typing import Callable

from .archive import ArchiveError

PART = 4 << 20
SKIP = (".git", "__pycache__", "node_modules", ".venv")


def tree(folder: Path, prefix: str = "in") -> dict[str, Path]:
    """Every plain file in a folder, named for the job. Nothing is read yet."""
    folder = folder.resolve()
    return {f"{prefix}/{p.relative_to(folder).as_posix()}": p for p in sorted(folder.rglob("*"))
            if p.is_file() and not p.is_symlink() and not any(x in SKIP for x in p.relative_to(folder).parts)}


def as_bytes(files: dict) -> dict[str, bytes]:
    return {k: v.read_bytes() if isinstance(v, Path) else v for k, v in files.items()}


def size_of(files: dict) -> int:
    return sum(v.stat().st_size if isinstance(v, Path) else len(v) for v in files.values())


def _hash(source) -> str:
    h = hashlib.sha256()
    if isinstance(source, Path):
        with open(source, "rb") as f:
            while b := f.read(PART):
                h.update(b)
    else:
        h.update(source)
    return h.hexdigest()


async def upload(s, grant_id: str, files: dict, progress: Callable[[int, int], None], stop: Callable[[], None]) -> list[dict]:
    """Send job inputs and return the list to put in job.submit. `stop` raises if the task was cancelled."""
    total, done, out = size_of(files), 0, []
    for name, source in files.items():
        stop()
        size = source.stat().st_size if isinstance(source, Path) else len(source)
        digest = await asyncio.to_thread(_hash, source)
        meta = {"grant_id": grant_id, "sha256": digest}
        have = int((await s.ask("file.offer", {**meta, "size": size}, timeout=600)).body.get("offset", 0))
        done += have
        if have < size:
            f = open(source, "rb") if isinstance(source, Path) else None
            try:
                if f:
                    f.seek(have)
                while have < size:
                    stop()
                    part = f.read(min(PART, size - have)) if f else source[have:have + PART]
                    if not part:
                        raise ArchiveError(f"{name} changed while it was being sent")
                    await s.send("file.part", {**meta, "offset": have}, blob=part)
                    have += len(part)
                    done += len(part)
                    progress(done, total)
            finally:
                if f:
                    f.close()
        await s.ask("file.done", meta, timeout=600)
        out.append({"path": name, "sha256": digest, "size": size})
    return out


class Receiver:
    """Writes job.file pieces into a result folder. The host is not trusted with names or sizes."""

    def __init__(self, folder: Path, limit: int):
        self.folder, self.limit, self.total = folder, limit, 0

    def take(self, body: dict, blob: bytes) -> str | None:
        """Returns the file's name once all of it has arrived and checks out."""
        name, offset = str(body.get("path", "")), int(body.get("offset", -1))
        n = PurePosixPath(name)
        if not name or n.is_absolute() or ".." in n.parts or "\\" in name or ":" in name:
            raise ArchiveError(f"unsafe result path {name!r}")
        self.total += len(blob)
        if self.total > self.limit:
            raise ArchiveError("the results are larger than the disk space that was approved")
        self.folder.mkdir(parents=True, exist_ok=True)
        root = self.folder.resolve()
        final = root / str(n)
        final.parent.mkdir(parents=True, exist_ok=True)
        if not str(final.parent.resolve()).startswith(str(root)):
            raise ArchiveError(f"unsafe result path {name!r}")
        part = final.with_name(final.name + ".part")
        if offset != 0 and (not part.exists() or part.stat().st_size != offset):
            raise ArchiveError(f"a piece of {name} went missing")
        with open(part, "ab" if offset else "wb") as f:
            f.write(blob)
        if not body.get("sha256"):
            return None
        if _hash(part) != body["sha256"]:
            part.unlink()
            raise ArchiveError(f"{name} was damaged on the way")
        os.replace(part, final)
        return str(n)
