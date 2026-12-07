package main

import (
	"fmt"
	"slices"
	"testing"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
	"github.com/planckdotgg/planck/pkg/input"
)

// pointerLog is the absolute moves and the buttons in evs, as "@x" and
// "L+".
func pointerLog(evs []input.Event) []string {
	var out []string
	for _, ev := range evs {
		switch ev.Type {
		case input.TypeMouseMoveAbs:
			out = append(out, fmt.Sprintf("@%d", ev.MouseAbs.X))
		case input.TypeMouseButton:
			out = append(out, buttonLog([]input.Event{ev})...)
		}
	}
	return out
}

// TestCancelLetsGoOfEveryButton: the system taking a chord's press, which
// MyGo reports as one canceled release, lets go of every button held on
// the host, not the last pressed alone.
func TestCancelLetsGoOfEveryButton(t *testing.T) {
	f, tt, got := barsForwarder(1920, 1080)
	sys := &fakeButtons{held: map[input.Button]bool{}}
	f.btnSys = sys
	tt.MoveTo(mui.Point{X: 400, Y: 200})
	tt.Frame()
	sys.held[input.ButtonRight], sys.held[input.ButtonLeft] = true, true
	tt.PressButton(mui.Point{X: 400, Y: 200}, 1, 1)
	tt.PressButton(mui.Point{X: 400, Y: 200}, 0, 1)
	tt.CancelPress()
	tt.Frame()
	if b := buttonLog(*got); !slices.Equal(b, []string{"R+", "L+", "L-", "R-"}) {
		t.Fatalf("sent %v, want both let go", b)
	}
}

// TestReleaseMissedOffTheWindowFoundOnReentry: a button let go off the
// window, where the view hears nothing of it, goes up as the pointer comes
// back, though no frame ran while it was away.
func TestReleaseMissedOffTheWindowFoundOnReentry(t *testing.T) {
	f, tt, got := barsForwarder(1920, 1080)
	sys := &fakeButtons{held: map[input.Button]bool{}}
	f.btnSys = sys
	tt.MoveTo(mui.Point{X: 400, Y: 200})
	tt.Frame()
	sys.held[input.ButtonRight], sys.held[input.ButtonLeft] = true, true
	tt.PressButton(mui.Point{X: 400, Y: 200}, 1, 1)
	tt.PressButton(mui.Point{X: 400, Y: 200}, 0, 1)
	tt.MoveTo(mui.Point{X: 900, Y: 200})
	sys.held[input.ButtonLeft] = false
	tt.ReleaseButton(mui.Point{X: 900, Y: 200}, 0)
	sys.held[input.ButtonRight] = false
	tt.MoveTo(mui.Point{X: 400, Y: 200})
	tt.Frame()
	if b := buttonLog(*got); !slices.Equal(b, []string{"R+", "L+", "L-", "R-"}) {
		t.Fatalf("sent %v, want the right let go on reentry", b)
	}
}

// TestButtonLandsWhereItWasPressed: a press queued before the pointer
// moves on, both in one frame, goes to the host at the press's place, and
// the move after it.
func TestButtonLandsWhereItWasPressed(t *testing.T) {
	f, tt, got := barsForwarder(1920, 1080)
	tt.MoveTo(mui.Point{X: 300, Y: 200})
	tt.Frame()
	tt.PressButton(mui.Point{X: 300, Y: 200}, 1, 1)
	tt.Frame()
	*got = nil
	f.observe(mui.InputEvent{Kind: mui.InputPointerDown, Button: 0, X: 400, Y: 200})
	tt.MoveTo(mui.Point{X: 600, Y: 200})
	tt.Frame()
	at := func(x float32) string {
		nx, _ := mapPointer(x, 200, 800, 400, 1920, 1080, 1600, 800)
		return fmt.Sprintf("@%d", nx)
	}
	if l, want := pointerLog(*got), []string{at(400), "L+", at(600)}; !slices.Equal(l, want) {
		t.Fatalf("sent %v, want %v", l, want)
	}
}

// hudForwarder is barsForwarder's view with a control of the overlay over
// the picture, from 300,100 to 400,150.
func hudForwarder() (*inputForwarder, *mui.Tester, *[]input.Event) {
	got := &[]input.Event{}
	f := &inputForwarder{send: func(ev input.Event) { *got = append(*got, ev) },
		video: func() (int, int, int, int) { return 1920, 1080, 1600, 800 }}
	tt := mui.NewTester(func() {
		mui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			f.view()
			mui.Box().Label("hud").Style(s.Position(s.Absolute), s.Left(300), s.Top(100), s.Width(100), s.Height(50)).
				OnPointer(func(mui.PointerEvent) {}).OnScroll(func(mui.ScrollEvent) bool { return true })
		})
	}, 800, 400)
	return f, tt, got
}

// TestSideButtonOnEnteringHUDStaysLocal: a side button clicked from raw
// input as the pointer comes onto the overlay, before a frame finds it
// there, does not reach the host; one clicked on the picture does.
func TestSideButtonOnEnteringHUDStaysLocal(t *testing.T) {
	f, tt, got := hudForwarder()
	tt.MoveTo(mui.Point{X: 350, Y: 200})
	tt.Frame()
	f.sideButton(input.ButtonX1, true)
	f.sideButton(input.ButtonX1, false)
	tt.MoveTo(mui.Point{X: 350, Y: 120})
	tt.Frame()
	if b := buttonLog(*got); len(b) != 0 {
		t.Fatalf("a side click on the overlay sent %v", b)
	}
	tt.MoveTo(mui.Point{X: 350, Y: 200})
	tt.Frame()
	f.sideButton(input.ButtonX1, true)
	tt.Frame()
	tt.MoveTo(mui.Point{X: 350, Y: 120})
	f.sideButton(input.ButtonX1, false)
	tt.Frame()
	if b := buttonLog(*got); !slices.Equal(b, []string{"X1+", "X1-"}) {
		t.Fatalf("sent %v, want the click on the picture, let go over the overlay", b)
	}
}

// TestSideClickOnHUDBeforeLeaving: a side button clicked over the overlay,
// the pointer back on the picture before the next frame, stays local.
func TestSideClickOnHUDBeforeLeaving(t *testing.T) {
	f, tt, got := hudForwarder()
	tt.MoveTo(mui.Point{X: 350, Y: 120})
	tt.Frame()
	f.sideButton(input.ButtonX2, true)
	f.sideButton(input.ButtonX2, false)
	tt.MoveTo(mui.Point{X: 350, Y: 200})
	tt.Frame()
	if b := buttonLog(*got); len(b) != 0 {
		t.Fatalf("a side click on the overlay sent %v", b)
	}
	f.sideButton(input.ButtonX2, true)
	f.sideButton(input.ButtonX2, false)
	tt.Frame()
	if b := buttonLog(*got); !slices.Equal(b, []string{"X2+", "X2-"}) {
		t.Fatalf("sent %v, want the click on the picture", b)
	}
}
