//go:build windows

package main

// The safety box: a Windows AppContainer, the same kind of wall Windows puts round Store apps. A job in it
// can use its own folder, Windows' own program files and the Capri tool packs. It cannot open the owner's
// files, and with no capabilities granted it cannot reach any network, not even this computer's own.

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

const boxAvailable = true

// every AppContainer belongs to this group; the tool packs are readable by it
const allBoxes = "*S-1-15-2-1"

var (
	userenv    = windows.NewLazySystemDLL("userenv.dll")
	procCreate = userenv.NewProc("CreateAppContainerProfile")
	procDelete = userenv.NewProc("DeleteAppContainerProfile")
	procDerive = userenv.NewProc("DeriveAppContainerSidFromAppContainerName")
)

type securityCapabilities struct {
	appContainer *windows.SID
	capabilities uintptr
	count, _     uint32
}

func boxProfile(name string) (*windows.SID, error) {
	n, _ := windows.UTF16PtrFromString(name)
	var sid *windows.SID
	r, _, _ := procCreate.Call(uintptr(unsafe.Pointer(n)), uintptr(unsafe.Pointer(n)), uintptr(unsafe.Pointer(n)), 0, 0, uintptr(unsafe.Pointer(&sid)))
	if uint32(r) == 0x800700B7 { // already there
		r, _, _ = procDerive.Call(uintptr(unsafe.Pointer(n)), uintptr(unsafe.Pointer(&sid)))
	}
	if r != 0 {
		return nil, fmt.Errorf("Windows could not make the safety box (0x%08x)", uint32(r))
	}
	return sid, nil
}

func allow(dir, who, rights string) error {
	out, err := cliOutput(10*time.Minute, "icacls", dir, "/grant", who+":(OI)(CI)"+rights, "/T", "/C", "/Q")
	if err != nil {
		return fmt.Errorf("could not open %s to the safety box: %v %s", dir, err, lastLine(out))
	}
	return nil
}

type boxProc struct {
	process, job windows.Handle
	copies       sync.WaitGroup
	mu           sync.Mutex
	timer        *time.Timer
	timedOut     bool
	ended        bool
	profile      string
}

// startBox runs s.Argv[0], which must be a full path, inside a fresh box that may change only s.Dir.
func startBox(s RunSpec, env []string) (Proc, error) {
	name := "capri.job." + strings.TrimPrefix(s.Name, "capri-")
	sid, err := boxProfile(name)
	if err != nil {
		return nil, err
	}
	p := &boxProc{profile: name}
	fail := func(err error) (Proc, error) { p.release(); return nil, err }
	// Windows points a boxed program's temp folder here, under the LOCALAPPDATA it is given
	if err := os.MkdirAll(filepath.Join(s.Dir, "Packages", name, "AC", "Temp"), 0o700); err != nil {
		return fail(err)
	}
	if err := allow(s.Dir, "*"+sid.String(), "M"); err != nil {
		return fail(err)
	}

	// pipes: only the child's ends are inheritable, and only they are handed over
	var read, write [2]*os.File
	for i := range 2 {
		if read[i], write[i], err = os.Pipe(); err != nil {
			return fail(err)
		}
		defer write[i].Close()
		if err := windows.SetHandleInformation(windows.Handle(write[i].Fd()), windows.HANDLE_FLAG_INHERIT, windows.HANDLE_FLAG_INHERIT); err != nil {
			return fail(err)
		}
	}
	nul, err := os.Open(os.DevNull)
	if err != nil {
		return fail(err)
	}
	defer nul.Close()
	if err := windows.SetHandleInformation(windows.Handle(nul.Fd()), windows.HANDLE_FLAG_INHERIT, windows.HANDLE_FLAG_INHERIT); err != nil {
		return fail(err)
	}
	handles := []windows.Handle{windows.Handle(nul.Fd()), windows.Handle(write[0].Fd()), windows.Handle(write[1].Fd())}

	attrs, err := windows.NewProcThreadAttributeList(2)
	if err != nil {
		return fail(err)
	}
	defer attrs.Delete()
	caps := &securityCapabilities{appContainer: sid}
	const securityCapabilitiesAttribute = 0x00020009
	if err := attrs.Update(securityCapabilitiesAttribute, unsafe.Pointer(caps), unsafe.Sizeof(*caps)); err != nil {
		return fail(err)
	}
	if err := attrs.Update(windows.PROC_THREAD_ATTRIBUTE_HANDLE_LIST, unsafe.Pointer(&handles[0]), uintptr(len(handles))*unsafe.Sizeof(handles[0])); err != nil {
		return fail(err)
	}
	si := &windows.StartupInfoEx{ProcThreadAttributeList: attrs.List()}
	si.Cb = uint32(unsafe.Sizeof(*si))
	si.Flags = windows.STARTF_USESTDHANDLES
	si.StdInput, si.StdOutput, si.StdErr = handles[0], handles[1], handles[2]

	if p.job, err = windows.CreateJobObject(nil, nil); err != nil {
		return fail(err)
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE | windows.JOB_OBJECT_LIMIT_JOB_MEMORY | windows.JOB_OBJECT_LIMIT_ACTIVE_PROCESS
	info.BasicLimitInformation.ActiveProcessLimit = 256
	info.JobMemoryLimit = uintptr(s.Lim.MemoryMB) << 20
	if _, err := windows.SetInformationJobObject(p.job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		return fail(err)
	}

	quoted := make([]string, len(s.Argv))
	for i, a := range s.Argv {
		quoted[i] = syscall.EscapeArg(a)
	}
	line, err := windows.UTF16PtrFromString(strings.Join(quoted, " "))
	if err != nil {
		return fail(err)
	}
	exe, _ := windows.UTF16PtrFromString(s.Argv[0])
	cwd, _ := windows.UTF16PtrFromString(s.Dir)
	// Windows will not start a boxed program without these; all but the drive letter point into the job folder
	env = append(slices.Clone(env), "LOCALAPPDATA="+s.Dir, "APPDATA="+s.Dir, "SystemDrive="+os.Getenv("SystemDrive"))
	slices.SortFunc(env, func(a, b string) int { return strings.Compare(strings.ToUpper(a), strings.ToUpper(b)) })
	block := utf16.Encode([]rune(strings.Join(env, "\x00") + "\x00\x00"))

	var pi windows.ProcessInformation
	flags := uint32(windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_SUSPENDED | windows.CREATE_NO_WINDOW | windows.CREATE_UNICODE_ENVIRONMENT)
	if err := windows.CreateProcess(exe, line, nil, nil, true, flags, &block[0], cwd, &si.StartupInfo, &pi); err != nil {
		return fail(fmt.Errorf("could not start the program in the safety box: %w", err))
	}
	defer windows.CloseHandle(pi.Thread)
	p.process = pi.Process
	if err := windows.AssignProcessToJobObject(p.job, pi.Process); err != nil { // before it has run a single instruction
		windows.TerminateProcess(pi.Process, 1)
		return fail(err)
	}
	if _, err := windows.ResumeThread(pi.Thread); err != nil {
		windows.TerminateProcess(pi.Process, 1)
		return fail(err)
	}
	var one sync.Mutex // the two may be the same writer
	for i, out := range []io.Writer{s.Stdout, s.Stderr} {
		out = &lockedWriter{&one, out}
		p.copies.Add(1)
		go func(r *os.File, w io.Writer) {
			defer p.copies.Done()
			defer r.Close()
			io.Copy(w, r)
		}(read[i], out)
	}
	p.timer = time.AfterFunc(s.Timeout, func() { p.mu.Lock(); p.timedOut = true; p.mu.Unlock(); p.Kill() })
	return p, nil
}

type lockedWriter struct {
	mu *sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(b)
}

func (p *boxProc) release() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ended = true
	if p.job != 0 {
		windows.CloseHandle(p.job) // ends anything still running
		p.job = 0
	}
	if p.process != 0 {
		windows.CloseHandle(p.process)
		p.process = 0
	}
	n, _ := windows.UTF16PtrFromString(p.profile)
	procDelete.Call(uintptr(unsafe.Pointer(n)))
}

func (p *boxProc) Wait() (int, string, error) {
	if _, err := windows.WaitForSingleObject(p.process, windows.INFINITE); err != nil {
		return -1, "", err
	}
	var code uint32
	err := windows.GetExitCodeProcess(p.process, &code)
	p.timer.Stop()
	p.Kill() // stray children would hold the pipes open
	p.copies.Wait()
	p.mu.Lock()
	timedOut := p.timedOut
	p.mu.Unlock()
	p.release()
	if timedOut {
		return int(code), "time limit reached", nil
	}
	return int(int32(code)), "", err
}

func (p *boxProc) Kill() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.ended && p.job != 0 {
		windows.TerminateJobObject(p.job, 1)
	}
}
func (p *boxProc) Pause() error {
	return errors.New("pausing is not available in the safety box; use Stop")
}
func (p *boxProc) Resume() error {
	return errors.New("pausing is not available in the safety box; use Stop")
}
