"""Trains a picture classifier on the pictures Capri sent, saving progress so it can resume.

Uses PyTorch (and a GPU if one is visible) when installed, otherwise NumPy, which is much less accurate on photos.
"""
import gzip, json, os, time

import numpy as np

E = lambda k, d: type(d)(os.environ.get("CAPRI_JOB_" + k, d))
EPOCHS, BATCH, SEED, SAVE_EVERY = E("EPOCHS", 30), E("BATCH", 32), E("SEED", 7), E("SAVE_EVERY_S", 10.0)
LR, PICK = E("LR", 1e-3), E("PICK", 0)  # PICK: one of several versions, so some pictures are held back to choose between them
say = lambda **k: print("CAPRI " + json.dumps(k), flush=True)

PREDICT = '''"""Ask your model what a picture is:  python predict.py picture.jpg   (needs: pip install pillow numpy, plus torch for model.pt)"""
import json, sys
from pathlib import Path
import numpy as np
from PIL import Image, ImageOps

here = Path(__file__).parent
classes = json.loads((here / "labels.json").read_text())
with Image.open(sys.argv[1]) as im:
    x = np.asarray(ImageOps.fit(ImageOps.exif_transpose(im).convert("RGB"), (64, 64)), np.float32)[None] / 127.5 - 1
if (here / "model.pt").exists():
    import torch, torch.nn as nn
    def block(a, b): return [nn.Conv2d(a, b, 3, padding=1), nn.BatchNorm2d(b), nn.ReLU(), nn.MaxPool2d(2)]
    net = nn.Sequential(*block(3, 32), *block(32, 64), *block(64, 128), nn.AdaptiveAvgPool2d(4), nn.Flatten(), nn.Dropout(.3), nn.Linear(2048, len(classes)))
    net.load_state_dict(torch.load(here / "model.pt", map_location="cpu", weights_only=True)["net"]); net.eval()
    with torch.no_grad(): p = net(torch.from_numpy(x).permute(0, 3, 1, 2)).softmax(1)[0].numpy()
else:
    with np.load(here / "model.npz") as z: a, b, c, d = (z[f"arr_{i}"] for i in range(4))
    v = x.reshape(1, 32, 2, 32, 2, 3).mean((2, 4)).reshape(1, -1)
    s = (np.maximum(0, v @ a + b) @ c + d)[0]; p = np.exp(s - s.max()); p /= p.sum()
for i in np.argsort(-p)[:3]: print(f"{classes[i]}: {p[i]:.0%}")
'''


def load():
    meta = json.load(open("in/meta.json"))
    s, y = meta["size"], np.array(meta["labels"], np.int64)
    x = np.frombuffer(gzip.open("in/images.bin.gz").read(), np.uint8).reshape(len(y), s, s, 3)
    rng, train, test = np.random.default_rng(0), [], []
    for c in range(len(meta["classes"])):  # hold back a fifth of every kind; those never train
        i = rng.permutation(np.flatnonzero(y == c)); n = max(1, len(i) // 5); test += list(i[:n]); train += list(i[n:])
    scale = lambda i: x[i].astype(np.float32) / 127.5 - 1
    pick = []
    if PICK:  # the same pictures for every version, never learned from, and not the ones the final score is measured on
        train = np.array(train); part = np.random.default_rng(1).permutation(len(train)); k = max(1, len(train) // 8); pick, train = train[part[:k]], train[part[k:]]
    return scale(train), y[train], scale(test), y[test], meta["classes"], scale(pick) if PICK else None, y[pick] if PICK else None


def augment(x, rng):
    """Mirrored and nudged copies, so a small set of pictures goes further."""
    x = x.copy(); m = rng.random(len(x)) < .5; x[m] = x[m, :, ::-1]
    for i, (a, b) in enumerate(rng.integers(-4, 5, (len(x), 2))): x[i] = np.roll(x[i], (a, b), (0, 1))
    return x


def atomic(name, write):
    with open(name + ".tmp", "wb") as f: write(f); f.flush(); os.fsync(f.fileno())
    os.replace(name + ".tmp", name)


class NumpyNet:
    backend, device, ext = "numpy", "cpu", "npz"
    def __init__(self, n):
        r = np.random.default_rng(SEED); inp, h = 32 * 32 * 3, 128
        self.p = [r.normal(0, (2 / inp) ** .5, (inp, h)).astype(np.float32), np.zeros(h, np.float32), r.normal(0, (1 / h) ** .5, (h, n)).astype(np.float32), np.zeros(n, np.float32)]
        self.m = [np.zeros_like(a) for a in self.p]
    @staticmethod
    def flat(x): return x.reshape(len(x), 32, 2, 32, 2, 3).mean((2, 4)).reshape(len(x), -1)
    def step(self, x, y):
        x = self.flat(x); a, b, c, d = self.p; h = np.maximum(0, x @ a + b); z = h @ c + d; z -= z.max(1, keepdims=True); q = np.exp(z); q /= q.sum(1, keepdims=True)
        n = len(y); loss = -np.log(q[np.arange(n), y] + 1e-9).mean(); q[np.arange(n), y] -= 1; q /= n; gh = (q @ c.T) * (h > 0)
        for i, g in enumerate((x.T @ gh + 1e-3 * a, gh.sum(0), h.T @ q, q.sum(0))): self.m[i] = .9 * self.m[i] + g; self.p[i] = self.p[i] - 5 * LR * self.m[i]
        return float(loss)
    def predict(self, x): a, b, c, d = self.p; return (np.maximum(0, self.flat(x) @ a + b) @ c + d).argmax(1)
    def dump(self, f): np.savez(f, *self.p, *self.m)
    def restore(self, path):
        with np.load(path) as z: v = [z[f"arr_{i}"] for i in range(8)]
        self.p, self.m = v[:4], v[4:]


def torch_net(classes):
    import torch, torch.nn as nn
    torch.manual_seed(SEED); torch.set_num_threads(max(1, int(os.environ.get("OMP_NUM_THREADS", os.cpu_count() or 1))))
    dev = "cpu"
    if torch.cuda.is_available():
        try: torch.ones(8, 8, device="cuda") @ torch.ones(8, 8, device="cuda"); dev = "cuda"
        except Exception as e: print("The graphics card did not work, so this uses the processor:", str(e)[:200])
    def block(a, b): return [nn.Conv2d(a, b, 3, padding=1), nn.BatchNorm2d(b), nn.ReLU(), nn.MaxPool2d(2)]
    t = lambda x: torch.from_numpy(np.ascontiguousarray(x)).permute(0, 3, 1, 2).to(dev)
    class TorchNet:
        backend, device, ext = "torch " + torch.__version__, torch.cuda.get_device_name(0) if dev == "cuda" else "cpu", "pt"
        def __init__(self):
            self.n = nn.Sequential(*block(3, 32), *block(32, 64), *block(64, 128), nn.AdaptiveAvgPool2d(4), nn.Flatten(), nn.Dropout(.3), nn.Linear(2048, classes)).to(dev)
            self.o = torch.optim.AdamW(self.n.parameters(), LR, weight_decay=.01); self.l = nn.CrossEntropyLoss()
        def step(self, x, y):
            if len(y) < 2: return 0.0  # batch normalisation needs two
            self.n.train(); self.o.zero_grad(); l = self.l(self.n(t(x)), torch.from_numpy(y).to(dev)); l.backward(); self.o.step(); return float(l.detach())
        def predict(self, x):
            self.n.eval()
            with torch.no_grad(): return np.concatenate([self.n(t(x[i:i + 128])).argmax(1).cpu().numpy() for i in range(0, len(x), 128)])
        def dump(self, f): torch.save({"net": self.n.state_dict(), "opt": self.o.state_dict()}, f)
        def restore(self, path): s = torch.load(path, map_location=dev, weights_only=True); self.n.load_state_dict(s["net"]); self.o.load_state_dict(s["opt"])
    return TorchNet()


def main():
    t0 = time.time(); xa, ya, xt, yt, classes, xp, yp = load()
    try: net = NumpyNet(len(classes)) if os.environ.get("CAPRI_JOB_BACKEND") == "numpy" else torch_net(len(classes))
    except ImportError: net = NumpyNet(len(classes))
    start, spent, state = 0, 0.0, "ckpt/state.json"
    if os.path.exists(state):
        s = json.load(open(state))
        if s["ext"] == net.ext: net.restore("ckpt/" + s["file"]); start, spent = s["epoch"], s["seconds"]; print(f"Resumed after epoch {start}")
    print(f"Training on {net.device} with {net.backend}: {len(xa)} pictures to learn from, {len(xt)} held back for testing, kinds: {', '.join(classes)}")
    last, t1 = time.time(), time.time()
    for ep in range(start, EPOCHS):
        rng = np.random.default_rng(SEED + ep); order = rng.permutation(len(xa)); losses = []
        for i in range(0, len(xa), BATCH): j = order[i:i + BATCH]; losses.append(net.step(augment(xa[j], rng), ya[j]))
        acc, done, save = float((net.predict(xt) == yt).mean()), (ep + 1) / EPOCHS, False
        if time.time() - last >= SAVE_EVERY and ep + 1 < EPOCHS:
            f = f"model-{ep + 1}.{net.ext}"; atomic("ckpt/" + f, net.dump); info = dict(epoch=ep + 1, file=f, ext=net.ext, seconds=spent + time.time() - t1)
            atomic(state, lambda h: h.write(json.dumps(info).encode()))
            for old in os.listdir("ckpt"):
                if old not in (f, "state.json"): os.remove("ckpt/" + old)
            last, save = time.time(), True
        say(progress=done, message=f"epoch {ep + 1} of {EPOCHS}", metrics=dict(loss=round(float(np.mean(losses)), 4), accuracy=round(acc, 4)), checkpoint=save)
    guess = net.predict(xt); acc = float((guess == yt).mean())
    with open(f"out/model.{net.ext}", "wb") as f: net.dump(f)
    json.dump(classes, open("out/labels.json", "w"))
    open("out/predict.py", "w").write(PREDICT)
    per = {c: round(float((guess[yt == i] == i).mean()), 3) for i, c in enumerate(classes)}
    json.dump(dict(accuracy=acc, per_class=per, epochs=EPOCHS, learning_rate=LR, **(dict(pick_accuracy=float((net.predict(xp) == yp).mean())) if PICK else {}), backend=net.backend, device=net.device, train_seconds=round(spent + time.time() - t1, 3), test_images=len(xt)), open("out/metrics.json", "w"), indent=1)
    print(f"Right on {acc:.0%} of {len(xt)} pictures it had never seen")


if __name__ == "__main__": main()
