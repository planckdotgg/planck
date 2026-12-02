package main

import (
	"testing"

	"github.com/planckdotgg/planck/pkg/wire"
)

// fakePresentation stands in for NSApp's options, and fails the test
// where AppKit would raise NSInvalidArgumentException.
type fakePresentation struct {
	t    *testing.T
	opts uint
	sets int
}

func (f *fakePresentation) options() uint { return f.opts }

func (f *fakePresentation) setOptions(o uint) {
	f.t.Helper()
	if !validOptions(o) {
		f.t.Fatalf("setPresentationOptions(%#x) would raise", o)
	}
	f.opts = o
	f.sets++
}

const appKitFullScreen = presFullScreen | presAutoHideDock | presAutoHideMenuBar

// TestValidOptionsMatchesAppKit checks validOptions against the
// combinations Apple's documentation allows and refuses.
func TestValidOptionsMatchesAppKit(t *testing.T) {
	for _, c := range []struct {
		o    uint
		want bool
	}{
		{0, true},
		{presHideDock, true},
		{presAutoHideDock, true},
		{presHideDock | presHideMenuBar, true},
		{presHideDock | presAutoHideMenuBar, true},
		{presAutoHideDock | presAutoHideMenuBar, true},
		{appKitFullScreen, true},
		{appKitFullScreen | presAutoHideToolbar, true},
		{presFullScreen | presHideDock | presHideMenuBar, true},
		{presAutoHideDock | presHideDock, false},
		{presHideDock | presHideMenuBar | presAutoHideMenuBar, false},
		{presHideMenuBar, false},
		{presAutoHideDock | presHideMenuBar, false},
		{presAutoHideMenuBar, false},
		{1 << 5, false},
		{presHideDock | 1<<5, true},
		{presFullScreen | presHideDock | presHideMenuBar | presAutoHideToolbar, false},
		{presHideDock | presAutoHideMenuBar | presAutoHideToolbar, false},
	} {
		if got := validOptions(c.o); got != c.want {
			t.Errorf("validOptions(%#x) = %v, want %v", c.o, got, c.want)
		}
	}
}

// TestGuardOptionsStayValid: hiding from, and showing back to, any valid
// options gives valid options with the Dock hidden, and never touches
// the options but the Dock's and the menu bar's.
func TestGuardOptionsStayValid(t *testing.T) {
	for cur := uint(0); cur < 1<<12; cur++ {
		if !validOptions(cur) {
			continue
		}
		h := hiddenOptions(cur)
		if !validOptions(h) {
			t.Fatalf("hiddenOptions(%#x) = %#x, which AppKit refuses", cur, h)
		}
		if h&presHideDock == 0 || h&presAutoHideDock != 0 {
			t.Fatalf("hiddenOptions(%#x) = %#x leaves the Dock able to show", cur, h)
		}
		if h&^presChrome != cur&^presChrome {
			t.Fatalf("hiddenOptions(%#x) = %#x changed options besides the Dock's and menu bar's", cur, h)
		}
		if s := shownOptions(h, cur); s != cur {
			t.Fatalf("shownOptions(%#x, %#x) = %#x, want %#x back", h, cur, s, cur)
		}
	}
}

func TestDockGuardWindowedHeld(t *testing.T) {
	p := &fakePresentation{t: t}
	g := newDockGuard(p)
	g.sync(true, false)
	if p.sets != 0 {
		t.Fatalf("a free pointer in a window changed the options to %#x", p.opts)
	}
	g.sync(true, true)
	if p.opts != presHideDock {
		t.Fatalf("held in a window: options %#x, want the Dock hidden and the menu bar left", p.opts)
	}
	g.sync(true, true)
	if p.sets != 1 {
		t.Fatalf("set the options %d times for one change", p.sets)
	}
	g.sync(true, false)
	if p.opts != 0 {
		t.Fatalf("released: options %#x, want 0", p.opts)
	}
}

func TestDockGuardFullScreen(t *testing.T) {
	p := &fakePresentation{t: t, opts: appKitFullScreen}
	g := newDockGuard(p)
	g.sync(true, false)
	if want := presFullScreen | presHideDock | presHideMenuBar; p.opts != want {
		t.Fatalf("full screen, pointer free: options %#x, want %#x", p.opts, want)
	}
	g.sync(false, false)
	if p.opts != appKitFullScreen {
		t.Fatalf("window resigned key: options %#x, want AppKit's %#x back", p.opts, appKitFullScreen)
	}
	g.sync(true, true)
	g.release()
	if p.opts != appKitFullScreen {
		t.Fatalf("released: options %#x, want %#x", p.opts, appKitFullScreen)
	}
}

// TestDockGuardFullScreenToolbar: an auto-hidden toolbar needs the menu
// bar auto-hidden, so only the Dock hides.
func TestDockGuardFullScreenToolbar(t *testing.T) {
	p := &fakePresentation{t: t, opts: appKitFullScreen | presAutoHideToolbar}
	g := newDockGuard(p)
	g.sync(true, true)
	if want := presFullScreen | presHideDock | presAutoHideMenuBar | presAutoHideToolbar; p.opts != want {
		t.Fatalf("options %#x, want %#x", p.opts, want)
	}
}

// TestDockGuardAcrossFullScreen: held in a window, then into full screen
// and out, AppKit puts back the options it found going in, the guard's
// own; the guard gives the Dock back once the pointer is free.
func TestDockGuardAcrossFullScreen(t *testing.T) {
	p := &fakePresentation{t: t}
	g := newDockGuard(p)
	g.sync(true, true)
	stash := p.opts
	p.opts = appKitFullScreen
	g.sync(true, true)
	if want := presFullScreen | presHideDock | presHideMenuBar; p.opts != want {
		t.Fatalf("held in full screen: options %#x, want %#x", p.opts, want)
	}
	g.sync(true, false)
	p.opts = stash
	g.sync(true, false)
	if p.opts != 0 {
		t.Fatalf("free in a window after full screen: options %#x, want 0", p.opts)
	}
}

func TestDockGuardNil(t *testing.T) {
	var g *dockGuard
	g.sync(true, true)
	g.release()
	if newDockGuard(nil) != nil {
		t.Fatal("no presentation system made a guard")
	}
}

// TestForwarderHidesDockWhileHeld: the forwarder hides the Dock while the
// lock holds the pointer, relative or confined, and gives it back as the
// lock lets go, the window resigns key, and the stream ends.
func TestForwarderHidesDockWhileHeld(t *testing.T) {
	f, tt, _ := barsForwarder(1920, 1080)
	sys := &fakePointer{t: t}
	f.lock = newPointerLock(sys, f.send)
	p := &fakePresentation{t: t}
	f.dock = newDockGuard(p)
	tt.Frame()
	if p.opts != 0 {
		t.Fatalf("free: options %#x", p.opts)
	}
	f.lock.setHost(wire.CursorState{Captured: true})
	tt.Frame()
	if sys.mode != pointerRelative || p.opts != presHideDock {
		t.Fatalf("relative: mode %d, options %#x", sys.mode, p.opts)
	}
	f.lock.setHost(wire.CursorState{Captured: true, Visible: true})
	tt.Frame()
	if sys.mode != pointerConfined || p.opts != presHideDock {
		t.Fatalf("confined: mode %d, options %#x", sys.mode, p.opts)
	}
	f.lock.setLocked(false)
	tt.Frame()
	if sys.mode != pointerFree || p.opts != 0 {
		t.Fatalf("user released: mode %d, options %#x", sys.mode, p.opts)
	}
	f.lock.setLocked(true)
	tt.Frame()
	if p.opts != presHideDock {
		t.Fatalf("locked again: options %#x", p.opts)
	}
	tt.SetWindowActive(false)
	tt.Frame()
	if sys.mode != pointerFree || p.opts != 0 {
		t.Fatalf("resigned key: mode %d, options %#x", sys.mode, p.opts)
	}
	tt.SetWindowActive(true)
	f.lock.clickPicture()
	tt.Frame()
	if p.opts != presHideDock {
		t.Fatalf("clicked back in: options %#x", p.opts)
	}
	f.streamEnded()
	if p.opts != 0 {
		t.Fatalf("stream ended: options %#x", p.opts)
	}
}

// TestForwarderHidesDockInFullScreen: in full screen the Dock stays hidden
// with the pointer free too, as a game that hides the host's cursor
// without confining it leaves it.
func TestForwarderHidesDockInFullScreen(t *testing.T) {
	f, tt, _ := barsForwarder(1920, 1080)
	f.lock = newPointerLock(&fakePointer{t: t}, f.send)
	p := &fakePresentation{t: t, opts: appKitFullScreen}
	f.dock = newDockGuard(p)
	f.lock.setHost(wire.CursorState{Visible: false, Captured: false, HasPos: true})
	tt.Frame()
	if f.lock.held() != pointerFree || p.opts&presHideDock == 0 {
		t.Fatalf("full screen, host cursor hidden, not captured: mode %d, options %#x", f.lock.held(), p.opts)
	}
	tt.SetWindowActive(false)
	tt.Frame()
	if p.opts != appKitFullScreen {
		t.Fatalf("resigned key: options %#x, want %#x", p.opts, appKitFullScreen)
	}
}

// TestDockGuardKeepsAppKitFullScreenOptions: going into full screen while
// guarded, the options AppKit sets are the ones given back, not the
// guard's default for full screen.
func TestDockGuardKeepsAppKitFullScreenOptions(t *testing.T) {
	p := &fakePresentation{t: t}
	g := newDockGuard(p)
	g.sync(true, true)
	appKit := presFullScreen | presHideDock | presAutoHideMenuBar | presAutoHideToolbar
	p.opts = appKit
	g.sync(true, true)
	g.release()
	if p.opts != appKit {
		t.Fatalf("released: options %#x, want AppKit's %#x", p.opts, appKit)
	}

	p = &fakePresentation{t: t}
	g = newDockGuard(p)
	g.sync(true, true)
	p.opts = presFullScreen | presAutoHideDock | presAutoHideMenuBar | presAutoHideToolbar
	g.sync(true, true)
	if want := presFullScreen | presHideDock | presAutoHideMenuBar | presAutoHideToolbar; p.opts != want {
		t.Fatalf("held in full screen: options %#x, want %#x", p.opts, want)
	}
	g.sync(false, false)
	if want := presFullScreen | presAutoHideDock | presAutoHideMenuBar | presAutoHideToolbar; p.opts != want {
		t.Fatalf("resigned key: options %#x, want %#x", p.opts, want)
	}
}
