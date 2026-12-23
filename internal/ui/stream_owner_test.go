package ui

import (
	"testing"

	mui "github.com/egoist/mygo/ui"
)

type captureCursor struct {
	fakeCursor
	relative, paused bool
}

func (c *captureCursor) CursorRelative() bool { return c.relative }

func (c *captureCursor) CursorPaused() bool { return c.paused }

func TestCaptureHintsAndIsolation(t *testing.T) {
	f := streamFake()
	a, tt, probe := newStreamTester(t, f)
	tt.Frame()
	c := &captureCursor{relative: true}
	c.locked = true
	a.SetCursor(c)
	if err := f.SetHotkey(HotkeyStreamMenu, "Ctrl+Shift+J"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(hookPoll * 2)
	tt.Frame()
	if !tt.HasText("Ctrl Shift J") || !tt.HasText("for menu") || !tt.HasText("Ctrl Alt G") {
		t.Errorf("capture: %q", tt.Texts())
	}
	b := bounds(t, tt, "Stream controls")
	tt.ClickAt(at(b.X+22, b.Y+22))
	tt.Frame()
	if c.menuOpen || probe.presses != 1 {
		t.Error("relative click opened menu")
	}
	c.relative, c.paused, c.locked = false, true, false
	tt.Advance(toastHold * 2)
	tt.Frame()
	snapshot(t, tt, "capture-paused")
	if !tt.HasText("Click stream to resume") {
		t.Error(tt.Texts())
	}
}

func TestReconnectCancel(t *testing.T) {
	a, tt, c, _ := cursorTester(t)
	a.SetReconnecting(true)
	tt.Frame()
	snapshot(t, tt, "reconnecting")
	if !c.menuOpen || !tt.HasText("Reconnecting…") || !shows(tt, "Disconnect") {
		t.Fatal(tt.Texts())
	}
	a.SetReconnecting(false)
	tt.Frame()
	if c.menuOpen || tt.HasText("Reconnecting…") {
		t.Fatal("still reconnecting")
	}
}

func (c *captureCursor) CursorBounds() mui.Rect { return mui.Rect{X: 150, Y: 120, W: 500, H: 280} }

func TestConfinedControls(t *testing.T) {
	a, tt, _, _ := cursorTester(t)
	c := &captureCursor{}
	a.SetCursor(c)
	tt.Advance(hookPoll * 2)
	tt.Frame()
	if a.ovl.btn.X < 150 {
		t.Fatal(a.ovl.btn)
	}
	a.ovl.dock = DockTop
	_, hit, _ := a.ovl.dockGeom()
	if hit.Y < 120 {
		t.Fatal(hit)
	}
}

func TestAltGrMenu(t *testing.T) {
	a, tt, _, _ := cursorTester(t)
	tt.CodeDown(mui.Ctrl, mui.CodeControlLeft)
	tt.CodeDown(mui.Ctrl|mui.Alt, mui.CodeAltRight)
	tt.Key(mui.Ctrl|mui.Alt, mui.KeyO)
	tt.Frame()
	if a.ovl.menuOpen.Peek() {
		t.Fatal("AltGr opened the menu")
	}
}

func TestDisconnectDuringReconnect(t *testing.T) {
	a, tt, _, f := cursorTester(t)
	a.SetReconnecting(true)
	tt.Frame()
	tt.Click("Disconnect")
	tt.Frame()
	if f.disconnects == 0 {
		t.Fatal("disconnect action not called")
	}
}
