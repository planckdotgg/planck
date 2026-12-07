package ui

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/internal/platform"
)

// codesTester returns a Tester whose view follows CodesDown in an effect,
// and every value the effect saw, the latest last.
func codesTester() (*Tester, *[][]KeyCode) {
	seen := new([][]KeyCode)
	tt := NewTester(func() {
		c := Current()
		Text("Hello")
		Effect(func() { *seen = append(*seen, c.CodesDown()) })
	}, 100, 100)
	return tt, seen
}

func lastCodes(seen *[][]KeyCode) []KeyCode {
	if len(*seen) == 0 {
		return nil
	}
	return (*seen)[len(*seen)-1]
}

// Both sides of a modifier are held apart, each let go of on its own, in
// either order, with keys Key has no name for among them.
func TestCodesHeldSides(t *testing.T) {
	tt, seen := codesTester()
	tt.CodeDown(Shift, CodeShiftLeft)
	tt.CodeDown(Shift, CodeShiftRight)
	if held := lastCodes(seen); !slices.Equal(held, []KeyCode{CodeShiftLeft, CodeShiftRight}) {
		t.Fatalf("both Shifts: %v", held)
	}
	tt.CodeUp(Shift, CodeShiftLeft)
	if held := lastCodes(seen); !slices.Equal(held, []KeyCode{CodeShiftRight}) {
		t.Fatalf("left let go of: %v", held)
	}
	tt.CodeUp(0, CodeShiftRight)
	if held := lastCodes(seen); held != nil {
		t.Fatalf("both let go of: %v", held)
	}
	tt.CodeDown(Ctrl, CodeControlRight)
	tt.CodeDown(Ctrl, CodeControlLeft)
	tt.CodeUp(Ctrl, CodeControlRight)
	if held := lastCodes(seen); !slices.Equal(held, []KeyCode{CodeControlLeft}) {
		t.Fatalf("right Ctrl let go of first: %v", held)
	}
	tt.CodeUp(0, CodeControlLeft)
	tt.send(platform.SurfaceEvent{Kind: platform.KeyPressed, Key: platform.KeyEnter, Code: platform.CodeNumpadEnter})
	tt.send(platform.SurfaceEvent{Kind: platform.RawKeyPressed, Code: platform.CodeF13})
	if held := lastCodes(seen); !slices.Equal(held, []KeyCode{CodeNumpadEnter, CodeF13}) {
		t.Fatalf("keypad Enter and F13: %v", held)
	}
	tt.send(platform.SurfaceEvent{Kind: platform.KeyReleased, Key: platform.KeyEnter, Code: platform.CodeNumpadEnter})
	tt.send(platform.SurfaceEvent{Kind: platform.RawKeyReleased, Code: platform.CodeF13})
	if held := lastCodes(seen); held != nil {
		t.Fatalf("let go of: %v", held)
	}
}

// Windows tells of no release of the first Shift let go of while both are
// held: the release of the last lets go of both.
func TestCodesHeldModifierLostRelease(t *testing.T) {
	tt, seen := codesTester()
	tt.CodeDown(Shift, CodeShiftLeft)
	tt.CodeDown(Shift, CodeShiftRight)
	tt.send(platform.SurfaceEvent{Kind: platform.KeyPressed, Key: platform.KeyA, Code: platform.CodeKeyA, Mods: platform.ModShift})
	tt.CodeUp(0, CodeShiftRight)
	if held := lastCodes(seen); !slices.Equal(held, []KeyCode{CodeKeyA}) {
		t.Fatalf("Shift let go of, A held: %v", held)
	}
}

// A key pressed and let go of with no frame between is seen held, then let
// go of: each event runs the effects reading the codes, frame or not.
func TestCodesHeldTap(t *testing.T) {
	tt, seen := codesTester()
	*seen = nil
	tt.e.event(platform.SurfaceEvent{Kind: platform.RawKeyPressed, Code: platform.CodeCapsLock})
	tt.e.event(platform.SurfaceEvent{Kind: platform.RawKeyReleased, Code: platform.CodeCapsLock})
	if len(*seen) != 2 || !slices.Equal((*seen)[0], []KeyCode{CodeCapsLock}) || (*seen)[1] != nil {
		t.Fatalf("Caps Lock tapped between frames: %v", *seen)
	}
	tt.Frame()
	if len(*seen) != 2 {
		t.Fatalf("a frame with nothing changed ran the effect again: %v", *seen)
	}
	*seen = nil
	tt.e.event(platform.SurfaceEvent{Kind: platform.KeyPressed, Key: platform.KeyW, Code: platform.CodeKeyW})
	tt.Frame()
	tt.e.event(platform.SurfaceEvent{Kind: platform.KeyPressed, Key: platform.KeyW, Code: platform.CodeKeyW, Repeat: true})
	tt.e.event(platform.SurfaceEvent{Kind: platform.KeyReleased, Key: platform.KeyW, Code: platform.CodeKeyW})
	tt.Frame()
	if len(*seen) != 2 || !slices.Equal((*seen)[0], []KeyCode{CodeKeyW}) || (*seen)[1] != nil {
		t.Fatalf("W held over a frame, repeating: %v", *seen)
	}
}

// The window losing the keyboard lets go of every code; a release that
// comes back after is of nothing held.
func TestCodesHeldBlur(t *testing.T) {
	tt, seen := codesTester()
	tt.CodeDown(Alt, CodeAltRight)
	tt.send(platform.SurfaceEvent{Kind: platform.KeyPressed, Key: platform.KeyTab, Code: platform.CodeTab, Mods: platform.ModAlt})
	if held := lastCodes(seen); !slices.Equal(held, []KeyCode{CodeAltRight, CodeTab}) {
		t.Fatalf("Alt+Tab: %v", held)
	}
	tt.SetFocused(false)
	if held := lastCodes(seen); held != nil {
		t.Fatalf("blurred: %v", held)
	}
	n := len(*seen)
	tt.SetFocused(true)
	tt.CodeUp(0, CodeAltRight)
	if held := lastCodes(seen); held != nil || len(*seen) != n {
		t.Fatalf("a release of nothing held: %v (%d runs, was %d)", held, len(*seen), n)
	}
}
