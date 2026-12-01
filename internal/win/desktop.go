//go:build windows

package win

import (
	"errors"
	"fmt"
)

var (
	procOpenInputDesktop             = user32.NewProc("OpenInputDesktop")
	procSetThreadDesktop             = user32.NewProc("SetThreadDesktop")
	procCloseDesktop                 = user32.NewProc("CloseDesktop")
	procSetThreadDpiAwarenessContext = user32.NewProc("SetThreadDpiAwarenessContext")
)

const (
	dfAllowOtherAccountHook = 0x1
	genericAll              = 0x10000000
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
	h, _, err := procOpenInputDesktop.Call(dfAllowOtherAccountHook, 0, genericAll)
	if h == 0 {
		return fmt.Errorf("win: OpenInputDesktop: %w", err)
	}
	defer procCloseDesktop.Call(h)
	if ok, _, err := procSetThreadDesktop.Call(h); ok == 0 {
		return fmt.Errorf("win: SetThreadDesktop: %w", err)
	}
	return nil
}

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
