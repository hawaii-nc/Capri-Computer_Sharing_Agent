"""The Pi's end of the encrypted link: accepts connections from hosts, pairs, and exchanges messages."""
from __future__ import annotations

import asyncio
import contextlib
import logging
import secrets
import socket
import time
from typing import Awaitable, Callable

from . import __version__
from .away import sign_in_link
from .store import Store
from .sharing import guess
from .wire import MAX_BLOB, PORT, Identity, Msg, ProtocolError, encode, pair_code, pair_commit, read_msg, sha

log = logging.getLogger("capri.link")
SILENCE = 15.0


class HostGone(Exception):
    """The cable was pulled, the host app closed, or the network dropped."""


class HostError(Exception):
    pass


class Session:
    def __init__(self, link: "Link", reader, writer, fp: str, addr: str):
        self.link, self.r, self.w, self.fp, self.addr = link, reader, writer, fp, addr
        self.name, self.paired, self.info = "host", False, {}
        self.info_ready = asyncio.Event()
        self.info_at = 0.0  # a host sends this again when its owner changes the rules
        self.waiting: dict[str, asyncio.Future] = {}
        self.jobs: dict[str, asyncio.Queue] = {}
        self.away: dict = {}  # what the host says about its side of the Tailscale network
        self.revoked: dict[str, str] = {}
        self.pair: dict | None = None
        self.gone = False
        self.lock = asyncio.Lock()
        self.connected_at = time.time()

    async def send(self, type: str, body: dict | None = None, re: str = "", blob: bytes = b"") -> str:
        if self.gone:
            raise HostGone()
        m = Msg(type, body or {}, re=re, blob=blob)
        try:
            async with self.lock:
                self.w.write(encode(m))
                await asyncio.wait_for(self.w.drain(), 30 + len(blob) / (32 << 10))  # slow internet uploads take a while
        except (OSError, asyncio.TimeoutError) as e:
            self.close()
            raise HostGone() from e
        return m.id

    async def ask(self, type: str, body: dict, blob: bytes = b"", timeout: float = 30) -> Msg:
        m = Msg(type, body, blob=blob)
        fut = self.waiting[m.id] = asyncio.get_running_loop().create_future()
        try:
            async with self.lock:
                if self.gone:
                    raise HostGone()
                self.w.write(encode(m))
                await self.w.drain()
            r: Msg = await asyncio.wait_for(fut, timeout)
        except OSError as e:
            raise HostGone() from e
        except asyncio.TimeoutError as e:
            raise HostError("the host did not answer in time") from e
        finally:
            self.waiting.pop(m.id, None)
        if r.type == "error":
            raise HostError(str(r.body.get("message", "the host refused")))
        return r

    def close(self) -> None:
        if self.gone:
            return
        self.gone = True
        for f in self.waiting.values():
            if not f.done():
                f.set_exception(HostGone())
        for q in self.jobs.values():
            q.put_nowait(None)
        with contextlib.suppress(Exception):
            self.w.transport.abort()

    async def run(self) -> None:
        await self.send("hello", {"name": self.link.name, "software": f"capri-pi {__version__}",
                                  "computer": socket.gethostname()[:40]})
        while True:
            m = await asyncio.wait_for(self._read(), 300)
            await self._handle(m)

    async def _read(self) -> Msg:
        # The host pings every 4 s. Silence for 15 s means it is gone, but a large transfer may take longer in total.
        t = asyncio.ensure_future(read_msg(self.r, MAX_BLOB if self.paired else 0))
        last = self.link.bytes_seen(self)
        while True:
            done, _ = await asyncio.wait({t}, timeout=SILENCE)
            if done:
                return t.result()
            now = self.link.bytes_seen(self)
            if now == last:
                t.cancel()
                raise HostGone()
            last = now

    async def _handle(self, m: Msg) -> None:
        b = m.body
        if m.re and (f := self.waiting.get(m.re)) and not f.done():
            f.set_result(m)
        if m.type == "ping":
            await self.send("pong", re=m.id)
        elif m.type == "hello.ok":
            self.name = str(b.get("name", "host"))[:40]
            self.paired = self.link.store.trusted(self.fp) and bool(b.get("paired"))
            if self.link.store.trusted(self.fp) and not self.paired:
                self.link.store.event(f"{self.name} no longer trusts this Capri. Pair again to use it.")
            self.link.adopt(self)
            self.link.on_change()
        elif m.type.startswith("pair."):
            await self._pairing(m)
        elif not self.paired:
            return  # nothing else is accepted from a stranger
        elif m.type == "host.info":
            self.info, self.info_at = b, time.time()
            if not self.info_ready.is_set():
                self.link.store.db.execute("UPDATE hosts SET last_seen=? WHERE fp=?", (time.time(), self.fp))
                self.link.store.event(f"Connected to {self.name} ({b.get('os')}, {b.get('cpus')} cores).")
            self.info_ready.set()
            await self.offer_away()
            self.link.on_change()
        elif m.type == "away.state":
            self.away = {"state": str(b.get("state"))[:20], "url": sign_in_link(b.get("url"))}
            self.link.on_change()
        elif m.type == "grant.revoked":
            gid = str(b.get("grant_id"))
            self.revoked[gid] = str(b.get("reason", ""))
            await self.link.on_revoked(self, gid, self.revoked[gid])
        elif m.type == "patch.reviewed":
            await self.link.on_review(self, b)
        elif m.type.startswith("job.") and (q := self.jobs.get(str(b.get("job_id")))):
            q.put_nowait(m)

    async def offer_away(self) -> None:
        """Tell the host where Capri is on the private network. Its owner decides whether to use that."""
        if self.paired and self.link.away_address():
            await self.send("away.offer", {"addr": self.link.away_address()})

    # pairing, see PROTOCOL.md
    async def _pairing(self, m: Msg) -> None:
        me = self.link.identity.fp
        if m.type == "pair.invite" and not self.paired:
            n = secrets.token_bytes(32)
            self.pair = {"n": n, "code": "", "mine": False, "their": False}
            await self.send("pair.start", {"commit": pair_commit(me, self.fp, n)})
        elif m.type == "pair.nonce" and self.pair and not self.pair["code"]:
            nh = bytes.fromhex(str(m.body.get("nonce", "")))
            if len(nh) != 32:
                raise ProtocolError("bad pairing nonce")
            await self.send("pair.reveal", {"nonce": self.pair["n"].hex()})
            self.pair["code"] = pair_code(me, self.fp, self.pair["n"], nh)
            if self.addr.startswith("169.254."):  # a direct cable: the Allow over there is enough
                await self.confirm_pair(True)
        elif m.type == "pair.confirm" and self.pair and self.pair["code"]:
            self.pair["their"] = True
            self._maybe_paired()
        elif m.type == "pair.cancel":
            self.pair = None
        elif m.type == "pair.forgotten":
            self.link.store.forget_host(self.fp)
            self.link.store.event(f"{self.name} removed this Capri.")
            self.close()
        self.link.on_change()

    async def confirm_pair(self, yes: bool) -> None:
        if not self.pair or not self.pair["code"]:
            raise HostError("there is no code to confirm")
        if not yes:
            self.pair = None
            await self.send("pair.cancel")
        else:
            self.pair["mine"] = True
            await self.send("pair.confirm")
            self._maybe_paired()
        self.link.on_change()

    def _maybe_paired(self) -> None:
        if self.pair and self.pair["mine"] and self.pair["their"]:
            self.pair, self.paired = None, True
            self.link.store.trust(self.fp, self.name)
            self.link.store.event(f"Paired with {self.name}.")


class _Accept(asyncio.Protocol):
    """Takes the raw TCP connection, then hands it to TLS with the Pi in the client role."""

    def __init__(self, link: "Link"):
        self.link = link

    def connection_made(self, transport):
        self.link.spawn(self.link.accept(transport, self))

    def data_received(self, data):  # a TLS server waits for us to speak first
        self.transport_error = True


class Link:
    def __init__(self, store: Store, identity: Identity, name: str = "Capri"):
        self.store, self.identity, self.name = store, identity, name
        self.sessions: dict[str, Session] = {}
        self.on_change: Callable[[], None] = lambda: None
        self.away_address: Callable[[], str] = lambda: ""
        self.on_revoked: Callable[..., Awaitable] = self._noop
        self.on_review: Callable[..., Awaitable] = self._noop
        self.server = None
        self.port = 0
        self.local_only = False
        self._tasks: set = set()
        self._seen: dict[int, int] = {}

    async def _noop(self, *_):
        pass

    def spawn(self, coro) -> asyncio.Task:
        t = asyncio.ensure_future(coro)
        self._tasks.add(t)
        t.add_done_callback(self._tasks.discard)
        return t

    def bytes_seen(self, s: Session) -> int:
        return s.r.total  # counted by _CountingReader

    async def listen(self, bind: str = "0.0.0.0", port: int = PORT) -> None:
        self.server = await asyncio.get_running_loop().create_server(lambda: _Accept(self), bind, port)
        self.port = self.server.sockets[0].getsockname()[1]
        self.local_only = bind == "localhost" or bind == "::1" or bind.startswith("127.")

    def adopt(self, s: Session) -> None:
        """Make this the host's connection, replacing an older one. Only once it has answered hello: a host that reaches
        Capri at two addresses dials both and hangs up on the second, which must not cost it the first."""
        if (old := self.sessions.get(s.fp)) and old is not s and not old.gone:
            old.close()
        self.sessions[s.fp] = s

    async def accept(self, raw, proto) -> None:
        s = None
        addr = "?"
        try:
            addr = str((raw.get_extra_info("peername") or ("?",))[0])
            if len(self._tasks) > 32:
                raw.abort()
                return
            loop = asyncio.get_running_loop()
            reader = _CountingReader(limit=1 << 20)
            p = asyncio.StreamReaderProtocol(reader)
            tls = await loop.start_tls(raw, p, self.identity.tls(), server_side=False, ssl_handshake_timeout=8)
            reader.set_transport(tls)
            p._transport = tls  # start_tls does not call connection_made on the new protocol
            writer = asyncio.StreamWriter(tls, p, reader, loop)
            obj = tls.get_extra_info("ssl_object")
            if obj.selected_alpn_protocol() != "capri/1":
                raise ProtocolError("not a Capri host")
            s = Session(self, reader, writer, sha(obj.getpeercert(binary_form=True)), addr)
            await s.run()  # it joins self.sessions when the host answers hello, see adopt()
        except (HostGone, ProtocolError, OSError, asyncio.IncompleteReadError, asyncio.TimeoutError, ValueError) as e:
            log.debug("connection from %s ended: %r", addr, e)
        finally:
            if s:
                s.close()
                if self.sessions.get(s.fp) is s:
                    del self.sessions[s.fp]
                if s.paired:
                    self.store.event(f"{s.name} disconnected.")
                self.on_change()
            else:
                raw.abort()

    def ready(self) -> Session | None:
        """The paired host that can take work, preferring one with a GPU."""
        return next(iter(self.all_ready()), None)

    def all_ready(self) -> list[Session]:
        """Every paired host that can take work, the strongest first."""
        ok = [s for s in self.sessions.values() if s.paired and s.info_ready.is_set() and not s.gone]
        return sorted(ok, key=lambda s: (guess(s.info, "train"), guess(s.info, "render"), s.info.get("cpus", 0)), reverse=True)

    async def close(self) -> None:
        if self.server:
            self.server.close()
        for s in list(self.sessions.values()):
            s.close()
        for t in list(self._tasks):
            t.cancel()
        await asyncio.gather(*self._tasks, return_exceptions=True)


class _CountingReader(asyncio.StreamReader):
    total = 0

    def feed_data(self, data: bytes) -> None:
        self.total += len(data)
        super().feed_data(data)


async def advertise(port: int, name: str):
    """Announce _capri._tcp so a host app on the same network, or at the other end of a cable, can find Capri."""
    from zeroconf import ServiceInfo
    from zeroconf.asyncio import AsyncZeroconf
    import socket
    z = AsyncZeroconf()
    info = ServiceInfo("_capri._tcp.local.", f"{name}-{secrets.token_hex(2)}._capri._tcp.local.", port=port, properties={"v": "1"}, server=f"{socket.gethostname()}.local.", parsed_addresses=connect_addresses())  # 169.254.x.x is what a direct cable gives
    await z.async_register_service(info)
    return z


def local_addresses() -> list[str]:
    import ifaddr
    return [ip.ip for a in ifaddr.get_adapters() for ip in a.ips if isinstance(ip.ip, str) and not ip.ip.startswith(("127.", "169.254."))]


def _usable(ip: str) -> bool:
    """Windows lists addresses for unplugged and switched-off adapters; those cannot be bound."""
    with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as s:
        try:
            s.bind((ip, 0))
        except OSError:
            return False
    return True


def connect_addresses() -> list[str]:
    import ifaddr
    ips = [ip.ip for a in ifaddr.get_adapters() for ip in a.ips if isinstance(ip.ip, str) and not ip.ip.startswith("127.") and _usable(ip.ip)]
    lan = [ip for ip in ips if not ip.startswith("169.254.")]
    link_local = [ip for ip in ips if ip.startswith("169.254.")]
    return list(dict.fromkeys(lan + link_local))
