//go:build linux && !android && (amd64 || arm64)

package main

import (
	"sync/atomic"
	"unsafe"

	"github.com/egoist/mygo"
)

// linuxPointer holds the pointer through the window's seat: Wayland's
// pointer constraints with relative pointer motion, or on X11 XFixes
// barriers with XInput 2 raw motion. The cursor hides with GDK's blank
// cursor on the widget MyGo draws in, which wins over MyGo's own.
type linuxPointer struct {
	ok         bool
	constraint *atomic.Bool
	win        func() *mygo.Window
	motion     func(dx, dy float64)
}

func newSystemPointer(win func() *mygo.Window, motion func(dx, dy float64)) pointerSys {
	return &linuxPointer{win: win, motion: motion}
}

// seat is the current window's seat, nil without one. Main thread.
func (p *linuxPointer) seat() *seat {
	w := p.win()
	if w == nil || w.IsDestroyed() || w.NativeHandle() == 0 {
		return nil
	}
	s, err := seatFor(w.NativeHandle())
	if err != nil {
		return nil
	}
	f := p.motion
	s.motion.Store(&f)
	return s
}

func (p *linuxPointer) hide() {
	if s := p.seat(); s != nil && loadGDK() == nil && s.native.Area != 0 {
		ccall(gdk.widgetSetCursor, s.native.Area, blankCursor())
	}
}

func (p *linuxPointer) show() {
	if s := p.seat(); s != nil && loadGDK() == nil && s.native.Area != 0 {
		ccall(gdk.widgetSetCursor, s.native.Area, 0)
	}
}

// hold and free warp on X11; on Wayland the place goes as a lock's
// cursor hint, which the compositor may ignore, so it is no warp.
func (p *linuxPointer) hold(m pointerMode, area rect, at spot) bool {
	p.ok = false
	p.constraint = nil
	s := p.seat()
	if s == nil {
		return false
	}
	if s.x != nil {
		s.x.hold(m, area, at)
		p.ok = len(s.x.barriers) == 4
		if !p.ok {
			s.x.free()
		}
		s.relOn.Store(p.ok && m == pointerRelative)
		return p.ok && at.set
	}
	s.waylandHold(m, area, at)
	p.ok = s.held != 0
	p.constraint = s.constraintActive
	s.relOn.Store(p.ok && m == pointerRelative)
	return false
}

func (p *linuxPointer) free(at spot) bool {
	s := p.seat()
	if s == nil {
		return false
	}
	s.relOn.Store(false)
	if s.x != nil {
		s.x.free()
		s.x.warp(at)
		return at.set
	}
	s.waylandHint(at)
	s.waylandFree()
	return false
}

var blank uintptr

// blankCursor is GDK's cursor that shows nothing, made once.
func blankCursor() uintptr {
	if blank == 0 {
		name := cstr("none")
		blank = ccall(gdk.cursorNewFromName, uintptr(unsafe.Pointer(&name[0])), 0)
	}
	return blank
}

func (p *linuxPointer) acquired() bool { return p.ok && (p.constraint == nil || p.constraint.Load()) }
