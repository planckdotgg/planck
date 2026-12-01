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
)

// ConsoleLauncher starts Exe with Args as LocalSystem in the console
// session, on its interactive desktop (winsta0\default), with no window,
// each worker in its own job object that kills it when the job handle
// closes. The worker inherits no handles: a session 0 handle means nothing
// in another session, so the worker opens its own log (planck-host run
// -log-file).
type ConsoleLauncher struct {
	Exe  string
	Args []string
}

func (l *ConsoleLauncher) ConsoleSession() (uint32, bool) {
	sid := windows.WTSGetActiveConsoleSessionId()
	return sid, sid != noConsoleSession
}

// newJob is a job that kills its processes when its last handle closes.
// Children may break away, as Sunshine's do, so a game the worker starts
// does not die with it.
func newJob() (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, fmt.Errorf("CreateJobObject: %w", err)
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE | windows.JOB_OBJECT_LIMIT_BREAKAWAY_OK
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		windows.CloseHandle(job)
		return 0, fmt.Errorf("SetInformationJobObject: %w", err)
	}
	return job, nil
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

func (l *ConsoleLauncher) Start(session uint32) (_ Worker, err error) {
	tok, err := sessionToken(session)
	if err != nil {
		return nil, err
	}
	defer tok.Close()
	w := &processWorker{done: make(chan struct{})}
	defer func() {
		if err != nil {
			w.release()
		}
	}()
	if w.job, err = newJob(); err != nil {
		return nil, err
	}
	var stopName string
	if w.stop, stopName, err = newStopEvent(); err != nil {
		return nil, err
	}
	env, err := tok.Environ(false)
	if err != nil {
		return nil, fmt.Errorf("worker environment: %w", err)
	}
	env = append(env, StopEventEnv+"="+stopName)

	exe, err := windows.UTF16PtrFromString(l.Exe)
	if err != nil {
		return nil, err
	}
	cmd, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(append([]string{l.Exe}, l.Args...)))
	if err != nil {
		return nil, err
	}
	dir, _ := windows.UTF16PtrFromString(filepath.Dir(l.Exe))
	desktop, _ := windows.UTF16PtrFromString(`winsta0\default`)
	si := &windows.StartupInfo{Desktop: desktop}
	si.Cb = uint32(unsafe.Sizeof(*si))
	pi := &windows.ProcessInformation{}
	block := envBlock(env)
	flags := uint32(windows.CREATE_NO_WINDOW | windows.CREATE_UNICODE_ENVIRONMENT | windows.CREATE_SUSPENDED)
	if err := windows.CreateProcessAsUser(tok, exe, cmd, nil, nil, false, flags, &block[0], dir, si, pi); err != nil {
		return nil, fmt.Errorf("CreateProcessAsUser in session %d: %w", session, err)
	}
	defer windows.CloseHandle(pi.Thread)
	w.proc = pi.Process
	if err := windows.AssignProcessToJobObject(w.job, pi.Process); err != nil {
		windows.TerminateProcess(pi.Process, 1)
		return nil, fmt.Errorf("AssignProcessToJobObject: %w", err)
	}
	if _, err := windows.ResumeThread(pi.Thread); err != nil {
		windows.TerminateProcess(pi.Process, 1)
		return nil, fmt.Errorf("ResumeThread: %w", err)
	}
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
	proc, stop, job windows.Handle
	done            chan struct{}
	code            uint32
	closeOnce       sync.Once
}

func (w *processWorker) wait() {
	windows.WaitForSingleObject(w.proc, windows.INFINITE)
	windows.GetExitCodeProcess(w.proc, &w.code)
	close(w.done)
}

func (w *processWorker) Done() <-chan struct{} { return w.done }
func (w *processWorker) ExitCode() uint32      { return w.code }

func (w *processWorker) Stop(grace time.Duration) {
	windows.SetEvent(w.stop)
	select {
	case <-w.done:
	case <-time.After(grace):
		windows.TerminateProcess(w.proc, 1)
		<-w.done
	}
}

func (w *processWorker) Close() {
	select {
	case <-w.done:
	default:
		windows.TerminateProcess(w.proc, 1)
		<-w.done
	}
	w.release()
}

// release closes the job, which kills anything left in it, then the
// process and stop event handles.
func (w *processWorker) release() {
	w.closeOnce.Do(func() {
		for _, h := range []windows.Handle{w.job, w.proc, w.stop} {
			if h != 0 {
				windows.CloseHandle(h)
			}
		}
	})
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
