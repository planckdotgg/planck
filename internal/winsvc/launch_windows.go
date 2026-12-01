//go:build windows

package winsvc

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// StopEventEnv names the event a worker waits on: the service sets it to
// ask the worker to stop. A worker has no console, so no Ctrl+C reaches it.
const StopEventEnv = "PLANCK_HOST_STOP_EVENT"

const (
	noConsoleSession = 0xFFFFFFFF
	tokenSessionID   = 12 // TokenSessionId
	logMaxBytes      = 16 << 20
)

// ConsoleLauncher starts Exe with Args as LocalSystem in the console
// session, on its interactive desktop (winsta0\default), with no window,
// in a job object that kills the worker when the service goes. Its output
// goes to LogPath.
type ConsoleLauncher struct {
	Exe     string
	Args    []string
	LogPath string

	once   sync.Once
	job    windows.Handle
	jobErr error
}

func (l *ConsoleLauncher) ConsoleSession() (uint32, bool) {
	sid := windows.WTSGetActiveConsoleSessionId()
	return sid, sid != noConsoleSession
}

// Close kills any worker still in the job.
func (l *ConsoleLauncher) Close() {
	if l.job != 0 {
		windows.CloseHandle(l.job)
		l.job = 0
	}
}

func (l *ConsoleLauncher) jobObject() (windows.Handle, error) {
	l.once.Do(func() {
		job, err := windows.CreateJobObject(nil, nil)
		if err != nil {
			l.jobErr = fmt.Errorf("CreateJobObject: %w", err)
			return
		}
		info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
		info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
		if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
			uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
			windows.CloseHandle(job)
			l.jobErr = fmt.Errorf("SetInformationJobObject: %w", err)
			return
		}
		l.job = job
	})
	return l.job, l.jobErr
}

// sessionToken is a primary copy of this process's token moved to
// session. Changing a token's session needs SeTcbPrivilege, which
// LocalSystem holds.
func sessionToken(session uint32) (windows.Token, error) {
	var self windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_DUPLICATE|windows.TOKEN_QUERY, &self); err != nil {
		return 0, fmt.Errorf("OpenProcessToken: %w", err)
	}
	defer self.Close()
	var tok windows.Token
	if err := windows.DuplicateTokenEx(self, windows.MAXIMUM_ALLOWED, nil, windows.SecurityImpersonation, windows.TokenPrimary, &tok); err != nil {
		return 0, fmt.Errorf("DuplicateTokenEx: %w", err)
	}
	if err := windows.SetTokenInformation(tok, tokenSessionID, (*byte)(unsafe.Pointer(&session)), 4); err != nil {
		tok.Close()
		return 0, fmt.Errorf("SetTokenInformation(TokenSessionId %d): %w", session, err)
	}
	return tok, nil
}

func (l *ConsoleLauncher) Start(session uint32) (Worker, error) {
	job, err := l.jobObject()
	if err != nil {
		return nil, err
	}
	tok, err := sessionToken(session)
	if err != nil {
		return nil, err
	}
	defer tok.Close()

	stop, stopName, err := newStopEvent()
	if err != nil {
		return nil, err
	}
	env, err := tok.Environ(false)
	if err != nil {
		windows.CloseHandle(stop)
		return nil, fmt.Errorf("worker environment: %w", err)
	}
	env = append(env, StopEventEnv+"="+stopName)

	logf, err := openLog(l.LogPath)
	if err != nil {
		windows.CloseHandle(stop)
		return nil, err
	}
	defer windows.CloseHandle(logf)

	exe, err := windows.UTF16PtrFromString(l.Exe)
	if err != nil {
		windows.CloseHandle(stop)
		return nil, err
	}
	cmd, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(append([]string{l.Exe}, l.Args...)))
	if err != nil {
		windows.CloseHandle(stop)
		return nil, err
	}
	dir, _ := windows.UTF16PtrFromString(filepath.Dir(l.Exe))
	desktop, _ := windows.UTF16PtrFromString(`winsta0\default`)
	si := &windows.StartupInfo{Desktop: desktop, Flags: windows.STARTF_USESTDHANDLES, StdOutput: logf, StdErr: logf}
	si.Cb = uint32(unsafe.Sizeof(*si))
	pi := &windows.ProcessInformation{}
	block := envBlock(env)
	flags := uint32(windows.CREATE_NO_WINDOW | windows.CREATE_UNICODE_ENVIRONMENT | windows.CREATE_SUSPENDED)
	if err := windows.CreateProcessAsUser(tok, exe, cmd, nil, nil, true, flags, &block[0], dir, si, pi); err != nil {
		windows.CloseHandle(stop)
		return nil, fmt.Errorf("CreateProcessAsUser in session %d: %w", session, err)
	}
	defer windows.CloseHandle(pi.Thread)
	if err := windows.AssignProcessToJobObject(job, pi.Process); err != nil {
		windows.TerminateProcess(pi.Process, 1)
		windows.CloseHandle(pi.Process)
		windows.CloseHandle(stop)
		return nil, fmt.Errorf("AssignProcessToJobObject: %w", err)
	}
	if _, err := windows.ResumeThread(pi.Thread); err != nil {
		windows.TerminateProcess(pi.Process, 1)
		windows.CloseHandle(pi.Process)
		windows.CloseHandle(stop)
		return nil, fmt.Errorf("ResumeThread: %w", err)
	}
	w := &processWorker{proc: pi.Process, stop: stop, done: make(chan struct{})}
	go w.wait()
	return w, nil
}

// newStopEvent makes a manual-reset event only LocalSystem may open, under
// a fresh name.
func newStopEvent() (windows.Handle, string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return 0, "", err
	}
	name := `Global\PlanckHostStop-` + hex.EncodeToString(b[:])
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;SY)")
	if err != nil {
		return 0, "", err
	}
	sa := &windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(*sa))
	n, _ := windows.UTF16PtrFromString(name)
	h, err := windows.CreateEvent(sa, 1, 0, n)
	if err != nil {
		return 0, "", fmt.Errorf("CreateEvent: %w", err)
	}
	return h, name, nil
}

// openLog opens path for appending, inheritable, starting it over once
// it passes logMaxBytes (the old one is kept as path.1).
func openLog(path string) (windows.Handle, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return 0, err
	}
	if fi, err := os.Stat(path); err == nil && fi.Size() > logMaxBytes {
		_ = os.Rename(path, path+".1")
	}
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	sa := &windows.SecurityAttributes{InheritHandle: 1}
	sa.Length = uint32(unsafe.Sizeof(*sa))
	h, err := windows.CreateFile(p, windows.FILE_APPEND_DATA, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, sa,
		windows.OPEN_ALWAYS, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return 0, fmt.Errorf("open %s: %w", path, err)
	}
	return h, nil
}

// envBlock is env as CreateProcess takes it: NUL-separated, NUL-ended
// UTF-16.
func envBlock(env []string) []uint16 {
	var b []uint16
	for _, kv := range env {
		if strings.IndexByte(kv, 0) >= 0 {
			continue
		}
		u, _ := windows.UTF16FromString(kv)
		b = append(b, u...)
	}
	return append(b, 0)
}

type processWorker struct {
	proc, stop windows.Handle
	done       chan struct{}
	code       uint32
}

func (w *processWorker) wait() {
	windows.WaitForSingleObject(w.proc, windows.INFINITE)
	windows.GetExitCodeProcess(w.proc, &w.code)
	close(w.done)
}

func (w *processWorker) Done() <-chan struct{} { return w.done }
func (w *processWorker) ExitCode() uint32     { return w.code }

func (w *processWorker) Stop(grace time.Duration) {
	windows.SetEvent(w.stop)
	select {
	case <-w.done:
	case <-time.After(grace):
		windows.TerminateProcess(w.proc, 1)
		<-w.done
	}
	windows.CloseHandle(w.stop)
	windows.CloseHandle(w.proc)
}

// WaitStop calls stop once the event StopEventEnv names is set. It does
// nothing in a process the service did not start.
func WaitStop(stop func()) {
	name := os.Getenv(StopEventEnv)
	if name == "" {
		return
	}
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return
	}
	h, err := windows.OpenEvent(windows.SYNCHRONIZE, false, n)
	if err != nil {
		return
	}
	go func() {
		defer windows.CloseHandle(h)
		if ev, _ := windows.WaitForSingleObject(h, windows.INFINITE); ev == windows.WAIT_OBJECT_0 {
			stop()
		}
	}()
}
