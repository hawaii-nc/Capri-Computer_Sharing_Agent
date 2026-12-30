"""Tar packing and unpacking that only ever accepts plain files and folders."""
from __future__ import annotations

import io
import os
import tarfile
from pathlib import Path, PurePosixPath


class ArchiveError(Exception):
    pass


def pack(files: dict[str, bytes]) -> bytes:
    buf = io.BytesIO()
    with tarfile.open(fileobj=buf, mode="w") as t:
        for name, data in files.items():
            i = tarfile.TarInfo(name)
            i.size, i.mode = len(data), 0o644
            t.addfile(i, io.BytesIO(data))
    return buf.getvalue()


def read_folder(folder: Path, prefix: str = "in", limit: int = 200 << 20) -> dict[str, bytes]:
    out, total, folder = {}, 0, folder.resolve()
    for p in sorted(folder.rglob("*")):
        rel = p.relative_to(folder)
        if p.is_symlink() or not p.is_file() or any(x in (".git", "__pycache__", "node_modules", ".venv") for x in rel.parts):
            continue
        total += p.stat().st_size
        if total > limit:
            raise ArchiveError(f"{folder} is larger than {limit >> 20} MB")
        out[f"{prefix}/{rel.as_posix()}"] = p.read_bytes()
    return out


def unpack(data: bytes, limit: int = 512 << 20) -> dict[str, bytes]:
    out, total = {}, 0
    try:
        with tarfile.open(fileobj=io.BytesIO(data), mode="r:") as t:
            for m in t:
                n = PurePosixPath(m.name)
                if n.is_absolute() or ".." in n.parts or "\\" in m.name or ":" in m.name:
                    raise ArchiveError(f"unsafe path {m.name!r}")
                if m.isdir():
                    continue
                if not m.isreg():
                    raise ArchiveError(f"{m.name!r} is a link or special file")
                total += m.size
                if total > limit:
                    raise ArchiveError("archive is too large")
                out[str(n)] = t.extractfile(m).read()
    except tarfile.TarError as e:
        raise ArchiveError(str(e)) from e
    return out


def write_files(files: dict[str, bytes], folder: Path) -> None:
    """Write into a folder that only Capri controls."""
    folder.mkdir(parents=True, exist_ok=True)
    root = folder.resolve()
    for name, data in files.items():
        p = root / name
        p.parent.mkdir(parents=True, exist_ok=True)
        if not str(p.parent.resolve() / p.name).startswith(str(root) + os.sep):
            raise ArchiveError(f"unsafe path {name!r}")
        p.write_bytes(data)
