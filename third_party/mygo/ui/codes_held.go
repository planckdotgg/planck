package ui

import (
	"slices"

	"github.com/egoist/mygo/internal/platform"
)

// CodesDown returns the keys held down in the window by their position on
// the keyboard, in the order they were pressed; nil while none is. Unlike
// KeysDown it tells the sides of the modifiers apart and counts every key
// the system reports a position for, those Key has no name for too, as the
// keypad's, Caps Lock and F13, whichever element has the focus. A binding
// or an effect reading it follows each press and release, one event at a
// time, so a key pressed and let go of before the next frame is still seen
// held, then let go of. The window lets go of every key as it loses the
// keyboard. The keys are known from the first time the view asks, on.
//
//	ui.Effect(func() { forward(ui.Current().CodesDown()) })
func (c *Context) CodesDown() []KeyCode {
	e := c.e
	st := e.more()
	if st.codes == nil {
		st.codes = e.heldCodes()
	}
	return st.codes.Get()
}

// heldCodes follows the keys held down by position, from now on. Each
// change is set in a handler of its own, so the effects reading it run
// once per event.
func (e *engine) heldCodes() *Signal[[]KeyCode] {
	held := NewSignalFunc[[]KeyCode](nil, slices.Equal)
	var codes, shown []KeyCode
	e.watch(func(ev *platform.SurfaceEvent) {
		code, mods := KeyCode(ev.Code), Modifiers(ev.Mods)
		switch ev.Kind {
		case platform.KeyPressed, platform.RawKeyPressed:
			if code != CodeUnknown && !slices.Contains(codes, code) {
				codes = append(codes, code)
			}
			codes = reconcileCodes(codes, code, mods)
		case platform.KeyReleased, platform.RawKeyReleased:
			if i := slices.Index(codes, code); code != CodeUnknown && i >= 0 {
				codes = slices.Delete(codes, i, i+1)
			}
			codes = reconcileCodes(codes, code, mods)
		case platform.SurfaceBlur:
			codes = codes[:0]
		default:
			return
		}
		if slices.Equal(codes, shown) {
			return
		}
		shown = nil
		if len(codes) > 0 {
			shown = slices.Clone(codes)
		}
		now := shown
		e.handle(func() { held.Set(now) })
	})
	return held
}

// reconcileCodes lets go of both sides of a modifier the system no longer
// holds, after an event of a modifier key with mods held: Windows tells of
// no release of the first Shift let go of while both are down.
func reconcileCodes(codes []KeyCode, code KeyCode, mods Modifiers) []KeyCode {
	class := codeModifier(code)
	if class == 0 || mods&class != 0 {
		return codes
	}
	return slices.DeleteFunc(codes, func(c KeyCode) bool { return codeModifier(c) == class })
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
