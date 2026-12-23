package ui

import "testing"

func TestReconnectSwitchHost(t *testing.T) {
	f := streamFake()
	f.tel.HostID = "A"
	a, tt, p := newStreamTester(t, f)
	tt.Frame()
	c := &fakeCursor{}
	a.SetCursor(c)
	f.tel.Reconnecting = true
	a.bump()
	tt.Frame()
	if !c.menuOpen || !tt.HasText("Reconnecting…") {
		t.Fatal("stall did not block input")
	}
	f.tel.HostID = "B"
	f.tel.Reconnecting = false
	a.bump()
	tt.Frame()
	tt.ClickAt(at(300, 300))
	tt.Frame()
	if c.menuOpen || tt.HasText("Reconnecting…") || p.presses != 1 {
		t.Fatalf("host B: blocked=%v presses=%d", c.menuOpen, p.presses)
	}
}
