//go:build windows

// CapriSetup installs Capri for the current user: no administrator rights, nothing outside its own folder
// except two shortcuts.
package main

import (
	"archive/zip"
	"bytes"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

//go:embed payload.zip
var payload []byte

const (
	iconError = 0x10
	askYesNo  = 0x24
	iconInfo  = 0x40
	yes       = 6
)

func box(text string, flags uintptr) uintptr {
	t, _ := syscall.UTF16PtrFromString("Capri setup")
	m, _ := syscall.UTF16PtrFromString(text)
	r, _, _ := syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), flags)
	return r
}

func unpack(dir string) error {
	z, err := zip.NewReader(bytes.NewReader(payload), int64(len(payload)))
	if err != nil {
		return err
	}
	for _, f := range z.File {
		name := filepath.FromSlash(f.Name)
		if !filepath.IsLocal(name) {
			return fmt.Errorf("unsafe name in the package: %s", f.Name)
		}
		to := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		in, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.Create(to)
		if err == nil {
			_, err = io.Copy(out, in)
			err = errors.Join(err, out.Close())
		}
		in.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// install unpacks beside the destination and swaps it in, so a failed update leaves the old copy working.
func install(dir string) error {
	fresh, old := dir+".new", dir+".old"
	os.RemoveAll(fresh)
	os.RemoveAll(old)
	if err := unpack(fresh); err != nil {
		os.RemoveAll(fresh)
		return err
	}
	if _, err := os.Stat(dir); err == nil {
		if _, err := os.Stat(filepath.Join(dir, "Capri.exe")); err != nil {
			os.RemoveAll(fresh)
			return fmt.Errorf("%s exists and is not a Capri folder, so it was left alone", dir)
		}
		if err := os.Rename(dir, old); err != nil {
			os.RemoveAll(fresh)
			return errors.New("Capri seems to be running. Quit it from its tray icon, then run setup again")
		}
	}
	if err := os.Rename(fresh, dir); err != nil {
		os.Rename(old, dir)
		return err
	}
	os.RemoveAll(old)
	return nil
}

func shortcuts(dir string) error {
	q := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
	script := fmt.Sprintf(`$w=New-Object -ComObject WScript.Shell
foreach($p in [Environment]::GetFolderPath('Desktop'),[Environment]::GetFolderPath('Programs')){$l=$w.CreateShortcut((Join-Path $p 'Capri.lnk'));$l.TargetPath=%s;$l.WorkingDirectory=%s;$l.Save()}`, q(filepath.Join(dir, "Capri.exe")), q(dir))
	c := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return c.Run()
}

func main() {
	dir := flag.String("dir", filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Capri"), "where to install")
	quiet := flag.Bool("quiet", false, "no questions and no shortcuts")
	flag.Parse()
	if !*quiet && box("Install Capri for you?\n\nIt goes in "+*dir+" and adds Desktop and Start menu shortcuts.", askYesNo) != yes {
		return
	}
	err := install(*dir)
	if err == nil && !*quiet {
		err = shortcuts(*dir)
	}
	if err != nil {
		if !*quiet {
			box("Capri was not installed.\n\n"+err.Error(), iconError)
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if !*quiet && box("Capri is installed. Open it now?\n\nIf Windows Firewall asks, allow it on private networks so other computers can connect.\n\nTo remove Capri later, run Uninstall.cmd in "+*dir+".", askYesNo|iconInfo) == yes {
		c := exec.Command(filepath.Join(*dir, "Capri.exe"))
		c.Dir = *dir
		c.Start()
	}
}
