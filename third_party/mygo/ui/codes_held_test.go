package ui

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/internal/platform"
)

// Both sides of a modifier are held apart, each let go of on its own, in
// either order, with keys Key has no name for among them.
func TestCodesHeldSides(t *testing.T) {
	var held []KeyCode
	tt := coreNewTester(func(c *context) { held = c.CodesDown() }, 100, 100)
	tt.CodeDown(Shift, CodeShiftLeft)
	tt.CodeDown(Shift, CodeShiftRight)
	if !slices.Equal(held, []KeyCode{CodeShiftLeft, CodeShiftRight}) {
		t.Fatalf("both Shifts: %v", held)
	}
	tt.CodeUp(Shift, CodeShiftLeft)
	if !slices.Equal(held, []KeyCode{CodeShiftRight}) {
		t.Fatalf("left let go of: %v", held)
	}
	tt.CodeUp(0, CodeShiftRight)
	if held != nil {
		t.Fatalf("both let go of: %v", held)
	}
	tt.CodeDown(Ctrl, CodeControlRight)
	tt.CodeDown(Ctrl, CodeControlLeft)
	tt.CodeUp(Ctrl, CodeControlRight)
	if !slices.Equal(held, []KeyCode{CodeControlLeft}) {
		t.Fatalf("right Ctrl let go of first: %v", held)
	}
	tt.CodeUp(0, CodeControlLeft)
	tt.send(platform.SurfaceEvent{Kind: platform.KeyPressed, Key: platform.KeyEnter, Code: platform.CodeNumpadEnter})
	tt.send(platform.SurfaceEvent{Kind: platform.RawKeyPressed, Code: platform.CodeF13})
	if !slices.Equal(held, []KeyCode{CodeNumpadEnter, CodeF13}) {
		t.Fatalf("keypad Enter and F13: %v", held)
	}
	tt.send(platform.SurfaceEvent{Kind: platform.KeyReleased, Key: platform.KeyEnter, Code: platform.CodeNumpadEnter})
	tt.send(platform.SurfaceEvent{Kind: platform.RawKeyReleased, Code: platform.CodeF13})
	if held != nil {
		t.Fatalf("let go of: %v", held)
	}
}

// Windows tells of no release of the first Shift let go of while both are
// held: the release of the last lets go of both.
func TestCodesHeldModifierLostRelease(t *testing.T) {
	var held []KeyCode
	tt := coreNewTester(func(c *context) { held = c.CodesDown() }, 100, 100)
	tt.CodeDown(Shift, CodeShiftLeft)
	tt.CodeDown(Shift, CodeShiftRight)
	tt.send(platform.SurfaceEvent{Kind: platform.KeyPressed, Key: platform.KeyA, Code: platform.CodeKeyA, Mods: platform.ModShift})
	tt.CodeUp(0, CodeShiftRight)
	if !slices.Equal(held, []KeyCode{CodeKeyA}) {
		t.Fatalf("Shift let go of, A held: %v", held)
	}
}

// A key pressed and let go of between two frames is held in the next
// frame that reads the codes, and only in it; one let go of after a frame
// read it goes at once.
func TestCodesHeldTap(t *testing.T) {
	var frames [][]KeyCode
	tt := newRepaintTester(func(c *context) {
		coreText(c, "Hello")
		frames = append(frames, c.CodesDown())
	})
	tt.frame(0)
	frames = nil
	tt.rt.event(platform.SurfaceEvent{Kind: platform.RawKeyPressed, Code: platform.CodeCapsLock})
	tt.rt.event(platform.SurfaceEvent{Kind: platform.RawKeyReleased, Code: platform.CodeCapsLock})
	if !tt.h.requested.Load() {
		t.Fatal("a tap asked for no frame")
	}
	if _, more := tt.frame(0); !more {
		t.Fatal("the frame that saw the tap asked for none to let go of it")
	}
	if built, more := tt.frame(0); !built || more {
		t.Fatalf("the frame that let go of the tap: built %v, asked for another %v", built, more)
	}
	if len(frames) != 2 || !slices.Equal(frames[0], []KeyCode{CodeCapsLock}) || frames[1] != nil {
		t.Fatalf("Caps Lock tapped between frames: %v", frames)
	}
	frames = nil
	tt.rt.event(platform.SurfaceEvent{Kind: platform.KeyPressed, Key: platform.KeyW, Code: platform.CodeKeyW})
	tt.frame(0)
	tt.rt.event(platform.SurfaceEvent{Kind: platform.KeyReleased, Key: platform.KeyW, Code: platform.CodeKeyW})
	tt.frame(0)
	if len(frames) != 2 || !slices.Equal(frames[0], []KeyCode{CodeKeyW}) || frames[1] != nil {
		t.Fatalf("W held over a frame: %v", frames)
	}
}

// The window losing the keyboard lets go of every code; a release that
// comes back after is of nothing held.
func TestCodesHeldBlur(t *testing.T) {
	var held []KeyCode
	tt := coreNewTester(func(c *context) { held = c.CodesDown() }, 100, 100)
	tt.CodeDown(Alt, CodeAltRight)
	tt.send(platform.SurfaceEvent{Kind: platform.KeyPressed, Key: platform.KeyTab, Code: platform.CodeTab, Mods: platform.ModAlt})
	tt.SetFocused(false)
	if held != nil {
		t.Fatalf("blurred: %v", held)
	}
	tt.SetFocused(true)
	tt.CodeUp(0, CodeAltRight)
	if held != nil {
		t.Fatalf("a release of nothing held: %v", held)
	}
}
