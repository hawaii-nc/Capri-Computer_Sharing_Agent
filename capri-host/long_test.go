package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The training kit holds some very deep folders; deleting the tools must cope with them.
func TestDeleteToolsWithLongPaths(t *testing.T) {
	a := newTestApp(t)
	deep := a.toolsDir()
	for range 6 {
		deep = filepath.Join(deep, strings.Repeat("d", 60))
	}
	if err := os.MkdirAll(deep, 0o700); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(deep, "f"), []byte("x"), 0o600)
	if err := a.removeTools(); err != nil || a.toolsSize() != 0 {
		t.Fatal(err)
	}
	if _, err := os.Stat(a.toolsDir()); err == nil {
		t.Fatal("still there")
	}
}
