package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func link(t *testing.T, target, name string) {
	if os.Symlink(target, name) == nil {
		return
	}
	if runtime.GOOS == "windows" { // a junction needs no special rights
		if _, err := cliOutput(0x7fffffff, "cmd", "/c", "mklink", "/J", name, target); err == nil {
			return
		}
	}
	t.Skip("cannot make a link here")
}

// A job can swap its own folder for a link to somewhere private. Nothing may be read through it.
func TestSwappedJobFolderIsNotFollowed(t *testing.T) {
	private, job := t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(private, "secret.txt"), []byte("OWNER-SECRET"), 0o600)
	out := filepath.Join(job, "out")
	link(t, private, out)
	b, n, _ := tarDir(out, 1<<20)
	if n != 0 || bytes.Contains(b, []byte("OWNER-SECRET")) {
		t.Fatal("the archive followed the link")
	}
	if names := outputNames(out); len(names) != 0 {
		t.Fatal("listed through the link:", names)
	}
	if p, err := (&Workspace{hashes: map[string]string{}}).diffAgainst(out); err == nil && strings.Contains(p.Diff, "OWNER-SECRET") {
		t.Fatal("the review followed the link")
	}
	os.Remove(out)
	os.Mkdir(out, 0o755)
	os.WriteFile(filepath.Join(out, "ok.txt"), []byte("fine"), 0o644)
	if _, n, err := tarDir(out, 1<<20); n != 1 || err != nil {
		t.Fatal("an ordinary folder must still work", n, err)
	}
}
