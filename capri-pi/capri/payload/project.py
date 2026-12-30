"""Runs inside the sandbox for coding tasks: applies edits to the copy, runs the tests, reports back.

Usage: project.py            describe the project and run its tests
Edits come from in/edits.json: {"path": "new full content" or null to delete}
"""
import json, os, subprocess, sys

ROOT = os.path.realpath("repo")
SKIP = {".git", "node_modules", "__pycache__", ".venv", "venv", "dist", "build"}
TEXT_LIMIT = int(os.environ.get("CAPRI_JOB_CONTEXT", 48000))
say = lambda **k: print("CAPRI " + json.dumps(k), flush=True)

def inside(p):
    full = os.path.realpath(os.path.join(ROOT, p))
    if os.path.isabs(p) or not full.startswith(ROOT + os.sep): raise ValueError("path leaves the project: " + p)
    return full

def apply(edits):
    done, refused = [], []
    for p, text in edits.items():
        try:
            full = inside(p)
            if text is None:
                if os.path.exists(full): os.remove(full)
            else:
                os.makedirs(os.path.dirname(full), exist_ok=True)
                with open(full, "w", encoding="utf-8", newline="") as f: f.write(text)
            done.append(p)
        except (ValueError, OSError) as e: refused.append(f"{p}: {e}")
    return done, refused

def describe():
    files, texts, used = [], {}, 0
    for d, ds, fs in os.walk(ROOT):
        ds[:] = sorted(x for x in ds if x not in SKIP)
        for f in sorted(fs):
            full = os.path.join(d, f)
            if os.path.islink(full): continue
            files.append((os.path.getsize(full), os.path.relpath(full, ROOT).replace(os.sep, "/")))
    # small source files first: that is where most of the useful context is
    for size, rel in sorted(files, key=lambda s: (not s[1].endswith((".py", ".js", ".ts", ".go", ".rs", ".c", ".cpp", ".h", ".java", ".toml", ".md")), s[0])):
        if size > 20000 or used + size > TEXT_LIMIT: continue
        try: texts[rel] = open(os.path.join(ROOT, rel), encoding="utf-8").read(); used += size
        except (UnicodeDecodeError, OSError): pass
    return [r for _, r in files], texts

def tests():
    cmd = json.loads(os.environ.get("CAPRI_JOB_TEST", "null"))
    if not cmd:
        try: import pytest; cmd = [sys.executable, "-m", "pytest", "-q", "-p", "no:cacheprovider"]
        except ImportError: cmd = [sys.executable, "-m", "unittest", "discover", "-v"] + (["-s", "tests", "-t", "."] if os.path.isdir(ROOT + "/tests") and os.path.exists(ROOT + "/tests/__init__.py") else ["-s", "tests"] if os.path.isdir(ROOT + "/tests") else [])
    env = dict(os.environ, PYTHONPATH=os.pathsep.join([ROOT, os.path.join(ROOT, "src")]))
    try: r = subprocess.run(cmd, cwd=ROOT, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=float(os.environ.get("CAPRI_JOB_TEST_S", 600)), env=env)
    except subprocess.TimeoutExpired: return cmd, 124, "the tests took too long"
    except OSError as e: return cmd, 127, str(e)
    out = r.stdout.decode("utf-8", "replace")
    # Python 3.12+ unittest exits with 5 when it finds no tests at all
    return cmd, r.returncode, out[-12000:]

def main():
    say(progress=.1, message="applying edits")
    edits = json.load(open("in/edits.json", encoding="utf-8")) if os.path.exists("in/edits.json") else {}
    done, refused = apply(edits); say(progress=.4, message="running tests"); cmd, code, out = tests()
    print(out); files, texts = describe()
    json.dump(dict(applied=done, refused=refused, test_command=cmd, test_exit=code, no_tests=code == 5, test_output=out, files=files, texts=texts), open("out/report.json", "w")); say(progress=1, message="tests passed" if code == 0 else "no tests found" if code == 5 else "tests failed")

if __name__ == "__main__": main()
