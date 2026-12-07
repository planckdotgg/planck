package ui

import (
	"errors"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
	"github.com/planckdotgg/planck/internal/ui/theme"
)

func (a *App) inputPage(f *settingsFrame) {
	settingsHeader("Input & Hotkeys", "Chords stay on "+a.chordWord()+" so "+a.hostKeysWord()+" keys reach the host. All are yours to change.", nil)
	columns(568, 320, func() {
		setPanel("Hotkeys", func() { a.resetAllLink() }, func() { a.entries(f, "input.hotkeys") })
	}, func() {
		setPanel("Input", nil, func() { a.entries(f, "input.syskeys", "input.mouse", "input.swap") })
		setPanel("Never send these keys", nil, func() { a.entries(f, "input.neverSend") })
		setPanel("What the capture field accepts", nil, func() { a.entries(f, "input.rules") })
	})
}

func (a *App) chordWord() string {
	if a.goos == "darwin" {
		return "⌃⌥"
	}
	return "Ctrl+Alt"
}

func (a *App) hostKeysWord() string {
	if a.goos == "darwin" {
		return "⌘"
	}
	return "Windows"
}

// hotkeyEdit is the chord capture in progress on Input & Hotkeys.
type hotkeyEdit struct {
	// recording is the hotkey whose pill takes the next chord; never is
	// the never-send list's "+ Record a chord" doing so instead.
	recording HotkeyAction
	never     bool
	// errAction and err are the last chord refused for a hotkey, shown
	// under its row; neverErr is the never-send list's.
	errAction HotkeyAction
	err       string
	neverErr  string
}

func (e *hotkeyEdit) stop() { e.recording, e.never = "", false }

// keys is the hotkey edit, for a binding: it follows its changes.
func (a *App) keys() *hotkeyEdit { a.tracks(); return &a.set.keys }

func (a *App) resetAllLink() {
	textLink("Reset all to defaults", theme.RoleText3, func() {
		a.set.keys.stop()
		a.set.keys.err, a.set.keys.errAction = "", ""
		a.setSettingsErr(a.backend.ResetAllHotkeys())
	})
}

// hotkeyTable is every hotkey with its chord pill and reset: the stream's,
// then the host's, which fire while Planck is not in front.
func (a *App) hotkeyTable(f *settingsFrame) {
	keys := func() []Hotkey { a.tracks(); return a.backend.Hotkeys() }
	named := func(h Hotkey) bool { return strings.Contains(strings.ToLower(hotkeyNames[h.Action]), f.query) }
	// A search that names no hotkey found the table by its other words:
	// it shows whole.
	shown := func(global bool) func() []Hotkey {
		return func() []Hotkey {
			ks := keys()
			all := !f.searching || !slices.ContainsFunc(ks, named)
			var out []Hotkey
			for _, h := range ks {
				if h.Global == global && (all || named(h)) {
					out = append(out, h)
				}
			}
			return out
		}
	}
	local, global := shown(false), shown(true)
	row := func(h Hotkey) {
		divider()
		a.hotkeyRow(f, h.Action, func() Hotkey {
			for _, k := range keys() {
				if k.Action == h.Action {
					return k
				}
			}
			return h
		})
	}
	action := func(h Hotkey) HotkeyAction { return h.Action }
	mui.Column().Label("Hotkeys").Style(style.Width(style.Fill)).Children(func() {
		mui.Row().Style(style.Width(style.Fill), style.Height(28), style.Align(style.Center), style.Gap(theme.Space2)).Children(func() {
			sectionLabel("Action").Style(style.Grow(1))
			sectionLabel("Shortcut").Style(style.Width(150))
			mui.Box().Style(style.Width(24))
		})
		mui.For(local, action, row)
		mui.Show(func() bool { return len(global()) > 0 }, func() {
			divider()
			mui.Row().Style(style.Width(style.Fill), style.Height(28), style.Align(style.End), style.Gap(theme.Space2)).Children(func() {
				sectionLabel("When hosting")
				caption("these fire even when Planck is not in front")
			})
		})
		mui.For(global, action, row)
		divider()
	})
}

func (a *App) hotkeyRow(f *settingsFrame, action HotkeyAction, h func() Hotkey) {
	name := hotkeyNames[action]
	e := &a.set.keys
	recording := func() bool { return a.keys().recording == action }
	mui.Row().Style(style.Width(style.Fill), style.Height(32), style.Align(style.Center), style.Gap(theme.Space2)).Children(func() {
		f.title(name, theme.RoleText)
		mui.Spacer()
		pill := a.chordPill("Shortcut for "+name, func() string { return chordLabel(a.goos, h().Chord) }, recording, 150)
		pill.OnClick(func() {
			if e.recording == action {
				return
			}
			e.stop()
			e.recording = action
			e.err, e.errAction = "", ""
			a.bump()
			pill.Focus(mui.FocusOptions{PreventScroll: true})
		})
		pill.OnKey(func(ev mui.KeyEvent) bool {
			if e.recording != action {
				return false
			}
			return a.hotkeyKey(ev, action, mui.Untrack(h).Chord)
		})
		a.holdFocus(pill, func() bool { return e.recording == action })
		mui.DynamicOn(func() bool { hk := h(); return hk.Chord == hk.Default }, func(atDefault bool) {
			if atDefault {
				mui.Box().Style(style.Width(24), style.Height(24))
				return
			}
			r := mui.ButtonBase().Label("Reset "+name).Group().Style(style.Width(24), style.Height(24), style.Align(style.Center),
				style.Justify(style.Center), style.Radius(theme.RadiusXs), style.Cursor(style.CursorPointer))
			r.Children(func() {
				mui.Icon(theme.IconReset).Style(style.Width(14), style.Height(14), style.TextColor(theme.RoleText3),
					style.GroupHover(style.TextColor(theme.RoleText)))
			})
			r.OnClick(func() {
				e.stop()
				e.err, e.errAction = "", ""
				if err := a.backend.ResetHotkey(action); err != nil {
					e.err, e.errAction = a.chordRefused(err, h().Chord), action
				}
				a.bump()
			})
		})
	})
	errText := func() string {
		if k := a.keys(); k.errAction == action {
			return k.err
		}
		return ""
	}
	mui.Show(func() bool { return errText() != "" }, func() {
		mui.Box().Style(style.Width(style.Fill), style.MinHeight(18)).Children(func() { warningLine(errText) })
	})
}

// holdFocus ends the recording when the keyboard leaves the pill.
func (a *App) holdFocus(pill mui.Element, recording func() bool) {
	pill.OnFocus(func(on bool) {
		if !on && recording() {
			a.set.keys.stop()
			a.bump()
		}
	})
}

// chordPill is a chord's 24 px pill: the chord, Press keys… while it
// records, or a dashed Set a shortcut while unbound. It is a button named
// name.
func (a *App) chordPill(name string, chord func() string, recording func() bool, width float32) mui.Element {
	unset := func() bool { return !recording() && chord() == "" }
	set := func() bool { return !recording() && chord() != "" }
	b := mui.ButtonBase().Label(name).Description(func() string {
		switch {
		case recording():
			return "Recording: press keys, Esc to cancel"
		case chord() == "":
			return "Not set"
		}
		return chord()
	}).Style(style.Width(width), style.Height(24), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center),
		style.Gap(6), style.Radius(theme.RadiusXs), style.Cursor(style.CursorPointer), style.BorderWidth(1),
		style.BorderColor(style.Transparent),
		style.When(recording, style.Background(theme.RoleWell), style.BorderColor(theme.RoleAccent)),
		style.When(set, style.Background(theme.RoleWell), style.BorderColor(theme.RoleBorder),
			style.Hover(style.BorderColor(theme.RoleBorderStrong))))
	b.Draw(func(p *mui.Painter, r mui.Rect) {
		if mui.Untrack(unset) {
			p.StrokeDashed(r, theme.RoleBorderStrong, theme.RadiusXs, 1)
		}
	})
	repaintOn(b, func() { unset() })
	b.Children(func() {
		mui.DynamicOn(func() int {
			switch {
			case recording():
				return 1
			case chord() == "":
				return 2
			}
			return 0
		}, func(k int) {
			switch k {
			case 1:
				caption("Press keys…").Style(style.TextColor(theme.RoleText2))
				mui.Box().Style(style.Width(1), style.Height(12), style.Background(theme.RoleAccent))
			case 2:
				caption("Set a shortcut")
			default:
				mono(chord).Style(style.FontSize(theme.TextCaption), style.LetterSpacing(0.06*theme.TextCaption))
			}
		})
	})
	b.OnKeyUp(func(mui.KeyEvent) bool { return recording() })
	return b
}

// chordOf is the chord a key press makes, false for a key Planck has no
// HID usage for or a modifier on its own.
func chordOf(ev mui.KeyEvent) (string, bool) {
	u, ok := HIDUsage[ev.Key]
	if !ok {
		u, ok = HIDUsage[ev.Physical]
	}
	if !ok {
		return "", false
	}
	return ChordOf(ev.Mods, u).String(), true
}

// hotkeyKey takes a key pressed while action's pill records: Esc keeps
// old, Backspace on its own unbinds it, and any other chord binds it or
// says why not.
func (a *App) hotkeyKey(ev mui.KeyEvent, action HotkeyAction, old string) bool {
	e := &a.set.keys
	if ev.Repeat {
		return true
	}
	defer a.bump()
	switch {
	case ev.Mods == 0 && ev.Key == mui.KeyEscape:
		e.stop()
		e.err, e.errAction = "", ""
		return true
	case ev.Mods == 0 && (ev.Key == mui.KeyBackspace || ev.Key == mui.KeyDelete):
		e.stop()
		e.err, e.errAction = "", ""
		a.setSettingsErr(a.backend.SetHotkey(action, ""))
		return true
	}
	chord, ok := chordOf(ev)
	if !ok {
		return ev.Key != mui.KeyUnknown
	}
	if err := a.backend.SetHotkey(action, chord); err != nil {
		e.errAction = action
		e.err = a.chordRefused(err, old)
		return true
	}
	e.stop()
	e.err, e.errAction = "", ""
	return true
}

// chordRefused says why a chord was refused for a hotkey whose chord was
// old, and what to do next.
func (a *App) chordRefused(err error, old string) string {
	keep := "Press another chord, or Esc to leave it unset."
	if l := chordLabel(a.goos, old); l != "" {
		keep = "Press another chord, or Esc to keep " + l + "."
	}
	var he *HotkeyError
	if !errors.As(err, &he) {
		return err.Error()
	}
	chord := chordLabel(a.goos, he.Chord.String())
	switch {
	case errors.Is(err, ErrChordInUse) && he.Owner != "":
		return chord + " already belongs to " + hotkeyNames[he.Owner] + ". " + keep
	case errors.Is(err, ErrChordInUse):
		return chord + " is on the never-send list. " + keep
	case errors.Is(err, ErrReservedChord):
		return chord + ": " + he.Reason + ". " + keep
	case errors.Is(err, ErrNoModifier):
		return "A shortcut needs at least one modifier. " + keep
	case errors.Is(err, ErrNotGlobal):
		return chord + " cannot fire while Planck is not in front. " + keep
	case errors.Is(err, ErrDesktopRefused):
		return chord + " is taken by another app. " + keep
	}
	return err.Error()
}

// swapRow trades Cmd and Ctrl for a host of the other OS family.
func (a *App) swapRow(f *settingsFrame) {
	title, help := "Swap ⌘ and Ctrl on Windows hosts", "⌘C copies on the host instead of Ctrl+C."
	if a.goos != "darwin" {
		title, help = "Swap Ctrl and ⌘ on Mac hosts", "Ctrl+C copies on a Mac host as ⌘C."
	}
	f.sSwitch(title, help, func(s *Settings) *bool { return &s.SwapCmdCtrl })
}

// neverSendList is the chords kept on this device: a chip each with its
// remove, and a pill that records one more.
func (a *App) neverSendList(f *settingsFrame) {
	chords := func() []string { a.tracks(); return a.backend.NeverSend() }
	mui.Column().Label("Never send these keys").Style(style.Width(style.Fill), style.Gap(theme.Space3)).Children(func() {
		caption("Kept on this " + machineWord(a.goos) + " even in immersive mode: push-to-talk, screenshots, whatever you need locally.").
			Style(style.FixedLineHeight(theme.LeadingCaption))
		mui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(theme.Space2), style.Align(style.Center)).Children(func() {
			mui.For(chords, func(s string) string { return s }, a.neverChip)
		})
		mui.Row().Style(style.Width(style.Fill)).Children(a.neverRecord)
		errText := func() string { return a.keys().neverErr }
		mui.Show(func() bool { return errText() != "" }, func() { warningLine(errText) })
	})
}

// neverRecord is + Record a chord, or its pill while it records.
func (a *App) neverRecord() {
	e := &a.set.keys
	const name = "Record a chord to never send"
	recording := func() bool { return a.keys().never }
	mui.DynamicOn(recording, func(rec bool) {
		if rec {
			pill := a.chordPill(name, fixed(""), recording, 150)
			pill.OnKey(func(ev mui.KeyEvent) bool { return e.never && a.neverKey(ev) })
			a.holdFocus(pill, func() bool { return e.never })
			pill.Focus(mui.FocusOptions{PreventScroll: true})
			return
		}
		b := mui.ButtonBase().Label(name).Group().Style(style.Height(26), style.PaddingX(10), style.Align(style.Center),
			style.Radius(theme.RadiusXs), style.Cursor(style.CursorPointer))
		b.Draw(func(p *mui.Painter, r mui.Rect) { p.StrokeDashed(r, theme.RoleBorderStrong, theme.RadiusXs, 1) })
		b.Children(func() {
			caption("+ Record a chord").Style(style.TextColor(theme.RoleText3), style.GroupHover(style.TextColor(theme.RoleText2)))
		})
		b.OnClick(func() {
			e.stop()
			e.never, e.neverErr = true, ""
			a.bump()
		})
	})
}

func (a *App) neverChip(chord string) {
	l := chordLabel(a.goos, chord)
	mui.Row().Style(style.Height(26), style.PaddingStart(10), style.PaddingEnd(4), style.Gap(4), style.Align(style.Center),
		style.Radius(theme.RadiusXs), style.BorderWidth(1), style.BorderColor(theme.RoleBorderStrong)).Children(func() {
		mono(l).Style(style.FontSize(theme.TextCaption), style.LetterSpacing(0.06*theme.TextCaption))
		closeButton("Send "+l+" to the host again", func() {
			a.set.keys.neverErr = ""
			a.setSettingsErr(a.backend.RemoveNeverSend(chord))
		})
	})
}

// closeButton is a chip's 18 px ×, which runs onClick.
func closeButton(name string, onClick func()) mui.Element {
	b := mui.ButtonBase().Label(name).Group().Style(style.Width(18), style.Height(18), style.Align(style.Center),
		style.Justify(style.Center), style.Radius(theme.RadiusXs), style.Cursor(style.CursorPointer))
	b.Children(func() {
		mui.Icon(theme.IconClose).Style(style.Width(10), style.Height(10), style.TextColor(theme.RoleText3),
			style.GroupHover(style.TextColor(theme.RoleText)))
	})
	return b.OnClick(onClick)
}

// neverKey takes a key pressed while the never-send pill records: Esc
// cancels; any other key, bare or with modifiers, joins the list.
func (a *App) neverKey(ev mui.KeyEvent) bool {
	e := &a.set.keys
	if ev.Repeat {
		return true
	}
	defer a.bump()
	if ev.Mods == 0 && ev.Key == mui.KeyEscape {
		e.stop()
		e.neverErr = ""
		return true
	}
	chord, ok := chordOf(ev)
	if !ok {
		return ev.Key != mui.KeyUnknown
	}
	if err := a.backend.AddNeverSend(chord); err != nil {
		e.neverErr = a.neverRefused(err)
		return true
	}
	e.stop()
	e.neverErr = ""
	return true
}

func (a *App) neverRefused(err error) string {
	var he *HotkeyError
	if errors.As(err, &he) && errors.Is(err, ErrChordInUse) && he.Owner != "" {
		return chordLabel(a.goos, he.Chord.String()) + " is the " + hotkeyNames[he.Owner] + " hotkey, which never reaches the host already. Press another chord, or Esc."
	}
	return err.Error()
}

// captureRules are the rules the chord capture keeps, as the user sees
// them.
func (a *App) captureRules(f *settingsFrame) {
	clear := "⌫"
	if a.goos != "darwin" {
		clear = "Backspace"
	}
	mui.Column().Style(style.Width(style.Fill), style.Gap(theme.Space2)).Children(func() {
		for _, r := range []string{
			"At least one modifier. A bare letter is refused.",
			"Chords the OS owns are refused, with the reason.",
			"A chord already in use names the action it belongs to.",
			"Esc keeps the old chord, " + clear + " clears it.",
			"Bound chords stay local even in immersive mode.",
		} {
			mui.Row().Style(style.Width(style.Fill), style.Gap(10), style.Align(style.Start)).Children(func() {
				mui.Box().Style(style.Width(3), style.Height(16), style.NoShrink(true), style.Margin(1, 0, 0), style.Background(theme.RoleBorderStrong))
				secondary(r).Style(style.FontSize(12), style.FixedLineHeight(18), style.Grow(1), style.Shrink(1))
			})
		}
	})
}
