package win

import (
	"fmt"
	"runtime"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// fakeDesktops is a window station whose input desktop the test moves.
// close fails, as CloseDesktop does, on a handle a thread is on.
type fakeDesktops struct {
	t      *testing.T
	input  string
	next   uintptr
	open   map[uintptr]string
	thread map[uint32]uintptr
	tid    uint32
}

func (f *fakeDesktops) openInput() (uintptr, error) {
	f.next++
	f.open[f.next] = f.input
	return f.next, nil
}
func (f *fakeDesktops) current(tid uint32) uintptr { return f.thread[tid] }
func (f *fakeDesktops) name(h uintptr) string {
	if h >= 1000 {
		return "Default"
	}
	return f.open[h]
}
func (f *fakeDesktops) set(h uintptr) error { f.thread[f.tid] = h; return nil }
func (f *fakeDesktops) close(h uintptr) {
	for tid, on := range f.thread {
		if on == h {
			f.t.Fatalf("closed desktop %d while thread %d is on it", h, tid)
		}
	}
	if _, ok := f.open[h]; !ok {
		f.t.Fatalf("closed desktop %d twice", h)
	}
	delete(f.open, h)
}

// TestSyncDesktopNeverLeaks: repeated syncs, with the input desktop moving
// between Default and Winlogon (UAC prompts) on two threads, keep at most
// one opened handle per thread and never close the one a thread is on.
func TestSyncDesktopNeverLeaks(t *testing.T) {
	f := &fakeDesktops{t: t, open: map[uintptr]string{}, thread: map[uint32]uintptr{1: 1000, 2: 1000}}
	t.Cleanup(func() { threadDesktops.Delete(uint32(1)); threadDesktops.Delete(uint32(2)) })
	for i := range 40 {
		f.input = "Default"
		if i%3 == 1 {
			f.input = "Winlogon"
		}
		f.tid = uint32(1 + i%2)
		if err := syncDesktop(f, f.tid); err != nil {
			t.Fatal(err)
		}
		if got := f.name(f.thread[f.tid]); got != f.input {
			t.Fatalf("sync %d: thread %d on %q, input is %q", i, f.tid, got, f.input)
		}
		if len(f.open) > 2 {
			t.Fatalf("sync %d: %d desktop handles open: %v", i, len(f.open), f.open)
		}
	}
}

// TestSyncThreadDesktopHandles: syncing a thread already on the input
// desktop many times does not grow the process's handle count by a handle
// per sync. The bound leaves room for the few handles the Go runtime and
// the OS open in the background (CI saw +5 over 200 syncs); a leak adds
// 200.
func TestSyncThreadDesktopHandles(t *testing.T) {
	const syncs, slack = 200, 50
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for range 10 {
		if err := SyncThreadDesktop(); err != nil {
			t.Skipf("no input desktop here: %v", err)
		}
	}
	before := handleCount(t)
	for range syncs {
		if err := SyncThreadDesktop(); err != nil {
			t.Fatal(err)
		}
	}
	after := handleCount(t)
	t.Logf("handles %d -> %d over %d syncs", before, after, syncs)
	if after > before+slack {
		t.Fatalf("handles %d -> %d over %d syncs", before, after, syncs)
	}
}

func handleCount(t *testing.T) uint32 {
	var n uint32
	r, _, err := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetProcessHandleCount").Call(uintptr(windows.CurrentProcess()), uintptr(unsafe.Pointer(&n)))
	if r == 0 {
		t.Fatal(fmt.Errorf("GetProcessHandleCount: %w", err))
	}
	return n
}
