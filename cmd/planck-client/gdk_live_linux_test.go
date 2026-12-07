//go:build linux && !android && (amd64 || arm64)

package main

import (
	"os"
	"runtime"
	"testing"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/planckdotgg/planck/pkg/wire"
)

// TestGDKCallsLive runs the client's GTK 4 calls on a real window: a host
// shape's cursor set and read back on a widget, the blank cursor, the
// toplevel's monitor, and the system shortcuts inhibitor, taken and given
// back. Run it with a display, as under xvfb-run, and
// PLANCK_LIVE_GTK_TEST=1.
func TestGDKCallsLive(t *testing.T) {
	if os.Getenv("PLANCK_LIVE_GTK_TEST") != "1" {
		t.Skip("set PLANCK_LIVE_GTK_TEST=1, with a display")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	g, err := purego.Dlopen("libgtk-4.so.1", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		t.Fatal(err)
	}
	gl, err := purego.Dlopen("libglib-2.0.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		t.Fatal(err)
	}
	var (
		initCheck   func() bool
		windowNew   func() uintptr
		setDefault  func(win uintptr, w, h int32)
		present     func(win uintptr)
		destroy     func(win uintptr)
		nativeSurf  func(win uintptr) uintptr
		iterationDo func(ctx uintptr, block bool) bool
	)
	purego.RegisterLibFunc(&initCheck, g, "gtk_init_check")
	purego.RegisterLibFunc(&windowNew, g, "gtk_window_new")
	purego.RegisterLibFunc(&setDefault, g, "gtk_window_set_default_size")
	purego.RegisterLibFunc(&present, g, "gtk_window_present")
	purego.RegisterLibFunc(&destroy, g, "gtk_window_destroy")
	purego.RegisterLibFunc(&nativeSurf, g, "gtk_native_get_surface")
	purego.RegisterLibFunc(&iterationDo, gl, "g_main_context_iteration")
	if !initCheck() {
		t.Fatal("GTK found no display")
	}
	iterate := func(d time.Duration) {
		for end := time.Now().Add(d); time.Now().Before(end); {
			if !iterationDo(0, false) {
				time.Sleep(time.Millisecond)
			}
		}
	}
	win := windowNew()
	setDefault(win, 320, 200)
	present(win)
	iterate(300 * time.Millisecond)
	defer func() { destroy(win); iterate(50 * time.Millisecond) }()

	if err := loadGDK(); err != nil {
		t.Fatal(err)
	}
	px := make([]byte, 16*16*4)
	for i := 3; i < len(px); i += 4 {
		px[i] = 0xff
	}
	cur := newGdkCursor(&wire.CursorShape{ID: 1, Width: 16, Height: 16, HotX: 2, HotY: 3, DPI: 96, RGBA: px})
	if cur == 0 {
		t.Fatal("no cursor from a host shape")
	}
	defer ccall(gdk.objectUnref, cur)
	ccall(gdk.widgetSetCursor, win, cur)
	if got := ccall(gdk.widgetGetCursor, win); got != cur {
		t.Fatalf("widget cursor %#x, want %#x", got, cur)
	}
	if blankCursor() == 0 {
		t.Fatal("no blank cursor")
	}
	ccall(gdk.widgetSetCursor, win, blankCursor())
	ccall(gdk.widgetSetCursor, win, 0)
	if got := ccall(gdk.widgetGetCursor, win); got != 0 {
		t.Fatalf("widget cursor %#x after unset", got)
	}

	surf := nativeSurf(win)
	if surf == 0 {
		t.Fatal("no surface")
	}
	m := ccall(gdk.monitorAtSurface, ccall(gdk.displayGetDefault), surf)
	if m == 0 {
		t.Fatal("no monitor at the window's surface")
	}
	var geo struct{ x, y, w, h int32 }
	ccall(gdk.monitorGeometry, m, uintptr(unsafe.Pointer(&geo)))
	if geo.w <= 0 || geo.h <= 0 {
		t.Fatalf("monitor geometry %+v", geo)
	}
	t.Logf("monitor %dx%d at scale %d, %d mHz", geo.w, geo.h, int32(ccall(gdk.monitorScale, m)), int32(ccall(gdk.monitorRefresh, m)))

	if objectBool(surf, "shortcuts-inhibited") {
		t.Fatal("shortcuts inhibited before asking")
	}
	ccall(gdk.inhibitShortcuts, surf, 0)
	iterate(50 * time.Millisecond)
	on := objectBool(surf, "shortcuts-inhibited")
	t.Logf("shortcuts inhibited: %v (X11 inhibits only a focused toplevel)", on)
	ccall(gdk.restoreShortcuts, surf)
	iterate(50 * time.Millisecond)
	if objectBool(surf, "shortcuts-inhibited") {
		t.Fatal("shortcuts still inhibited after restore")
	}
}
