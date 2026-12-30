package main

// Framing and message types. The written contract is capri-protocol/PROTOCOL.md;
// capri-protocol/vectors holds test cases that this package and the Pi both run.

import (
	"bufio"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"
)

const (
	ProtoVersion = 1
	DefaultPort  = 47800
	maxHeader    = 4 << 20
	maxBlob      = 256 << 20
)

type Msg struct {
	V    int             `json:"v"`
	Type string          `json:"type"`
	ID   string          `json:"id"`
	Re   string          `json:"re,omitempty"`
	Body json.RawMessage `json:"body"`
	Blob int64           `json:"blob,omitempty"`
	Data []byte          `json:"-"`
}

func newID() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func encodeFrame(m Msg) ([]byte, error) {
	m.V, m.Blob = ProtoVersion, int64(len(m.Data))
	if len(m.Body) == 0 {
		m.Body = json.RawMessage("{}")
	}
	h, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	if len(h) > maxHeader || len(m.Data) > maxBlob {
		return nil, errors.New("message too large")
	}
	out := make([]byte, 4, 4+len(h)+len(m.Data))
	binary.BigEndian.PutUint32(out, uint32(len(h)))
	return append(append(out, h...), m.Data...), nil
}

func readFrame(r io.Reader, blobLimit int64) (Msg, error) {
	var n [4]byte
	var m Msg
	if _, err := io.ReadFull(r, n[:]); err != nil {
		return m, err
	}
	size := binary.BigEndian.Uint32(n[:])
	if size == 0 || size > maxHeader {
		return m, fmt.Errorf("bad header size %d", size)
	}
	h := make([]byte, size)
	if _, err := io.ReadFull(r, h); err != nil {
		return m, err
	}
	if err := json.Unmarshal(h, &m); err != nil {
		return m, fmt.Errorf("bad header: %w", err)
	}
	if m.V != ProtoVersion {
		return m, fmt.Errorf("protocol version %d is not supported (this host speaks %d)", m.V, ProtoVersion)
	}
	if m.Blob < 0 || m.Blob > blobLimit {
		return m, fmt.Errorf("attachment of %d bytes is over the limit", m.Blob)
	}
	if m.Blob > 0 {
		m.Data = make([]byte, m.Blob)
		if _, err := io.ReadFull(r, m.Data); err != nil {
			return m, err
		}
	}
	return m, nil
}

type deadlineWriter interface {
	io.Writer
	SetWriteDeadline(time.Time) error
}

type Conn struct {
	r    *bufio.Reader
	w    deadlineWriter
	sent func() // called while a message is going out, so a slow upload does not look like silence
	mu   sync.Mutex
}

func (c *Conn) Send(typ, re string, body any, blob []byte) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	f, err := encodeFrame(Msg{Type: typ, ID: newID(), Re: re, Body: b, Data: blob})
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for len(f) > 0 {
		n := min(len(f), 64<<10)
		c.w.SetWriteDeadline(time.Now().Add(30 * time.Second)) // even a poor connection manages this much
		if _, err := c.w.Write(f[:n]); err != nil {
			return err
		}
		f = f[n:]
		if c.sent != nil {
			c.sent()
		}
	}
	return nil
}

// ---- pairing math: numeric comparison with a commitment (see PROTOCOL.md) ----

func pairCommit(fpPi, fpHost string, nPi []byte) string {
	h := sha256.New()
	h.Write([]byte("capri-pair-commit-v1|" + fpPi + "|" + fpHost + "|"))
	h.Write(nPi)
	return hex.EncodeToString(h.Sum(nil))
}

func pairCode(fpPi, fpHost string, nPi, nHost []byte) string {
	h := sha256.New()
	h.Write([]byte("capri-pair-code-v1|" + fpPi + "|" + fpHost + "|"))
	h.Write(nPi)
	h.Write(nHost)
	return fmt.Sprintf("%06d", binary.BigEndian.Uint64(h.Sum(nil)[:8])%1000000)
}

// ---- message bodies ----

type Hello struct {
	Name     string `json:"name"`
	Software string `json:"software"`
	Computer string `json:"computer,omitempty"` // the computer Capri runs on, so the owner can tell who is asking
}
type HelloOK struct {
	Name     string `json:"name"`
	Software string `json:"software"`
	Paired   bool   `json:"paired"`
}
type Runtime struct {
	Name  string `json:"name"`
	Tier  string `json:"tier"` // "container", "sandbox" or "process"
	Ready bool   `json:"ready"`
	Note  string `json:"note,omitempty"`
}
type GPU struct {
	Name        string `json:"name"`
	MemoryMB    int    `json:"memory_mb"`
	NoContainer bool   `json:"no_container,omitempty"`
	Train       bool   `json:"train,omitempty"` // an NVIDIA card the training kit can use in the safety box
	driver      string
	compute     float64
}
type HostInfo struct {
	OS         string    `json:"os"`
	Arch       string    `json:"arch"`
	CPUs       int       `json:"cpus"`
	MemoryMB   int       `json:"memory_mb"`
	GPUs       []GPU     `json:"gpus"`
	Runtimes   []Runtime `json:"runtimes"`
	Model      bool      `json:"model"`
	Transfer   int       `json:"transfer"`              // 1: big files can be sent in pieces
	ToolsMB    int       `json:"tools_mb"`              // downloaded tool packs
	PythonPack string    `json:"python_pack,omitempty"` // the training kit that is here: "cpu", or "nvidia" once its card has passed the test
	CardNote   string    `json:"card_note,omitempty"`   // why an NVIDIA card is not used for training
}

// Limits is both what Capri asks for and what the owner grants.
type Limits struct {
	CPUs      float64  `json:"cpus"`
	MemoryMB  int      `json:"memory_mb"`
	DiskMB    int      `json:"disk_mb"`
	Minutes   int      `json:"minutes"`
	GPU       bool     `json:"gpu"`
	Network   []string `json:"network"` // allowed host names; empty means off
	Model     bool     `json:"model"`   // may use the host's local model server
	Workspace bool     `json:"workspace"`
	Images    []string `json:"images"`
	Tier      string   `json:"tier"` // weakest isolation accepted
}
type GrantRequest struct {
	Purpose string   `json:"purpose"`
	Tasks   []string `json:"tasks"`
	Limits  Limits   `json:"limits"`
}
type GrantResult struct {
	Status    string   `json:"status"`             // approved | denied | later
	RetryAt   int64    `json:"retry_at,omitempty"` // with later: when the owner's rules next allow it
	Reason    string   `json:"reason,omitempty"`
	GrantID   string   `json:"grant_id,omitempty"`
	ExpiresAt int64    `json:"expires_at,omitempty"`
	Limits    *Limits  `json:"limits,omitempty"`
	Models    []string `json:"models,omitempty"`
	Reconnect bool     `json:"reconnect,omitempty"`
}
type JobSubmit struct {
	JobID     string            `json:"job_id"`
	GrantID   string            `json:"grant_id"`
	Title     string            `json:"title"`
	Kind      string            `json:"kind"`
	Image     string            `json:"image"`
	Argv      []string          `json:"argv"`
	Env       map[string]string `json:"env,omitempty"`
	TimeoutS  int               `json:"timeout_s"`
	GPU       bool              `json:"gpu,omitempty"`
	Workspace bool              `json:"workspace,omitempty"`
	ResumeSeq int               `json:"resume_seq,omitempty"`
	Files     []JobFile         `json:"files,omitempty"`  // inputs sent ahead with file.offer
	Stream    bool              `json:"stream,omitempty"` // send results back as job.file pieces
}
type JobResult struct {
	JobID     string  `json:"job_id"`
	Status    string  `json:"status"` // ok | failed | stopped
	Reason    string  `json:"reason,omitempty"`
	ExitCode  int     `json:"exit_code"`
	WallS     float64 `json:"wall_s"`
	SetupS    float64 `json:"setup_s"`
	Isolation string  `json:"isolation"`
	SHA256    string  `json:"sha256,omitempty"`
}
