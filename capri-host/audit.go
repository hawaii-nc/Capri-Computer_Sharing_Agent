package main

// Plain-language audit log. One JSON object per line; each line carries the hash
// of the previous one, so edits and deletions in the middle are detectable.
// (Someone with write access can still rewrite the whole file or cut its end.)

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type AuditEntry struct {
	Time   string         `json:"time"`
	Event  string         `json:"event"`
	Text   string         `json:"text"`
	Detail map[string]any `json:"detail,omitempty"`
	Prev   string         `json:"prev"`
	Hash   string         `json:"hash"`
}

type Audit struct {
	mu   sync.Mutex
	path string
	last string
	tail []AuditEntry
	hook func()
}

func (e AuditEntry) digest() string {
	e.Hash = ""
	b, _ := json.Marshal(e)
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func OpenAudit(dir string) (*Audit, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	a := &Audit{path: filepath.Join(dir, "audit.jsonl")}
	entries, err := readAudit(a.path)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if n := len(entries); n > 0 {
		a.last = entries[n-1].Hash
		a.tail = entries[max(0, n-200):]
	}
	return a, nil
}

func readAudit(p string) ([]AuditEntry, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []AuditEntry
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 8<<20)
	for sc.Scan() {
		var e AuditEntry
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			return out, fmt.Errorf("line %d is not readable: %w", len(out)+1, err)
		}
		out = append(out, e)
	}
	return out, sc.Err()
}

func VerifyAudit(p string) (int, error) {
	es, err := readAudit(p)
	if err != nil {
		return 0, err
	}
	prev := ""
	for i, e := range es {
		if e.Prev != prev || e.digest() != e.Hash {
			return i, fmt.Errorf("entry %d (%s) was changed or an entry before it is missing", i+1, e.Time)
		}
		prev = e.Hash
	}
	return len(es), nil
}

func (a *Audit) Log(event string, detail map[string]any, format string, args ...any) {
	a.mu.Lock()
	if detail != nil { // round-trip so the stored form and the hashed form are identical
		b, _ := json.Marshal(detail)
		detail = nil
		json.Unmarshal(b, &detail)
	}
	e := AuditEntry{Time: time.Now().Format(time.RFC3339), Event: event, Text: fmt.Sprintf(format, args...), Detail: detail, Prev: a.last}
	e.Hash = e.digest()
	b, _ := json.Marshal(e)
	f, err := os.OpenFile(a.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err == nil {
		_, err = f.Write(append(b, '\n'))
		f.Close()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "audit log could not be written:", err)
	}
	a.last = e.Hash
	a.tail = append(a.tail, e)
	if len(a.tail) > 200 {
		a.tail = a.tail[len(a.tail)-200:]
	}
	a.mu.Unlock()
	if a.hook != nil {
		a.hook()
	}
}

func (a *Audit) Tail(n int) []AuditEntry {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]AuditEntry(nil), a.tail[max(0, len(a.tail)-n):]...)
}
