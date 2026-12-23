package main

import (
	"math"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/gpusurface"
	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
	"github.com/planckdotgg/planck/internal/ui"
	"github.com/planckdotgg/planck/pkg/input"
	"github.com/planckdotgg/planck/pkg/inputtrace"
)

// inputForwarder turns what the stream view sees, the keys held and the
// pointer over it, into input events for the host. It runs in the view's
// build, on the main thread.
type inputForwarder struct {
	fileDrag                  func(bool)
	fileDrop                  func([]string)
	syncInput, captureChanged func()
	overlay, suspended        bool
	blocked                   []mui.KeyCode
	physical                  func() []mui.KeyCode

	send func(input.Event)
	// picture draws the frames in the view, where the surface has the UI
	// draw them (Linux picture mode); nil draws nothing.
	picture func()
	// video is the size of the picture shown and of the drawable it shows
	// in, in pixels; nil, or zeros, map the pointer over the whole view.
	video func() (fw, fh, dw, dh int)
	// lock holds the pointer while the mouse is locked to the stream; nil
	// leaves it free.
	lock *pointerLock
	// sys is immersive mode, whose hook takes the keyboard over while it
	// captures; nil leaves the keyboard here.
	sys *systemKeys
	// local are the chords never sent to the host.
	local *localKeys
	// dock keeps the Dock off the stream; nil leaves it be.
	dock *dockGuard
	// fullscreen reports whether the stream's window is in full screen;
	// nil is never.
	fullscreen func() bool

	// keys are the keys down on the host, as HID usages, and mods its
	// modifiers; kept are the keys held that stay on this device until
	// they go up. held and next are scratch.
	keys, kept, held, next []uint16
	mods                   uint8
	// named are the keys held as the layout names them, as the last frame
	// found them.
	named []mui.Key
	// over is whether the host has the pointer's position x, y.
	over bool
	// px, py is where the pointer was last over the view, pOver whether
	// that is inside it, and hovered whether the view, not what is over
	// it, has the pointer.
	px, py         float32
	pOver, hovered bool
	// noCursor hides the UI's cursor over the view.
	noCursor *mui.Signal[bool]
	x, y     uint16
	// relative is whether the last frame found the pointer held relative,
	// which moves the host's cursor where no place sent says.
	relative bool
	// relMoves is the lock's count of relative moves sent, as the last
	// frame found it.
	relMoves uint32
	warp     warpPin
	// now is the clock warp pins keep; nil is time.Now.
	now func() time.Time
	// btnSys tells what MyGo does not of the buttons; nil takes MyGo's
	// buttons 0, 1 and 2 as left, right and middle, and its releases alone.
	btnSys     buttonSys
	btnStarted bool
	// notify asks for a frame, from any goroutine.
	notify func()
	// edges are the presses and releases come since the last frame; a side
	// button's may come from another thread.
	edgeMu            sync.Mutex
	edges, edgesSpare []buttonEdge
	// buttons are the buttons down on the host, as 1<<Button: only a press
	// begun on the picture goes to the host.
	buttons uint8
	// live is whether the stream view takes side buttons' presses.
	live atomic.Bool
	// sideIn is whether the last frame found a side press would go to the
	// host, as for one come since.
	sideIn atomic.Bool
	// bw and bh are the view's size; wx and wy the scrolling not sent
	// yet, under a wheel unit.
	bw, bh, wx, wy float32

	// meta is the stream window for the input trace's session_meta; nil
	// tells nothing of it. lastMeta and lastFrame are what the trace
	// last wrote of them.
	meta      func() windowMeta
	lastMeta  sessionMeta
	metaEpoch uint32
	lastFrame frameKey
}

// buttonSys is what the system tells of the mouse's buttons that MyGo does
// not. MyGo follows one press at a time, the button pressed last, so the
// forwarder takes each button's press and release as it comes instead.
type buttonSys interface {
	// start runs once, on the main thread, as the stream view first builds.
	start()
	// other is the host's button for the press or release of MyGo's button
	// 2 being delivered, which on macOS is any button past the right; ok
	// is false for one the host has not.
	other() (b input.Button, ok bool)
	// down reports whether b is down now.
	down(b input.Button) bool
}

// buttonEdge is a press, begun on the picture or not (in), or a release.
// at tells x, y, in the view's DIPs, is where it came. A side press from
// raw input knows no place: in is what the frame before it found, and the
// frame that sends it finds where the pointer is. cancel lets go of every
// button.
type buttonEdge struct {
	b                          input.Button
	down, in, side, at, cancel bool
	x, y                       float32
}

// warpPin is the lock's warp number n, to x, y in the view, made at at,
// taken while on and MyGo still has the pointer at myX, myY, where it had
// it then; lastX, lastY is where MyGo had it at the frame before.
type warpPin struct {
	n                            uint32
	on                           bool
	myX, myY, x, y, lastX, lastY float32
	at                           time.Time
}

// framePointer is where the frame finds the pointer, on the host's
// picture, where ok.
type framePointer struct {
	x, y uint16
	ok   bool
}

// view builds the stream's input surface, which fills the stream view.
// The pointer goes to the host over the picture alone, not over the bars
// beside it, except to carry a press begun on the picture to its edge.
// While the lock holds the pointer relative, its motion goes instead, and
// every press is on the picture. Over the picture, not under the overlay,
// the view asks the UI for no cursor of its own while the lock shows the
// host's there (pointerLock.pictureCursor).
//
// MyGo 1.0 makes the view once. What the view did as each frame built
// it, step does in a frame loop that runs in every frame while the view
// lasts: the system tells of the buttons, the lock and immersive mode
// between events, which only a frame looks at. A frame with nothing
// changed lays out and paints nothing.
func (f *inputForwarder) view() {
	c := mui.Current()
	f.noCursor = mui.NewSignal(false)
	el := mui.Box().Label("Stream").Style(s.Width(s.Fill), s.Height(s.Fill), s.When(f.noCursor, s.Cursor(s.CursorNone)))
	if f.fileDrop != nil && f.fileDrag != nil {
		el.OnFileDragOver(f.fileDrag).OnFileDragMove(func(mui.Point) { f.fileDrag(true) }).OnFileDrop(f.fileDrop)
	}
	f.live.Store(true)
	f.physical = func() []mui.KeyCode { return mui.Untrack(c.CodesDown) }
	mui.OnCleanup(func() { f.physical = nil; f.noCursor = nil })
	mui.OnFrame(func(mui.Frame) bool {
		f.step(c, el)
		return true
	})
	// Taking presses, the view gets the releases of the button pressed
	// last wherever the pointer goes; the observer gets those over it.
	el.OnPointer(func(ev mui.PointerEvent) {
		f.pointerAt(ev.X, ev.Y, el)
		if ev.Kind == mui.PointerRelease || ev.Kind == mui.PointerCancel {
			f.observe(mui.InputEvent{Kind: mui.InputPointerUp, Button: ev.Button, X: ev.X, Y: ev.Y, Canceled: ev.Kind == mui.PointerCancel})
		}
	})
	el.ObserveInput(f.observe)
	el.OnPointerMove(func(x, y float32) { f.pointerAt(x, y, el) })
	el.OnHover(func(in bool) { f.hovered = in })
	el.OnScroll(func(ev mui.ScrollEvent) bool { return f.scroll(ev.X, ev.Y, ev.DX, ev.DY) })
	if f.picture != nil {
		el.Children(f.picture)
	}
}

// pointerAt keeps where the pointer is over the view el, at x, y in its
// box.
func (f *inputForwarder) pointerAt(x, y float32, el mui.Element) {
	b := el.Bounds()
	f.px, f.py = x, y
	f.pOver = x >= 0 && y >= 0 && x <= b.W && y <= b.H
}

// step sends what changed since the last frame: the keys, the buttons and
// the pointer.
func (f *inputForwarder) step(c *mui.Context, el mui.Element) {
	if f.btnSys != nil && !f.btnStarted {
		f.btnSys.start()
		f.btnStarted = true
	}
	active := c.WindowActive().Peek() && !f.suspended
	f.keysFrame(mui.Untrack(c.CodesDown), mui.Untrack(c.KeysDown), active)
	x, y, over := f.px, f.py, f.pOver
	rawX, rawY, rawOver := x, y, over
	hovered := f.hovered
	b := el.Bounds()
	f.bw, f.bh = b.W, b.H
	fw, fh, dw, dh := f.videoSize()
	relative := false
	noCursor := false
	if f.lock != nil {
		pic := pictureRect(b.W, b.H, fw, fh, dw, dh)
		pic.X, pic.Y = pic.X+b.X, pic.Y+b.Y
		f.lock.setFullScreen(f.fullscreen != nil && f.fullscreen())
		f.lock.frame(active, pic)
		relative = f.owner(active) == gameRelative
		x, y, over = f.warped(x, y, over, b.X, b.Y)
		if moves := f.lock.relativeMoves(); f.relative && !relative || moves != f.relMoves {
			f.over = false
			f.relMoves = moves
		}
		f.relative = relative
		onPic := over && hovered && b.W > 0 && b.H > 0 && onPicture(x, y, b.W, b.H, fw, fh, dw, dh)
		noCursor = f.lock.pictureCursor(onPic) != cursorLocal
	}
	f.noCursor.Set(noCursor)
	if f.captureChanged != nil {
		f.captureChanged()
	}
	if !active {
		f.buttonsFrame(false, false, false, framePointer{})
		f.dock.release()
		f.over = false
	}
	if f.owner(active) < gameAbsolute {
		return
	}
	f.dock.sync(active, f.lock != nil && f.lock.held() != pointerFree)
	in := relative
	var at framePointer
	if over && b.W > 0 && b.H > 0 && !relative {
		in = onPicture(x, y, b.W, b.H, fw, fh, dw, dh)
		at.x, at.y = mapPointer(x, y, b.W, b.H, fw, fh, dw, dh)
		at.ok = true
	}
	reaches := over && hovered && x >= 0 && y >= 0 && x <= b.W && y <= b.H
	held := f.buttons
	f.buttonsFrame(active, active && (relative || in && reaches), !relative, at)
	if !relative && f.owner(active) == gameRelative {
		if f.captureChanged != nil {
			f.captureChanged()
		}
		return
	}
	sent := false
	if at.ok && (in || held|f.buttons != 0) {
		sent = f.moveAbs(at.x, at.y)
	}
	if itrace.On() {
		f.traceMeta(traceArea{b.X, b.Y, b.W, b.H}, fw, fh, dw, dh, active, relative)
		f.traceFrame(rawX, rawY, rawOver, relative, b.W > 0 && b.H > 0, at, in || held|f.buttons != 0, sent)
	}
	f.over = in || (over && held|f.buttons != 0)
}

// warpPinSlop is how far, in DIPs, from where MyGo had the pointer at a
// warp an event it reports may be and still be one from before the warp:
// the cursor relative mode held stays within a point of its place. Those
// events come within warpPinWindow of the warp; after it, any change of
// MyGo's place from the frame before is the mouse's.
const (
	warpPinSlop   = 2
	warpPinWindow = 100 * time.Millisecond
)

// warped is where the pointer is, x, y and over as MyGo has it in a view
// at bx, by: no system tells MyGo of a warp, so after the lock's last
// warp the pointer is where the warp put it until MyGo's place moves off
// where it had it then. A warp to within warpPinSlop of that place pins
// nothing: MyGo's place is the warp's, near enough, and a stale event
// there is no move away.
func (f *inputForwarder) warped(x, y float32, over bool, bx, by float32) (float32, float32, bool) {
	now := f.clock()
	if n, wx, wy := f.lock.lastWarp(); n != f.warp.n {
		tx, ty := wx-bx, wy-by
		f.warp = warpPin{n: n, on: !within(x, y, tx, ty, warpPinSlop), myX: x, myY: y, x: tx, y: ty, lastX: x, lastY: y, at: now}
	}
	if !f.warp.on {
		return x, y, over
	}
	stale := within(x, y, f.warp.myX, f.warp.myY, warpPinSlop)
	if now.Sub(f.warp.at) > warpPinWindow {
		stale = x == f.warp.lastX && y == f.warp.lastY
	}
	if !stale {
		f.warp.on = false
		return x, y, over
	}
	f.warp.lastX, f.warp.lastY = x, y
	return f.warp.x, f.warp.y, true
}

// within reports whether x, y is within d of bx, by on both axes.
func within(x, y, bx, by, d float32) bool {
	return math.Abs(float64(x-bx)) <= float64(d) && math.Abs(float64(y-by)) <= float64(d)
}

func (f *inputForwarder) clock() time.Time {
	if f.now != nil {
		return f.now()
	}
	return time.Now()
}

// moveAbs puts the host's pointer at x, y, unless it is there, and
// reports whether it sent the move.
func (f *inputForwarder) moveAbs(x, y uint16) bool {
	sent := !f.over || x != f.x || y != f.y
	if sent {
		f.send(input.Event{Type: input.TypeMouseMoveAbs, MouseAbs: input.MouseMoveAbs{X: x, Y: y}})
	}
	f.x, f.y, f.over = x, y, true
	return sent
}

// observe queues each button's press over the view, and its release, with
// where it came, for the frame to send in order. A canceled release, the
// system taking the press, lets go of every button: MyGo gives one release
// of the lot.
func (f *inputForwarder) observe(ev mui.InputEvent) {
	if f.owner(true) < gameAbsolute {
		return
	}
	if ev.Kind != mui.InputPointerDown && ev.Kind != mui.InputPointerUp {
		return
	}
	if ev.Kind == mui.InputPointerUp && ev.Canceled {
		f.queue(buttonEdge{cancel: true})
		return
	}
	b, ok := f.hostButton(ev.Button)
	if !ok {
		return
	}
	e := buttonEdge{b: b, down: ev.Kind == mui.InputPointerDown, at: true, x: ev.X, y: ev.Y}
	if e.down {
		fw, fh, dw, dh := f.videoSize()
		e.in = f.lock != nil && f.lock.held() == pointerRelative ||
			f.bw > 0 && f.bh > 0 && onPicture(ev.X, ev.Y, f.bw, f.bh, fw, fh, dw, dh)
	}
	f.queue(e)
}

// sideButton takes a side button's press or release, which MyGo does not
// report, from any goroutine. Whether a press goes to the host is the
// next frame's to say, once it knows where the pointer is: it goes where
// that frame and the one before it both found the pointer on the picture,
// as the pointer may have crossed the overlay between them.
func (f *inputForwarder) sideButton(b input.Button, down bool) {
	if down && !f.live.Load() {
		return
	}
	f.queue(buttonEdge{b: b, down: down, side: down, in: down && f.sideIn.Load()})
	if f.notify != nil {
		f.notify()
	}
}

func (f *inputForwarder) queue(e buttonEdge) {
	f.edgeMu.Lock()
	f.edges = append(f.edges, e)
	f.edgeMu.Unlock()
}

// hostButton is the host's button for MyGo's button b.
func (f *inputForwarder) hostButton(b int) (input.Button, bool) {
	switch b {
	case 0:
		return input.ButtonLeft, true
	case 1:
		return input.ButtonRight, true
	case 2:
		if f.btnSys != nil {
			return f.btnSys.other()
		}
		return input.ButtonMiddle, true
	}
	return 0, false
}

// buttonsFrame sends the presses and releases queued since the last frame,
// each button on its own and, unless the pointer is held relative (abs
// false), at its place: its own, or the frame's (at). A side press goes
// where sideIn. With the window inactive every button goes up. Otherwise a
// button the system no longer holds goes up, as its release may have come
// where the view does not hear it, off the window or over the overlay,
// even with the pointer back since; one pressed this frame waits for the
// next.
func (f *inputForwarder) buttonsFrame(active, sideIn, abs bool, at framePointer) {
	f.edgeMu.Lock()
	edges := f.edges
	f.edges, f.edgesSpare = f.edgesSpare[:0], edges
	f.edgeMu.Unlock()
	var pressed uint8
	for _, e := range edges {
		bit := uint8(1) << e.b
		switch {
		case e.cancel:
			f.releaseButtons(func(input.Button) bool { return true })
		case e.down && active && f.buttons&bit == 0 && e.in && (!e.side || sideIn):
			if f.lock != nil && f.lock.clickPicture() {
				f.traceDroppedButton(e, "engaged_lock")
				continue
			}
			f.edgeAt(e, abs, at)
			f.buttons |= bit
			pressed |= bit
			f.sendButton(e.b, true)
		case !e.down && f.buttons&bit != 0:
			f.edgeAt(e, abs, at)
			f.buttons &^= bit
			f.sendButton(e.b, false)
		case itrace.On():
			f.traceDroppedButton(e, droppedEdge(e, active, f.buttons&bit != 0, sideIn))
		}
	}
	f.sideIn.Store(sideIn)
	f.releaseButtons(func(b input.Button) bool {
		return !active || f.btnSys != nil && pressed&(1<<b) == 0 && !f.btnSys.down(b)
	})
}

// releaseButtons lets go of the buttons held on the host that up says to.
func (f *inputForwarder) releaseButtons(up func(input.Button) bool) {
	for b := input.ButtonLeft; b <= input.ButtonX2 && f.buttons != 0; b++ {
		bit := uint8(1) << b
		if f.buttons&bit != 0 && up(b) {
			f.buttons &^= bit
			f.sendButton(b, false)
		}
	}
}

// edgeAt puts the host's pointer where e came, before e goes.
func (f *inputForwarder) edgeAt(e buttonEdge, abs bool, at framePointer) {
	switch {
	case !abs:
	case e.at && f.bw > 0 && f.bh > 0:
		fw, fh, dw, dh := f.videoSize()
		f.moveAbs(mapPointer(e.x, e.y, f.bw, f.bh, fw, fh, dw, dh))
	case at.ok:
		f.moveAbs(at.x, at.y)
	}
}

// streamEnded forgets the keys and buttons held, as the host lets go of
// them as the stream ends, and the pointer's place: the next host has
// none, and every warp so far, seen by a frame or not, is the old
// picture's.
func (f *inputForwarder) streamEnded() {
	f.suspended, f.overlay = false, false
	f.blocked = nil
	f.live.Store(false)
	f.dock.release()
	f.edgeMu.Lock()
	f.edges = f.edges[:0]
	f.edgeMu.Unlock()
	f.buttons = 0
	f.keys, f.kept, f.named, f.mods = f.keys[:0], f.kept[:0], f.named[:0], 0
	f.over, f.relative = false, false
	f.lastMeta, f.metaEpoch, f.lastFrame = sessionMeta{}, 0, frameKey{}
	f.warp = warpPin{}
	if f.lock != nil {
		f.warp.n, _, _ = f.lock.lastWarp()
	}
}

func (f *inputForwarder) videoSize() (fw, fh, dw, dh int) {
	if f.video != nil {
		return f.video()
	}
	return 0, 0, 0, 0
}

// wheelDIPs is how far one notch of a mouse wheel scrolls a MyGo view,
// which the host takes as WheelNotch: three lines of 33 DIPs on Windows, a
// line of 40 on macOS.
func wheelDIPs() float32 {
	if runtime.GOOS == "windows" {
		return 99
	}
	return 40
}

// scroll sends the wheel turned over the picture, or anywhere while the
// pointer is held relative; a touchpad's finer scrolling adds up to whole
// units.
func (f *inputForwarder) scroll(px, py, dx, dy float32) bool {
	if f.owner(true) < gameAbsolute {
		return false
	}
	if f.owner(true) != gameRelative {
		fw, fh, dw, dh := f.videoSize()
		if f.bw <= 0 || f.bh <= 0 || !onPicture(px, py, f.bw, f.bh, fw, fh, dw, dh) {
			if itrace.On() {
				inputtrace.Emit(itrace, "client_input", clientInputRec{Event: "wheel", RawDX: float64(dx), RawDY: float64(dy),
					Mode: f.mode().String(), SentKind: "suppressed", Suppress: "off_picture"})
			}
			return false
		}
	}
	k := input.WheelNotch / wheelDIPs()
	f.wx += dx * k
	f.wy -= dy * k
	x, y := whole(float64(f.wx)), whole(float64(f.wy))
	if x != 0 || y != 0 {
		f.wx -= float32(x)
		f.wy -= float32(y)
		f.send(input.Event{Type: input.TypeMouseWheel, Wheel: input.MouseWheel{DX: x, DY: y}})
	}
	if itrace.On() {
		r := clientInputRec{Event: "wheel", RawDX: float64(dx), RawDY: float64(dy), Mode: f.mode().String(), SentKind: "wheel",
			SentDX: int32(x), SentDY: int32(y)}
		if x == 0 && y == 0 {
			r.SentKind, r.Suppress = "suppressed", "under_one_unit"
		}
		inputtrace.Emit(itrace, "client_input", r)
	}
	return true
}

// pictureRect is where the picture sits in a bw x bh view, in its DIPs.
func pictureRect(bw, bh float32, fw, fh, dw, dh int) rect {
	if bw <= 0 || bh <= 0 {
		return rect{}
	}
	if dw <= 0 || dh <= 0 {
		dw, dh = int(bw+0.5), int(bh+0.5)
	}
	rx, ry, w, h := gpusurface.FitRect(fw, fh, dw, dh)
	sx, sy := bw/float32(dw), bh/float32(dh)
	return rect{X: float32(rx) * sx, Y: float32(ry) * sy, W: float32(w) * sx, H: float32(h) * sy}
}

// mapPointer maps a point of a bw x bh view onto 0..65535 across the
// picture: a fw x fh frame shown whole in the view's dw x dh drawable, as
// the surface places it. Over a bar the point clamps to the picture's
// edge.
func mapPointer(x, y, bw, bh float32, fw, fh, dw, dh int) (uint16, uint16) {
	vx, vy, rw, rh := pictureOffset(x, y, bw, bh, fw, fh, dw, dh)
	return normalize(vx, rw), normalize(vy, rh)
}

// onPicture reports whether a point of the view, as mapPointer takes it,
// is on the picture rather than on a bar beside it.
func onPicture(x, y, bw, bh float32, fw, fh, dw, dh int) bool {
	vx, vy, rw, rh := pictureOffset(x, y, bw, bh, fw, fh, dw, dh)
	return vx >= 0 && vx <= rw && vy >= 0 && vy <= rh
}

// pictureOffset is where a point of the view is from the picture's
// top-left corner, and the picture's size, in the drawable's pixels.
func pictureOffset(x, y, bw, bh float32, fw, fh, dw, dh int) (vx, vy, rw, rh float32) {
	if dw <= 0 || dh <= 0 {
		dw, dh = int(bw+0.5), int(bh+0.5)
	}
	px, py := x/bw*float32(dw), y/bh*float32(dh)
	rx, ry, w, h := gpusurface.FitRect(fw, fh, dw, dh)
	return px - float32(rx), py - float32(ry), float32(w), float32(h)
}

// normalize maps a position along a side of length n onto 0..65535.
func normalize(v, n float32) uint16 {
	switch {
	case v <= 0:
		return 0
	case v >= n:
		return 65535
	}
	return uint16(v / n * 65535)
}

func (f *inputForwarder) sendButton(b input.Button, pressed bool) {
	f.send(input.Event{Type: input.TypeMouseButton, Button: input.MouseButton{Button: b, Pressed: pressed}})
	if itrace.On() {
		down := pressed
		inputtrace.Emit(itrace, "client_input", clientInputRec{Event: "button", Mode: f.mode().String(), SentKind: "button",
			Button: buttonName(b), Pressed: &down, SentX: f.x, SentY: f.y})
	}
}

// keysFrame sends the keyboard's changes: codes are the keys held by
// position and keys as the layout names them. While immersive mode's hook
// has the keyboard, or the window does not, the keys sent so far go up,
// and the hook sends every key until it lets go.
func (f *inputForwarder) keysFrame(codes []mui.KeyCode, keys []mui.Key, active bool) {
	owner := f.owner(active)
	if owner == localOverlay {
		f.blocked = append(f.blocked[:0], codes...)
	} else if owner >= gameAbsolute {
		f.blocked = slices.DeleteFunc(f.blocked, func(k mui.KeyCode) bool { return !slices.Contains(codes, k) })
	}
	if f.sys != nil && !f.sys.capturing() && owner >= gameAbsolute {
		f.sys.block(f.blocked)
	}
	if f.sys != nil && f.sys.frame(owner >= gameAbsolute) || owner < gameAbsolute {
		codes, keys = nil, nil
	}
	f.held = f.held[:0]
	for _, c := range codes {
		if !slices.Contains(f.blocked, c) {
			f.held = append(f.held, uint16(c))
		}
	}
	f.keyboard(f.held, keys)
}

// keyboard sends the keys held, as HID usages, that changed since the last
// frame: modifiers first going down, as they were pressed, and last coming
// up. A key pressed with a local chord's modifiers stays on this device
// when the chord names its position, or the key the layout types there
// (keys), as the window's shortcuts take it: a chord's key pressed by the
// layout keeps one key pressed in the same frame, as keys tells no
// position.
func (f *inputForwarder) keyboard(held []uint16, keys []mui.Key) {
	var mods uint8
	for _, u := range held {
		mods |= modifierBit(u)
	}
	for _, u := range held {
		if bit := modifierBit(u); bit != 0 && f.mods&bit == 0 {
			f.mods |= bit
			f.key(u, true, f.mods)
		}
	}
	chord := chordModifiers(mods)
	windowsAltGr := runtime.GOOS == "windows" && altGr(mods)
	layoutLocal := !windowsAltGr && slices.ContainsFunc(keys, func(k mui.Key) bool {
		u, ok := hidUsage[k]
		return ok && !slices.Contains(f.named, k) && f.local.has(chord, u)
	})
	f.named = append(f.named[:0], keys...)
	local := func(u uint16) bool {
		if !windowsAltGr && f.local.has(chord, u) {
			return true
		}
		was := layoutLocal
		layoutLocal = false
		return was
	}
	for _, u := range f.keys {
		if !slices.Contains(held, u) {
			f.key(u, false, f.mods)
		}
	}
	f.kept = slices.DeleteFunc(f.kept, func(u uint16) bool { return !slices.Contains(held, u) })
	f.next = f.next[:0]
	for _, u := range held {
		switch {
		case modifierBit(u) != 0 || slices.Contains(f.kept, u):
		case slices.Contains(f.keys, u):
			f.next = append(f.next, u)
		case local(u):
			f.kept = append(f.kept, u)
		default:
			f.key(u, true, f.mods)
			f.next = append(f.next, u)
		}
	}
	f.keys, f.next = f.next, f.keys
	for u := input.KeyLeftControl; u <= input.KeyRightGUI; u++ {
		if bit := modifierBit(u); mods&bit == 0 && f.mods&bit != 0 {
			f.mods &^= bit
			f.key(u, false, f.mods)
		}
	}
}

func (f *inputForwarder) key(usage uint16, pressed bool, mods uint8) {
	f.send(input.Event{Type: input.TypeKey, Key: input.KeyEvent{Usage: usage, Pressed: pressed, Modifiers: mods}})
}

var hidUsage = ui.HIDUsage

type inputOwner uint8

const (
	suspended inputOwner = iota
	localOverlay
	gameAbsolute
	gameRelative
)

func (f *inputForwarder) owner(active bool) inputOwner {
	switch {
	case !active || f.suspended:
		return suspended
	case f.overlay:
		return localOverlay
	case f.lock != nil && f.lock.held() == pointerRelative:
		return gameRelative
	default:
		return gameAbsolute
	}
}

func (f *inputForwarder) releaseInput() {
	if f.sys != nil {
		f.sys.frame(false)
	}
	f.keyboard(nil, nil)
	f.edgeMu.Lock()
	f.edges = f.edges[:0]
	f.edgeMu.Unlock()
	f.sideIn.Store(false)
	f.releaseButtons(func(input.Button) bool { return true })
	f.over = false
	f.wx, f.wy = 0, 0
	if f.syncInput != nil {
		f.syncInput()
	}
	f.dock.release()
	if f.lock != nil {
		f.lock.pictureCursor(false)
	}
	if f.noCursor != nil {
		f.noCursor.Set(false)
	}
}

func (f *inputForwarder) setOverlay(open bool) {
	if f.overlay == open {
		return
	}
	f.overlay = open
	if f.physical != nil {
		f.blocked = append(f.blocked[:0], f.physical()...)
	}
	if f.lock != nil {
		f.lock.setMenuOpen(open)
	}
	if open {
		f.releaseInput()
	}
}

func (f *inputForwarder) suspend() {
	f.suspended = true
	if f.lock != nil {
		f.lock.frame(false, rect{})
	}
	f.releaseInput()
}

func altGr(mods uint8) bool {
	const pair = input.ModRightAlt | input.ModLeftControl
	return mods&pair == pair
}
