package main

import (
	"testing"

	mui "github.com/egoist/mygo/ui"
	"github.com/planckdotgg/planck/pkg/input"
	"github.com/planckdotgg/planck/pkg/wire"
)

func TestOverlayOwnsKeys(t *testing.T) {
	for _, immersive := range []bool{false, true} {
		r := newSysRig()
		f := &inputForwarder{send: r.sys.send, sys: r.sys}
		r.sys.setEnabled(immersive)
		key := func(k mui.Key) { f.keysFrame(codes(0, k), []mui.Key{k}, true) }
		key(mui.KeyW)
		r.tap.press(input.KeyW, true, 0)
		r.take()
		f.setOverlay(true)
		if got := r.take(); len(got) != 1 || got[0].Key.Pressed {
			t.Fatalf("release: %+v", got)
		}
		key(mui.KeyEnter)
		r.tap.press(input.KeyEnter, true, 0)
		f.setOverlay(false)
		key(mui.KeyEnter)
		r.tap.press(input.KeyEnter, true, 0)
		if got := r.take(); len(got) != 0 {
			t.Fatalf("leak: %+v", got)
		}
		r.tap.press(input.KeyEnter, false, 0)
		f.keysFrame(nil, nil, true)
		key(mui.KeyEnter)
		r.tap.press(input.KeyEnter, true, 0)
		if got := r.take(); len(got) != 1 || !got[0].Key.Pressed {
			t.Fatalf("fresh press: %+v", got)
		}
	}
}

func TestSuspendImmediately(t *testing.T) {
	for _, overlay := range []bool{false, true} {
		l, p, sent := newTestLock(t)
		l.setHost(wire.CursorState{Captured: true})
		l.frame(true, testPicture)
		f := &inputForwarder{send: l.send, lock: l, buttons: 1 << input.ButtonLeft}
		f.keysFrame(codes(0, mui.KeyW), nil, true)
		*sent = nil
		if overlay {
			f.setOverlay(true)
		} else {
			f.suspend()
		}
		if p.hides != 0 || l.held() != pointerFree || len(*sent) != 2 || f.buttons != 0 || len(f.keys) != 0 {
			t.Fatalf("held: %+v", *sent)
		}
	}
}

type refusedPointer struct{ fakePointer }

func (*refusedPointer) acquired() bool { return false }

func TestRefusedPointer(t *testing.T) {
	p := &refusedPointer{fakePointer{t: t}}
	l := newPointerLock(p, nil)
	l.frame(true, testPicture)
	l.setLocked(true)
	if l.held() != pointerFree || p.hides != 0 {
		t.Fatal("failed hold hid cursor")
	}
}

func TestClipMove(t *testing.T) {
	l, p, _ := newTestLock(t)
	l.setLocked(true)
	p.take()
	l.geometryChanged(100, 20, 2)
	wantCalls(t, p, "hold 1 at 400,202.5")
}

func TestAltGrPair(t *testing.T) {
	if !altGr(input.ModRightAlt|input.ModLeftControl) || altGr(input.ModLeftAlt|input.ModLeftControl) {
		t.Fatal("AltGr treated as Ctrl Alt")
	}
}

func TestAbsoluteRawDelta(t *testing.T) {
	var d absoluteMotion
	if x, y := d.delta(100, 200); x != 0 || y != 0 {
		t.Fatal("first sample moved")
	}
	if x, y := d.delta(105, 198); x != 5 || y != -2 {
		t.Fatal(x, y)
	}
}

type pendingPointer struct {
	fakePointer
	confirmed bool
}

func (p *pendingPointer) acquired() bool { return p.confirmed }

func TestDeferredHoldAndRevocation(t *testing.T) {
	p := &pendingPointer{fakePointer: fakePointer{t: t}}
	l := newPointerLock(p, nil)
	l.frame(true, testPicture)
	l.setLocked(true)
	p.confirmed = true
	l.frame(true, testPicture)
	if l.held() != pointerRelative {
		t.Fatal("confirmation ignored")
	}
	p.confirmed = false
	l.frame(true, testPicture)
	if l.held() != pointerFree || p.hides != 0 {
		t.Fatal("revoked hold stayed active")
	}
	l.setMenuOpen(true)
	if p.mode != pointerFree {
		t.Fatal("pending hold outlived ownership")
	}
}

func TestAltGrTap(t *testing.T) {
	r := newSysRig()
	r.sys.setEnabled(true)
	r.sys.frame(true)
	if !r.sys.event(tapEvent{usage: input.KeyO, down: true, chord: mui.Ctrl | mui.Alt, altGr: true}) || len(r.take()) != 1 {
		t.Fatal("AltGr O was interpreted as menu")
	}
}

func TestOverlayBlocksWheelAndPress(t *testing.T) {
	l, _, sent := newTestLock(t)
	l.setHost(wire.CursorState{Captured: true})
	l.frame(true, testPicture)
	f := &inputForwarder{send: l.send, lock: l, bw: 800, bh: 400}
	f.setOverlay(true)
	f.observe(mui.InputEvent{Kind: mui.InputPointerDown, X: 200, Y: 200})
	if f.scroll(200, 200, 0, 120) || len(f.edges) != 0 || len(*sent) != 0 {
		t.Fatal("local wheel or press escaped")
	}
}

func TestFailedLockNotAdvertised(t *testing.T) {
	l := newPointerLock(&refusedPointer{fakePointer{t: t}}, nil)
	l.frame(true, testPicture)
	l.setLocked(true)
	if l.locked() {
		t.Fatal("failed capture advertised as locked")
	}
}
