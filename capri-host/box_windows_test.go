//go:build windows

package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestMain lets the test program double as the job: copied into the job folder and run in the box, it tries things.
func TestMain(m *testing.M) {
	if secret := os.Getenv("CAPRI_JOB_SECRET"); secret != "" {
		b, err := os.ReadFile(secret)
		fmt.Printf("secret: %q %v\n", b, err)
		b, err = os.ReadFile("given.txt")
		fmt.Printf("given: %q %v\n", b, err)
		fmt.Println("write:", os.WriteFile("made.txt", []byte("x"), 0o644))
		for _, addr := range []string{os.Getenv("CAPRI_JOB_ADDR"), "1.1.1.1:443"} {
			c, err := net.DialTimeout("tcp", addr, 4*time.Second)
			if err == nil {
				c.Close()
			}
			fmt.Println("tried", addr, "->", err)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// A job in the box must not read the owner's files or reach any network, and must still be able to work.
func TestBoxKeepsAJobIn(t *testing.T) {
	secret := filepath.Join(t.TempDir(), "secret.txt")
	os.WriteFile(secret, []byte("OWNER-SECRET"), 0o600)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "given.txt"), []byte("JOB-INPUT"), 0o644)
	self, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "job.exe")
	os.WriteFile(exe, self, 0o755)
	var out, errs bytes.Buffer
	spec := RunSpec{Name: "capri-test" + newID()[:8], Argv: []string{exe}, Dir: dir, Lim: Limits{MemoryMB: 1024}, Stdout: &out, Stderr: &errs, Timeout: time.Minute}
	p, err := startBox(spec, scrubbedEnv(dir, map[string]string{"CAPRI_JOB_SECRET": secret, "CAPRI_JOB_ADDR": l.Addr().String()}))
	if err != nil {
		t.Fatal(err)
	}
	p.Wait()
	all := out.String() + errs.String()
	t.Log(all)
	if !strings.Contains(all, `given: "JOB-INPUT"`) || !strings.Contains(all, "write: <nil>") {
		t.Fatal("the job could not work in its own folder")
	}
	if strings.Contains(all, "OWNER-SECRET") || !strings.Contains(all, `secret: ""`) {
		t.Fatal("the job read a file outside its folder")
	}
	if strings.Count(all, "tried ") != 2 || strings.Contains(all, "-> <nil>") {
		t.Fatal("the job reached the network")
	}
}

func TestBlenderPackIsCheckedAndUnpacked(t *testing.T) {
	var z bytes.Buffer
	w := zip.NewWriter(&z)
	f, _ := w.Create("blender-x/blender.exe")
	f.Write([]byte("pretend"))
	w.Close()
	good := fmt.Sprintf("%x", sha256.Sum256(z.Bytes()))
	sumFile := good
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".sha256") {
			fmt.Fprintf(rw, "%s  %s\n", sumFile, blenderZip)
			return
		}
		rw.Write(z.Bytes())
	}))
	defer srv.Close()
	old := blenderBase
	blenderBase = srv.URL + "/"
	defer func() { blenderBase = old }()
	a := &App{dir: t.TempDir()}
	sumFile = strings.Repeat("0", 64)
	if err := a.installBlender(func(string) {}); err == nil || a.toolsSize() != 0 {
		t.Fatal("a download that does not match its checksum must leave nothing behind", err)
	}
	sumFile = good
	if err := a.installBlender(func(string) {}); err != nil {
		t.Fatal(err)
	}
	if a.blenderPath() != filepath.Join(a.blenderPack(), "blender.exe") {
		t.Fatal("the pack is not used")
	}
}
