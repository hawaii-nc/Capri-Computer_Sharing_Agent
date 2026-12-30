"""Turn an .ico into rsrc_windows_amd64.syso, which `go build` links in as Capri.exe's icon.

    python mkicon.py tray.ico
"""
import pathlib
import struct
import sys

RT_ICON, RT_GROUP_ICON, LANG = 3, 14, 0x409


def resources(ico: bytes):
    """(type, id, data) for every picture in the .ico, then the group that lists them."""
    count = struct.unpack_from("<H", ico, 4)[0]
    out, group = [], struct.pack("<HHH", 0, 1, count)
    for i in range(count):
        head, size, offset = struct.unpack_from("<8sII", ico, 6 + 16 * i)
        out.append((RT_ICON, i + 1, ico[offset:offset + size]))
        group += head + struct.pack("<IH", size, i + 1)
    return out + [(RT_GROUP_ICON, 1, group)]


def section(items):
    """The .rsrc section (type / id / language directories) and where its addresses need relocating."""
    types = sorted({t for t, _, _ in items})
    ids = {t: sorted(i for u, i, _ in items if u == t) for t in types}
    directory = lambda n: struct.pack("<IIHHHH", 0, 0, 0, 0, 0, n)
    pos = 16 + 8 * len(types)
    type_at = {}
    for t in types:
        type_at[t], pos = pos, pos + 16 + 8 * len(ids[t])
    lang_at = {}
    for t, i, _ in items:
        lang_at[t, i], pos = pos, pos + 24
    entry_at = {}
    for t, i, _ in items:
        entry_at[t, i], pos = pos, pos + 16
    data_at = {}
    for t, i, data in items:
        pos = (pos + 7) & ~7
        data_at[t, i], pos = pos, pos + len(data)
    buf = bytearray((pos + 7) & ~7)

    def put(at, raw):
        buf[at:at + len(raw)] = raw

    put(0, directory(len(types)) + b"".join(struct.pack("<II", t, 0x80000000 | type_at[t]) for t in types))
    for t in types:
        put(type_at[t], directory(len(ids[t])) + b"".join(struct.pack("<II", i, 0x80000000 | lang_at[t, i]) for i in ids[t]))
    for t, i, data in items:
        put(lang_at[t, i], directory(1) + struct.pack("<II", LANG, entry_at[t, i]))
        put(entry_at[t, i], struct.pack("<IIII", data_at[t, i], len(data), 0, 0))
        put(data_at[t, i], data)
    return bytes(buf), sorted(entry_at.values())


def coff(ico: bytes) -> bytes:
    body, relocs = section(resources(ico))
    header, sect = 20, 40
    data_at = header + sect
    reloc_at = data_at + len(body)
    symbols_at = reloc_at + 10 * len(relocs)
    return b"".join([
        struct.pack("<HHIIIHH", 0x8664, 1, 0, symbols_at, 1, 0, 0),
        struct.pack("<8sIIIIIIHHI", b".rsrc", 0, 0, len(body), data_at, reloc_at, 0, len(relocs), 0, 0x40000040),
        body,
        *(struct.pack("<IIH", at, 0, 3) for at in relocs),  # IMAGE_REL_AMD64_ADDR32NB against the section symbol
        struct.pack("<8sIhHBB", b".rsrc", 0, 1, 0, 3, 0),
        struct.pack("<I", 4),  # empty string table
    ])


if __name__ == "__main__":
    here = pathlib.Path(__file__).parent
    (here / "rsrc_windows_amd64.syso").write_bytes(coff(pathlib.Path(sys.argv[1]).read_bytes()))
