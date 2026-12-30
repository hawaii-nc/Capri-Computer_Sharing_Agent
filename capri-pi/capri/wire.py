"""Framing, pairing math and the device identity. The contract is capri-protocol/PROTOCOL.md."""
from __future__ import annotations

import asyncio
import datetime
import hashlib
import json
import os
import secrets
import ssl
import struct
from dataclasses import dataclass, field
from pathlib import Path

from cryptography import x509
from cryptography.hazmat.primitives import hashes, serialization
from cryptography.hazmat.primitives.asymmetric import ec
from cryptography.x509.oid import NameOID

PROTO, PORT = 1, 47800
MAX_HEADER, MAX_BLOB = 4 << 20, 256 << 20


class ProtocolError(Exception):
    pass


@dataclass
class Msg:
    type: str
    body: dict
    id: str = field(default_factory=lambda: secrets.token_hex(12))
    re: str = ""
    blob: bytes = b""


def encode(m: Msg) -> bytes:
    h = {"v": PROTO, "type": m.type, "id": m.id, "body": m.body}
    if m.re:
        h["re"] = m.re
    if m.blob:
        h["blob"] = len(m.blob)
    raw = json.dumps(h, separators=(",", ":")).encode()
    if len(raw) > MAX_HEADER or len(m.blob) > MAX_BLOB:
        raise ProtocolError("message too large")
    return struct.pack(">I", len(raw)) + raw + m.blob


async def read_msg(r: asyncio.StreamReader, blob_limit: int = MAX_BLOB) -> Msg:
    (n,) = struct.unpack(">I", await r.readexactly(4))
    if not 0 < n <= MAX_HEADER:
        raise ProtocolError(f"bad header size {n}")
    try:
        h = json.loads(await r.readexactly(n))
    except ValueError as e:
        raise ProtocolError("bad header") from e
    if not isinstance(h, dict) or h.get("v") != PROTO:
        raise ProtocolError(f"protocol version {h.get('v') if isinstance(h, dict) else '?'} is not supported")
    size, body = h.get("blob", 0), h.get("body", {})
    if not isinstance(size, int) or not 0 <= size <= blob_limit or not isinstance(body, dict):
        raise ProtocolError("bad attachment size or body")
    return Msg(str(h.get("type", "")), body, str(h.get("id", "")), str(h.get("re", "")), await r.readexactly(size) if size else b"")


def sha(b: bytes) -> str:
    return hashlib.sha256(b).hexdigest()


def pair_commit(fp_pi: str, fp_host: str, n_pi: bytes) -> str:
    return sha(f"capri-pair-commit-v1|{fp_pi}|{fp_host}|".encode() + n_pi)


def pair_code(fp_pi: str, fp_host: str, n_pi: bytes, n_host: bytes) -> str:
    d = hashlib.sha256(f"capri-pair-code-v1|{fp_pi}|{fp_host}|".encode() + n_pi + n_host).digest()
    return f"{int.from_bytes(d[:8], 'big') % 1_000_000:06d}"


class Identity:
    """Capri's own key. It never leaves the Pi."""

    def __init__(self, folder: Path):
        folder.mkdir(parents=True, exist_ok=True, mode=0o700)
        self.key_path, self.cert_path = folder / "device.key", folder / "device.crt"
        if not self.key_path.exists():
            self._create()
        self.fp = sha(x509.load_pem_x509_certificate(self.cert_path.read_bytes()).public_bytes(serialization.Encoding.DER))

    def _create(self) -> None:
        key = ec.generate_private_key(ec.SECP256R1())
        name, now = x509.Name([x509.NameAttribute(NameOID.COMMON_NAME, "capri")]), datetime.datetime.now(datetime.timezone.utc)
        cert = (x509.CertificateBuilder().subject_name(name).issuer_name(name).public_key(key.public_key()).serial_number(x509.random_serial_number())
                .not_valid_before(now - datetime.timedelta(days=1)).not_valid_after(now + datetime.timedelta(days=7300)).sign(key, hashes.SHA256()))
        self.cert_path.write_bytes(cert.public_bytes(serialization.Encoding.PEM))
        fd = os.open(self.key_path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        with os.fdopen(fd, "wb") as f:
            f.write(key.private_bytes(serialization.Encoding.PEM, serialization.PrivateFormat.PKCS8, serialization.NoEncryption()))

    def tls(self) -> ssl.SSLContext:
        # No certificate authority exists here, so ssl's own check is off. The caller must compare
        # the peer's fingerprint with the paired hosts before trusting anything it says.
        c = ssl.SSLContext(ssl.PROTOCOL_TLS_CLIENT)
        c.minimum_version = ssl.TLSVersion.TLSv1_3
        c.check_hostname, c.verify_mode = False, ssl.CERT_NONE
        c.load_cert_chain(self.cert_path, self.key_path)
        c.set_alpn_protocols(["capri/1"])
        return c
