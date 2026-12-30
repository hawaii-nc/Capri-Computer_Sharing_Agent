package main

// Which NVIDIA card can train in the safety box. The driver and the card's generation are checked first, and once the
// kit is here a short real training run in the box decides. If that fails, training uses the processor.

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	minDriver  = 580 // for CUDA 13
	minCompute = 7.5 // Turing: GTX 16, RTX 20 and later
	cardMemory = 8192
)

// cardResult is what the test said, for one card, driver and kit. A new driver or kit is tried again.
type cardResult struct {
	Key string `json:"key"`
	OK  bool   `json:"ok"`
	Why string `json:"why,omitempty"`
}

func cardKey(g GPU) string { return g.Name + "|" + g.driver + "|" + kitVersion }

func (a *App) cardFile() string { return filepath.Join(a.toolsDir(), "card.json") }

func (a *App) cardResult(g GPU) (r cardResult, tested bool) {
	b, err := os.ReadFile(a.cardFile())
	if err != nil || json.Unmarshal(b, &r) != nil || r.Key != cardKey(g) {
		return cardResult{}, false
	}
	return r, true
}

// fillTools adds what depends on the downloaded tools to what is known about this computer.
func (a *App) fillTools(info *HostInfo) {
	info.ToolsMB, info.PythonPack, info.CardNote = int(a.toolsSize()>>20), "", ""
	if a.kitPython(false) != "" {
		info.PythonPack = "cpu"
	}
	for i := range info.GPUs {
		g := &info.GPUs[i]
		g.Train = false
		if g.driver == "" || !boxAvailable {
			continue
		}
		major, _, _ := strings.Cut(g.driver, ".")
		n, _ := strconv.Atoi(major)
		r, tested := a.cardResult(*g)
		switch {
		case g.compute > 0 && g.compute < minCompute:
			info.CardNote = g.Name + " is too old to train here, so training uses the processor."
		case n < minDriver:
			info.CardNote = fmt.Sprintf("To train on the %s, update its NVIDIA driver to %d or newer (this is %s).", g.Name, minDriver, g.driver)
		case tested && !r.OK:
			info.CardNote = "Training uses the processor, because the test on the " + g.Name + " failed: " + r.Why
		default:
			g.Train = true
			if tested && a.kitPython(true) != "" && filepath.Dir(a.kitPython(true)) == a.kitDir(true) {
				info.PythonPack = "nvidia"
			}
		}
	}
	for _, g := range info.GPUs { // another card can do it
		if g.Train {
			info.CardNote = ""
		}
	}
}

func trainCard(gpus []GPU) *GPU {
	for i := range gpus {
		if gpus[i].Train {
			return &gpus[i]
		}
	}
	return nil
}

// refreshTools works out the tools again and tells every connected Capri.
func (a *App) refreshTools() {
	a.mu.Lock()
	info := a.info
	info.GPUs = append([]GPU{}, a.info.GPUs...)
	a.mu.Unlock()
	a.fillTools(&info)
	a.mu.Lock()
	a.info = info
	for _, s := range a.sessions {
		if s.paired {
			go s.conn.Send("host.info", "", info, nil)
		}
	}
	a.mu.Unlock()
	a.changed()
}

const cardScript = `import json, os, sys, warnings
def end(ok, why=""): print("CARD " + json.dumps({"ok": ok, "why": str(why)[:300]}), flush=True); os._exit(0)
try:
    import torch, torch.nn as nn
    if not torch.cuda.is_available():
        try: torch.zeros(1, device="cuda")
        except Exception as e: end(False, e)
        end(False, "PyTorch cannot see the card")
    torch.manual_seed(1)
    x = torch.randn(64, 3, 64, 64, device="cuda"); y = (x.mean((1, 2, 3)) > 0).long()
    net = nn.Sequential(nn.Conv2d(3, 16, 3), nn.BatchNorm2d(16), nn.ReLU(), nn.AdaptiveAvgPool2d(4), nn.Flatten(), nn.Linear(256, 2)).cuda()
    o = torch.optim.AdamW(net.parameters(), 1e-2); losses = []
    for _ in range(30):
        loss = nn.functional.cross_entropy(net(x), y); o.zero_grad(); loss.backward(); o.step(); losses.append(loss.item())
    end(losses[-1] < losses[0], "it did not learn")
except BaseException as e: end(False, f"{type(e).__name__}: {e}")
`

// cardTest trains for a moment on the card, in the box. Empty means it worked. Tests replace it.
var cardTest = func(a *App, memoryMB int) string {
	dir, err := os.MkdirTemp(a.scratch, "card-")
	if err != nil {
		return err.Error()
	}
	defer os.RemoveAll(dir)
	os.MkdirAll(filepath.Join(dir, "tmp"), 0o700)
	if err := os.WriteFile(filepath.Join(dir, "card.py"), []byte(cardScript), 0o644); err != nil {
		return err.Error()
	}
	var out bytes.Buffer
	p, err := startBox(RunSpec{Name: "capri-card" + newID()[:8], Argv: []string{a.kitPython(true), "card.py"}, Dir: dir, Lim: Limits{MemoryMB: memoryMB}, Stdout: &out, Stderr: &out, Timeout: 5 * time.Minute}, scrubbedEnv(dir, nil))
	if err != nil {
		return err.Error()
	}
	code, reason, err := p.Wait()
	for line := range strings.Lines(out.String()) {
		if rest, ok := strings.CutPrefix(line, "CARD "); ok {
			var r cardResult
			if json.Unmarshal([]byte(rest), &r) == nil {
				if r.OK {
					return ""
				}
				return cmp.Or(clip(r.Why, 300), "it gave no reason")
			}
		}
	}
	if err != nil {
		reason = err.Error()
	}
	if reason == "" {
		reason = fmt.Sprintf("the test stopped with code %d", code)
	}
	return reason
}

// cardWorks tests the card the first time. With little memory a failure may be the limit's fault, so it isn't kept.
func (a *App) cardWorks(g GPU, memoryMB int) bool {
	if r, tested := a.cardResult(g); tested {
		return r.OK
	}
	why := cardTest(a, memoryMB)
	if why == "" {
		a.audit.Log("card.ok", nil, "A short training test on the %s worked.", g.Name)
	} else {
		a.audit.Log("card.failed", nil, "A short training test on the %s failed, so this uses the processor: %s", g.Name, why)
	}
	if why == "" || memoryMB >= cardMemory {
		b, _ := json.Marshal(cardResult{cardKey(g), why == "", why})
		os.WriteFile(a.cardFile(), b, 0o600)
	}
	return why == ""
}
