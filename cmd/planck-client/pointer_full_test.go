package main

import (
	"slices"
	"testing"

	mui "github.com/egoist/mygo/ui"
	"github.com/planckdotgg/planck/pkg/input"
	"github.com/planckdotgg/planck/pkg/wire"
)

// TestFullScreenHiddenCursorHoldsRelative: in full screen, a host cursor
// hidden without a capture, as a game reading raw input leaves it, holds
// the pointer relative where it is, with no warp, so that the mouse's
// motion goes on however far it turns; the host's cursor showing frees it
// at the host's place.
func TestFullScreenHiddenCursorHoldsRelative(t *testing.T) {
	l, sys, sent := newTestLock(t)
	l.setFullScreen(true)
	l.setHost(wire.CursorState{Visible: true, HasPos: true, X: 100, Y: 100})
	l.frame(true, testPicture)
	wantCalls(t, sys)

	l.setHost(wire.CursorState{HasPos: true, X: 200, Y: 200})
	l.frame(true, testPicture)
	wantCalls(t, sys, "hold 1", "hide")
	if !l.locked() || l.held() != pointerRelative {
		t.Fatalf("locked %v held %d", l.locked(), l.held())
	}
	for range 1000 {
		l.motion(-25, 0)
	}
	var dx int
	for _, e := range *sent {
		if e.Type != input.TypeMouseMoveRel {
			t.Fatalf("sent %+v while relative", e)
		}
		dx += int(e.MouseRel.DX)
	}
	if dx != -25000 {
		t.Fatalf("sent %d across, want all -25000 of the turn", dx)
	}

	l.setHost(wire.CursorState{Visible: true, HasPos: true, X: 0, Y: 65535})
	l.frame(true, testPicture)
	wantCalls(t, sys, "free at 40,405", "show")
}

// TestWindowedHiddenCursorStaysFree: in a window a hidden host cursor
// alone leaves the pointer free, as a video or typing hides it; leaving
// full screen lets a relative hold of a hidden cursor go.
func TestWindowedHiddenCursorStaysFree(t *testing.T) {
	l, sys, _ := newTestLock(t)
	l.setHost(wire.CursorState{HasPos: true, X: 200, Y: 200})
	l.frame(true, testPicture)
	wantCalls(t, sys)
	if l.locked() {
		t.Fatal("a hidden cursor locked the pointer in a window")
	}

	l.setFullScreen(true)
	l.frame(true, testPicture)
	wantCalls(t, sys, "hold 1", "hide")
	l.setFullScreen(false)
	l.frame(true, testPicture)
	wantCalls(t, sys, "free", "show")
}

// TestFullScreenCaptureStillCentres: a game's capture keeps its warp to
// the picture's centre in full screen.
func TestFullScreenCaptureStillCentres(t *testing.T) {
	l, sys, _ := newTestLock(t)
	l.setFullScreen(true)
	l.setHost(wire.CursorState{Captured: true})
	l.frame(true, testPicture)
	wantCalls(t, sys, "hold 1 at 400,202.5", "hide")
}

// TestFullScreenHiddenCursorRelease: the user's release frees a hidden
// cursor's hold until a click on the picture, or until the host's cursor
// shows and hides again.
func TestFullScreenHiddenCursorRelease(t *testing.T) {
	l, sys, _ := newTestLock(t)
	l.setFullScreen(true)
	l.setHost(wire.CursorState{})
	l.frame(true, testPicture)
	l.setLocked(false)
	if got := sys.take(); !slices.Equal(got, []string{"hold 1", "hide", "free", "show"}) {
		t.Fatalf("calls %q", got)
	}
	l.frame(true, testPicture)
	wantCalls(t, sys)
	if !l.clickPicture() {
		t.Fatal("a click on the picture did not take the lock back")
	}
	wantCalls(t, sys, "hold 1", "hide")

	l.setLocked(false)
	sys.take()
	l.setHost(wire.CursorState{Visible: true})
	l.frame(true, testPicture)
	l.setHost(wire.CursorState{})
	l.frame(true, testPicture)
	wantCalls(t, sys, "hold 1", "hide")
}

// TestForwarderFullScreenHiddenCursor: through the forwarder, a full
// screen stream with the host's cursor hidden sends motion, not places,
// and keeps the Dock hidden.
func TestForwarderFullScreenHiddenCursor(t *testing.T) {
	f, tt, got := barsForwarder(1920, 1080)
	sys := &fakePointer{t: t}
	f.lock = newPointerLock(sys, f.send)
	full := true
	f.fullscreen = func() bool { return full }
	p := &fakePresentation{t: t, opts: appKitFullScreen}
	f.dock = newDockGuard(p)
	f.lock.setHost(wire.CursorState{HasPos: true, X: 30000, Y: 30000})
	tt.Frame()
	if sys.mode != pointerRelative || p.opts&presHideDock == 0 {
		t.Fatalf("mode %d, options %#x", sys.mode, p.opts)
	}
	*got = nil
	tt.MoveTo(mui.Point{X: 300, Y: 100})
	tt.Frame()
	f.lock.motion(-40, 3)
	tt.Frame()
	want := []input.Event{{Type: input.TypeMouseMoveRel, MouseRel: input.MouseMoveRel{DX: -40, DY: 3}}}
	if !slices.Equal(*got, want) {
		t.Fatalf("sent %+v\nwant %+v", *got, want)
	}
	full = false
	p.opts = 0
	tt.Frame()
	if sys.mode != pointerFree || p.opts != 0 {
		t.Fatalf("windowed: mode %d, options %#x", sys.mode, p.opts)
	}
}

// TestFullScreenHiddenHoldThenCapture: a game capturing the mouse while a
// hidden cursor's hold has it in place parks it at the picture's centre;
// letting the capture go leaves it held where it is.
func TestFullScreenHiddenHoldThenCapture(t *testing.T) {
	l, sys, _ := newTestLock(t)
	l.setFullScreen(true)
	l.setHost(wire.CursorState{})
	l.frame(true, testPicture)
	wantCalls(t, sys, "hold 1", "hide")
	l.setHost(wire.CursorState{Captured: true})
	l.frame(true, testPicture)
	wantCalls(t, sys, "hold 1 at 400,202.5")
	l.frame(true, testPicture)
	wantCalls(t, sys)
	l.setHost(wire.CursorState{})
	l.frame(true, testPicture)
	wantCalls(t, sys)
}

// TestFullScreenHiddenReleaseSurvivesCapture: a release of a hidden
// cursor's hold, by the shortcut or the focus leaving, keeps the local
// cursor free and shown through the host capturing the mouse, until a
// click on the picture or the shortcut takes the lock at the centre.
func TestFullScreenHiddenReleaseSurvivesCapture(t *testing.T) {
	releases := []struct {
		name    string
		release func(l *pointerLock)
	}{
		{"shortcut", func(l *pointerLock) { l.setLocked(false) }},
		{"focus", func(l *pointerLock) {
			l.frame(false, testPicture)
			l.frame(true, testPicture)
		}},
	}
	engages := []struct {
		name   string
		engage func(t *testing.T, l *pointerLock)
	}{
		{"click", func(t *testing.T, l *pointerLock) {
			if !l.clickPicture() {
				t.Fatal("a click on the picture did not take the lock back")
			}
		}},
		{"shortcut", func(t *testing.T, l *pointerLock) { l.setLocked(true) }},
	}
	for _, r := range releases {
		for _, e := range engages {
			t.Run(r.name+"/"+e.name, func(t *testing.T) {
				l, sys, cur, _ := newCursorLock(t)
				l.setShape(arrowShape)
				l.setFullScreen(true)
				l.setHost(wire.CursorState{})
				l.frame(true, testPicture)
				wantCalls(t, sys, "hold 1", "hide")
				r.release(l)
				wantCalls(t, sys, "free", "show")

				l.setHost(wire.CursorState{Captured: true})
				l.frame(true, testPicture)
				wantCalls(t, sys)
				if l.held() != pointerFree || l.locked() {
					t.Fatalf("held %d locked %v after the capture", l.held(), l.locked())
				}
				wantPicture(t, l, cur, true, cursorLocal)

				e.engage(t, l)
				l.frame(true, testPicture)
				wantCalls(t, sys, "hold 1 at 400,202.5", "hide")
				if l.held() != pointerRelative {
					t.Fatalf("held %d after engaging", l.held())
				}
			})
		}
	}
}

// TestFullScreenHiddenCursorReleaseShowsLocal: the user letting go of a
// hidden cursor's hold, or the focus leaving, shows the local cursor over
// the picture until the lock engages again.
func TestFullScreenHiddenCursorReleaseShowsLocal(t *testing.T) {
	l, sys, cur, _ := newCursorLock(t)
	l.setShape(arrowShape)
	l.setFullScreen(true)
	l.setHost(wire.CursorState{})
	l.frame(true, testPicture)
	wantCalls(t, sys, "hold 1", "hide")
	wantPicture(t, l, cur, true, cursorLocal)
	l.setLocked(false)
	wantCalls(t, sys, "free", "show")
	l.frame(true, testPicture)
	wantPicture(t, l, cur, true, cursorLocal)
	if !l.clickPicture() {
		t.Fatal("a click did not lock again")
	}
	wantCalls(t, sys, "hold 1", "hide")
	l.frame(false, testPicture)
	l.frame(true, testPicture)
	wantCalls(t, sys, "free", "show")
	wantPicture(t, l, cur, true, cursorLocal)
}
