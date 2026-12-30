//go:build windows

package main

import (
	"archive/zip"
	"bytes"
	"cmp"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestKitIsCheckedAndUnpacked(t *testing.T) {
	pack := func(names ...string) []byte {
		var z bytes.Buffer
		w := zip.NewWriter(&z)
		for _, n := range names {
			f, _ := w.Create(n)
			f.Write([]byte("x"))
		}
		w.Close()
		return z.Bytes()
	}
	crt := pack("msvc_runtime-1.data/data/msvcp140.dll", "msvc_runtime-1.data/data/Scripts/vcruntime140.dll", "msvc_runtime-1.dist-info/RECORD")
	py, wheel, sly := pack("python.exe", "python313._pth"), pack("torch/__init__.py", "hook.pth", "a.data/data/man"), pack("../../evil.txt")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(map[string][]byte{"/py": py, "/wheel": wheel, "/sly": sly, "/msvc_runtime-1.whl": crt}[r.URL.Path])
	}))
	defer srv.Close()
	keepKits(t)
	kitCPU = nil
	file := func(name string, b []byte) kitFile {
		return kitFile{srv.URL + "/" + name, fmt.Sprintf("%x", sha256.Sum256(b)), int64(len(b))}
	}
	a := &App{dir: t.TempDir()}
	for _, bad := range [][]kitFile{{file("py", py), {srv.URL + "/wheel", strings.Repeat("0", 64), 1}}, {file("py", py), file("sly", sly)}} {
		kitBase = bad
		if err := a.installKit(false, func(string) {}); err == nil || a.kitPython(false) != "" || a.toolsSize() != 0 {
			t.Fatal("a wrong or sneaky file must leave nothing behind", err)
		}
	}
	kitBase = []kitFile{file("py", py), file("msvc_runtime-1.whl", crt), file("wheel", wheel)}
	if err := a.installKit(false, func(string) {}); err != nil || a.kitPython(false) == "" || a.kitPython(true) != "" {
		t.Fatal("the kit is not used", err)
	}
	if fileSize(filepath.Join(a.kitDir(false), "msvcp140.dll")) <= 0 || fileSize(filepath.Join(a.kitDir(false), "vcruntime140.dll")) > 0 {
		t.Fatal("Microsoft's files are not beside python.exe")
	}
	site := filepath.Join(a.kitDir(false), "Lib", "site-packages")
	if fileSize(filepath.Join(site, "torch", "__init__.py")) <= 0 || fileSize(filepath.Join(site, "hook.pth")) > 0 {
		t.Fatal("the packages are not where Python looks")
	}
	if err := a.installKit(true, func(string) {}); err != nil || a.kitPython(true) == "" || a.kitPython(false) != a.kitPython(true) || fileSize(filepath.Join(a.kitDir(false), "python.exe")) > 0 {
		t.Fatal("the NVIDIA kit should replace the smaller one and do its work", err)
	}
}

func keepKits(t *testing.T) {
	b, c, n, test := kitBase, kitCPU, kitNVIDIA, cardTest
	t.Cleanup(func() { kitBase, kitCPU, kitNVIDIA, cardTest = b, c, n, test })
	kitBase, kitCPU, kitNVIDIA = nil, nil, nil // so no test can fetch the real files
}

func TestWhatFitsTheBox(t *testing.T) {
	for _, c := range []struct {
		l    Limits
		want string
	}{
		{Limits{Images: []string{imageBlender}}, "blender"}, {Limits{Images: []string{imageML}}, "python"}, {Limits{Images: []string{imageBase}}, "python"},
		{Limits{Images: []string{imageBase}, Model: true}, ""}, {Limits{Images: []string{imageBlender, imageML}}, ""}, {Limits{Images: []string{"someone/else:1"}}, ""},
		{Limits{Images: []string{imageML}, Network: []string{"x.org"}}, ""}, {Limits{Images: []string{imageML}, Workspace: true}, ""},
	} {
		if got := boxKit(c.l); got != c.want {
			t.Errorf("%+v: %q, want %q", c.l, got, c.want)
		}
	}
}

// With CAPRI_KIT_FILES set to a folder that holds the real downloads, this unpacks them and trains inside the box.
func TestRealKitTrainsInTheBox(t *testing.T) {
	from := os.Getenv("CAPRI_KIT_FILES")
	if from == "" {
		t.Skip("needs the real files")
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(from)))
	defer srv.Close()
	real := [][]kitFile{kitBase, kitCPU, kitNVIDIA}
	keepKits(t)
	for k, l := range []*[]kitFile{&kitBase, &kitCPU, &kitNVIDIA} {
		*l = slices.Clone(real[k])
		for i, f := range *l {
			(*l)[i].URL = srv.URL + "/" + f.URL[strings.LastIndex(f.URL, "/")+1:]
		}
	}
	nv := os.Getenv("CAPRI_KIT_NVIDIA") != ""
	a := &App{dir: cmp.Or(os.Getenv("CAPRI_KIT_KEEP"), t.TempDir())}
	a.scratch = t.TempDir()
	t0 := time.Now()
	last := ""
	if err := a.installKit(nv, func(s string) { last = s }); err != nil {
		t.Fatal(err)
	}
	t.Logf("installed in %.0f s, %d MB, last said %q", time.Since(t0).Seconds(), a.toolsSize()>>20, last)
	secret := filepath.Join(t.TempDir(), "secret.txt")
	os.WriteFile(secret, []byte("OWNER-SECRET"), 0o600)
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "in"), 0o755)
	os.MkdirAll(filepath.Join(dir, "tmp"), 0o755)
	os.WriteFile(filepath.Join(dir, "in", "helper.py"), []byte("word = 'found its helper'\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "in", "x.py"), []byte(`
import os, time, urllib.request, socket
import helper, numpy as np, torch, torch.nn as nn
print(helper.word, torch.__version__, np.__version__, "threads", torch.get_num_threads())
x = torch.randn(256, 3, 32, 32); y = (x.mean((1, 2, 3)) > 0).long()
net = nn.Sequential(nn.Conv2d(3, 16, 3), nn.ReLU(), nn.AdaptiveAvgPool2d(1), nn.Flatten(), nn.Linear(16, 2)); o = torch.optim.Adam(net.parameters(), .01)
t = time.time(); first = None
for i in range(60):
    loss = nn.functional.cross_entropy(net(x), y); o.zero_grad(); loss.backward(); o.step(); first = first or loss.item()
print("learned" if loss.item() < first else "did not learn", round(time.time() - t, 1))
torch.save(net.state_dict(), "saved.pt"); torch.load("saved.pt", weights_only=True); print("saved")
for name, f in (("secret", lambda: open(os.environ["SECRET"]).read()), ("network", lambda: socket.create_connection(("127.0.0.1", int(os.environ["PORT"])), 3)), ("kit", lambda: open(os.path.join(os.path.dirname(torch.__file__), "x"), "w"))):
    try: f(); print("LEAK", name)
    except OSError as e: print("blocked", name)
`), 0o644)
	u, _ := url.Parse(srv.URL)
	var out bytes.Buffer
	p, err := startBox(RunSpec{Name: "capri-kit" + newID()[:8], Argv: []string{a.kitPython(false), "in/x.py"}, Dir: dir, Lim: Limits{MemoryMB: 4096}, Stdout: &out, Stderr: &out, Timeout: 2 * time.Minute},
		scrubbedEnv(dir, map[string]string{"SECRET": secret, "PORT": u.Port(), "OMP_NUM_THREADS": "3"}))
	if err != nil {
		t.Fatal(err)
	}
	code, why, _ := p.Wait()
	t.Log(code, why, out.String())
	for _, want := range []string{"found its helper", "threads 3", "learned", "saved", "blocked secret", "blocked network", "blocked kit"} {
		if !strings.Contains(out.String(), want) {
			t.Error("missing:", want)
		}
	}
	if strings.Contains(out.String(), "unable to find") {
		t.Error("PyTorch did not find NVIDIA's files")
	}
	if nv { // passes on a computer with a card, and must say why on one without
		t0 := time.Now()
		why := cardTest(a, cardMemory)
		t.Logf("card test in %.0f s: %q", time.Since(t0).Seconds(), why)
		if len(nvidiaGPUs()) == 0 && !strings.Contains(why, "NVIDIA") {
			t.Error("the card test should say there is no NVIDIA card")
		}
	}
	if strings.Contains(out.String(), "LEAK") || strings.Contains(out.String(), "did not learn") {
		t.Fatal("not safe, or not training")
	}
}

// Rules an owner made for renders must not start covering programs by themselves.
func TestRulesCoverTrainingOnlyWhenTicked(t *testing.T) {
	idle := idleFor
	idleFor = func() time.Duration { return time.Hour }
	defer func() { idleFor = idle }()
	now := time.Now()
	r := &Rules{On: true, AllDay: true, Until: now.AddDate(0, 0, 5), CPUs: 2, MemoryMB: 1024, DiskMB: 500, Download: true}
	a := &App{cfg: &Config{Trusted: map[string]Device{"p": {Name: "Capri", Rules: r}}}, grants: map[string]*Grant{}}
	if _, ok := a.byRules(&Pending{Device: "p", Box: true, Kit: "python", Pack: true}, now); ok {
		t.Fatal("rules for renders started a Python program")
	}
	if _, ok := a.byRules(&Pending{Device: "p", Box: true, Kit: "python"}, now); ok {
		t.Fatal("rules for renders started a Python program once the kit was there")
	}
}

func TestReadsNVIDIACards(t *testing.T) {
	g := readCards("NVIDIA GeForce RTX 4070, 12282, 581.29, 8.9\r\nNVIDIA GeForce GTX 1060, 6144, 581.29, 6.1\nNVIDIA Old, 2048, 390.10")
	if len(g) != 3 || g[0].Name != "NVIDIA GeForce RTX 4070" || g[0].MemoryMB != 12282 || g[0].driver != "581.29" || g[0].compute != 8.9 || g[2].driver != "390.10" {
		t.Fatalf("%+v", g)
	}
}

func TestWhichCardsTrain(t *testing.T) {
	a := &App{dir: t.TempDir()}
	for _, c := range []struct {
		g    GPU
		ok   bool
		note string
	}{
		{GPU{Name: "RTX 4070", driver: "581.29", compute: 8.9}, true, ""}, {GPU{Name: "GTX 1650", driver: "580.1", compute: 7.5}, true, ""},
		{GPU{Name: "GTX 1060", driver: "581.29", compute: 6.1}, false, "too old"}, {GPU{Name: "RTX 3060", driver: "551.10", compute: 8.6}, false, "update"},
		{GPU{Name: "AMD Radeon RX 7800 XT"}, false, ""},
	} {
		info := HostInfo{GPUs: []GPU{c.g}}
		a.fillTools(&info)
		if info.GPUs[0].Train != c.ok || !strings.Contains(info.CardNote, c.note) || c.note == "" && info.CardNote != "" {
			t.Errorf("%+v: %+v", c, info)
		}
	}
}

// The whole of an owner's yes on a computer with a pretend NVIDIA card: right kit, one test, and the processor when the test fails.
func TestCardIsTriedOnceThenTrustedOrLeft(t *testing.T) {
	for _, why := range []string{"", "no kernel image is available"} {
		func() {
			keepKits(t)
			var z bytes.Buffer
			w := zip.NewWriter(&z)
			for _, n := range []string{"python.exe", "Lib/site-packages/x"} {
				f, _ := w.Create(n)
				f.Write([]byte("x"))
			}
			w.Close()
			gets := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { gets++; w.Write(z.Bytes()) }))
			defer srv.Close()
			kitBase, kitCPU = []kitFile{{srv.URL + "/py", fmt.Sprintf("%x", sha256.Sum256(z.Bytes())), int64(z.Len())}}, nil
			kitNVIDIA = nil
			tests := 0
			cardTest = func(a *App, _ int) string { tests++; return why }
			a := newTestApp(t)
			a.info.CPUs, a.info.MemoryMB, a.info.GPUs = 8, 32768, []GPU{{Name: "RTX 4070", driver: "581.29", compute: 8.9}}
			a.refreshTools()
			req := Limits{CPUs: 2, MemoryMB: 8192, DiskMB: 500, Minutes: 5, GPU: true, Images: []string{imageML}, Tier: "sandbox"}
			ask := func(gpu, download bool) (GrantResult, error) {
				p := &Pending{Device: strings.Repeat("p", 64), sess: &Session{fp: strings.Repeat("p", 64), done: make(chan struct{})}, Req: GrantRequest{Limits: req}, Box: true, Kit: "python", Pack: a.kitPython(false) == ""}
				if g := trainCard(a.info.GPUs); g != nil {
					p.Card, p.PackCard = g.Name, a.kitPython(true) == ""
				}
				l := req
				l.GPU = gpu
				r, err := a.approve(p, Decision{Approve: true, Limits: l, Download: download})
				a.revoke(r.GrantID, "done")
				return r, err
			}
			if _, err := ask(true, false); err == nil || gets != 0 {
				t.Fatal("it downloaded without the owner's tick")
			}
			if r, err := ask(false, true); err != nil || r.Limits.GPU || tests != 0 || a.kitPython(true) != "" {
				t.Fatal("the owner said no to the card", err)
			}
			if _, err := ask(true, false); err == nil {
				t.Fatal("the larger kit needs its own tick")
			}
			for range 2 {
				if r, err := ask(true, true); err != nil || r.Limits.GPU != (why == "") {
					t.Fatal(r.Limits, err)
				}
			}
			if tests != 1 || gets != 2 || a.info.GPUs[0].Train != (why == "") || (a.info.PythonPack == "nvidia") != (why == "") || strings.Contains(a.info.CardNote, "kernel image") != (why != "") {
				t.Fatal(tests, gets, a.info)
			}
			if err := a.removeTools(); err != nil {
				t.Fatal(err)
			}
			if _, tested := a.cardResult(a.info.GPUs[0]); tested {
				t.Fatal("deleting the tools should forget the test")
			}
		}()
	}
}

func TestRulesOnlyDownloadWhatTheOwnerSaw(t *testing.T) {
	idle := idleFor
	idleFor = func() time.Duration { return time.Hour }
	defer func() { idleFor = idle }()
	keepKits(t)
	asked := ""
	cardTest = func(*App, int) string { asked = "card"; return "" }
	now := time.Now()
	r := &Rules{On: true, AllDay: true, Until: now.AddDate(0, 0, 5), CPUs: 2, MemoryMB: 1024, DiskMB: 500, GPU: true, Python: true}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) { asked += q.URL.Path; http.Error(w, "", 404) }))
	defer srv.Close()
	kitBase, kitCPU, kitNVIDIA = nil, []kitFile{{srv.URL + "/cpu", "", 1}}, []kitFile{{srv.URL + "/nvidia", "", 1}}
	for _, c := range []struct {
		agreed int
		want   string
	}{{0, "/cpu"}, {170, "/cpu"}, {2500, "/nvidia"}} {
		asked, r.KitMB = "", c.agreed
		a := newTestApp(t)
		a.info.CPUs, a.info.MemoryMB, a.info.GPUs = 8, 32768, []GPU{{Name: "RTX 4070", Train: true}}
		a.cfg.Trusted = map[string]Device{"p": {Name: "Capri", Rules: r}}
		lim := Limits{CPUs: 2, MemoryMB: 1024, DiskMB: 500, Minutes: 5, GPU: true, Images: []string{imageML}}
		a.byRules(&Pending{Device: "p", Box: true, Kit: "python", Pack: true, PackCard: true, Card: "RTX 4070", KitMB: [2]int{162, 2345}, Req: GrantRequest{Limits: lim}}, now)
		if !strings.HasPrefix(asked, c.want) {
			t.Errorf("agreed to %d MB, fetched %q, want %q", c.agreed, asked, c.want)
		}
	}
}
