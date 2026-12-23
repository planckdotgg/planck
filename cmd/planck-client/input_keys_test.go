package main

import (
	"fmt"
	"runtime"
	"slices"
	"testing"

	mui "github.com/egoist/mygo/ui"
	"github.com/planckdotgg/planck/pkg/input"
)

type keyRig struct {
	t   *testing.T
	f   *inputForwarder
	tt  *mui.Tester
	got []input.Event
}

func newKeyRig(t *testing.T) *keyRig {
	r := &keyRig{t: t}
	r.f = &inputForwarder{send: func(ev input.Event) { r.got = append(r.got, ev) }}
	r.tt = mui.NewTester(r.f.view, 800, 600)
	return r
}

// keys returns the key events sent since the last call.
func (r *keyRig) keys() []input.KeyEvent {
	var out []input.KeyEvent
	for _, ev := range r.got {
		if ev.Type == input.TypeKey {
			out = append(out, ev.Key)
		}
	}
	r.got = nil
	return out
}

func (r *keyRig) want(name string, want ...input.KeyEvent) {
	r.t.Helper()
	if got := r.keys(); !slices.Equal(got, want) {
		r.t.Errorf("%s:\n got %+v\nwant %+v", name, got, want)
	}
}

func down(u uint16, mods uint8) input.KeyEvent {
	return input.KeyEvent{Usage: u, Pressed: true, Modifiers: mods}
}

func up(u uint16, mods uint8) input.KeyEvent { return input.KeyEvent{Usage: u, Modifiers: mods} }

// TestForwarderModifierSides: each modifier goes to the host as the side
// pressed, alone and with the other side held, let go of in either order.
func TestForwarderModifierSides(t *testing.T) {
	for _, c := range []struct {
		name              string
		mod               mui.Modifiers
		left, right       mui.KeyCode
		leftU, rightU     uint16
		leftBit, rightBit uint8
	}{
		{"Shift", mui.Shift, mui.CodeShiftLeft, mui.CodeShiftRight, input.KeyLeftShift, input.KeyRightShift, input.ModLeftShift, input.ModRightShift},
		{"Ctrl", mui.Ctrl, mui.CodeControlLeft, mui.CodeControlRight, input.KeyLeftControl, input.KeyRightControl, input.ModLeftControl, input.ModRightControl},
		{"Alt", mui.Alt, mui.CodeAltLeft, mui.CodeAltRight, input.KeyLeftAlt, input.KeyRightAlt, input.ModLeftAlt, input.ModRightAlt},
		{"Super", mui.Super, mui.CodeSuperLeft, mui.CodeSuperRight, input.KeyLeftGUI, input.KeyRightGUI, input.ModLeftGUI, input.ModRightGUI},
	} {
		r := newKeyRig(t)
		both := c.leftBit | c.rightBit
		r.tt.CodeDown(c.mod, c.right)
		r.tt.CodeUp(0, c.right)
		r.want(c.name+": right alone", down(c.rightU, c.rightBit), up(c.rightU, 0))

		r.tt.CodeDown(c.mod, c.left)
		r.tt.CodeDown(c.mod, c.right)
		r.tt.CodeUp(c.mod, c.left)
		r.tt.CodeUp(0, c.right)
		r.want(c.name+": left down, right down, left up, right up",
			down(c.leftU, c.leftBit), down(c.rightU, both), up(c.leftU, c.rightBit), up(c.rightU, 0))

		r.tt.CodeDown(c.mod, c.right)
		r.tt.CodeDown(c.mod, c.left)
		r.tt.CodeUp(c.mod, c.right)
		r.tt.CodeUp(0, c.left)
		r.want(c.name+": right down, left down, right up, left up",
			down(c.rightU, c.rightBit), down(c.leftU, both), up(c.rightU, c.leftBit), up(c.leftU, 0))
	}
}

// TestForwarderKeypadAndUnnamedKeys: the keypad's keys go as themselves,
// not as the main keys they type, and keys MyGo has no Key for go too.
func TestForwarderKeypadAndUnnamedKeys(t *testing.T) {
	r := newKeyRig(t)
	for _, c := range []struct {
		code  mui.KeyCode
		usage uint16
	}{
		{mui.CodeEnter, input.KeyEnter}, {mui.CodeNumpadEnter, input.KeyKPEnter},
		{mui.CodeDigit1, input.Key1}, {mui.CodeNumpad1, input.KeyKP1},
		{mui.CodeNumpad0, input.KeyKP0}, {mui.CodeNumpadDecimal, input.KeyKPDecimal},
		{mui.CodeNumpadAdd, input.KeyKPPlus}, {mui.CodeNumLock, input.KeyNumLock},
		{mui.CodeCapsLock, input.KeyCapsLock}, {mui.CodeF13, input.KeyF13}, {mui.CodeF24, input.KeyF24},
		{mui.CodeIntlBackslash, input.KeyNonUSBackslash}, {mui.CodeScrollLock, input.KeyScrollLock},
	} {
		r.tt.CodeDown(0, c.code)
		r.tt.CodeUp(0, c.code)
		r.want(fmt.Sprintf("usage %#x", c.usage), down(c.usage, 0), up(c.usage, 0))
	}
	r.tt.CodeDown(mui.Shift, mui.CodeShiftRight)
	r.tt.CodeDown(mui.Shift, mui.CodeNumpad7)
	r.tt.CodeUp(mui.Shift, mui.CodeNumpad7)
	r.tt.CodeUp(0, mui.CodeShiftRight)
	r.want("right Shift and keypad 7", down(input.KeyRightShift, input.ModRightShift), down(input.KeyKP7, input.ModRightShift),
		up(input.KeyKP7, input.ModRightShift), up(input.KeyRightShift, 0))
}

// TestForwarderReleasesOnFocusLoss: the window losing the keyboard lets go
// of every key on the host, both sides of a modifier among them, and a
// release coming back after sends nothing.
func TestForwarderReleasesOnFocusLoss(t *testing.T) {
	r := newKeyRig(t)
	r.tt.CodeDown(mui.Shift, mui.CodeShiftLeft)
	r.tt.CodeDown(mui.Shift, mui.CodeShiftRight)
	r.tt.CodeDown(mui.Shift, mui.CodeNumpadEnter)
	r.keys()
	r.tt.SetFocused(false)
	r.want("blur", up(input.KeyKPEnter, input.ModLeftShift|input.ModRightShift),
		up(input.KeyLeftShift, input.ModRightShift), up(input.KeyRightShift, 0))
	r.tt.SetFocused(true)
	r.tt.CodeUp(0, mui.CodeShiftRight)
	r.want("a release after the focus came back")
}

// TestForwarderStreamEndForgetsKeys: the host lets go of every key as the
// stream ends; a key still held goes down on the next stream, and Ctrl+Alt+
// Del's modifiers are not taken as held.
func TestForwarderStreamEndForgetsKeys(t *testing.T) {
	var got []input.Event
	f := &inputForwarder{send: func(ev input.Event) { got = append(got, ev) }}
	f.keyboard(pressed(mui.Ctrl, mui.KeyW))
	f.streamEnded()
	if f.mods != 0 {
		t.Fatalf("modifiers %08b held after the stream ended", f.mods)
	}
	got = nil
	f.keyboard(pressed(mui.Ctrl, mui.KeyW))
	want := []input.KeyEvent{down(input.KeyLeftControl, input.ModLeftControl), down(input.KeyW, input.ModLeftControl)}
	if k := keys(got); !slices.Equal(k, want) {
		t.Fatalf("next stream: %+v, want %+v", k, want)
	}
}

// TestForwarderLocalChordsEitherSide: the overlay's chords stay here
// whichever side holds their modifiers, and their key stays here until it
// goes up, though the modifiers go first.
func TestForwarderLocalChordsEitherSide(t *testing.T) {
	var got []input.Event
	f := &inputForwarder{send: func(ev input.Event) { got = append(got, ev) }}
	altGrHeld := []uint16{input.KeyLeftControl, input.KeyRightAlt, input.KeyO}
	cases := [][]uint16{
		{input.KeyRightControl, input.KeyRightAlt, input.KeyO},
		{input.KeyRightControl, input.KeyLeftAlt, input.KeyRightShift, input.KeyD},
	}
	if runtime.GOOS == "windows" {
		cases = append(cases, []uint16{input.KeyLeftControl, input.KeyLeftAlt, input.KeyO})
	} else {
		cases = append(cases, altGrHeld)
	}
	for _, held := range cases {
		got = nil
		f.keyboard(held, nil)
		f.keyboard(held[len(held)-1:], nil)
		f.keyboard(nil, nil)
		for _, ev := range got {
			if modifierBit(ev.Key.Usage) == 0 {
				t.Errorf("chord %#x: sent %+v", held, ev.Key)
			}
		}
	}
	if runtime.GOOS == "windows" {
		got = nil
		f.keyboard(altGrHeld, nil)
		f.keyboard(nil, nil)
		if !slices.ContainsFunc(got, func(ev input.Event) bool { return ev.Key.Usage == input.KeyO && ev.Key.Pressed }) {
			t.Errorf("Windows AltGr %#x was swallowed instead of forwarded: %v", altGrHeld, keys(got))
		}
	}
	got = nil
	f.keyboard([]uint16{input.KeyRightControl, input.KeyRightAlt, input.KeyO, input.KeyP}, nil)
	if slices.ContainsFunc(got, func(ev input.Event) bool { return ev.Key.Usage == input.KeyP }) {
		t.Errorf("a second overlay key with the chord went to the host: %v", keys(got))
	}
}

// TestForwarderLocalChordByLayout: a chord the window's shortcut takes by
// the key the layout types stays here though its position names another
// key, as M on AZERTY sits where US has the semicolon.
func TestForwarderLocalChordByLayout(t *testing.T) {
	var got []input.Event
	f := &inputForwarder{send: func(ev input.Event) { got = append(got, ev) }}
	f.keyboard([]uint16{input.KeyLeftControl, input.KeyLeftAlt, input.KeySemicolon}, []mui.Key{mui.KeyM})
	f.keyboard(nil, nil)
	if slices.ContainsFunc(got, func(ev input.Event) bool { return ev.Key.Usage == input.KeySemicolon }) {
		t.Errorf("Ctrl+Alt+M typed at the semicolon's place went to the host: %v", keys(got))
	}
	got = nil
	f.keyboard([]uint16{input.KeyLeftControl, input.KeyLeftAlt, input.KeySemicolon}, nil)
	if !slices.ContainsFunc(got, func(ev input.Event) bool { return ev.Key.Usage == input.KeySemicolon && ev.Key.Pressed }) {
		t.Errorf("Ctrl+Alt+semicolon, no hotkey, was not sent: %v", keys(got))
	}
}

// TestForwarderLocalChordByLayoutKeepsOneKey: a key pressed while a chord
// taken by the layout's key is held, in its frame or after, goes to the
// host.
func TestForwarderLocalChordByLayoutKeepsOneKey(t *testing.T) {
	var got []input.Event
	f := &inputForwarder{send: func(ev input.Event) { got = append(got, ev) }}
	sent := func(u uint16) bool {
		return slices.ContainsFunc(got, func(ev input.Event) bool { return ev.Key.Usage == u && ev.Key.Pressed })
	}
	f.keyboard([]uint16{input.KeyLeftControl, input.KeyLeftAlt, input.KeySemicolon}, []mui.Key{mui.KeyM})
	f.keyboard([]uint16{input.KeyLeftControl, input.KeyLeftAlt, input.KeySemicolon, input.KeyX}, []mui.Key{mui.KeyM, mui.KeyX})
	if sent(input.KeySemicolon) || !sent(input.KeyX) {
		t.Errorf("X pressed after Ctrl+Alt+M by layout: %v", keys(got))
	}
	f.keyboard(nil, nil)
	got = nil
	f.keyboard([]uint16{input.KeyLeftControl, input.KeyLeftAlt, input.KeySemicolon, input.KeyX}, []mui.Key{mui.KeyM, mui.KeyX})
	if !sent(input.KeySemicolon) && !sent(input.KeyX) {
		t.Errorf("X pressed with Ctrl+Alt+M by layout in one frame: both kept: %v", keys(got))
	}
}
