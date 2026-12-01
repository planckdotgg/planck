//go:build windows

package win

import (
	"errors"
	"fmt"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	procOpenInputDesktop             = user32.NewProc("OpenInputDesktop")
	procSetThreadDesktop             = user32.NewProc("SetThreadDesktop")
	procCloseDesktop                 = user32.NewProc("CloseDesktop")
	procGetThreadDesktop             = user32.NewProc("GetThreadDesktop")
	procGetUserObjectInformationW    = user32.NewProc("GetUserObjectInformationW")
	procSetThreadDpiAwarenessContext = user32.NewProc("SetThreadDpiAwarenessContext")
)

const (
	dfAllowOtherAccountHook = 0x1
	genericAll              = 0x10000000
	uoiName                 = 2
	// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2, (HANDLE)-4.
	dpiAwarenessContextPerMonitorV2 = ^uintptr(3)
)

// SyncThreadDesktop moves the calling OS thread onto the desktop that
// receives input now: Default normally, Winlogon while UAC's secure
// desktop or the lock screen is up. Only a LocalSystem process may open
// Winlogon; any other caller gets an error and stays where it is. The
// caller holds runtime.LockOSThread so the switch sticks to its thread.
// SetThreadDesktop fails on a thread that owns windows or hooks.
func SyncThreadDesktop() error {
	if err := procOpenInputDesktop.Find(); err != nil {
		return err
	}
	return syncDesktop(sysDesktops{}, windows.GetCurrentThreadId())
}

// threadDesktops holds, per OS thread, the desktop handle this package
// opened and set on it. A desktop a thread is on cannot be closed
// (CloseDesktop fails with ERROR_BUSY), so it is closed once the thread
// has moved off it.
var threadDesktops sync.Map // uint32 thread ID -> uintptr HDESK

type desktopOps interface {
	openInput() (uintptr, error)
	current(tid uint32) uintptr
	name(h uintptr) string
	set(h uintptr) error
	close(h uintptr)
}

func syncDesktop(ops desktopOps, tid uint32) error {
	h, err := ops.openInput()
	if err != nil {
		return err
	}
	if cur := ops.current(tid); cur != 0 {
		if n := ops.name(h); n != "" && n == ops.name(cur) {
			ops.close(h)
			return nil
		}
	}
	if err := ops.set(h); err != nil {
		ops.close(h)
		return err
	}
	if old, ok := threadDesktops.Swap(tid, h); ok {
		ops.close(old.(uintptr))
	}
	return nil
}

type sysDesktops struct{}

func (sysDesktops) openInput() (uintptr, error) {
	h, _, err := procOpenInputDesktop.Call(dfAllowOtherAccountHook, 0, genericAll)
	if h == 0 {
		return 0, fmt.Errorf("win: OpenInputDesktop: %w", err)
	}
	return h, nil
}

func (sysDesktops) current(tid uint32) uintptr {
	h, _, _ := procGetThreadDesktop.Call(uintptr(tid))
	return h
}

func (sysDesktops) name(h uintptr) string {
	var buf [256]uint16
	var need uint32
	r, _, _ := procGetUserObjectInformationW.Call(h, uoiName, uintptr(unsafe.Pointer(&buf[0])), unsafe.Sizeof(buf), uintptr(unsafe.Pointer(&need)))
	if r == 0 {
		return ""
	}
	return windows.UTF16ToString(buf[:])
}

func (sysDesktops) set(h uintptr) error {
	if ok, _, err := procSetThreadDesktop.Call(h); ok == 0 {
		return fmt.Errorf("win: SetThreadDesktop: %w", err)
	}
	return nil
}

func (sysDesktops) close(h uintptr) { procCloseDesktop.Call(h) }

// PerMonitorDPI makes the calling OS thread Per-Monitor-V2 DPI aware until
// restore runs. IDXGIOutput5::DuplicateOutput1 answers
// DXGI_ERROR_UNSUPPORTED to a thread that is not. The caller holds
// runtime.LockOSThread across both.
func PerMonitorDPI() (restore func(), err error) {
	if procSetThreadDpiAwarenessContext.Find() != nil {
		return func() {}, errors.New("win: SetThreadDpiAwarenessContext needs Windows 10 1607")
	}
	old, _, callErr := procSetThreadDpiAwarenessContext.Call(dpiAwarenessContextPerMonitorV2)
	if old == 0 {
		return func() {}, fmt.Errorf("win: SetThreadDpiAwarenessContext: %w", callErr)
	}
	return func() { procSetThreadDpiAwarenessContext.Call(old) }, nil
}
