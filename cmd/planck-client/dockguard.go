package main

// NSApplicationPresentationOptions, as AppKit numbers them.
const (
	presAutoHideDock    uint = 1 << 0
	presHideDock        uint = 1 << 1
	presAutoHideMenuBar uint = 1 << 2
	presHideMenuBar     uint = 1 << 3
	// presNeedsDock are the disable-* options AppKit takes only with the
	// Dock hidden or auto-hidden: every one but DisableAppleMenu.
	presNeedsDock       uint = 1<<5 | 1<<6 | 1<<7 | 1<<8 | 1<<9
	presFullScreen      uint = 1 << 10
	presAutoHideToolbar uint = 1 << 11

	presChrome = presAutoHideDock | presHideDock | presAutoHideMenuBar | presHideMenuBar
)

// presentationSys is the app's presentation options. Main thread.
type presentationSys interface {
	options() uint
	setOptions(uint)
}

// dockGuard keeps the Dock from showing over the stream: in full screen,
// where AppKit's default auto-hides it and the cursor at the screen's foot
// brings it up, and while the pointer is held, wherever the window is.
// The guard ends once the stream's window is no longer key, which a
// Cmd+Tab, a click elsewhere and the stream's end all do; AppKit applies
// an app's options only while it is active, so another app's Dock is
// never touched.
type dockGuard struct {
	sys presentationSys
	// touched is whether the guard ever changed the options; base holds the
	// Dock and menu bar options it found, windowed and in full screen,
	// before it did, or as AppKit set them going into full screen; wasFS
	// is whether the options it last saw were full screen's.
	touched bool
	base    [2]uint
	known   [2]bool
	wasFS   bool
}

func newDockGuard(sys presentationSys) *dockGuard {
	if sys == nil {
		return nil
	}
	return &dockGuard{sys: sys}
}

// sync hides the Dock while the stream's window is key and the pointer is
// held or the app is in full screen, and gives it back otherwise.
func (g *dockGuard) sync(key, held bool) {
	if g == nil {
		return
	}
	cur := g.sys.options()
	fs := cur&presFullScreen != 0
	// Going into full screen AppKit sets the options the window asked for,
	// which the guard has not changed yet; going out it puts back those it
	// found going in, which may be the guard's own.
	if g.touched && fs && !g.wasFS {
		g.remember(cur)
	}
	g.wasFS = fs
	var next uint
	switch {
	case key && (held || fs):
		if !g.touched {
			g.remember(cur)
		}
		g.touched = true
		next = hiddenOptions(cur)
	case g.touched:
		next = shownOptions(cur, g.baseFor(fs))
	default:
		g.remember(cur)
		return
	}
	if next != cur && validOptions(next) {
		g.sys.setOptions(next)
		if itrace.On() {
			traceSys(pointerSysRec{Call: "presentation", Ret: int64(next)})
		}
	}
}

// release gives the Dock back, as the stream ends or the app quits.
func (g *dockGuard) release() { g.sync(false, false) }

func (g *dockGuard) remember(cur uint) {
	i := fsIndex(cur&presFullScreen != 0)
	g.base[i], g.known[i] = cur&presChrome, true
}

// baseFor is the Dock and menu bar options the guard found before it
// changed them, or AppKit's own where it found none: none windowed, both
// auto-hidden in full screen. Those it finds once it has changed them may
// be its own, which AppKit puts back as a window leaves full screen.
func (g *dockGuard) baseFor(fs bool) uint {
	if i := fsIndex(fs); g.known[i] {
		return g.base[i]
	}
	if fs {
		return presAutoHideDock | presAutoHideMenuBar
	}
	return 0
}

func fsIndex(fs bool) int {
	if fs {
		return 1
	}
	return 0
}

// hiddenOptions is cur with the Dock hidden, and in full screen the menu
// bar too, unless an auto-hidden toolbar needs it auto-hidden.
func hiddenOptions(cur uint) uint {
	o := cur&^presAutoHideDock | presHideDock
	if cur&presFullScreen != 0 && cur&presAutoHideToolbar == 0 {
		o = o&^presAutoHideMenuBar | presHideMenuBar
	}
	return o
}

// shownOptions is cur with the Dock and menu bar as base has them.
func shownOptions(cur, base uint) uint {
	return cur&^presChrome | base&presChrome
}

// validOptions reports whether AppKit takes o: setPresentationOptions:
// raises NSInvalidArgumentException on any other.
func validOptions(o uint) bool {
	dock := o&(presAutoHideDock|presHideDock) != 0
	switch {
	case o&presAutoHideDock != 0 && o&presHideDock != 0,
		o&presAutoHideMenuBar != 0 && o&presHideMenuBar != 0,
		o&presHideMenuBar != 0 && o&presHideDock == 0,
		o&presAutoHideMenuBar != 0 && !dock,
		o&presNeedsDock != 0 && !dock,
		o&presAutoHideToolbar != 0 && (o&presFullScreen == 0 || o&presAutoHideMenuBar == 0):
		return false
	}
	return true
}
