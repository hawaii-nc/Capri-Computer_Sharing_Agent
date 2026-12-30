"""Everything Capri remembers, in one SQLite file plus a folder of saves and results on the Pi."""
from __future__ import annotations

import json
import shutil
import sqlite3
import time
import uuid
from pathlib import Path

from .wire import sha

SCHEMA = """
CREATE TABLE IF NOT EXISTS hosts(fp TEXT PRIMARY KEY, name TEXT, paired_at REAL, last_seen REAL);
CREATE TABLE IF NOT EXISTS tasks(id TEXT PRIMARY KEY, kind TEXT, title TEXT, params TEXT, state TEXT, place TEXT DEFAULT '', note TEXT DEFAULT '',
  progress REAL, metrics TEXT DEFAULT '{}', result TEXT DEFAULT '{}', created REAL, updated REAL);
CREATE TABLE IF NOT EXISTS attempts(id INTEGER PRIMARY KEY, task TEXT, place TEXT, started REAL, ended REAL, status TEXT, resumed_from INTEGER, lost_s REAL);
CREATE TABLE IF NOT EXISTS saves(task TEXT, seq INTEGER, sha256 TEXT, progress REAL, created REAL, PRIMARY KEY(task, seq));
CREATE TABLE IF NOT EXISTS memory(id INTEGER PRIMARY KEY, text TEXT, shareable INTEGER DEFAULT 0, created REAL);
CREATE TABLE IF NOT EXISTS events(id INTEGER PRIMARY KEY, created REAL, task TEXT, text TEXT);
CREATE TABLE IF NOT EXISTS metrics(id INTEGER PRIMARY KEY, created REAL, name TEXT, value REAL, detail TEXT);
CREATE TABLE IF NOT EXISTS settings(key TEXT PRIMARY KEY, value TEXT);
"""
OPEN = ("queued", "waiting", "asking", "running")
KEEP_SAVES = 3


class Store:
    def __init__(self, folder: Path):
        folder.mkdir(parents=True, exist_ok=True, mode=0o700)
        self.folder = folder
        self.db = sqlite3.connect(folder / "capri.db", isolation_level=None)
        (folder / "capri.db").chmod(0o600)
        self.db.row_factory = sqlite3.Row
        self.db.execute("PRAGMA journal_mode=WAL")
        self.db.execute("PRAGMA synchronous=FULL")  # the Pi can lose power at any moment
        self.db.executescript(SCHEMA)
        self.listeners: list = []
        # Anything that was active when power was lost goes back in the queue and resumes from its last save.
        for t in self.q("SELECT id FROM tasks WHERE state IN ('waiting','asking','running')"):
            self.update(t["id"], state="queued", note="Capri restarted")
        self.db.execute("UPDATE attempts SET ended=?, status='interrupted' WHERE ended IS NULL", (time.time(),))

    def q(self, sql: str, *a) -> list[dict]:
        return [dict(r) for r in self.db.execute(sql, a).fetchall()]

    def one(self, sql: str, *a) -> dict | None:
        r = self.db.execute(sql, a).fetchone()
        return dict(r) if r else None

    def changed(self) -> None:
        for f in self.listeners:
            f()

    # tasks
    def add_task(self, kind: str, title: str, params: dict) -> str:
        i, now = uuid.uuid4().hex[:12], time.time()
        self.db.execute("INSERT INTO tasks(id,kind,title,params,state,created,updated) VALUES(?,?,?,?,?,?,?)", (i, kind, title[:200], json.dumps(params), "queued", now, now))
        self.event(f"Added “{title[:120]}”.", i)
        return i

    def task(self, i: str) -> dict | None:
        return self._load(self.one("SELECT * FROM tasks WHERE id=?", i))

    def tasks(self, limit: int = 50) -> list[dict]:
        return [self._load(t) for t in self.q("SELECT * FROM tasks ORDER BY created DESC LIMIT ?", limit)]

    def next_task(self) -> dict | None:
        return self._load(self.one("SELECT * FROM tasks WHERE state='queued' ORDER BY created LIMIT 1"))

    def queued(self) -> list[dict]:
        return [self._load(t) for t in self.q("SELECT * FROM tasks WHERE state='queued' ORDER BY created")]

    @staticmethod
    def _load(t: dict | None) -> dict | None:
        if t:
            for k in ("params", "metrics", "result"):
                t[k] = json.loads(t[k] or "{}")
        return t

    def update(self, i: str, **kw) -> None:
        kw["updated"] = time.time()
        for k in ("params", "metrics", "result"):
            if k in kw:
                kw[k] = json.dumps(kw[k])
        self.db.execute(f"UPDATE tasks SET {','.join(f'{k}=?' for k in kw)} WHERE id=?", (*kw.values(), i))
        self.changed()

    # attempts, for the recovery numbers
    def begin(self, task: str, place: str, resumed_from: int) -> int:
        return self.db.execute("INSERT INTO attempts(task,place,started,resumed_from) VALUES(?,?,?,?)", (task, place, time.time(), resumed_from)).lastrowid

    def end(self, attempt: int, status: str, lost_s: float | None = None) -> None:
        self.db.execute("UPDATE attempts SET ended=?,status=?,lost_s=? WHERE id=?", (time.time(), status, lost_s, attempt))

    # saves
    def save_dir(self, task: str) -> Path:
        d = self.folder / "saves" / task
        d.mkdir(parents=True, exist_ok=True)
        return d

    def add_save(self, task: str, seq: int, data: bytes, digest: str, progress: float | None) -> bool:
        if sha(data) != digest:
            return False
        d = self.save_dir(task)
        tmp, final = d / f"{seq}.tmp", d / f"{seq}.tar"
        with open(tmp, "wb") as f:
            f.write(data)
            f.flush()
            import os
            os.fsync(f.fileno())
        tmp.replace(final)
        self.db.execute("INSERT OR REPLACE INTO saves VALUES(?,?,?,?,?)", (task, seq, digest, progress, time.time()))
        for old in self.q("SELECT seq FROM saves WHERE task=? ORDER BY seq DESC LIMIT -1 OFFSET ?", task, KEEP_SAVES):
            (d / f"{old['seq']}.tar").unlink(missing_ok=True)
            self.db.execute("DELETE FROM saves WHERE task=? AND seq=?", (task, old["seq"]))
        return True

    def last_save(self, task: str) -> tuple[int, bytes, float | None] | None:
        """Newest save that is still intact on disk."""
        for s in self.q("SELECT * FROM saves WHERE task=? ORDER BY seq DESC", task):
            p = self.save_dir(task) / f"{s['seq']}.tar"
            if p.exists() and sha(data := p.read_bytes()) == s["sha256"]:
                return s["seq"], data, s["progress"]
        return None

    def drop_saves(self, task: str) -> None:
        shutil.rmtree(self.folder / "saves" / task, ignore_errors=True)
        self.db.execute("DELETE FROM saves WHERE task=?", (task,))

    def delete_task(self, i: str) -> None:
        t = self.task(i)
        if not t:
            return
        self.drop_saves(i)
        shutil.rmtree(self.folder / "results" / Path(i).name, ignore_errors=True)
        (self.folder / "results" / f"{Path(i).name}.log").unlink(missing_ok=True)
        if stage := t["params"].get("stage"):
            shutil.rmtree(self.folder / "inputs" / Path(str(stage)).name, ignore_errors=True)
        self.db.execute("DELETE FROM attempts WHERE task=?", (i,))
        self.db.execute("DELETE FROM tasks WHERE id=?", (i,))
        self.changed()

    def result_dir(self, task: str) -> Path:
        d = self.folder / "results" / task
        d.mkdir(parents=True, exist_ok=True)
        return d

    # hosts
    def trust(self, fp: str, name: str) -> None:
        self.db.execute("INSERT OR REPLACE INTO hosts VALUES(?,?,?,?)", (fp, name, time.time(), time.time()))
        self.changed()

    def trusted(self, fp: str) -> bool:
        return self.one("SELECT fp FROM hosts WHERE fp=?", fp) is not None

    def forget_host(self, fp: str) -> None:
        self.db.execute("DELETE FROM hosts WHERE fp=?", (fp,))
        self.changed()

    # memory
    def remember(self, text: str, shareable: bool = False) -> int:
        i = self.db.execute("INSERT INTO memory(text,shareable,created) VALUES(?,?,?)", (text[:4000], int(shareable), time.time())).lastrowid
        self.changed()
        return i

    def memories(self, shareable_only: bool = False) -> list[dict]:
        return self.q("SELECT * FROM memory" + (" WHERE shareable=1" if shareable_only else "") + " ORDER BY id")

    def forget(self, i: int) -> None:
        self.db.execute("DELETE FROM memory WHERE id=?", (i,))
        self.changed()

    # log, settings, local metrics
    def event(self, text: str, task: str = "") -> None:
        self.db.execute("INSERT INTO events(created,task,text) VALUES(?,?,?)", (time.time(), task, text))
        self.changed()

    def events(self, n: int = 50) -> list[dict]:
        return self.q("SELECT * FROM events ORDER BY id DESC LIMIT ?", n)

    def get(self, key: str, default=None):
        r = self.one("SELECT value FROM settings WHERE key=?", key)
        return json.loads(r["value"]) if r else default

    def set(self, key: str, value) -> None:
        self.db.execute("INSERT OR REPLACE INTO settings VALUES(?,?)", (key, json.dumps(value)))

    def metric(self, name: str, value: float, **detail) -> None:
        if self.get("metrics", False):  # opt-in, and it never leaves the Pi
            self.db.execute("INSERT INTO metrics(created,name,value,detail) VALUES(?,?,?,?)", (time.time(), name, value, json.dumps(detail)))
