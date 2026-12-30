package main

// Tar handling. Both directions treat the archive or directory as hostile:
// only plain files and folders, no links, no absolute or parent paths, size caps,
// and os.Root so nothing can be read or written outside the job directory.

import (
	"archive/tar"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

var errTooBig = errors.New("over the size limit")

func safeRel(name string) (string, error) {
	n := path.Clean(strings.ReplaceAll(name, "\\", "/"))
	if n == "." {
		return n, nil
	}
	if strings.HasPrefix(n, "/") || n == ".." || strings.HasPrefix(n, "../") || strings.ContainsAny(n, ":\x00") {
		return "", fmt.Errorf("unsafe path %q", name)
	}
	return n, nil
}

func untar(data []byte, dir string, limit int64) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	tr, total := tar.NewReader(bytes.NewReader(data)), int64(0)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		n, err := safeRel(h.Name)
		if err != nil {
			return err
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if n != "." {
				if err := root.MkdirAll(n, 0o755); err != nil {
					return err
				}
			}
		case tar.TypeReg:
			if total += h.Size; total > limit {
				return errTooBig
			}
			if d := path.Dir(n); d != "." {
				if err := root.MkdirAll(d, 0o755); err != nil {
					return err
				}
			}
			mode := fs.FileMode(0o644)
			if h.Mode&0o100 != 0 {
				mode = 0o755
			}
			f, err := root.OpenFile(n, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
			if err != nil {
				return err
			}
			_, err = io.Copy(f, tr)
			if e := f.Close(); err == nil {
				err = e
			}
			if err != nil {
				return err
			}
		default:
			return fmt.Errorf("archive entry %q is a link or special file, which is not allowed", h.Name)
		}
	}
}

// openJobDir opens a folder a job could have swapped for a link. Opening it through its parent refuses any
// link or junction that leads elsewhere, with no gap between the check and the open.
func openJobDir(dir string) (*os.Root, error) {
	parent, err := os.OpenRoot(filepath.Dir(dir))
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	return parent.OpenRoot(filepath.Base(dir))
}

// tarDir packs plain files under dir. Links and special files are skipped, never followed.
func tarDir(dir string, limit int64) (data []byte, files int, err error) {
	root, err := openJobDir(dir)
	if err != nil {
		return nil, 0, err
	}
	defer root.Close()
	var buf bytes.Buffer
	tw, total := tar.NewWriter(&buf), int64(0)
	err = fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) { // the job may still be writing
				return nil
			}
			return err
		}
		if !d.Type().IsRegular() {
			return nil
		}
		f, err := root.Open(p)
		if err != nil {
			return nil
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil || !st.Mode().IsRegular() {
			return nil
		}
		if total += st.Size(); total > limit {
			return errTooBig
		}
		b, err := io.ReadAll(io.LimitReader(f, st.Size()))
		if err != nil {
			return err
		}
		files++
		if err := tw.WriteHeader(&tar.Header{Name: p, Mode: int64(st.Mode().Perm()), Size: int64(len(b)), Typeflag: tar.TypeReg}); err != nil {
			return err
		}
		_, err = tw.Write(b)
		return err
	})
	if err != nil {
		return nil, 0, err
	}
	if err := tw.Close(); err != nil {
		return nil, 0, err
	}
	return buf.Bytes(), files, nil
}

func dirSize(dir string) (n int64) {
	fs.WalkDir(os.DirFS(dir), ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if i, e := d.Info(); e == nil {
				n += i.Size()
			}
		}
		return nil
	})
	return
}
