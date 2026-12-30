package main

// Tool packs: programs a job needs that Capri fetches into its own folder, so the owner installs nothing.
// Nothing goes into Windows itself, and "Delete downloaded tools" removes all of it.

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

const (
	blenderVersion = "5.3.1"
	blenderZip     = "blender-" + blenderVersion + "-windows-x64.zip"
)

// Blender publishes a list of checksums beside each release; the download must match it. Tests point this elsewhere.
var blenderBase = "https://download.blender.org/release/Blender5.3/"

func (a *App) toolsDir() string    { return filepath.Join(a.dir, "tools") }
func (a *App) blenderPack() string { return filepath.Join(a.toolsDir(), "blender-"+blenderVersion) }

// blenderPath prefers the pack, then a Blender the owner already has. Empty means neither.
func (a *App) blenderPath() string {
	if p := filepath.Join(a.blenderPack(), "blender.exe"); fileSize(p) > 0 {
		return p
	}
	return findBlender()
}

func get(url string) (*http.Response, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "capri-host/"+Version)
	res, err := (&http.Client{Timeout: 2 * time.Hour}).Do(req)
	if err == nil && res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("the download site answered %s", res.Status)
	}
	return res, err
}

func publishedSum(file string) (string, error) {
	res, err := get(blenderBase + "blender-" + blenderVersion + ".sha256")
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if err != nil {
		return "", err
	}
	for line := range strings.Lines(string(b)) {
		if f := strings.Fields(line); len(f) == 2 && strings.TrimPrefix(f[1], "*") == file && validSHA(f[0]) {
			return f[0], nil
		}
	}
	return "", errors.New("no checksum is published for " + file)
}

type counter struct {
	what     string
	n, total int64
	last     time.Time
	say      func(string)
}

func (c *counter) Write(b []byte) (int, error) {
	c.n += int64(len(b))
	if time.Since(c.last) > 500*time.Millisecond {
		c.last = time.Now()
		if c.total > 0 {
			c.say(fmt.Sprintf("Downloading %s: %d%% of %d MB", c.what, c.n*100/c.total, c.total>>20))
		} else {
			c.say(fmt.Sprintf("Downloading %s: %d MB", c.what, c.n>>20))
		}
	}
	return len(b), nil
}

// installBlender downloads, checks and unpacks the pack. Callers must have the owner's explicit yes.
func (a *App) installBlender(say func(string)) error {
	want, err := publishedSum(blenderZip)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(a.toolsDir(), 0o700); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(a.toolsDir(), "new-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	zipPath := filepath.Join(tmp, blenderZip)
	if err := download(blenderBase+blenderZip, zipPath, want, &counter{what: "Blender", say: say}); err != nil {
		return err
	}
	say("Unpacking Blender …")
	out := filepath.Join(tmp, "out")
	if err := unzip(zipPath, out, 8<<30, func(n string) string { _, n, _ = strings.Cut(n, "/"); return n }); err != nil { // without the single top folder
		return err
	}
	if err := allow(out, allBoxes, "(RX)"); err != nil {
		return err
	}
	os.RemoveAll(a.blenderPack())
	return os.Rename(out, a.blenderPack())
}

// download saves url to path. A file that isn't exactly the expected one is an error, and the caller throws it away.
func download(url, path, want string, c *counter) error {
	res, err := get(url)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if c.total == 0 {
		c.total = res.ContentLength
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h, c), io.LimitReader(res.Body, 3<<30))
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != want {
		return errors.New("a download does not match its checksum, so it was thrown away")
	}
	return nil
}

// unzip refuses anything that would land outside dir. rename gives each file its place; an empty name leaves it out.
func unzip(zipPath, dir string, limit int64, rename func(string) string) error {
	z, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer z.Close()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	total := int64(0)
	for _, f := range z.File {
		name := rename(f.Name)
		if name == "" || strings.HasSuffix(name, "/") || !f.Mode().IsRegular() {
			continue
		}
		n, err := safeRel(name)
		if err != nil {
			return err
		}
		if total += int64(f.UncompressedSize64); total > limit {
			return errTooBig
		}
		if d := path.Dir(n); d != "." {
			if err := root.MkdirAll(d, 0o755); err != nil {
				return err
			}
		}
		in, err := f.Open()
		if err != nil {
			return err
		}
		out, err := root.OpenFile(n, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err == nil {
			_, err = io.Copy(out, in)
			if e := out.Close(); err == nil {
				err = e
			}
		}
		in.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// toolsSize is what the packs take up, for the page.
func (a *App) toolsSize() (n int64) {
	filepath.WalkDir(a.toolsDir(), func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if i, e := d.Info(); e == nil {
				n += i.Size()
			}
		}
		return nil
	})
	return n
}

func (a *App) removeTools() error {
	a.mu.Lock()
	busy := len(a.grants) > 0 || a.pending != nil
	a.mu.Unlock()
	if busy {
		return errors.New("end what Capri is doing first")
	}
	if err := os.RemoveAll(a.toolsDir()); err != nil {
		return err
	}
	a.refreshTools()
	a.audit.Log("tools.remove", nil, "You deleted the downloaded tools.")
	return nil
}
