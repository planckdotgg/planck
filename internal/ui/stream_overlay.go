package ui

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
	"github.com/planckdotgg/planck/internal/ui/theme"
)

// The floating button's geometry and timings, in DIPs.
const (
	btnSize     = 44
	btnDragSize = 48
	// btnInset holds the floating button inside the view; a popped-out
	// button sits popGap off its edge.
	btnInset = 12
	popGap   = 6
	// dockReach is how near an edge the button's centre must come to rest
	// for it to dock there.
	dockReach = 56
	// dockHysteresis is how much nearer than the lit edge another must be,
	// or how far past dockReach the lit edge must go, for a drag to light
	// another or none.
	dockHysteresis = 12
	// tabLong and tabShort size the docked tab, hitLong and hitShort its
	// hit zone; a tab stays dockCorner from the view's corners.
	tabLong, tabShort = 40, 8
	hitLong, hitShort = 72, 24
	dockCorner        = 16
	// idleReach is how near the pointer keeps the button from dimming.
	idleReach = 120
)

const (
	dwellTime  = 80 * time.Millisecond
	popOutTime = 140 * time.Millisecond
	popBack    = 110 * time.Millisecond
	meltTime   = 160 * time.Millisecond
	lingerTime = 900 * time.Millisecond
	idleTime   = 6 * time.Second
	dimTime    = 160 * time.Millisecond
	toastIn    = 160 * time.Millisecond
	toastHold  = 2400 * time.Millisecond
	toastOut   = 110 * time.Millisecond
	tipFirst   = 4 * time.Second
	// animFrame is how often the overlay moves on while something of it
	// moves by the clock: a melt, a fade.
	animFrame = 16 * time.Millisecond
	// hookPoll is how often the overlay asks the client's hooks what the
	// app has no change of to hear: the mouse lock, the system keys, full
	// screen.
	hookPoll = 16 * time.Millisecond
)

var easeOverlay = mui.CubicBezier(0.16, 1, 0.3, 1)

// overlay is the stream overlay's state. Handlers, timers and Watch
// applies change it and then move it on (App.ovlStep); the view's
// bindings read it after App.ovlTracks.
type overlay struct {
	transfer                                 FileStatus
	dropTitle, dropHint                      string
	relative, paused, reconnecting, fileDrop bool
	clip                                     mui.Rect
	hidden                                   bool
	toast                                    toast
	tipUntil                                 time.Time
	// cursorLocked is whether the mouse lock was on when last asked, and
	// cursorTold whether this stream's toast said how to release it.
	cursorLocked, cursorTold bool
	// sysKeysTold is the system key capture's problem a toast told of.
	sysKeysTold string
	// btn is the button's top-left corner in the view while it floats or
	// is popped out of its dock; off is how far a drag moved it from
	// there, folded into btn once it comes to rest. btnAt is where it
	// floats when not docked, which btn follows while it is at rest.
	btn      mui.Point
	btnAt    Placement
	off      mui.Point
	dock     DockEdge
	dockFrac float32
	popped   bool
	// hover, focused, pressed and dragging are the round button's;
	// gliding is set while it goes to rest after a drag.
	hover, focused, pressed, dragging, gliding bool
	// fold counts the button's places: a drag's end makes it anew where it
	// came to rest.
	fold uint64
	// bounds is where a drag may take the button, from btn.
	bounds mui.Rect
	// morph moves the button between its bubble and its tab.
	morph tween
	// dwellAt is when the pointer went into the hit zone, leftAt when it
	// left the button and the hit zone, nearAt when it last moved near the
	// button.
	dwellAt, leftAt, nearAt time.Time
	px, py                  float32
	pointerOver             bool
	// released is set by snap as a drag lets go, with where it docks.
	released    bool
	releaseDock DockEdge
	releaseFrac float32
	// target is the edge and place the dragged button's dock target lights,
	// where letting go docks it.
	target     DockEdge
	targetFrac float32
	vw, vh     float32
	menuOpen   *mui.Signal[bool]
	metrics    metricsWindow
	saved      OverlayLayout
	// restAt is what of the button rests, if anything, and restOpacity
	// the floating button's opacity; opacity is its opacity now.
	restAt      restKind
	restOpacity float32
	opacity     float32
}

// toast is a short note across the top of the stream: a title, and the
// hotkey that undoes it between lead and tail, which go too while that
// hotkey is unbound.
type toast struct {
	at                time.Time
	title, lead, tail string
	key               HotkeyAction
}

// tween is a rect moving from one place to another over dur.
type tween struct {
	from, to mui.Rect
	at       time.Time
	dur      time.Duration
}

func (t tween) active(now time.Time) bool { return !t.at.IsZero() && now.Sub(t.at) < t.dur }

func (t tween) progress(now time.Time) float32 {
	if t.dur <= 0 {
		return 1
	}
	k := float32(now.Sub(t.at)) / float32(t.dur)
	return easeOverlay(min(max(k, 0), 1))
}

func (t tween) rect(now time.Time) mui.Rect {
	k := t.progress(now)
	lerp := func(a, b float32) float32 { return a + (b-a)*k }
	return mui.Rect{X: lerp(t.from.X, t.to.X), Y: lerp(t.from.Y, t.to.Y), W: lerp(t.from.W, t.to.W), H: lerp(t.from.H, t.to.H)}
}

// begin sets the overlay up for a new stream from the layout kept: shown,
// whatever it was, and the menu closed.
func (o *overlay) begin(l OverlayLayout, now time.Time, vw, vh float32) {
	menu := o.menuOpen
	*o = overlay{vw: vw, vh: vh, nearAt: now, saved: l, metrics: o.metrics, menuOpen: menu, fold: o.fold + 1, opacity: 1}
	if o.menuOpen == nil {
		o.menuOpen = mui.NewSignal(false)
	} else {
		o.menuOpen.Set(false)
	}
	o.metrics.begin(l, vw, vh)
	o.btnAt = Placement{AnchorX: AnchorStart, AnchorY: AnchorCenter, OffsetX: 24}
	switch {
	case !l.Placed:
		o.tipUntil = now.Add(tipFirst)
	case l.ButtonPlace.set():
		o.btnAt = l.ButtonPlace
	case l.ButtonX != 0 || l.ButtonY != 0:
		b := btnBounds(vw, vh)
		p := clampPoint(mui.Point{X: round32(l.ButtonX*vw - btnSize/2), Y: round32(l.ButtonY*vh - btnSize/2)}, b)
		o.btnAt = placementAt(p, btnSize, btnSize, vw, vh, b, btnInset)
	}
	if l.Placed {
		o.dock, o.dockFrac = l.Dock, l.DockFrac
	}
	o.btn = o.floatAt()
}

// btnBounds is where the floating button's top-left corner may go.
func btnBounds(vw, vh float32) mui.Rect {
	return mui.Rect{X: btnInset, Y: btnInset, W: max(vw-2*btnInset-btnSize, 0), H: max(vh-2*btnInset-btnSize, 0)}
}

// floatAt is where the button floats at rest: at btnAt, held inside the
// view.
func (o *overlay) floatAt() mui.Point {
	b := btnBounds(o.vw, o.vh)
	if o.clip.W > 0 {
		b = btnBounds(o.clip.W, o.clip.H)
		b.X += o.clip.X
		b.Y += o.clip.Y
	}
	return clampPoint(o.btnAt.resolve(o.vw, o.vh, btnSize, btnSize), b)
}

// layout is what the next stream starts from. It depends on nothing the
// window's size changes, so a resize stores nothing.
func (o *overlay) layout() OverlayLayout {
	l := OverlayLayout{Placed: true, Dock: o.dock, DockFrac: o.dockFrac, ButtonPlace: o.btnAt}
	o.metrics.store(&l)
	return l
}

// dockFor is the edge a button resting with its centre at cx, cy docks
// to, and where along it: left and right before top and bottom.
func dockFor(cx, cy, vw, vh float32) (DockEdge, float32) {
	l, r, t, b := cx, vw-cx, cy, vh-cy
	e := DockNone
	switch {
	case min(l, r) <= dockReach && l <= r:
		e = DockLeft
	case min(l, r) <= dockReach:
		e = DockRight
	case min(t, b) <= dockReach && t <= b:
		e = DockTop
	case min(t, b) <= dockReach:
		e = DockBottom
	}
	return e, edgeFrac(e, cx, cy, vw, vh)
}

// dockCandidate is dockFor for a button being dragged whose target lights
// prev: prev keeps the lead until another edge is dockHysteresis nearer, or
// it is dockHysteresis past dockReach, so that a corner lights one edge.
func dockCandidate(cx, cy, vw, vh float32, prev DockEdge) (DockEdge, float32) {
	e, _ := dockFor(cx, cy, vw, vh)
	if prev != DockNone && e != prev {
		d := edgeDist(prev, cx, cy, vw, vh)
		if d <= dockReach+dockHysteresis && (e == DockNone || edgeDist(e, cx, cy, vw, vh) > d-dockHysteresis) {
			e = prev
		}
	}
	return e, edgeFrac(e, cx, cy, vw, vh)
}

// edgeDist is how far cx, cy is from edge e.
func edgeDist(e DockEdge, cx, cy, vw, vh float32) float32 {
	switch e {
	case DockLeft:
		return cx
	case DockRight:
		return vw - cx
	case DockTop:
		return cy
	case DockBottom:
		return vh - cy
	}
	return 0
}

// edgeFrac is where along edge e a tab level with cx, cy rests.
func edgeFrac(e DockEdge, cx, cy, vw, vh float32) float32 {
	switch e {
	case DockLeft, DockRight:
		return dockFrac(cy, vh)
	case DockTop, DockBottom:
		return dockFrac(cx, vw)
	}
	return 0
}

// dockFrac is where a tab centred at v along an edge of length n rests, as
// a fraction of n, dockCorner from the corners.
func dockFrac(v, n float32) float32 {
	if n <= 0 {
		return 0.5
	}
	lo := float32(dockCorner + tabLong/2)
	return min(max(v, lo), max(n-lo, lo)) / n
}

// snap docks the button where its target shows, or, with none lit, where
// the throw to p carries it.
func (o *overlay) snap(p mui.Point) mui.Point {
	o.released = true
	if o.target != DockNone {
		o.releaseDock, o.releaseFrac = o.target, o.targetFrac
		return p
	}
	o.releaseDock, o.releaseFrac = dockFor(o.btn.X+p.X+btnSize/2, o.btn.Y+p.Y+btnSize/2, o.vw, o.vh)
	return p
}

// dockGeom is where the docked tab, its hit zone and the popped-out button
// are in the view.
func (o *overlay) dockGeom() (tab, hit, out mui.Rect) {
	if r := o.clip; r.W > 0 {
		tab, hit, out = dockRects(o.dock, o.dockFrac, r.W, r.H)
		for _, b := range []*mui.Rect{&tab, &hit, &out} {
			b.X += r.X
			b.Y += r.Y
		}
		return
	}
	return dockRects(o.dock, o.dockFrac, o.vw, o.vh)
}

func dockRects(e DockEdge, frac, vw, vh float32) (tab, hit, out mui.Rect) {
	switch e {
	case DockLeft, DockRight:
		c := frac * vh
		tab = mui.Rect{Y: c - tabLong/2, W: tabShort, H: tabLong}
		hit = mui.Rect{Y: c - hitLong/2, W: hitShort, H: hitLong}
		out = mui.Rect{X: popGap, Y: c - btnSize/2, W: btnSize, H: btnSize}
		if e == DockRight {
			tab.X, hit.X, out.X = vw-tabShort, vw-hitShort, vw-popGap-btnSize
		}
	case DockTop, DockBottom:
		c := frac * vw
		tab = mui.Rect{X: c - tabLong/2, W: tabLong, H: tabShort}
		hit = mui.Rect{X: c - hitLong/2, W: hitLong, H: hitShort}
		out = mui.Rect{X: c - btnSize/2, Y: popGap, W: btnSize, H: btnSize}
		if e == DockBottom {
			tab.Y, hit.Y, out.Y = vh-tabShort, vh-hitShort, vh-popGap-btnSize
		}
	}
	return tab, hit, out
}

func inside(r mui.Rect, x, y float32) bool {
	return x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H
}

func near(r mui.Rect, x, y, d float32) bool {
	return inside(mui.Rect{X: r.X - d, Y: r.Y - d, W: r.W + 2*d, H: r.H + 2*d}, x, y)
}

// moving reports whether the button or the window is on its way
// somewhere, so the layout is not stored mid-move.
func (o *overlay) moving(now time.Time) bool {
	return o.morph.active(now) || o.metrics.dragging || o.off != (mui.Point{}) || o.gliding
}

// bubbleRect is where the round button is, or would pop out to.
func (o *overlay) bubbleRect() mui.Rect {
	if o.dock != DockNone {
		_, _, out := o.dockGeom()
		return out
	}
	return mui.Rect{X: o.btn.X, Y: o.btn.Y, W: btnSize, H: btnSize}
}

// bubbleShown reports whether the round button shows: floating, or
// popped out of its dock once the pop-out moved it there.
func (o *overlay) bubbleShown(now time.Time) bool {
	return !o.hidden && (o.dock == DockNone || o.popped && !o.morph.active(now))
}

func (o *overlay) popOut(now time.Time, d time.Duration, tab, out mui.Rect) {
	if o.popped {
		return
	}
	o.popped, o.leftAt = true, time.Time{}
	o.btn = mui.Point{X: out.X, Y: out.Y}
	o.morph = tween{from: tab, to: out, at: now, dur: d}
}

// menuOpensLeft reports whether the menu and the tip open towards the
// left: docked right, or floating in the right half.
func (o *overlay) menuOpensLeft() bool {
	switch o.dock {
	case DockRight:
		return true
	case DockNone:
		return o.btn.X+o.off.X+btnSize/2 > o.vw/2
	}
	return false
}

// ovlTracks has the binding running it follow the overlay, and returns it.
func (a *App) ovlTracks() *overlay {
	a.ovlRev.Get()
	return &a.ovl
}

// ovlNow is the overlay's window's time.
func (a *App) ovlNow() time.Time {
	if a.ovlC != nil {
		return a.ovlC.Now()
	}
	return time.Now()
}

// motion is d, or nothing while the desktop asks for less motion.
func (a *App) motion(d time.Duration) time.Duration {
	if a.ovlC != nil && a.ovlC.Preferences().ReduceMotion {
		return 0
	}
	return d
}

// ovlStep moves the overlay on to now, as the old frame did: the dock's
// dwell and linger, where the button rests and how dim, the layout kept,
// and what the client hears of it; then it has the view read it again
// and wakes again when something of it is due. Handlers, timers and Watch
// applies only.
func (a *App) ovlStep() {
	c := a.ovlC
	if c == nil || !a.ovlLive {
		return
	}
	o := &a.ovl
	now := c.Now()
	sz := c.Size().Peek()
	o.vw, o.vh = sz.Width, sz.Height
	next := time.Duration(-1)
	wake := func(d time.Duration) {
		if d > 0 && (next < 0 || d < next) {
			next = d
		}
	}
	defer func() {
		a.ovlSchedule(next)
		a.ovlRev.Set(a.ovlRev.Peek() + 1)
	}()
	a.toastWake(now, wake)
	if o.reconnecting || o.fileDrop {
		a.noteMenu(true)
		a.noteOverlay(true, nil)
		return
	}
	if o.hidden {
		a.noteMenu(false)
		a.noteOverlay(o.transfer.Visible() || o.paused || !o.toast.at.IsZero() && now.Before(o.toast.at.Add(toastIn+toastHold+toastOut)), nil)
		return
	}
	menu := o.menuOpen.Peek()
	o.restAt = restNone
	if o.dock != DockNone {
		tab, hit, out := o.dockGeom()
		onHit := o.pointerOver && inside(hit, o.px, o.py)
		onOut := o.pointerOver && o.popped && inside(out, o.px, o.py)
		switch {
		case !onHit:
			o.dwellAt = time.Time{}
		case o.dwellAt.IsZero():
			o.dwellAt = now
		}
		if !o.popped && !o.dwellAt.IsZero() {
			if left := o.dwellAt.Add(dwellTime).Sub(now); left > 0 {
				wake(left)
			} else {
				o.popOut(now, a.motion(popOutTime), tab, out)
			}
		}
		if menu && !o.popped {
			o.popOut(now, a.motion(popOutTime), tab, out)
		}
		if o.popped {
			held := onHit || onOut || menu || o.pressed || o.focused || o.dragging
			switch {
			case held:
				o.leftAt = time.Time{}
			case o.leftAt.IsZero():
				o.leftAt = now
			}
			if !o.leftAt.IsZero() {
				if left := o.leftAt.Add(lingerTime).Sub(now); left > 0 {
					wake(left)
				} else {
					o.popped, o.leftAt = false, time.Time{}
					o.morph = tween{from: out, to: tab, at: now, dur: a.motion(popBack)}
				}
			}
		}
		if !o.popped && !o.morph.active(now) && o.dwellAt.IsZero() {
			o.restAt = restTab
		}
	}
	if o.morph.active(now) {
		wake(min(animFrame, o.morph.at.Add(o.morph.dur).Sub(now)))
	}
	o.opacity = 1
	if o.bubbleShown(now) {
		held := o.pressed || o.dragging || o.gliding || o.off != (mui.Point{})
		inset := float32(btnInset)
		if o.dock != DockNone {
			inset = popGap
			if !held {
				_, _, out := o.dockGeom()
				o.btn = mui.Point{X: out.X, Y: out.Y}
			}
		} else if !held {
			o.btn = o.floatAt()
		}
		o.bounds = mui.Rect{X: inset - o.btn.X, Y: inset - o.btn.Y, W: max(o.vw-2*inset-btnSize, 0), H: max(o.vh-2*inset-btnSize, 0)}
		if !o.hover && !o.focused && !o.dragging && !menu && o.dock == DockNone {
			if idleFor := now.Sub(o.nearAt) - idleTime; idleFor < 0 {
				wake(-idleFor)
			} else {
				k := min(float32(idleFor)/float32(a.motion(dimTime)+1), 1)
				if k < 1 {
					wake(animFrame)
				}
				o.opacity = 1 - 0.65*k
			}
			if !held && !o.released {
				o.restAt, o.restOpacity = restButton, o.opacity
			}
		}
		if now.Before(o.tipUntil) {
			wake(o.tipUntil.Sub(now))
		}
	}
	a.noteMenu(menu)
	if o.paused || o.transfer.Visible() {
		a.noteOverlay(true, nil)
	} else {
		a.noteOverlay(true, a.rest(now))
	}
	if l := o.layout(); l != o.saved && !o.moving(now) {
		o.saved = l
		if err := a.backend.SaveOverlayLayout(l); err != nil {
			a.mu.Lock()
			a.settingsErr = err.Error()
			a.mu.Unlock()
		}
	}
}

// ovlSchedule wakes ovlStep after d, the one wake the overlay waits for;
// d below 0 waits for none.
func (a *App) ovlSchedule(d time.Duration) {
	if a.ovlCancel != nil {
		a.ovlCancel()
		a.ovlCancel = nil
	}
	if d >= 0 && a.ovlC != nil {
		a.ovlCancel = a.ovlC.After(d, a.ovlStep)
	}
}

// toastWake has the overlay wake while the toast fades and as it goes.
func (a *App) toastWake(now time.Time, wake func(time.Duration)) {
	t := a.ovl.toast
	end := toastIn + toastHold + toastOut
	el := now.Sub(t.at)
	if t.at.IsZero() || el >= end {
		return
	}
	switch {
	case el < toastIn:
		wake(min(animFrame, toastIn-el))
	case el < toastIn+toastHold:
		wake(toastIn + toastHold - el)
	default:
		wake(min(animFrame, end-el))
	}
}

// overlayView draws the overlay over the stream in well: the metrics
// window, the button or its tab, and the menu. While hidden it draws
// nothing but the toast saying so, and the stream gets every press.
func (a *App) overlayView(well mui.Element) {
	c := mui.Current()
	o := &a.ovl
	a.ovlC = c
	mui.OnCleanup(func() {
		if a.ovlC == c {
			a.ovlSchedule(-1)
			a.ovlC = nil
		}
	})
	// CodesDown only tracks events after its first read.
	mui.Untrack(c.CodesDown)
	a.overlayShortcuts()
	well.OnPointerMove(func(x, y float32) {
		if x != o.px || y != o.py || !o.pointerOver {
			if near(o.bubbleRect(), x, y, idleReach) {
				o.nearAt = c.Now()
			}
		}
		o.px, o.py, o.pointerOver = x, y, true
		a.ovlStep()
	})
	well.OnHover(func(in bool) {
		o.pointerOver = in
		a.ovlStep()
	})
	var cancel func()
	var poll func()
	poll = func() {
		if a.pollHooks() {
			a.ovlStep()
		}
		cancel = c.After(hookPoll, poll)
	}
	cancel = c.After(hookPoll, poll)
	mui.OnCleanup(func() { cancel() })
	mui.Watch(func() mui.Size { return c.Size().Get() }, func(_, _ mui.Size) { a.ovlStep() })
	mui.Watch(a.rev.Get, func(_, _ uint64) {
		a.pollHooks()
		a.ovlStep()
	})
	mui.Watch(o.menuOpen.Get, func(_, _ bool) { a.ovlStep() })

	shownNow := func(fn func(o *overlay, now time.Time) bool) func() bool {
		return func() bool { o := a.ovlTracks(); return !o.hidden && fn(o, c.Now()) }
	}
	mui.Box().PassThrough(true).IgnoreInput(func() bool {
		o := a.ovlTracks()
		return o.reconnecting || o.fileDrop || o.relative && !o.menuOpen.Get()
	}).Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0)).Children(func() {
		mui.Show(shownNow(func(o *overlay, _ time.Time) bool { return o.metrics.shown }), func() { a.metricsView() })
		mui.Show(shownNow(func(o *overlay, _ time.Time) bool { return o.dock != DockNone }), a.hitZone)
		mui.Show(shownNow(func(o *overlay, now time.Time) bool { return o.dock != DockNone && !o.popped && !o.morph.active(now) }), a.dockTab)
		mui.Show(shownNow(func(o *overlay, now time.Time) bool { return o.dock != DockNone && o.popped && !o.morph.active(now) }), a.traceLine)
		mui.Show(shownNow(func(o *overlay, now time.Time) bool { return o.morph.active(now) }), a.morphBox)
		mui.Show(shownNow(func(o *overlay, _ time.Time) bool { return o.dragging && o.target != DockNone }), a.dockTarget)
		mui.DynamicOn(func() uint64 {
			if o := a.ovlTracks(); o.bubbleShown(c.Now()) {
				return o.fold
			}
			return 0
		}, func(fold uint64) {
			if fold != 0 {
				a.bubble()
			}
		})
		mui.Show(func() bool { return a.ovlTracks().bubbleShown(c.Now()) }, a.streamMenu)
	})
	a.toastView()
	a.inputStatus()
	a.fileTransferView()
	a.ovlStep()
}

func (a *App) inputStatus() {
	mui.Show(func() bool { o := a.ovlTracks(); return o.paused || o.reconnecting }, func() {
		mui.Row().PassThrough(true).Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Top(26), style.Justify(style.Center)).Children(func() {
			mui.Row().IgnoreInput(func() bool { return !a.ovlTracks().reconnecting }).Style(tipLook(), style.Radius(theme.RadiusPill), style.Align(style.Center), style.Gap(theme.Space3), style.PaddingX(16), style.Height(44)).Children(func() {
				mui.Image(theme.Mark).Style(style.Width(10), style.Height(15))
				mui.Text(func() string {
					if a.ovlTracks().reconnecting {
						return "Reconnecting…"
					}
					return "Cursor released"
				}).Style(style.Font(theme.FontUI), style.TextColor(theme.RoleText), style.FontSize(theme.TextBody))
				mui.DynamicOn(func() bool { return a.ovlTracks().reconnecting }, func(on bool) {
					if on {
						mui.Button("Disconnect").OnClick(a.disconnect)
					} else {
						mui.Text("Click stream to resume").Style(style.Font(theme.FontUI), style.TextColor(theme.RoleText2), style.FontSize(theme.TextCaption+1))
					}
				})
			})
		})
	})
}

// hitZone takes a press on the docked tab, which pops the button out with
// its menu open.
func (a *App) hitZone() {
	hz := mui.ButtonBase().Label("Show stream controls").TabStop(false).Style(style.Position(style.Absolute),
		style.Dynamic(func() style.Attr {
			_, hit, _ := a.ovlTracks().dockGeom()
			return style.Of(style.Left(hit.X), style.Top(hit.Y), style.Width(hit.W), style.Height(hit.H))
		}))
	hz.OnClick(func() {
		o := &a.ovl
		tab, _, out := o.dockGeom()
		o.popOut(a.ovlNow(), a.motion(popOutTime), tab, out)
		o.menuOpen.Set(true)
		a.ovlStep()
	})
}

// bubble is the round button, which the pointer drags anywhere in the
// view and throws into an edge to dock it.
func (a *App) bubble() {
	o := &a.ovl
	c := a.ovlC
	offset := mui.NewSignal(mui.Point{})
	dragging := mui.NewSignal(false)
	shown := mui.NewSignal(mui.Point{})
	lit := func() bool { o := a.ovlTracks(); return o.hover || o.focused || o.menuOpen.Get() || o.popped }
	b := mui.ButtonBase().Label("Stream controls").Description(func() string { return a.keyLabel(HotkeyStreamMenu) }).
		Expanded(o.menuOpen).Style(style.Position(style.Absolute), style.Align(style.Center), style.Justify(style.Center),
		style.Cursor(style.CursorPointer), style.BorderWidth(1),
		style.Dynamic(func() style.Attr {
			o := a.ovlTracks()
			size, radius, margin := float32(btnSize), float32(12), float32(0)
			look := style.Of(style.Background(theme.HUDGlassIdle), style.BorderColor(theme.HUDEdge),
				style.Shadow(style.BoxShadow{Y: 10, Blur: 28, Color: style.RGBA(0, 0, 0, 0.45)}))
			switch {
			case o.dragging:
				size, radius, margin = btnDragSize, 13, -2
				look = style.Of(style.Background(theme.HUDGlass), style.BorderColor(theme.RoleText.Alpha(0.22)),
					style.Shadow(style.BoxShadow{Y: 20, Blur: 48, Color: style.RGBA(0, 0, 0, 0.60)}))
			case lit():
				look = style.Of(style.Background(theme.HUDGlass), style.BorderColor(theme.HUDEdgeLit),
					style.Shadow(style.BoxShadow{Y: 16, Blur: 40, Color: theme.FloatShadow}))
			}
			return style.Of(style.Left(o.btn.X), style.Top(o.btn.Y), style.Width(size), style.Height(size), style.Radius(radius),
				style.Margin(margin, 0, 0, margin), style.Opacity(o.opacity), look)
		}))
	b.Draggable(offset, mui.DraggableOptions{Bounds: &o.bounds, Rigid: true, Snap: o.snap, Dragging: dragging, Shown: shown,
		OnDragEnd: func(mui.Point) { a.release(c.Now()) },
		OnSettle: func(at mui.Point) {
			o.gliding = false
			if at != (mui.Point{}) && o.dock == DockNone {
				o.btn = mui.Point{X: o.btn.X + at.X, Y: o.btn.Y + at.Y}
				bb := btnBounds(o.vw, o.vh)
				o.btnAt = placementAt(clampPoint(o.btn, bb), btnSize, btnSize, o.vw, o.vh, bb, btnInset)
				o.fold++
			}
			o.off = mui.Point{}
			a.ovlStep()
		}})
	b.OnHover(func(in bool) { o.hover = in; a.ovlStep() })
	b.OnFocus(func(on bool) { o.focused = on; a.ovlStep() })
	b.OnPress(func(down bool) { o.pressed = down; a.ovlStep() })
	b.OnClick(func() {
		o.menuOpen.Set(!o.menuOpen.Peek())
		a.ovlStep()
	})
	mui.Watch(dragging.Get, func(on, was bool) {
		if on == was {
			return
		}
		o.dragging = on
		if !on {
			o.target = DockNone
		}
		a.ovlStep()
	})
	mui.Watch(shown.Get, func(p, was mui.Point) {
		if p == was {
			return
		}
		o.off = p
		if o.dragging {
			o.target, o.targetFrac = dockCandidate(o.btn.X+p.X+btnSize/2, o.btn.Y+p.Y+btnSize/2, o.vw, o.vh, o.target)
		}
		a.ovlStep()
	})
	b.Children(func() {
		mui.Image(theme.Mark).Style(style.Dynamic(func() style.Attr {
			o := a.ovlTracks()
			w, h, op := float32(13), float32(20), float32(1)
			if o.dragging {
				w, h = 14, 22
			}
			if !o.hover && !o.focused && !o.dragging && !o.menuOpen.Get() {
				op = markIdleOpacity
			}
			return style.Of(style.Width(w), style.Height(h), style.Opacity(op))
		}))
	})
	a.buttonTip(b)
}

// release docks the button where snap said, melting it into the edge, or
// leaves it floating to glide to rest.
func (a *App) release(now time.Time) {
	o := &a.ovl
	if !o.released {
		return
	}
	o.released = false
	from := mui.Rect{X: o.btn.X + o.off.X, Y: o.btn.Y + o.off.Y, W: btnSize, H: btnSize}
	if o.releaseDock == DockNone {
		o.dock, o.popped, o.gliding = DockNone, false, true
		a.ovlStep()
		return
	}
	o.dock, o.dockFrac, o.popped = o.releaseDock, o.releaseFrac, false
	o.off, o.gliding = mui.Point{}, false
	tab, _, _ := o.dockGeom()
	o.morph = tween{from: from, to: tab, at: now, dur: a.motion(meltTime)}
	o.menuOpen.Set(false)
	a.ovlStep()
}

// morphBox draws the button on its way between bubble and tab.
func (a *App) morphBox() {
	c := a.ovlC
	r := func() mui.Rect { return a.ovlTracks().morph.rect(c.Now()) }
	mui.Box().IgnoreInput(true).Style(style.Position(style.Absolute), style.Background(theme.HUDGlass), style.Align(style.Center),
		style.Justify(style.Center), style.Dynamic(func() style.Attr {
			m := r()
			return style.Of(style.Left(m.X), style.Top(m.Y), style.Width(m.W), style.Height(m.H), style.Radius(min(m.W, m.H)/4))
		})).Children(func() { emberSlice(r) })
}

// emberSlice is the 2 x 16 ember bar the docked tab carries, across the
// tab's short side.
func emberSlice(r func() mui.Rect) {
	mui.Box().Style(style.Radius(1), style.Background(theme.RoleAccent), style.Dynamic(func() style.Attr {
		w, h := float32(2), float32(16)
		box := r()
		if box.W > box.H {
			w, h = h, w
		}
		return style.Of(style.Width(min(w, box.W)), style.Height(min(h, box.H)))
	}))
}

// dockTab is the button melted into its edge: 8 px of glass carrying the
// ember slice, rounded on its inner corners.
func (a *App) dockTab() {
	tab := func() mui.Rect { t, _, _ := a.ovlTracks().dockGeom(); return t }
	mui.Box().IgnoreInput(true).Style(style.Position(style.Absolute), style.Background(theme.HUDGlassTab),
		style.Shadow(style.BoxShadow{Y: 4, Blur: 14, Color: style.RGBA(0, 0, 0, 0.35)}), style.Align(style.Center), style.Justify(style.Center),
		style.Dynamic(func() style.Attr {
			t := tab()
			var radius style.Attr
			switch a.ovlTracks().dock {
			case DockLeft:
				radius = style.Radius(0, 6, 6, 0)
			case DockRight:
				radius = style.Radius(6, 0, 0, 6)
			case DockTop:
				radius = style.Radius(0, 0, 6, 6)
			default:
				radius = style.Radius(6, 6, 0, 0)
			}
			return style.Of(style.Left(t.X), style.Top(t.Y), style.Width(t.W), style.Height(t.H), radius)
		})).Children(func() { emberSlice(tab) })
}

// traceLine is the 1 px ember line left on the edge behind a popped-out
// button.
func (a *App) traceLine() {
	mui.Box().IgnoreInput(true).Style(style.Position(style.Absolute), style.Background(theme.HUDTrace), style.Dynamic(func() style.Attr {
		o := a.ovlTracks()
		r, _, _ := o.dockGeom()
		switch o.dock {
		case DockLeft:
			r.W = 1
		case DockRight:
			r.X, r.W = r.X+r.W-1, 1
		case DockTop:
			r.H = 1
		case DockBottom:
			r.Y, r.H = r.Y+r.H-1, 1
		}
		return style.Of(style.Left(r.X), style.Top(r.Y), style.Width(r.W), style.Height(r.H))
	}))
}

// targetGeom is where the dock target draws: the ember lip on the edge,
// the wash from it, and the tab the button would melt into, level with
// the button, with the wash's angle.
func (o *overlay) targetGeom() (lip, wash, tab mui.Rect, angle float32) {
	const lipLong, glow = 124, 88
	tab, _, _ = dockRects(o.target, o.targetFrac, o.vw, o.vh)
	lip, wash = tab, tab
	angle = 90
	switch o.target {
	case DockLeft, DockRight:
		lip.Y, lip.W, lip.H = tab.Y+tab.H/2-lipLong/2, 3, lipLong
		wash.Y, wash.W, wash.H = lip.Y, glow, lipLong
		if o.target == DockRight {
			lip.X, wash.X, angle = o.vw-3, o.vw-glow, 270
		}
	default:
		lip.X, lip.W, lip.H = tab.X+tab.W/2-lipLong/2, lipLong, 3
		wash.X, wash.W, wash.H, angle = lip.X, lipLong, glow, 180
		if o.target == DockBottom {
			lip.Y, wash.Y, angle = o.vh-3, o.vh-glow, 0
		}
	}
	return lip, wash, tab, angle
}

// rectStyle places an absolute box on the rect r picks of the overlay.
func (a *App) rectStyle(r func(o *overlay) mui.Rect) style.Attr {
	return style.Of(style.Position(style.Absolute), style.Dynamic(func() style.Attr {
		b := r(a.ovlTracks())
		return style.Of(style.Left(b.X), style.Top(b.Y), style.Width(b.W), style.Height(b.H))
	}))
}

// dockTarget lights the edge the dragged button docks to if let go where
// it is: an ember lip, a wash from the edge, and the tab it would melt
// into, level with the button.
func (a *App) dockTarget() {
	wash := mui.Box().IgnoreInput(true).Style(a.rectStyle(func(o *overlay) mui.Rect { _, w, _, _ := o.targetGeom(); return w }))
	wash.Draw(func(p *mui.Painter, r mui.Rect) {
		_, _, _, angle := a.ovl.targetGeom()
		p.FillGradient(r, mui.LinearGradient{From: theme.HUDDockGlow, To: theme.HUDDockGlow.Alpha(0), Angle: angle}, 0)
	})
	repaintOn(wash, func() { a.ovlTracks() })
	mui.Box().IgnoreInput(true).Style(style.Radius(2), style.Background(theme.RoleAccent),
		a.rectStyle(func(o *overlay) mui.Rect { l, _, _, _ := o.targetGeom(); return l }))
	mui.Box().IgnoreInput(true).Label("Dock target").Style(style.Radius(3), style.Background(theme.RoleAccent.Alpha(0.38)),
		a.rectStyle(func(o *overlay) mui.Rect { _, _, t, _ := o.targetGeom(); return t }))
}

// tipBody is the tip naming the button and its key.
func (a *App) tipBody() {
	mui.Row().Style(style.Align(style.Center), style.Gap(theme.Space2)).Children(func() {
		mui.Text("Stream controls").Style(style.Font(theme.FontUI), style.FontSize(theme.TextCaption+1), style.TextColor(theme.RoleText),
			style.SingleLine(true))
		k := func() string { return a.keyLabel(HotkeyStreamMenu) }
		mui.Show(func() bool { return k() != "" }, func() { badge(k) })
	})
}

// tipLook is the tip's panel.
func tipLook() style.Attr {
	return style.Of(style.Padding(theme.Space1+1, theme.Space2+2), style.Radius(theme.RadiusSm), style.Background(theme.RoleRaised),
		style.BorderWidth(1), style.BorderColor(theme.RoleBorderStrong), style.Shadow(style.BoxShadow{Y: 16, Blur: 40, Color: theme.FloatShadow}))
}

// buttonTip names the button and its key: on hover, at once on keyboard
// focus, and for a while on the first stream ever.
func (a *App) buttonTip(b mui.Element) {
	c := a.ovlC
	quiet := func() bool { o := a.ovlTracks(); return o.menuOpen.Get() || o.dragging }
	mui.TooltipBase(b, func() string {
		if quiet() {
			return ""
		}
		return "Stream controls"
	}, func(tip mui.Element) {
		tip.Style(tipLook()).IgnoreInput(true).Children(a.tipBody)
	})
	mui.Show(func() bool { return !quiet() && c.Now().Before(a.ovlTracks().tipUntil) }, func() {
		mui.DynamicOn(func() bool { return a.ovlTracks().menuOpensLeft() }, func(left bool) {
			side := mui.SideRight
			if left {
				side = mui.SideLeft
			}
			mui.AttachTo(b, mui.Placement{Side: side, Offset: theme.Space2}, func(panel mui.Element) {
				panel.Style(tipLook()).IgnoreInput(true).Children(a.tipBody)
			})
		})
	})
}

// badge is a shortcut's keys in a hairline box.
func badge[V mui.StringValue](keys V) mui.Element {
	return mui.Row().Style(style.Height(18), style.PaddingX(5), style.Align(style.Center), style.Radius(3), style.BorderWidth(1),
		style.BorderColor(theme.RoleBorder)).Children(func() {
		mui.Text(keys).Style(style.Font(theme.FontMono), style.FontSize(theme.TextMini), style.TextColor(theme.RoleText3), style.SingleLine(true))
	})
}

// toastView shows the toast, if one is due, for a moment. It never takes
// the pointer.
func (a *App) toastView() {
	c := a.ovlC
	t := func() toast { return a.ovlTracks().toast }
	due := func() bool {
		tt := t()
		return !a.ovl.paused && !a.ovl.reconnecting && !tt.at.IsZero() && c.Now().Sub(tt.at) < toastIn+toastHold+toastOut
	}
	mui.Show(due, func() {
		opacity := func() float32 {
			el := c.Now().Sub(t().at)
			switch {
			case c.Preferences().ReduceMotion:
				return 1
			case el < toastIn:
				return float32(el) / float32(toastIn)
			case el > toastIn+toastHold:
				return max(1-float32(el-toastIn-toastHold)/float32(toastOut), 0)
			}
			return 1
		}
		note := func(text func() string) {
			mui.Show(func() bool { return text() != "" }, func() {
				mui.Text(text).Style(style.Font(theme.FontUI), style.FontSize(theme.TextCaption+1), style.TextColor(theme.RoleText3), style.SingleLine(true))
			})
		}
		key := func() string { return a.keyLabel(t().key) }
		keyed := func() bool { return t().key == "" || key() != "" }
		mui.Row().IgnoreInput(true).Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Top(26), style.Justify(style.Center)).Children(func() {
			mui.Row().IgnoreInput(true).Label(func() string { return t().title }).Style(style.Height(36), style.Padding(0, 14), style.Gap(9),
				style.Align(style.Center), style.Radius(theme.RadiusPill), style.Background(theme.HUDGlass), style.BorderWidth(1),
				style.BorderColor(theme.HUDEdge), style.Shadow(style.BoxShadow{Y: 16, Blur: 40, Color: theme.FloatShadow}),
				style.Opacity(func() float32 { a.ovlTracks(); return opacity() })).Children(func() {
				mui.Image(theme.Mark).Style(style.Width(10), style.Height(15), style.Opacity(0.8))
				mui.Box().Style(style.Width(1), style.Height(16), style.Background(theme.RoleText.Alpha(0.12)))
				mui.Text(func() string { return t().title }).Style(style.Font(theme.FontUI), style.FontSize(theme.TextBody), style.FontWeight(500),
					style.TextColor(theme.RoleText), style.SingleLine(true))
				menuKey := func() string { return a.keyLabel(HotkeyStreamMenu) }
				mui.Show(func() bool { return t().key == HotkeyCursorLock && t().title == "Cursor locked" && menuKey() != "" }, func() { badge(menuKey); note(func() string { return "for menu" }) })
				note(func() string {
					if !keyed() {
						return ""
					}
					return t().lead
				})
				mui.Show(func() bool { return key() != "" }, func() {
					mui.Row().Style(style.Height(18), style.PaddingX(5), style.Align(style.Center), style.Radius(3), style.BorderWidth(1),
						style.BorderColor(theme.RoleBorderStrong)).Children(func() {
						mui.Text(key).Style(style.Font(theme.FontMono), style.FontSize(theme.TextMini), style.TextColor(theme.RoleText2), style.SingleLine(true))
					})
				})
				note(func() string {
					if !keyed() {
						return ""
					}
					return t().tail
				})
			})
		})
	})
}

// ShowDisplayNotice says title over the stream, with how to move it to
// another host display. Call it on the main thread.
func (a *App) ShowDisplayNotice(title string) {
	a.showToast(toast{title: title, lead: "switch with", key: HotkeySwitchDisplay, tail: "or the stream menu"})
	a.Notify()
}

func (a *App) showToast(t toast) {
	t.at = a.ovlNow()
	a.ovl.toast = t
}

// chordsKey is the stream's hotkeys, as a key for what to bind again.
func (a *App) chordsKey() string {
	a.tracks()
	var b strings.Builder
	for _, h := range a.backend.Hotkeys() {
		if !h.Global {
			b.WriteString(string(h.Action) + "=" + h.Chord + "\x00")
		}
	}
	return b.String()
}

// overlayShortcuts are the stream's hotkeys, as the user bound them,
// which work while the overlay is hidden.
func (a *App) overlayShortcuts() {
	mui.DynamicOn(a.chordsKey, func(string) {
		for _, h := range a.backend.Hotkeys() {
			fn := a.streamAction(h.Action)
			if mods, key, ok := muiChord(h.Chord); ok && fn != nil && !h.Global {
				mui.Shortcut(mods, key, func() {
					if a.goos == "windows" && mods&(mui.Ctrl|mui.Alt) == mui.Ctrl|mui.Alt {
						codes := mui.Untrack(a.ovlC.CodesDown)
						if slices.Contains(codes, mui.CodeAltRight) && slices.Contains(codes, mui.CodeControlLeft) {
							return
						}
					}
					if (a.ovl.reconnecting || a.ovl.fileDrop) && h.Action != HotkeyDisconnect {
						return
					}
					fn()
					a.ovlStep()
				})
			}
		}
	})
}

// streamAction is what a stream hotkey does, nil for a host's.
func (a *App) streamAction(action HotkeyAction) func() {
	switch action {
	case HotkeyStreamMenu:
		return func() {
			o := &a.ovl
			if o.hidden {
				o.hidden = false
				o.menuOpen.Set(true)
				return
			}
			o.menuOpen.Set(!o.menuOpen.Peek())
		}
	case HotkeyHideButton:
		return a.toggleHidden
	case HotkeyCycleHUD:
		return func() {
			o := &a.ovl
			o.hidden = false
			o.metrics.cycle(o.vh)
		}
	case HotkeyMetrics:
		return func() {
			o := &a.ovl
			o.hidden = false
			o.metrics.toggle(o.vh)
		}
	case HotkeyMicrophone:
		return func() { go a.ToggleMic() }
	case HotkeyFullscreen:
		return a.toggleFullscreen
	case HotkeyImmersive:
		return func() {
			s := a.backend.Settings()
			before := s
			s.SystemKeysCapture = !s.SystemKeysCapture
			a.saveSettings(before, s)
		}
	case HotkeyCursorLock:
		return a.toggleCursorLock
	case HotkeySwitchDisplay:
		return func() {
			if err := a.backend.SwitchDisplay(); err != nil {
				a.showToast(toast{title: "Display not switched", tail: err.Error()})
			}
		}
	case HotkeyCtrlAltDel:
		return func() {
			a.backend.SendCtrlAltDel()
			a.showToast(toast{title: "Ctrl+Alt+Del sent"})
		}
	case HotkeyKeyframe:
		return func() {
			a.backend.RequestKeyframe()
			a.showToast(toast{title: "Keyframe requested"})
		}
	case HotkeyDisconnect:
		return a.disconnect
	}
	return nil
}

// toggleCursorLock locks the mouse to the stream, or releases it, and
// says how to undo it.
func (a *App) toggleCursorLock() {
	if a.cursor == nil {
		return
	}
	on := !a.cursor.CursorLocked()
	a.cursor.SetCursorLocked(on)
	if on && !a.cursor.CursorLocked() {
		return
	}
	a.ovl.cursorLocked, a.ovl.cursorTold = on, true
	if on {
		a.showToast(toast{title: "Cursor locked", key: HotkeyCursorLock, tail: "to release"})
	} else {
		a.showToast(toast{title: "Cursor released", key: HotkeyCursorLock, tail: "or click the stream to lock"})
	}
	a.ovlStep()
}

// pollHooks asks the client's hooks what they cannot tell: whether a game
// locked the mouse, whether the system keys can be captured, whether the
// window left full screen. It reports whether the overlay changed.
func (a *App) pollHooks() bool {
	a.watchStreamFullscreen()
	changed := a.watchCapture()
	return a.watchCursorLock() || a.watchSystemKeys() || changed
}

// watchCursorLock says, the first time a stream's game locks the mouse,
// how to release it.
func (a *App) watchCursorLock() bool {
	if a.cursor == nil {
		return false
	}
	o := &a.ovl
	on := a.cursor.CursorLocked()
	told := false
	if on && !o.cursorLocked && !o.cursorTold {
		o.cursorTold, told = true, true
		a.showToast(toast{title: "Cursor locked", key: HotkeyCursorLock, tail: "to release"})
	}
	changed := on != o.cursorLocked
	o.cursorLocked = on
	return told || changed
}

// watchSystemKeys says, once for each new reason, that immersive mode
// cannot capture the system's keys and what to do about it.
func (a *App) watchSystemKeys() bool {
	if a.sysKeys == nil {
		return false
	}
	p := a.sysKeys.SystemKeysProblem()
	if p == a.ovl.sysKeysTold {
		return false
	}
	if p != "" {
		a.showToast(toast{title: "System keys stay on this " + machineWord(a.goos), tail: p})
	}
	a.ovl.sysKeysTold = p
	return true
}

// noteMenu frees the mouse while the stream's menu is open.
func (a *App) noteMenu(open bool) {
	if a.cursor != nil {
		a.cursor.SetMenuOpen(open)
		a.watchCapture()
	}
}

// toggleHidden hides the whole overlay, or brings it back; hiding shows
// the toast that says how to bring it back.
func (a *App) toggleHidden() {
	o := &a.ovl
	o.hidden = !o.hidden
	o.menuOpen.Set(false)
	o.toast = toast{}
	if o.hidden {
		a.showToast(toast{title: "Overlay hidden", lead: "press", key: HotkeyHideButton, tail: "to show"})
	}
	a.ovlStep()
}

func (a *App) toggleFullscreen() {
	if a.window != nil {
		a.setStreamFullscreen(!a.window.Fullscreen())
	}
}

// noteOverlay tells OnOverlayChange's callback when what the overlay
// draws over the stream changes: whether it draws, and its resting shapes.
func (a *App) noteOverlay(shown bool, rest *OverlayRest) {
	a.mu.Lock()
	changed := shown != a.overlayShown || !rest.equal(a.overlayRest)
	a.overlayShown, a.overlayRest = shown, rest
	cb := a.onOverlay
	a.mu.Unlock()
	if changed && cb != nil {
		cb(OverlayState{Shown: shown, Rest: rest})
	}
}

// RefreshCapture updates hit testing in the same frame as a native hold.
func (a *App) RefreshCapture() {
	if a.watchCapture() {
		a.ovlStep()
	}
}

func (a *App) watchCapture() bool {
	o := &a.ovl
	c, ok := a.cursor.(interface {
		CursorRelative() bool
		CursorPaused() bool
		CursorBounds() mui.Rect
	})
	if !ok {
		return false
	}
	relative, paused, clip := c.CursorRelative(), c.CursorPaused(), c.CursorBounds()
	if relative == o.relative && paused == o.paused && clip == o.clip {
		return false
	}
	if paused || o.paused {
		o.toast = toast{}
	}
	o.relative, o.paused, o.clip = relative, paused, clip
	return true
}

// SetReconnecting takes ownership on the stream window's UI thread.
func (a *App) SetReconnecting(on bool) {
	if a.ovl.reconnecting != on {
		a.ovl.reconnecting = on
		a.ovlStep()
	}
}
