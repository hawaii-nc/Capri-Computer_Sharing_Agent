package main

// Big files. Job inputs arrive in pieces, straight to disk, and carry on from where they stopped after a
// disconnect. Results go back the same way, one file at a time, as soon as the job says each is finished.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

const partSize = 4 << 20

func validSHA(s string) bool {
	b, err := hex.DecodeString(s)
	return err == nil && len(b) == sha256.Size && s == strings.ToLower(s)
}

func (a *App) uploadDir(fp string) string { return filepath.Join(a.scratch, "uploads-"+fp[:16]) }

func fileSize(p string) int64 {
	if st, err := os.Stat(p); err == nil {
		return st.Size()
	}
	return 0
}

func fileSum(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// handleFile is the receiving side: offer, parts, done. Only a paired Capri with a live permission gets here.
func (s *Session) handleFile(m Msg) error {
	a := s.app
	var b struct {
		GrantID string `json:"grant_id"`
		SHA256  string `json:"sha256"`
		Size    int64  `json:"size"`
		Offset  int64  `json:"offset"`
	}
	if err := json.Unmarshal(m.Body, &b); err != nil {
		return err
	}
	if !validSHA(b.SHA256) {
		return errors.New("bad file name")
	}
	dir := a.uploadDir(s.fp)
	done, part := filepath.Join(dir, b.SHA256), filepath.Join(dir, b.SHA256+".part")
	switch m.Type {
	case "file.offer":
		a.mu.Lock()
		g := a.grants[b.GrantID]
		ok := !a.stopped && g != nil && g.Device == s.fp && time.Now().Before(g.ExpiresAt)
		a.mu.Unlock()
		if !ok {
			return errors.New("there is no active permission to send files under")
		}
		held := dirSize(dir) - fileSize(done) - fileSize(part)
		if b.Size < 0 || held+b.Size > int64(g.Limits.DiskMB)<<20 {
			return fmt.Errorf("the files are larger than the %d MB of disk that was approved", g.Limits.DiskMB)
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		have := int64(0)
		if got, err := fileSum(done); err == nil && got == b.SHA256 {
			have = b.Size
		} else {
			os.Remove(done)
			if have = fileSize(part); have > b.Size {
				os.Remove(part)
				have = 0
			}
		}
		s.offers[b.SHA256] = b.Size
		return s.conn.Send("file.have", m.ID, map[string]any{"offset": have}, nil)
	case "file.part":
		size, ok := s.offers[b.SHA256]
		if !ok || b.Offset != fileSize(part) || b.Offset+int64(len(m.Data)) > size {
			return errors.New("that piece of a file was not expected")
		}
		f, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return err
		}
		_, err = f.Write(m.Data)
		if e := f.Close(); err == nil {
			err = e
		}
		return err
	case "file.done":
		size, ok := s.offers[b.SHA256]
		if !ok {
			return errors.New("that file was not offered")
		}
		delete(s.offers, b.SHA256)
		if _, err := os.Stat(done); err != nil {
			if size == 0 { // nothing to send for an empty file
				if err := os.WriteFile(part, nil, 0o600); err != nil {
					return err
				}
			}
			if got, err := fileSum(part); err != nil || got != b.SHA256 || fileSize(part) != size {
				os.Remove(part)
				return errors.New("a file was damaged on the way")
			}
			if err := os.Rename(part, done); err != nil {
				return err
			}
		}
		return s.conn.Send("file.ok", m.ID, map[string]any{}, nil)
	}
	return errors.New("unknown message " + clip(m.Type, 40))
}

type JobFile struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// checkFiles makes sure every listed input has arrived and goes somewhere a job's inputs may go.
func (a *App) checkFiles(fp string, files []JobFile, limit int64) error {
	if len(files) > 20000 {
		return errors.New("too many files")
	}
	total := int64(0)
	for _, f := range files {
		n, err := safeRel(f.Path)
		if err != nil || !(strings.HasPrefix(n, "in/") || strings.HasPrefix(n, "ckpt/")) {
			return fmt.Errorf("bad input path %q", clip(f.Path, 120))
		}
		if !validSHA(f.SHA256) || fileSize(filepath.Join(a.uploadDir(fp), f.SHA256)) != f.Size {
			return fmt.Errorf("%q has not arrived", clip(f.Path, 120))
		}
		if total += f.Size; total > limit {
			return errors.New("the job files are larger than the approved disk space")
		}
	}
	return nil
}

// placeFiles puts received files into the job folder. A hard link saves copying gigabytes; where the
// disk cannot link, it copies.
func (a *App) placeFiles(fp, dir string, files []JobFile) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, f := range files {
		n, err := safeRel(f.Path)
		if err != nil {
			return err
		}
		if d := path.Dir(n); d != "." {
			if err := root.MkdirAll(d, 0o755); err != nil {
				return err
			}
		}
		src, dst := filepath.Join(a.uploadDir(fp), f.SHA256), filepath.Join(dir, filepath.FromSlash(n))
		if os.Link(src, dst) == nil {
			os.Chmod(dst, 0o644) // a container may run as another user
			continue
		}
		if err := copyFile(src, root, n); err != nil {
			return err
		}
	}
	return nil
}

func copyFile(src string, root *os.Root, name string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := root.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if e := out.Close(); err == nil {
		err = e
	}
	return err
}

// sendFile returns one result file to Capri. name is relative to the job's out folder.
func (s *Session) sendFile(jobID, outDir, name string) (int64, error) {
	root, err := openJobDir(outDir) // a job cannot use a link to get another of the owner's files sent
	if err != nil {
		return 0, err
	}
	defer root.Close()
	f, err := root.Open(name)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return 0, errors.New("not a plain file")
	}
	size, off, h, buf := st.Size(), int64(0), sha256.New(), make([]byte, partSize)
	for {
		n, err := io.ReadFull(f, buf[:min(int64(partSize), size-off)])
		if err != nil {
			return off, err
		}
		h.Write(buf[:n])
		body := map[string]any{"job_id": jobID, "path": name, "offset": off, "size": size}
		if off+int64(n) == size {
			body["sha256"] = hex.EncodeToString(h.Sum(nil))
		}
		if err := s.conn.Send("job.file", "", body, buf[:n]); err != nil {
			return off, err
		}
		if off += int64(n); off == size {
			return size, nil
		}
	}
}

func outputNames(outDir string) (names []string) {
	root, err := openJobDir(outDir)
	if err != nil {
		return nil
	}
	defer root.Close()
	fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			names = append(names, p)
		}
		return nil
	})
	return names
}
