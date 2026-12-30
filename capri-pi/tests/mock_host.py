"""A pretend host for testing the Pi without the real app. Dials the Pi, then takes the TLS server role."""
import asyncio
import socket
import ssl

from capri.wire import Identity, Msg, encode, pair_code, pair_commit, read_msg, sha


class MockHost:
    def __init__(self, folder, pi_cert):
        self.id = Identity(folder)
        self.ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
        self.ctx.minimum_version = ssl.TLSVersion.TLSv1_3
        self.ctx.load_cert_chain(self.id.cert_path, self.id.key_path)
        self.ctx.set_alpn_protocols(["capri/1"])
        self.ctx.load_verify_locations(pi_cert)  # Python can only ask for a client certificate it can verify
        self.ctx.verify_mode = ssl.CERT_REQUIRED
        self.pi_fp = None

    async def connect(self, port, paired=False, answer=True):
        s = socket.socket()
        s.setblocking(False)
        loop = asyncio.get_running_loop()
        await loop.sock_connect(s, ("127.0.0.1", port))
        self.r = asyncio.StreamReader()
        p = asyncio.StreamReaderProtocol(self.r)
        t, _ = await loop.connect_accepted_socket(lambda: p, s, ssl=self.ctx)
        self.w = asyncio.StreamWriter(t, p, self.r, loop)
        self.pi_fp = sha(t.get_extra_info("ssl_object").getpeercert(binary_form=True))
        m = await self.next("hello")
        if not answer:
            return
        await self.send("hello.ok", {"name": "mock", "paired": paired}, m.id)
        if paired:
            await self.info()

    async def info(self):
        await self.send("host.info", {"os": "linux", "cpus": 4, "memory_mb": 8000, "gpus": [], "runtimes": []})

    async def send(self, type, body=None, re="", blob=b""):
        self.w.write(encode(Msg(type, body or {}, re=re, blob=blob)))
        await self.w.drain()

    async def next(self, *types):
        while True:
            m = await asyncio.wait_for(read_msg(self.r), 10)
            if m.type in types or not types:
                return m

    async def pair(self, agent):
        await self.send("pair.invite")
        c = (await self.next("pair.start")).body["commit"]
        nh = b"\x05" * 32
        await self.send("pair.nonce", {"nonce": nh.hex()})
        np = bytes.fromhex((await self.next("pair.reveal")).body["nonce"])
        assert pair_commit(self.pi_fp, self.id.fp, np) == c
        code = pair_code(self.pi_fp, self.id.fp, np, nh)
        await asyncio.sleep(.05)
        s = agent.link.sessions[self.id.fp]
        assert s.pair["code"] == code
        await self.send("pair.confirm")
        await asyncio.sleep(.05)
        assert not s.paired, "must wait for the person on this side"
        await s.confirm_pair(True)
        await self.next("pair.confirm")
        await self.info()

    def drop(self):
        self.w.transport.abort()
