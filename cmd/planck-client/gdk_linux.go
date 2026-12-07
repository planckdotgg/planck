//go:build linux && !android && (amd64 || arm64)

package main

import (
	"math"
	"os"
	"strings"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/gpusurface"

	"github.com/planckdotgg/planck/pkg/defaults"
)

// GTK 4 and GDK through purego: MyGo's Linux backend loaded them already.
// GTK 4 sets cursors on widgets, and grabs the keyboard for a toplevel
// through its system shortcuts inhibitor.
var gdk struct {
	once sync.Once
	err  error

	widgetSetCursor, widgetGetCursor, cursorNewFromName, cursorNewFromTexture, objectUnref, objectGetProperty uintptr
	valueInit, valueGetBoolean, valueUnset                                                                    uintptr
	memoryTextureNew, bytesNew, bytesUnref, displayGetDefault                                                 uintptr
	inhibitShortcuts, restoreShortcuts, monitorAtSurface, monitorGeometry, monitorScale, monitorRefresh       uintptr
	widgetScale                                                                                               uintptr
}

func loadGDK() error {
	gdk.once.Do(func() {
		libs := map[string]uintptr{}
		for _, n := range []string{"libgtk-4.so.1", "libgobject-2.0.so.0", "libglib-2.0.so.0"} {
			h, err := purego.Dlopen(n, purego.RTLD_NOW|purego.RTLD_GLOBAL)
			if err != nil {
				gdk.err = err
				return
			}
			libs[n] = h
		}
		for _, f := range []struct {
			lib  string
			p    *uintptr
			name string
		}{
			{"libgtk-4.so.1", &gdk.widgetSetCursor, "gtk_widget_set_cursor"},
			{"libgtk-4.so.1", &gdk.widgetGetCursor, "gtk_widget_get_cursor"},
			{"libgtk-4.so.1", &gdk.widgetScale, "gtk_widget_get_scale_factor"},
			{"libgtk-4.so.1", &gdk.cursorNewFromName, "gdk_cursor_new_from_name"},
			{"libgtk-4.so.1", &gdk.cursorNewFromTexture, "gdk_cursor_new_from_texture"},
			{"libgtk-4.so.1", &gdk.memoryTextureNew, "gdk_memory_texture_new"},
			{"libgtk-4.so.1", &gdk.displayGetDefault, "gdk_display_get_default"},
			{"libgtk-4.so.1", &gdk.inhibitShortcuts, "gdk_toplevel_inhibit_system_shortcuts"},
			{"libgtk-4.so.1", &gdk.restoreShortcuts, "gdk_toplevel_restore_system_shortcuts"},
			{"libgtk-4.so.1", &gdk.monitorAtSurface, "gdk_display_get_monitor_at_surface"},
			{"libgtk-4.so.1", &gdk.monitorGeometry, "gdk_monitor_get_geometry"},
			{"libgtk-4.so.1", &gdk.monitorScale, "gdk_monitor_get_scale_factor"},
			{"libgtk-4.so.1", &gdk.monitorRefresh, "gdk_monitor_get_refresh_rate"},
			{"libgobject-2.0.so.0", &gdk.objectUnref, "g_object_unref"},
			{"libgobject-2.0.so.0", &gdk.objectGetProperty, "g_object_get_property"},
			{"libgobject-2.0.so.0", &gdk.valueInit, "g_value_init"},
			{"libgobject-2.0.so.0", &gdk.valueGetBoolean, "g_value_get_boolean"},
			{"libgobject-2.0.so.0", &gdk.valueUnset, "g_value_unset"},
			{"libglib-2.0.so.0", &gdk.bytesNew, "g_bytes_new"},
			{"libglib-2.0.so.0", &gdk.bytesUnref, "g_bytes_unref"},
		} {
			sym, err := purego.Dlsym(libs[f.lib], f.name)
			if err != nil {
				gdk.err = err
				return
			}
			*f.p = sym
		}
	})
	return gdk.err
}

// ccall calls C; go:uintptrescapes keeps a pointer argument valid when the
// goroutine's stack moves before the call.
//
//go:uintptrescapes
func ccall(fn uintptr, args ...uintptr) uintptr {
	r, _, _ := purego.SyscallN(fn, args...)
	return r
}

func cstr(s string) []byte { return append([]byte(s), 0) }

// waylandSession reports whether GTK will open Wayland: a Wayland display
// to connect to and GDK_BACKEND not asking for another first.
func waylandSession() bool {
	if os.Getenv("WAYLAND_DISPLAY") == "" {
		return false
	}
	b := os.Getenv("GDK_BACKEND")
	return b == "" || strings.HasPrefix(b, "wayland") || b == "*"
}

// composeUnderUI: on Wayland the video's subsurface goes under the
// toplevel, which a transparent window shows it through. X11 blends no
// window over another, so there the window stays opaque and the frames
// are drawn in it (gpusurface picture mode).
var composeUnderUI = waylandSession()

// windowPixels is the window's content size in pixels: its DIPs at GTK's
// integer scale.
func windowPixels(w *mygo.Window) (int, int) {
	cw, ch := w.ContentSize()
	scale := 1
	if loadGDK() == nil && w.NativeHandle() != 0 {
		scale = max(int(int32(ccall(gdk.widgetScale, w.NativeHandle()))), 1)
	}
	return cw * scale, ch * scale
}

// windowDisplay is the monitor w is on, from GDK. Main thread.
func windowDisplay(w *mygo.Window) defaults.ClientDisplay {
	if loadGDK() != nil || w.NativeHandle() == 0 {
		return defaults.ClientDisplay{}
	}
	n, err := gpusurface.NativeOf(w.NativeHandle())
	if err != nil {
		return defaults.ClientDisplay{}
	}
	m := ccall(gdk.monitorAtSurface, ccall(gdk.displayGetDefault), n.GdkSurface)
	if m == 0 {
		return defaults.ClientDisplay{}
	}
	var geo struct{ x, y, w, h int32 }
	ccall(gdk.monitorGeometry, m, uintptr(unsafe.Pointer(&geo)))
	scale := max(int(int32(ccall(gdk.monitorScale, m))), 1)
	hz := int(math.Round(float64(int32(ccall(gdk.monitorRefresh, m))) / 1000))
	return defaults.ClientDisplay{WidthPx: int(geo.w) * scale, HeightPx: int(geo.h) * scale, Scale: float64(scale), MaxHz: hz, MinHz: hz}
}

func unsafePointer(b []byte) unsafe.Pointer { return unsafe.Pointer(&b[0]) }

// objectBool reads the boolean property name of a GObject, through a
// GValue: g_object_get is variadic, which purego does not call.
func objectBool(obj uintptr, name string) bool {
	n := cstr(name)
	// GValue: a GType and two 8-byte words of data, zeroed as G_VALUE_INIT.
	v := new([3]uint64)
	ccall(gdk.valueInit, uintptr(unsafe.Pointer(v)), gTypeBoolean)
	defer ccall(gdk.valueUnset, uintptr(unsafe.Pointer(v)))
	ccall(gdk.objectGetProperty, obj, uintptr(unsafe.Pointer(&n[0])), uintptr(unsafe.Pointer(v)))
	return int32(ccall(gdk.valueGetBoolean, uintptr(unsafe.Pointer(v)))) != 0
}

// gTypeBoolean is G_TYPE_BOOLEAN, the fundamental type 5 shifted by
// G_TYPE_FUNDAMENTAL_SHIFT.
const gTypeBoolean = 5 << 2
