//go:build windows

package main

import (
	"errors"
	"os/exec"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

func hideWindow(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
}

var jobs sync.Map // *exec.Cmd -> windows.Handle

// startConfined runs the job inside a Windows Job Object: memory cap, process cap,
// no breakaway, and everything dies when the handle closes. It starts suspended so that
// no child can be created before the job object applies.
func startConfined(cmd *exec.Cmd, lim Limits) (func(), error) {
	h, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, err
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE | windows.JOB_OBJECT_LIMIT_JOB_MEMORY | windows.JOB_OBJECT_LIMIT_ACTIVE_PROCESS
	info.BasicLimitInformation.ActiveProcessLimit = 256
	info.JobMemoryLimit = uintptr(lim.MemoryMB) << 20
	if _, err := windows.SetInformationJobObject(h, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		windows.CloseHandle(h)
		return nil, err
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW | windows.CREATE_SUSPENDED}
	if err := cmd.Start(); err != nil {
		windows.CloseHandle(h)
		return nil, err
	}
	abort := func(err error) (func(), error) {
		cmd.Process.Kill()
		cmd.Wait()
		windows.CloseHandle(h)
		return nil, err
	}
	ph, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err != nil {
		return abort(err)
	}
	err = windows.AssignProcessToJobObject(h, ph)
	windows.CloseHandle(ph)
	if err != nil {
		return abort(err)
	}
	if err := resumeThreads(uint32(cmd.Process.Pid)); err != nil {
		return abort(err)
	}
	jobs.Store(cmd, h)
	return func() {
		if v, ok := jobs.LoadAndDelete(cmd); ok {
			windows.CloseHandle(v.(windows.Handle))
		}
	}, nil
}

func resumeThreads(pid uint32) error {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(snap)
	te := windows.ThreadEntry32{Size: uint32(unsafe.Sizeof(windows.ThreadEntry32{}))}
	n := 0
	for err = windows.Thread32First(snap, &te); err == nil; err = windows.Thread32Next(snap, &te) {
		if te.OwnerProcessID != pid {
			continue
		}
		th, e := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, te.ThreadID)
		if e != nil {
			return e
		}
		_, e = windows.ResumeThread(th)
		windows.CloseHandle(th)
		if e != nil {
			return e
		}
		n++
	}
	if n == 0 {
		return errors.New("could not resume the job")
	}
	return nil
}
func killTree(cmd *exec.Cmd) {
	if v, ok := jobs.Load(cmd); ok {
		windows.TerminateJobObject(v.(windows.Handle), 1)
	}
}
func pauseTree(*exec.Cmd, bool) error {
	return errors.New("pausing is not available for the restricted process tier on Windows; use Stop")
}
