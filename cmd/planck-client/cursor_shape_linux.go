//go:build linux && !android && (amd64 || arm64)

package main

import (
	"github.com/egoist/mygo"

	"github.com/planckdotgg/planck/pkg/wire"
)

// gdkHostCursor sets GdkCursors made of the host's shapes on the widget
// MyGo draws in, sized as the host's DPI sizes them at GTK's scale. GTK 4
// shows the cursor of the innermost widget under the pointer that has
// one, so the one set there wins over MyGo's, on the widget around it;
// set still puts the host's back if it finds another one.
type gdkHostCursor struct {
	win   func() *mygo.Window
	cache cursorCache[uint64, uintptr]
	ours  uintptr
}

func newHostCursor(win func() *mygo.Window) hostCursorSys {
	return &gdkHostCursor{win: win, cache: cursorCache[uint64, uintptr]{free: func(c uintptr) { ccall(gdk.objectUnref, c) }}}
}

// area is the widget MyGo draws the current window's content in, 0
// without.
func (c *gdkHostCursor) area() uintptr {
	if loadGDK() != nil {
		return 0
	}
	w := c.win()
	if w == nil || w.IsDestroyed() || w.NativeHandle() == 0 {
		return 0
	}
	s, err := seatFor(w.NativeHandle())
	if err != nil {
		return 0
	}
	return s.native.Area
}

func (c *gdkHostCursor) set(shape *wire.CursorShape) bool {
	win := c.area()
	if win == 0 {
		return false
	}
	want := blankCursor()
	if shape != nil {
		cur, ok := c.cache.get(shape.ID, func() (uintptr, bool) {
			cur := newGdkCursor(shape)
			return cur, cur != 0
		})
		if !ok {
			return false
		}
		want = cur
	}
	if ccall(gdk.widgetGetCursor, win) == want {
		return false
	}
	ccall(gdk.widgetSetCursor, win, want)
	c.ours = want
	return true
}

func (c *gdkHostCursor) unset() {
	if win := c.area(); win != 0 && c.ours != 0 && ccall(gdk.widgetGetCursor, win) == c.ours {
		ccall(gdk.widgetSetCursor, win, 0)
	}
	c.ours = 0
}

func (c *gdkHostCursor) close() {
	c.unset()
	c.cache.close()
}

// newGdkCursor makes a cursor of shape at 100% (96 DPI): GDK scales it
// to the window's scale on its own. The texture copies the pixels, which
// GBytes holds.
func newGdkCursor(shape *wire.CursorShape) uintptr {
	w, h := int(shape.Width), int(shape.Height)
	if w == 0 || h == 0 || len(shape.RGBA) < w*h*4 {
		return 0
	}
	px, hx, hy := shape.RGBA, int(shape.HotX), int(shape.HotY)
	if k := cursorScale(shape, 96); k != 1 {
		nw, nh := max(int(float64(w)*k+0.5), 1), max(int(float64(h)*k+0.5), 1)
		px = scaleRGBA(px, w, h, nw, nh)
		hx, hy = int(float64(hx)*k), int(float64(hy)*k)
		w, h = nw, nh
	}
	bytes := ccall(gdk.bytesNew, uintptr(unsafePointer(px)), uintptr(w*h*4))
	if bytes == 0 {
		return 0
	}
	defer ccall(gdk.bytesUnref, bytes)
	tex := ccall(gdk.memoryTextureNew, uintptr(w), uintptr(h), gdkMemoryR8G8B8A8, bytes, uintptr(w*4))
	if tex == 0 {
		return 0
	}
	defer ccall(gdk.objectUnref, tex)
	return ccall(gdk.cursorNewFromTexture, tex, uintptr(min(hx, w-1)), uintptr(min(hy, h-1)), 0)
}

// gdkMemoryR8G8B8A8 is GDK_MEMORY_R8G8B8A8: bytes in that order, alpha
// not premultiplied.
const gdkMemoryR8G8B8A8 = 5
