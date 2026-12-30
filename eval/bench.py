#!/usr/bin/env python3
"""Timings for the paper. Everything runs on this computer, so there is no Raspberry Pi in these numbers.

  overhead   the same training job: directly in the same image, versus through Capri
  start      host app launched until the first line of job output, owner's clicks scripted
  recovery   host killed mid-job: how much training had to be repeated
  transfer   tar round trip through the encrypted link

Usage: bench.py [repeats]     writes eval/results/bench.json and bench.md
"""
import json, os, platform, random, statistics as st, subprocess, sys, tempfile, time
from pathlib import Path

sys.path.insert(0, str(Path(__file__).parent))
from rig import Host, Pi, ROOT, host_binary, pair, until

N = int(sys.argv[1]) if len(sys.argv) > 1 else 5
PAY = ROOT / "capri-pi/capri/payload"
TRAIN = dict(epochs=12, copies=4, width=32)


def direct() -> float:
    d = Path(tempfile.mkdtemp())
    for x in ("in", "out", "ckpt"):
        (d / x).mkdir()
    for f in ("train.py", "digits.csv.gz"):
        (d / "in" / f).write_bytes((PAY / f).read_bytes())
    subprocess.run(["chmod", "-R", "777", str(d)], check=True)
    env = sum((["-e", f"CAPRI_JOB_{k.upper()}={v}"] for k, v in TRAIN.items()), [])
    t = time.time()
    subprocess.run(["docker", "run", "--rm", "--cpus", "1", "-e", "OMP_NUM_THREADS=1", *env, "-v", f"{d}:/work", "-w", "/work", "capri/ml:1", "python3", "in/train.py"], check=True, capture_output=True)
    return time.time() - t


def summary(xs):
    return {"n": len(xs), "median": round(st.median(xs), 3), "min": round(min(xs), 3), "max": round(max(xs), 3), "all": [round(x, 3) for x in xs]}


def main():
    b, out = host_binary(), {}
    pi = Pi()
    h = Host(b, pi.port)
    try:
        pair(pi, h)
        a, c, own = [], [], []
        direct()  # warm the page cache; not counted
        for _ in range(N):
            a.append(direct())
            i = pi.add("train", "bench", where="host", **TRAIN)
            until(lambda: h.state()["pending"], 20)
            t = time.time()
            h.approve(cpus=1)
            r = pi.wait(i, timeout=300)
            assert r["state"] == "done", r["note"]
            c.append(time.time() - t)
            own.append(json.loads(pi.result(i, "metrics.json"))["train_seconds"])
        out["train_direct_container_s"], out["train_through_capri_s"], out["train_only_s"] = summary(a), summary(c), summary(own)

        first = []
        for _ in range(N):
            h.unplug()
            until(lambda: not pi.state()["sessions"], 25)
            i = pi.run_folder({"a.py": "print('first')"}, ["python3", "in/a.py"])
            t = time.time()
            h.start()
            h.approve()
            until(lambda: "first" in pi.log(i), 60)
            first.append(time.time() - t)
            pi.wait(i)
        out["launch_to_first_output_s"] = summary(first)

        redo = []
        rnd = random.Random(1)
        for _ in range(2 * N):
            i = pi.add("train", "bench", where="host", epochs=80, slow_ms=150, save_every_s=2.0)
            h.approve()
            # Unplug at a random moment. A fixed one always lands at the same distance from the last save.
            when = rnd.uniform(.2, .8)
            until(lambda: (pi.task(i)["progress"] or 0) > when, 90)
            at = pi.task(i)["progress"] * 80
            h.unplug()
            until(lambda: pi.task(i)["state"] in ("queued", "waiting"), 30)
            h.start()
            h.approve()
            assert pi.wait(i, timeout=200)["state"] == "done"
            m = json.loads(pi.result(i, "metrics.json"))
            redo.append(max(0, at - m["resumed_from"]))
        out["epochs_repeated_after_unplug_of_80"], out["save_interval_s"] = summary(redo), 2.0

        rate = []
        size = 50
        for _ in range(N):
            i = pi.run_folder({"a.py": f"import os; open('out/x','wb').write(os.urandom({size}<<20)); print('go', flush=True)"}, ["python3", "in/a.py"])
            h.approve()
            until(lambda: "go" in pi.log(i), 60)
            t = time.time()
            assert pi.wait(i)["state"] == "done"
            rate.append(size / (time.time() - t))
        out["results_return_MB_per_s_incl_teardown"] = summary(rate)
    finally:
        h.close(); pi.close()
    cpu = next((l.split(":")[1].strip() for l in open("/proc/cpuinfo") if l.startswith("model name")), platform.machine())
    meta = {"date": time.strftime("%Y-%m-%d"), "machine": f"{cpu}, {os.cpu_count()} cores, no GPU, Linux VM", "note": "Pi agent and host app on the same machine, over loopback, job images already downloaded, owner's clicks scripted. No Raspberry Pi, USB cable or real person involved. Saves every 2 s; one epoch takes roughly 0.6 s (0.45 s of training plus a 0.15 s pause added to spread the kills out)."}
    d = Path(__file__).parent / "results"
    d.mkdir(exist_ok=True)
    (d / "bench.json").write_text(json.dumps({"meta": meta, **out}, indent=1))
    rows = "\n".join(f"| {k} | {v['median']} | {v['min']} to {v['max']} | {v['n']} |" for k, v in out.items() if isinstance(v, dict))
    (d / "bench.md").write_text(f"# Benchmark, {meta['date']}\n\n{meta['machine']}. {meta['note']}\n\n| Measure | Median | Range | Runs |\n|---|---|---|---|\n{rows}\n")
    print((d / "bench.md").read_text())


if __name__ == "__main__":
    main()
