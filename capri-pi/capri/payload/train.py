"""Small image classifier that saves its progress and can resume.

Runs unchanged in the host's container, in the fallback tier and on the Pi. Uses PyTorch (and a GPU
if one is visible) when installed, otherwise NumPy. Data: UCI optical recognition of handwritten digits.
"""
import csv, gzip, io, json, os, sys, time

E = lambda k, d: type(d)(os.environ.get("CAPRI_JOB_" + k, d))
EPOCHS, WIDTH, COPIES, BATCH, SEED, SLOW = E("EPOCHS", 30), E("WIDTH", 32), E("COPIES", 1), E("BATCH", 64), E("SEED", 7), E("SLOW_MS", 0)
SAVE_EVERY = E("SAVE_EVERY_S", 5.0)
say = lambda **k: print("CAPRI " + json.dumps(k), flush=True)

import numpy as np

def load():
    rows = np.array(list(csv.reader(io.TextIOWrapper(gzip.open("in/digits.csv.gz")))), dtype=np.float32)
    x, y = rows[:, :-1] / 16.0, rows[:, -1].astype(np.int64)
    order = np.random.default_rng(0).permutation(len(x)); x, y = x[order], y[order]; n = int(len(x) * .8)  # fixed split: test rows never train
    return x[:n], y[:n], x[n:], y[n:]

def shifted(x, rng):
    """Random one-pixel shifts, so COPIES > 1 adds real variety as well as real work."""
    im = x.reshape(-1, 8, 8); out = np.zeros_like(im); d = rng.integers(-1, 2, (len(im), 2))
    for a in (-1, 0, 1):
        for b in (-1, 0, 1):
            m = (d[:, 0] == a) & (d[:, 1] == b); r = np.roll(im[m], (a, b), (1, 2))
            if a == 1: r[:, 0] = 0
            if a == -1: r[:, -1] = 0
            if b == 1: r[:, :, 0] = 0
            if b == -1: r[:, :, -1] = 0
            out[m] = r
    return out.reshape(len(x), 64)

def atomic(name, write):
    with open(name + ".tmp", "wb") as f: write(f); f.flush(); os.fsync(f.fileno())
    os.replace(name + ".tmp", name)

class NumpyNet:
    backend, device = "numpy", "cpu"
    def __init__(self):
        r = np.random.default_rng(SEED); h = WIDTH * 4
        self.p = [r.normal(0, (2 / 64) ** .5, (64, h)), np.zeros(h), r.normal(0, (2 / h) ** .5, (h, 10)), np.zeros(10)]; self.m = [np.zeros_like(a) for a in self.p]
    def step(self, x, y):
        a, b, c, d = self.p; h = np.maximum(0, x @ a + b); z = h @ c + d; z -= z.max(1, keepdims=True); q = np.exp(z); q /= q.sum(1, keepdims=True)
        n = len(y); loss = -np.log(q[np.arange(n), y] + 1e-9).mean(); q[np.arange(n), y] -= 1; q /= n; gh = (q @ c.T) * (h > 0)
        for i, g in enumerate((x.T @ gh, gh.sum(0), h.T @ q, q.sum(0))): self.m[i] = .9 * self.m[i] + g; self.p[i] = self.p[i] - .08 * self.m[i]
        return float(loss)
    def predict(self, x): a, b, c, d = self.p; return (np.maximum(0, x @ a + b) @ c + d).argmax(1)
    def dump(self, f): np.savez(f, *self.p, *self.m)
    def restore(self, path):
        with np.load(path) as z: v = [z[k] for k in z.files]
        self.p, self.m = v[:4], v[4:]
    ext = "npz"

def torch_net():
    import torch, torch.nn as nn
    torch.manual_seed(SEED); torch.set_num_threads(max(1, int(os.environ.get("OMP_NUM_THREADS", os.cpu_count() or 1))))
    dev = "cpu"
    if torch.cuda.is_available():
        try: torch.ones(8, 8, device="cuda") @ torch.ones(8, 8, device="cuda"); dev = "cuda"
        except Exception as e: print("The graphics card did not work, so this uses the processor:", str(e)[:200])
    class TorchNet:
        backend, device, ext = "torch " + torch.__version__, torch.cuda.get_device_name(0) if dev == "cuda" else "cpu", "pt"
        def __init__(self):
            w = WIDTH
            self.n = nn.Sequential(nn.Unflatten(1, (1, 8, 8)), nn.Conv2d(1, w, 3, padding=1), nn.ReLU(), nn.Conv2d(w, w * 2, 3, padding=1), nn.ReLU(), nn.MaxPool2d(2), nn.Flatten(), nn.Linear(w * 2 * 16, 64), nn.ReLU(), nn.Linear(64, 10)).to(dev)
            self.o = torch.optim.AdamW(self.n.parameters(), 1e-3); self.l = nn.CrossEntropyLoss()
        def step(self, x, y):
            self.o.zero_grad(); l = self.l(self.n(torch.from_numpy(x).to(dev)), torch.from_numpy(y).to(dev)); l.backward(); self.o.step(); return float(l.detach())
        def predict(self, x):
            with torch.no_grad(): return self.n(torch.from_numpy(x).to(dev)).argmax(1).cpu().numpy()
        def dump(self, f): torch.save({"net": self.n.state_dict(), "opt": self.o.state_dict()}, f)
        def restore(self, path): s = torch.load(path, map_location=dev, weights_only=True); self.n.load_state_dict(s["net"]); self.o.load_state_dict(s["opt"])
    return TorchNet()

def main():
    t0 = time.time(); xa, ya, xt, yt = load()
    try: net = NumpyNet() if os.environ.get("CAPRI_JOB_BACKEND") == "numpy" else torch_net()
    except ImportError: net = NumpyNet()
    start, spent, state = 0, 0.0, "ckpt/state.json"
    if os.path.exists(state):
        s = json.load(open(state))
        if s["ext"] == net.ext and s["width"] == WIDTH: net.restore("ckpt/" + s["file"]); start, spent = s["epoch"], s["seconds"]; print(f"Resumed after epoch {start}")
        else: print("The save was made with a different backend, starting over")
    print(f"Training on {net.device} with {net.backend}, {len(xa) * COPIES} images per epoch, {len(xt)} held back for testing"); last, seen = time.time(), 0; t1 = time.time()
    for ep in range(start, EPOCHS):
        rng = np.random.default_rng([SEED, ep]); losses = []  # seeded per epoch, so a resumed run sees the same data order
        for c in range(COPIES):
            x = shifted(xa, rng) if COPIES > 1 or ep % 2 else xa; order = rng.permutation(len(x))
            for i in range(0, len(x), BATCH): j = order[i:i + BATCH]; losses.append(net.step(x[j], ya[j])); seen += len(j)
        if SLOW: time.sleep(SLOW / 1000)
        acc, done, save = float((net.predict(xt) == yt).mean()), (ep + 1) / EPOCHS, False
        if time.time() - last >= SAVE_EVERY and ep + 1 < EPOCHS:
            f = f"model-{ep + 1}.{net.ext}"; atomic("ckpt/" + f, net.dump); info = dict(epoch=ep + 1, file=f, ext=net.ext, width=WIDTH, seconds=spent + time.time() - t1)
            atomic(state, lambda h: h.write(json.dumps(info).encode()))
            for old in os.listdir("ckpt"):
                if old not in (f, "state.json"): os.remove("ckpt/" + old)
            last, save = time.time(), True
        say(progress=done, message=f"epoch {ep + 1} of {EPOCHS}", metrics=dict(loss=round(float(np.mean(losses)), 4), accuracy=round(acc, 4)), checkpoint=save)
    acc = float((net.predict(xt) == yt).mean())
    with open(f"out/model.{net.ext}", "wb") as f: net.dump(f)
    json.dump(dict(accuracy=acc, epochs=EPOCHS, resumed_from=start, backend=net.backend, device=net.device, train_seconds=round(spent + time.time() - t1, 3), images_per_second=round(seen / max(1e-6, time.time() - t1), 1), test_images=len(xt)), open("out/metrics.json", "w"), indent=1)
    print(f"Accuracy on {len(xt)} unseen images: {acc:.1%}")

if __name__ == "__main__": main()
