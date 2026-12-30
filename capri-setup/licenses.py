"""Collects the licences of the Go code inside the programs, to go with the download."""
import json, subprocess, sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
seen, out = set(), ["The Capri programs contain the open-source code below. The installer also contains Python and its packages,\nwhose licences are in python\\ inside the installed folder.\n"]
for part in ("capri-host", "capri-app"):
    raw = subprocess.run(["go", "list", "-deps", "-json=Module", "."], cwd=ROOT / part, capture_output=True, text=True, check=True, encoding="utf-8").stdout
    dec, i = json.JSONDecoder(), 0
    while i < len(raw.rstrip()):
        item, i = dec.raw_decode(raw, i + len(raw[i:]) - len(raw[i:].lstrip()))
        m = item.get("Module") or {}
        if m.get("Main") or not m.get("Dir") or m["Path"] in seen:
            continue
        seen.add(m["Path"])
        texts = [f for f in sorted(Path(m["Dir"]).iterdir()) if f.is_file() and f.name.upper().startswith(("LICENSE", "LICENCE", "COPYING", "NOTICE", "PATENTS"))]
        out += [f"\n{'=' * 100}\n{m['Path']} {m['Version']}\n{'=' * 100}\n"] + [f.read_text(encoding="utf-8", errors="replace") for f in texts]
root = Path(subprocess.run(["go", "env", "GOROOT"], capture_output=True, text=True, check=True).stdout.strip())
out += [f"\n{'=' * 100}\nThe Go standard library\n{'=' * 100}\n", (root / "LICENSE").read_text(encoding="utf-8")]
Path(sys.argv[1]).write_text("".join(out), encoding="utf-8")
print(len(seen), "modules")
