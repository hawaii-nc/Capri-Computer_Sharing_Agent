package main

// Copy-in, diff and (only after approval) copy-out for one folder the owner picked.
// The sandbox works on a copy. A second untouched copy stays outside the sandbox so
// that the diff cannot be influenced by anything the job did.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const maxWorkspaceFiles = 20000

type Workspace struct {
	Source  string            // the owner's folder
	Base    string            // pristine copy
	hashes  map[string]string // path -> sha256 at copy time
	Skipped []string
	Bytes   int64
}

var skipDirs = []string{".git", ".hg", ".svn", "node_modules", ".venv", "venv", "__pycache__", ".tox", ".mypy_cache", ".pytest_cache", ".idea", ".vscode"}

// looksSecret catches common credential files so they are left out even inside a chosen folder.
func looksSecret(p string) bool {
	b := strings.ToLower(path.Base(p))
	if b == ".env" || strings.HasPrefix(b, ".env.") && b != ".env.example" && b != ".env.sample" {
		return true
	}
	for _, n := range []string{".netrc", ".npmrc", ".pypirc", ".git-credentials", "credentials", "credentials.json", "secrets.json", "secrets.yaml", "secrets.yml", ".htpasswd", "service-account.json"} {
		if b == n {
			return true
		}
	}
	for _, x := range []string{".pem", ".key", ".p12", ".pfx", ".kdbx", ".keystore", ".jks", ".ppk"} {
		if strings.HasSuffix(b, x) {
			return true
		}
	}
	return strings.HasPrefix(b, "id_rsa") || strings.HasPrefix(b, "id_ed25519") || strings.HasPrefix(b, "id_ecdsa")
}

func sum(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

// checkWorkspaceChoice refuses folders that would sweep up personal files.
func checkWorkspaceChoice(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if abs, err = filepath.EvalSymlinks(abs); err != nil {
		return "", errors.New("that folder does not exist")
	}
	if st, err := os.Stat(abs); err != nil || !st.IsDir() {
		return "", errors.New("that is not a folder")
	}
	home, _ := os.UserHomeDir()
	if h, err := filepath.EvalSymlinks(home); err == nil {
		home = h
	}
	if filepath.Dir(abs) == abs {
		return "", errors.New("a whole drive cannot be shared; pick one project folder")
	}
	if rel, err := filepath.Rel(abs, home); err == nil && !strings.HasPrefix(rel, "..") {
		return "", errors.New("your home folder (or a folder that contains it) cannot be shared; pick one project folder")
	}
	if rel, err := filepath.Rel(home, abs); err == nil && !strings.HasPrefix(rel, "..") {
		parts := strings.Split(filepath.ToSlash(rel), "/")
		first := strings.ToLower(parts[0])
		if strings.HasPrefix(first, ".") || first == "appdata" || first == "library" {
			return "", errors.New("that folder holds app data or settings and cannot be shared")
		}
		if len(parts) == 1 && slices.Contains([]string{"documents", "desktop", "downloads", "pictures", "music", "movies", "videos", "onedrive", "dropbox"}, first) {
			return "", errors.New("pick a project folder inside " + parts[0] + ", not the whole folder")
		}
	}
	return abs, nil
}

func copyIn(src, work, base string, limit int64) (*Workspace, error) {
	src, err := checkWorkspaceChoice(src)
	if err != nil {
		return nil, err
	}
	in, err := os.OpenRoot(src)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	for _, d := range []string{work, base} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
	}
	w := &Workspace{Source: src, Base: base, hashes: map[string]string{}}
	err = fs.WalkDir(in.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			w.Skipped = append(w.Skipped, p+" (not readable)")
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if p != "." && slices.Contains(skipDirs, d.Name()) {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			w.Skipped = append(w.Skipped, p+" (link)")
			return nil
		}
		if looksSecret(p) {
			w.Skipped = append(w.Skipped, p+" (looks like a credential)")
			return nil
		}
		b, err := in.ReadFile(p)
		if err != nil {
			w.Skipped = append(w.Skipped, p+" (not readable)")
			return nil
		}
		if w.Bytes += int64(len(b)); w.Bytes > limit {
			return fmt.Errorf("the folder is larger than the %d MB that was approved", limit>>20)
		}
		if len(w.hashes) >= maxWorkspaceFiles {
			return fmt.Errorf("the folder has more than %d files", maxWorkspaceFiles)
		}
		mode := fs.FileMode(0o644)
		if i, e := d.Info(); e == nil && i.Mode()&0o100 != 0 {
			mode = 0o755
		}
		for _, root := range []string{work, base} {
			t := filepath.Join(root, filepath.FromSlash(p))
			if err := os.MkdirAll(filepath.Dir(t), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(t, b, mode); err != nil {
				return err
			}
		}
		w.hashes[p] = sum(b)
		return nil
	})
	return w, err
}

type Change struct {
	Path string `json:"path"`
	Kind string `json:"kind"` // added | changed | deleted
	Note string `json:"note,omitempty"`
	data []byte
}

type Patch struct {
	ID      string   `json:"id"`
	JobID   string   `json:"job_id"`
	Folder  string   `json:"folder"`
	Diff    string   `json:"diff"`
	Changes []Change `json:"changes"`
	State   string   `json:"state"` // waiting | applied | rejected
	ws      *Workspace
}

// diffAgainst compares the sandbox copy with the pristine copy. No tool runs inside the job's folder.
func (w *Workspace) diffAgainst(work string) (*Patch, error) {
	root, err := openJobDir(work)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	p := &Patch{ID: newID(), Folder: w.Source, State: "waiting", ws: w}
	seen, total := map[string]bool{}, int64(0)
	err = fs.WalkDir(root.FS(), ".", func(f string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if f != "." && slices.Contains(skipDirs, d.Name()) {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			p.Changes = append(p.Changes, Change{Path: f, Kind: "added", Note: "link, ignored"})
			seen[f] = true
			return nil
		}
		seen[f] = true
		b, err := root.ReadFile(f)
		if err != nil {
			return err
		}
		old, had := w.hashes[f]
		if had && old == sum(b) {
			return nil
		}
		if total += int64(len(b)); total > maxBlob/2 {
			return errTooBig
		}
		c := Change{Path: f, Kind: "added", data: b}
		if had {
			c.Kind = "changed"
		}
		p.Changes = append(p.Changes, c)
		return nil
	})
	if err != nil {
		return nil, err
	}
	for f := range w.hashes {
		if !seen[f] {
			p.Changes = append(p.Changes, Change{Path: f, Kind: "deleted"})
		}
	}
	slices.SortFunc(p.Changes, func(a, b Change) int { return strings.Compare(a.Path, b.Path) })
	var out strings.Builder
	for _, c := range p.Changes {
		if c.Note != "" {
			continue
		}
		var before []byte
		if c.Kind != "added" {
			before, _ = os.ReadFile(filepath.Join(w.Base, filepath.FromSlash(c.Path)))
		}
		out.WriteString(unifiedDiff(c.Path, c.Kind, before, c.data))
	}
	p.Diff = out.String()
	return p, nil
}

// apply writes approved changes into the owner's folder. It refuses if any file changed
// since the copy was made, and keeps a backup of everything it replaces or removes.
func (p *Patch) apply(backupDir string) error {
	root, err := os.OpenRoot(p.ws.Source)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, c := range p.Changes {
		if c.Note != "" {
			continue
		}
		b, err := root.ReadFile(c.Path)
		switch {
		case c.Kind == "added" && err == nil:
			return fmt.Errorf("%s now exists in your folder; nothing was changed", c.Path)
		case c.Kind != "added" && (err != nil || sum(b) != p.ws.hashes[c.Path]):
			return fmt.Errorf("%s changed since Capri copied it; nothing was changed", c.Path)
		}
	}
	bdir := filepath.Join(backupDir, time.Now().Format("20060102-150405")+"-"+p.ID[:6])
	for _, c := range p.Changes {
		if c.Note != "" {
			continue
		}
		if c.Kind != "added" {
			b, err := root.ReadFile(c.Path)
			if err != nil {
				return err
			}
			t := filepath.Join(bdir, filepath.FromSlash(c.Path))
			if err := os.MkdirAll(filepath.Dir(t), 0o700); err != nil {
				return err
			}
			if err := os.WriteFile(t, b, 0o600); err != nil {
				return err
			}
		}
		if c.Kind == "deleted" {
			if err := root.Remove(c.Path); err != nil {
				return err
			}
			continue
		}
		if d := path.Dir(c.Path); d != "." {
			if err := root.MkdirAll(d, 0o755); err != nil {
				return err
			}
		}
		mode := fs.FileMode(0o644)
		if st, err := root.Stat(c.Path); err == nil {
			mode = st.Mode().Perm()
		}
		if err := root.WriteFile(c.Path, c.data, mode); err != nil {
			return err
		}
	}
	return nil
}

// ---- unified diff ----

func isText(b []byte) bool { return !bytes.Contains(b[:min(len(b), 8000)], []byte{0}) && utf8.Valid(b) }

func splitLines(b []byte) []string {
	if len(b) == 0 {
		return nil
	}
	return strings.SplitAfter(strings.TrimSuffix(string(b), "\n")+map[bool]string{true: "\n", false: ""}[bytes.HasSuffix(b, []byte("\n"))], "\n")
}

func unifiedDiff(name, kind string, a, b []byte) string {
	from, to := "a/"+name, "b/"+name
	head := "diff --git " + from + " " + to + "\n"
	if kind == "added" {
		from = "/dev/null"
		head += "new file mode 100644\n"
	} else if kind == "deleted" {
		to = "/dev/null"
		head += "deleted file mode 100644\n"
	}
	if !isText(a) || !isText(b) {
		return head + fmt.Sprintf("Binary files %s and %s differ\n", from, to)
	}
	x, y := splitLines(a), splitLines(b)
	if n := len(x); n > 0 && x[n-1] == "" {
		x = x[:n-1]
	}
	if n := len(y); n > 0 && y[n-1] == "" {
		y = y[:n-1]
	}
	if len(x) == 0 && len(y) == 0 {
		return head
	}
	ops := lineOps(x, y)
	var out strings.Builder
	out.WriteString(head + "--- " + from + "\n+++ " + to + "\n")
	const ctx = 3
	for i := 0; i < len(ops); {
		if ops[i].k == ' ' {
			i++
			continue
		}
		s, e := max(0, i-ctx), i
		for j := i; j < len(ops) && j-e <= 2*ctx; j++ {
			if ops[j].k != ' ' {
				e = j
			}
		}
		e = min(len(ops), e+ctx+1)
		na, nb := 0, 0
		var body strings.Builder
		for _, o := range ops[s:e] {
			if o.k != '+' {
				na++
			}
			if o.k != '-' {
				nb++
			}
			body.WriteByte(o.k)
			body.WriteString(o.s)
			if !strings.HasSuffix(o.s, "\n") {
				body.WriteString("\n\\ No newline at end of file\n")
			}
		}
		la, lb := ops[s].a+1, ops[s].b+1
		if na == 0 {
			la--
		}
		if nb == 0 {
			lb--
		}
		fmt.Fprintf(&out, "@@ -%d,%d +%d,%d @@\n%s", la, na, lb, nb, body.String())
		i = e
	}
	return out.String()
}

type op struct {
	k    byte
	s    string
	a, b int
}

// lineOps finds a line edit script: common head and tail, then LCS for the middle
// (or a plain replace when the middle is too large for the quadratic table).
func lineOps(x, y []string) (ops []op) {
	h := 0
	for h < len(x) && h < len(y) && x[h] == y[h] {
		h++
	}
	t := 0
	for t < len(x)-h && t < len(y)-h && x[len(x)-1-t] == y[len(y)-1-t] {
		t++
	}
	add := func(k byte, i, j int) {
		s := ""
		if k == '+' {
			s = y[j]
		} else {
			s = x[i]
		}
		ops = append(ops, op{k, s, i, j})
	}
	for i := 0; i < h; i++ {
		add(' ', i, i)
	}
	mx, my := x[h:len(x)-t], y[h:len(y)-t]
	i, j := 0, 0
	if len(mx)*len(my) <= 16_000_000 {
		w := len(my) + 1
		l := make([]int32, (len(mx)+1)*w)
		for a := len(mx) - 1; a >= 0; a-- {
			for b := len(my) - 1; b >= 0; b-- {
				if mx[a] == my[b] {
					l[a*w+b] = l[(a+1)*w+b+1] + 1
				} else {
					l[a*w+b] = max(l[(a+1)*w+b], l[a*w+b+1])
				}
			}
		}
		for i < len(mx) && j < len(my) {
			if mx[i] == my[j] {
				add(' ', h+i, h+j)
				i++
				j++
			} else if l[(i+1)*w+j] >= l[i*w+j+1] {
				add('-', h+i, h+j)
				i++
			} else {
				add('+', h+i, h+j)
				j++
			}
		}
	}
	for ; i < len(mx); i++ {
		add('-', h+i, h+j)
	}
	for ; j < len(my); j++ {
		add('+', h+i, h+j)
	}
	for k := 0; k < t; k++ {
		add(' ', len(x)-t+k, len(y)-t+k)
	}
	return ops
}
