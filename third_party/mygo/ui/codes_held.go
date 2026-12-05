package ui

import "slices"

// heldCode is a key held in the window by position. up marks one let go
// of before a frame read it, which the next frame that reads the codes
// still sees held; seen marks one a frame has read.
type heldCode struct {
	code     KeyCode
	up, seen bool
}

// codeDown notes a key pressed, or repeating, at code.
func (rt *engine) codeDown(code KeyCode, mods Modifiers) {
	if code == CodeUnknown {
		return
	}
	if i := rt.codeIndex(code); i >= 0 {
		if rt.codesHeld[i].up {
			rt.codesHeld[i].up = false
			rt.keysChanged()
		}
	} else {
		rt.codesHeld = append(rt.codesHeld, heldCode{code: code})
		rt.keysChanged()
	}
	rt.reconcileCode(code, mods)
}

// codeUp notes a key let go of at code.
func (rt *engine) codeUp(code KeyCode, mods Modifiers) {
	if code == CodeUnknown {
		return
	}
	rt.liftCode(rt.codeIndex(code))
	rt.reconcileCode(code, mods)
}

// reconcileCode lets go of both sides of a modifier the system no longer
// holds, after an event of a modifier key with mods held: Windows tells of
// no release of the first Shift let go of while both are down.
func (rt *engine) reconcileCode(code KeyCode, mods Modifiers) {
	class := codeModifier(code)
	if class == 0 || mods&class != 0 {
		return
	}
	for i := len(rt.codesHeld) - 1; i >= 0; i-- {
		if codeModifier(rt.codesHeld[i].code) == class {
			rt.liftCode(i)
		}
	}
}

// liftCode lets go of the code at i of codesHeld, keeping it for the next
// frame that reads the codes if none has since it was pressed.
func (rt *engine) liftCode(i int) {
	switch {
	case i < 0 || rt.codesHeld[i].up:
		return
	case rt.codesHeld[i].seen:
		rt.codesHeld = slices.Delete(rt.codesHeld, i, i+1)
	default:
		rt.codesHeld[i].up = true
	}
	rt.keysChanged()
}

func (rt *engine) codeIndex(code KeyCode) int {
	return slices.IndexFunc(rt.codesHeld, func(h heldCode) bool { return h.code == code })
}

// releaseCodes lets go of every code held, as the window loses the
// keyboard.
func (rt *engine) releaseCodes() {
	if len(rt.codesHeld) > 0 {
		rt.codesHeld = rt.codesHeld[:0]
		rt.keysChanged()
	}
}

// settleCodes drops, as a frame begins, the codes let go of that a frame
// has read, or every one let go of when the last frame read none.
func (rt *engine) settleCodes() {
	read := rt.codesRead
	rt.codesRead = false
	rt.codesHeld = slices.DeleteFunc(rt.codesHeld, func(h heldCode) bool { return h.up && (h.seen || !read) })
}

// codesLifted reports whether a frame read a code let go of, which the
// next frame lets go of in turn.
func (rt *engine) codesLifted() bool {
	return slices.ContainsFunc(rt.codesHeld, func(h heldCode) bool { return h.up && h.seen })
}

func codeModifier(code KeyCode) Modifiers {
	switch code {
	case CodeShiftLeft, CodeShiftRight:
		return Shift
	case CodeControlLeft, CodeControlRight:
		return Ctrl
	case CodeAltLeft, CodeAltRight:
		return Alt
	case CodeSuperLeft, CodeSuperRight:
		return Super
	}
	return 0
}

// CodesDown returns the keys held down in the window by their position on
// the keyboard, in the order they were pressed; nil while none is. Unlike
// KeysDown it tells the sides of the modifiers apart and counts every key
// the system reports a position for, those Key has no name for too, as the
// keypad's, Caps Lock and F13, whichever element has the focus. A key
// pressed and let go of between two frames counts as held in the next frame
// that reads them, so that a tap shorter than a frame is seen. A frame that
// reads them is drawn again as they change; the window lets go of every key
// as it loses the keyboard.
func (c *context) CodesDown() []KeyCode {
	rt := c.rt
	rt.keysRead, rt.codesRead = true, true
	var codes []KeyCode
	for i := range rt.codesHeld {
		rt.codesHeld[i].seen = true
		codes = append(codes, rt.codesHeld[i].code)
	}
	return codes
}
