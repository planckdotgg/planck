package ui

import (
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
	"github.com/planckdotgg/planck/internal/ui/theme"
	"github.com/planckdotgg/planck/pkg/defaults"
	"github.com/planckdotgg/planck/pkg/discovery"
)

const (
	menuWidth   = 320
	flyoutWidth = 236
	// panelWidth is a flyout of controls rather than choices.
	panelWidth = 280
	menuGap    = 6
	// flyoutLift is how far a flyout's glass reaches above its first
	// item, which sits level with the row that opened it.
	flyoutLift = 7
)

// rebuildNote closes each flyout whose choice restarts the stream.
const rebuildNote = "The host rebuilds the stream. The picture holds until the new one starts."

// menuPlace is where the menu opens from the button: away from the edge
// it sits on, so the button never comes between the pointer and the menu.
func (a *App) menuPlace() mui.Placement {
	o := a.ovlTracks()
	side := mui.SideRight
	switch {
	case o.dock == DockTop:
		side = mui.SideBottom
	case o.dock == DockBottom:
		side = mui.SideTop
	case o.menuOpensLeft():
		side = mui.SideLeft
	}
	return mui.Placement{Side: side, Offset: menuGap}
}

// streamMenu is the quick-action menu: the stream's live controls, a
// second face on the knobs Settings has. It opens from a trigger laid
// over the round button, which takes no input of its own.
func (a *App) streamMenu() {
	o := &a.ovl
	e := a.editOverrides(func() overrideScope {
		t := a.tel()
		return overrideScope{hostID: t.HostID, name: t.HostName}
	})
	mui.DynamicOn(a.menuPlace, func(place mui.Placement) {
		m := mui.MenuBase(o.menuOpen)
		m.Trigger.TabStop(false).AccessHidden(true).IgnoreInput(true).Style(style.Position(style.Absolute),
			style.Dynamic(func() style.Attr {
				o := a.ovlTracks()
				r := o.bubbleRect()
				return style.Of(style.Left(r.X+o.off.X), style.Top(r.Y+o.off.Y), style.Width(r.W), style.Height(r.H))
			}))
		m.Popup(func(panel mui.Element) {
			panel.Label("Stream controls menu").Style(style.Width(menuWidth), style.Radius(theme.RadiusMd), style.Overflow(style.Clip),
				style.Background(theme.HUDGlass), style.BorderWidth(1), style.BorderColor(theme.HUDEdge),
				style.Shadow(style.BoxShadow{Y: 16, Blur: 40, Color: theme.FloatShadow}))
			a.menuHead()
			mui.Column().Style(style.Width(style.Fill), style.Padding(6), style.Gap(1)).Children(func() {
				a.modeGroup(m, e)
				a.videoGroup(m, e)
				a.soundGroup(m)
				a.overlayGroup(m)
			})
			a.menuFoot(m)
		}, place)
	})
}

// menuHead answers "how is it going" without the metrics window: host,
// route and glass to glass. It is not a drag handle.
func (a *App) menuHead() {
	mui.Row().Style(style.Width(style.Fill), style.Height(44), style.Padding(0, 10, 0, 12), style.Gap(theme.Space2),
		style.Align(style.Center), style.BorderWidth(0, 0, 1, 0), style.BorderColor(theme.HUDDivider)).Children(func() {
		mui.Text(func() string { return a.tel().HostName }).Style(style.Font(theme.FontUI), style.FontSize(theme.TextBody),
			style.FontWeight(600), style.TextColor(theme.RoleText), style.SingleLine(true), style.Grow(1), style.Shrink(1))
		path := func() discovery.PathKind { return a.tel().PathKind }
		pathBadge(path, func() string { return pathShort(path()) }, theme.TextMini)
		mui.Row().Style(style.Align(style.Baseline), style.Gap(2)).Children(func() {
			mono(func() string { return formatMs(a.tel().TotalMs) }).Style(style.FontWeight(500), style.TextColor(theme.RoleAccent))
			mono("ms").Style(style.FontSize(theme.TextMini), style.TextColor(theme.RoleText3))
		})
	})
}

// pathBadge is the route as a pill: its slice meter and name in the
// route's colour, so the bars carry the state without the colour.
func pathBadge(k func() discovery.PathKind, name func() string, size float32) mui.Element {
	col := func() style.Color { return signalColor(k()) }
	return mui.Row().Label(func() string { return pathLabel(k()) }).Style(style.Height(18), style.PaddingX(7), style.Gap(5),
		style.Align(style.Center), style.Radius(theme.RadiusPill), style.BorderWidth(1),
		style.Dynamic(func() style.Attr { return style.BorderColor(col().Alpha(0.4)) })).Children(func() {
		sliceMeter(func() int { return pathBars(k()) }, 3, col).Style(style.Width(8), style.Height(8))
		mui.Text(name).Style(style.Font(theme.FontMono), style.FontSize(size), style.SingleLine(true),
			style.Dynamic(func() style.Attr { return style.TextColor(col()) }))
	})
}

func pathShort(k discovery.PathKind) string {
	switch k {
	case discovery.PathLANDirect:
		return "LAN"
	case discovery.PathTailscaleDirect:
		return "Tailscale"
	case discovery.PathTailscaleDERP:
		return "Relay"
	}
	return "Unknown"
}

func groupLabel(s string, first bool) {
	top := float32(8)
	if first {
		top = 0
	}
	mui.Row().Style(style.Width(style.Fill), style.Height(22+top), style.Padding(top, 8, 0, 8), style.Align(style.Center)).Children(func() {
		mui.Text(strings.ToUpper(s)).Style(style.Font(theme.FontMono), style.FontSize(theme.TextMini),
			style.LetterSpacing(0.08*theme.TextMini), style.TextColor(theme.RoleText3), style.SingleLine(true))
	})
}

// rowParts are what a menu row shows besides its label. Nil funcs show
// nothing.
type rowParts struct {
	icon     *mui.SVG
	caption  func() string
	value    func() string
	open     func() bool
	trailing func()
}

func orEmpty(f func() string) func() string {
	if f == nil {
		return func() string { return "" }
	}
	return f
}

// menuRow lays an item out as a row of the menu: icon, label (and its
// caption), value, and what trails it.
func menuRow(item mui.Element, label string, r rowParts) {
	capt, value, open := orEmpty(r.caption), orEmpty(r.value), r.open
	if open == nil {
		open = func() bool { return false }
	}
	item.Label(label).Style(style.Width(style.Fill), style.Radius(theme.RadiusSm), style.Padding(0, 8), style.Gap(10),
		style.Align(style.Center), style.Cursor(style.CursorPointer),
		style.Height(func() float32 {
			if capt() != "" {
				return 44
			}
			return 32
		}),
		style.Focused(style.Background(theme.HUDRowHover)), style.When(open, style.Background(theme.HUDRowHover)))
	item.Children(func() {
		mui.Icon(r.icon).Style(style.Width(16), style.Height(16), style.NoShrink(true), style.TextColor(theme.RoleText2),
			style.When(open, style.TextColor(theme.RoleText)))
		mui.Column().Style(style.Grow(1), style.Shrink(1), style.Gap(1)).Children(func() {
			mui.Text(label).Style(style.Font(theme.FontUI), style.FontSize(theme.TextBody), style.TextColor(theme.RoleText), style.SingleLine(true))
			mui.Show(func() bool { return capt() != "" }, func() {
				mui.Text(capt).Style(style.Font(theme.FontUI), style.FontSize(theme.TextCaption), style.TextColor(theme.RoleText3), style.SingleLine(true))
			})
		})
		mui.Show(func() bool { return value() != "" }, func() {
			mui.Text(value).Style(style.Font(theme.FontMono), style.FontSize(theme.TextMini), style.TextColor(theme.RoleText2),
				style.SingleLine(true), style.NoShrink(true))
		})
		if r.trailing != nil {
			r.trailing()
		}
	})
}

// keyBadge shows keys in a badge while it names any.
func keyBadge(keys func() string) {
	if keys == nil {
		return
	}
	mui.Show(func() bool { return keys() != "" }, func() { badge(keys) })
}

// switchItem is a row with a switch, which flips without closing the
// menu.
func switchItem(m *mui.MenuParts, label string, on func() bool, r rowParts, keys func() string, flip func()) mui.Element {
	it := m.Item().Role(mui.RoleMenuItemCheckBox).Checked(on).KeepOpen().OnClick(flip)
	r.trailing = func() {
		keyBadge(keys)
		switchTrack(on)
	}
	menuRow(it, label, r)
	return it
}

// chevron trails a row that opens a flyout.
func chevron(open func() bool) {
	mui.Icon(theme.IconChevronRight).Style(style.Width(12), style.Height(12), style.NoShrink(true), style.TextColor(theme.RoleText3),
		style.When(open, style.TextColor(theme.RoleText)))
}

// choice is one choice of a flyout: value is what picking it sets.
type choice struct {
	label, detail, value string
	// reason, when set, is why the choice cannot be taken.
	reason string
}

// choices are a flyout's choices, which may change as the stream does,
// the value in force, and what picking one does.
type choices struct {
	list func() []choice
	cur  func() string
	pick func(v string)
}

func (cs choices) key() string {
	var b strings.Builder
	for _, c := range cs.list() {
		fmt.Fprintf(&b, "%s\x00%s\x00%s\x00%s\x01", c.label, c.detail, c.value, c.reason)
	}
	return b.String()
}

// sidePanel is a row opening a panel beside the menu, on the side away
// from the button, which body fills with the submenu's items. The menu
// never grows with what a row holds: every row with more than a switch
// opens one.
func (a *App) sidePanel(m *mui.MenuParts, label string, r rowParts, width float32, body func(sub *mui.MenuParts)) {
	sub := m.Submenu()
	shown := mui.NewSignal(false)
	open := shown.Get
	r.open = open
	r.trailing = func() { chevron(open) }
	menuRow(sub.Trigger, label, r)
	side := mui.SideRight
	if mui.Untrack(func() bool { return a.ovlTracks().menuOpensLeft() }) {
		side = mui.SideLeft
	}
	sub.Popup(func(panel mui.Element) {
		c := mui.Current()
		c.Post(func() { shown.Set(true) })
		mui.OnCleanup(func() { c.Post(func() { shown.Set(false) }) })
		panel.Label(label+" options").Style(style.Width(width), style.Padding(0, 6, 0, 6))
		// The glass reaches flyoutLift above the panel, so that its
		// first item sits level with the row that opened it.
		mui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Top(-flyoutLift), style.Bottom(0),
			style.Radius(theme.RadiusMd), style.Background(theme.HUDGlass), style.BorderWidth(1), style.BorderColor(theme.HUDEdge),
			style.Shadow(style.BoxShadow{Y: 16, Blur: 40, Color: theme.FloatShadow}))
		body(sub)
	}, mui.Placement{Side: side, Offset: menuGap + 6})
}

// flyout is a side panel of choices, with why any cannot be taken and
// note under them. keepOpen leaves the menu open as one is picked.
func (a *App) flyout(m *mui.MenuParts, label string, r rowParts, note string, cs choices, keepOpen bool) {
	a.sidePanel(m, label, r, flyoutWidth, func(sub *mui.MenuParts) {
		mui.DynamicOn(cs.key, func(string) {
			list := mui.Untrack(cs.list)
			var reasons []string
			for _, ch := range list {
				if ch.reason != "" && indexOf(reasons, ch.reason) < 0 {
					reasons = append(reasons, ch.reason)
				}
				selected := func() bool { return cs.cur() == ch.value }
				fi := sub.Item().Role(mui.RoleMenuItemRadio).Checked(selected).Disabled(ch.reason != "").
					Label(label+": "+ch.label).Style(style.Width(style.Fill), style.Height(30), style.Padding(0, 8, 0, 6), style.Gap(8),
					style.Radius(theme.RadiusSm), style.Align(style.Center))
				if keepOpen {
					fi.KeepOpen()
				}
				text := theme.RoleText
				if ch.reason != "" {
					text = theme.Carbon500
				} else {
					fi.Style(style.Cursor(style.CursorPointer), style.Focused(style.Background(theme.HUDRowHover)))
					fi.OnClick(func() { cs.pick(ch.value) })
				}
				fi.Children(func() {
					selSlice(selected, 12)
					mui.Text(ch.label).Style(style.Font(theme.FontUI), style.FontSize(theme.TextBody), style.TextColor(text),
						style.SingleLine(true), style.Grow(1))
					if ch.detail != "" {
						mui.Text(ch.detail).Style(style.Font(theme.FontMono), style.FontSize(theme.TextMini), style.TextColor(theme.RoleText3),
							style.SingleLine(true))
					}
				})
			}
			for _, n := range append(reasons, note) {
				if n != "" {
					mui.Text(n).Style(style.Font(theme.FontUI), style.FontSize(theme.TextCaption), style.FixedLineHeight(15),
						style.TextColor(theme.RoleText3), style.Width(style.Fill), style.Padding(8, 8, 10, 8))
				}
			}
		})
	})
}

// controlPanel is a side panel of controls, as a slider and switches,
// that stays open while they are used.
func (a *App) controlPanel(m *mui.MenuParts, label string, r rowParts, body func(sub *mui.MenuParts)) {
	a.sidePanel(m, label, r, panelWidth, func(sub *mui.MenuParts) {
		mui.Column().Style(style.Width(style.Fill), style.Padding(4, 4, 10, 4), style.Gap(9)).Children(func() { body(sub) })
	})
}

// selSlice is the selection marker everywhere in the overlay: a 2 px
// ember slice, transparent on the choices not in force.
func selSlice(on func() bool, h float32) {
	mui.Box().Label(func() string {
		if on() {
			return "In force"
		}
		return ""
	}).Style(style.Width(2), style.Height(h), style.Radius(1), style.NoShrink(true), style.When(on, style.Background(theme.RoleAccent)))
}

// chips lays a panel's choices out in a row the keys take as one item,
// with the reason under it for any that cannot be taken.
func chips(m *mui.MenuParts, label string, cs choices) {
	var reason string
	m.Group(func(g mui.Element) {
		g.Label(label).Style(style.Gap(6), style.Wrap(true))
		for _, ch := range mui.Untrack(cs.list) {
			selected := func() bool { return cs.cur() == ch.value }
			chip := m.Item().Role(mui.RoleMenuItemRadio).Checked(selected).KeepOpen().Disabled(ch.reason != "").
				Label(label+": "+ch.label).Style(style.Height(26), style.Padding(0, 10), style.Gap(6), style.Radius(theme.RadiusSm),
				style.Align(style.Center), style.BorderWidth(1))
			text := func() style.Color {
				switch {
				case ch.reason != "":
					return theme.Carbon500
				case selected():
					return theme.RoleText
				}
				return theme.RoleText2
			}
			if ch.reason != "" {
				chip.Style(style.BorderColor(theme.RoleBorder))
				reason = ch.reason
			} else {
				chip.Style(style.BorderColor(theme.RoleBorderStrong), style.Cursor(style.CursorPointer),
					style.Focused(style.Background(theme.HUDRowHover)), style.When(selected, style.Background(theme.RoleHover)))
				chip.OnClick(func() { cs.pick(ch.value) })
			}
			chip.Children(func() {
				mui.Show(selected, func() { selSlice(selected, 10) })
				mui.Text(ch.label).Style(style.Font(theme.FontMono), style.FontSize(theme.TextMini), style.SingleLine(true),
					style.Dynamic(func() style.Attr { return style.TextColor(text()) }))
			})
		}
	})
	if reason != "" {
		mui.Text(reason).Style(style.Font(theme.FontUI), style.FontSize(theme.TextCaption), style.FixedLineHeight(15),
			style.TextColor(theme.RoleText3), style.Width(style.Fill))
	}
}

// panelSlider is a panel's slider: ember at 45 % while auto holds the
// value, full once the user took it, with the scale's ends printed.
func panelSlider(label string, v *mui.Signal[float64], lo, hi float64, live func() bool, loText, hiText string) {
	mui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
		s := mui.SliderBase(v, lo, hi).Label(label).Style(style.Width(style.Fill), style.Height(16))
		s.Draw(func(p *mui.Painter, r mui.Rect) {
			const knob = 12
			track := mui.Rect{X: r.X + knob/2, Y: r.Y + r.H/2 - 2, W: r.W - knob, H: 4}
			k := float32(0)
			if hi > lo {
				k = float32((min(max(v.Peek(), lo), hi) - lo) / (hi - lo))
			}
			fill, kc := theme.RoleAccent.Alpha(0.45), theme.RoleText3
			if mui.Untrack(live) {
				fill, kc = theme.RoleAccent, theme.RoleText
			}
			p.Fill(track, theme.RoleHover, 2)
			p.Fill(mui.Rect{X: track.X, Y: track.Y, W: track.W * k, H: 4}, fill, 2)
			p.Fill(mui.Rect{X: track.X + track.W*k - knob/2, Y: r.Y + r.H/2 - knob/2, W: knob, H: knob}, kc, knob/2)
		})
		repaintOn(s, func() { v.Get(); live() })
		mui.Row().Style(style.Width(style.Fill)).Children(func() {
			mui.Text(loText).Style(style.Font(theme.FontMono), style.FontSize(theme.TextMini), style.TextColor(theme.RoleText3), style.Grow(1))
			mui.Text(hiText).Style(style.Font(theme.FontMono), style.FontSize(theme.TextMini), style.TextColor(theme.RoleText3))
		})
	})
}

// keyOf is a hotkey's label, following the bindings.
func (a *App) keyOf(h HotkeyAction) func() string {
	return func() string { a.tracks(); return a.keyLabel(h) }
}

func (a *App) modeGroup(m *mui.MenuParts, e *overrideEdit) {
	groupLabel("Mode & window", true)
	if w := a.window; w != nil {
		switchItem(m, "Fullscreen", func() bool { a.ovlTracks(); return w.Fullscreen() }, rowParts{icon: theme.IconFullscreen},
			a.keyOf(HotkeyFullscreen), func() {
				a.setStreamFullscreen(!w.Fullscreen())
				a.ovlStep()
			})
	}
	immersive := rowParts{icon: theme.IconImmersive, caption: func() string {
		if !a.settings().SystemKeysCapture || a.sysKeys == nil {
			return ""
		}
		a.ovlTracks()
		return a.sysKeys.SystemKeysProblem()
	}}
	switchItem(m, "Immersive mode", func() bool { return a.settings().SystemKeysCapture }, immersive, a.keyOf(HotkeyImmersive), func() {
		a.updateSettings(func(s *Settings) { s.SystemKeysCapture = !s.SystemKeysCapture })
	})
	if a.cursor != nil {
		locked := func() bool { a.ovlTracks(); return a.cursor.CursorLocked() }
		r := rowParts{icon: theme.IconCursor, caption: func() string {
			if locked() {
				return "Locks as this menu closes"
			}
			return ""
		}}
		switchItem(m, "Lock cursor", locked, r, a.keyOf(HotkeyCursorLock), a.toggleCursorLock)
	}
	if a.goos == "darwin" {
		on := func() bool { return e.o().MetalDirectDisplay != defaults.ToggleOff }
		switchItem(m, "Direct to display", on, rowParts{icon: theme.IconDirect, caption: fixed("macOS · pauses while the overlay is open")}, nil,
			func() {
				e.update(func(o *defaults.UserOverrides) {
					if o.MetalDirectDisplay != defaults.ToggleOff {
						o.MetalDirectDisplay = defaults.ToggleOff
					} else {
						o.MetalDirectDisplay = defaults.ToggleOn
					}
				})
			})
	}
}

func (a *App) videoGroup(m *mui.MenuParts, e *overrideEdit) {
	groupLabel("Video", false)
	a.knobFlyout(m, e, knobVDD, theme.IconDisplay, "Display", func() string {
		if p := a.tel().Profile; p != nil && p.VirtualDisplay {
			return "Virtual · VDD"
		}
		return "Physical"
	}, map[string][2]string{
		"auto": {"Auto", "virtual where the host can"}, "on": {"Virtual display", "SudoVDA"}, "off": {"Physical display", ""},
	})
	a.hostDisplayFlyout(m)
	custom := ""
	if o := mui.Untrack(e.o); o.CustomWidth > 0 && o.CustomHeight > 0 {
		custom = fmt.Sprintf("%d×%d", o.CustomWidth, o.CustomHeight)
	}
	a.knobFlyout(m, e, knobResolution, theme.IconResolution, "Resolution", func() string {
		t := a.tel()
		return strings.ReplaceAll(resolutionLabel(t.Width, t.Height), " x ", "×")
	}, map[string][2]string{
		"auto": {"Auto", "match window"}, "1080p": {"1920 × 1080", ""}, "1440p": {"2560 × 1440", ""},
		"4k": {"3840 × 2160", "virtual only"}, "custom": {"Custom", custom},
	})
	a.knobFlyout(m, e, knobCodec, theme.IconCodec, "Codec", func() string {
		if p := a.tel().Profile; p != nil {
			return codecName(p.Codec)
		}
		return ""
	}, nil)
	a.colorFlyout(m, e)
	a.knobFlyout(m, e, knobFPS, theme.IconFrameRate, "Frame rate", func() string {
		if p := a.tel().Profile; p != nil && p.FPS > 0 {
			return fmt.Sprint(p.FPS)
		}
		return ""
	}, nil)
	a.bitratePanel(m, e)
	a.flyout(m, "VSync", rowParts{icon: theme.IconVSync, value: func() string { return knobLabel(knobVSync, e.value(knobVSync)) }}, "",
		knobChoices(knobVSync, func() string { return e.value(knobVSync) }, func(v string) { e.set(knobVSync, v) }), true)
}

// hostDisplayFlyout picks which of the host's displays streams, live,
// when one other than the stream's is there to pick: any on a virtual
// display, and a second one on a physical display. The pick holds for
// the host's next streams.
func (a *App) hostDisplayFlyout(m *mui.MenuParts) {
	displays := func() []DisplayInfo {
		a.tracks()
		return a.backend.HostDisplays(a.tel().HostID)
	}
	cur := func() string { return streamedDisplay(a.tel().Profile) }
	cs := choices{
		list: func() []choice {
			var out []choice
			for i, d := range displays() {
				name, detail := hostDisplayLabel(d, i)
				out = append(out, choice{label: name, detail: detail, value: d.ID})
			}
			return out
		},
		cur: cur,
		pick: func(id string) {
			if err := a.backend.SelectHostDisplay(id); err != nil {
				a.showToast(toast{title: "Display not switched", tail: err.Error()})
				a.ovlStep()
			}
		},
	}
	value := func() string {
		for _, ch := range cs.list() {
			if ch.value == cur() {
				return ch.label
			}
		}
		return "Virtual"
	}
	mui.Show(func() bool {
		ds := displays()
		return len(ds) > 0 && !(len(ds) == 1 && ds[0].ID == cur())
	}, func() {
		note := "Streams this display now and on the next connection. " + a.keyText(HotkeySwitchDisplay) + " moves to the next."
		a.flyout(m, "Host display", rowParts{icon: theme.IconDisplay, value: value}, note, cs, false)
	})
}

// streamedDisplay is the host display a profile captures, "" on a
// virtual display or without a profile.
func streamedDisplay(p *defaults.ResolvedProfile) string {
	if p == nil || p.VirtualDisplay {
		return ""
	}
	return p.CaptureDisplay
}

// hostDisplayLabel names the i-th host display, by its own name, or by
// its number and whether it is the main one, with its mode as the detail.
func hostDisplayLabel(d DisplayInfo, i int) (name, detail string) {
	name = d.Name
	switch {
	case name != "":
	case d.Primary:
		name = fmt.Sprintf("Display %d · main", i+1)
	default:
		name = fmt.Sprintf("Display %d", i+1)
	}
	detail = fmt.Sprintf("%d×%d", d.Width, d.Height)
	if d.RefreshHz > 0 {
		detail += fmt.Sprintf(" %d Hz", d.RefreshHz)
	}
	if d.HDR {
		detail += " HDR"
	}
	return name, detail
}

// knobFlyout is a knob's flyout. value is what the stream resolved to,
// shown after "Auto · " while the knob is on auto; names relabel and
// detail the knob's choices.
func (a *App) knobFlyout(m *mui.MenuParts, e *overrideEdit, k knob, icon *mui.SVG, label string, value func() string, names map[string][2]string) {
	shown := func() string {
		cur := e.value(k)
		if v := value(); cur == defaults.Auto && v != "" {
			return "Auto · " + v
		}
		return knobLabel(k, cur)
	}
	cs := knobChoices(k, func() string { return e.value(k) }, func(v string) { e.set(k, v) })
	list := cs.list
	cs.list = func() []choice {
		out := list()
		for i := range out {
			if n, ok := names[out[i].value]; ok {
				out[i].label, out[i].detail = n[0], n[1]
			}
		}
		return out
	}
	a.flyout(m, label, rowParts{icon: icon, value: shown}, rebuildNote, cs, false)
}

func knobLabel(k knob, v string) string {
	if i := indexOf(k.values, v); i >= 0 {
		return k.labels[i]
	}
	return v
}

func knobChoices(k knob, cur func() string, set func(string)) choices {
	return choices{
		list: func() []choice {
			out := make([]choice, len(k.values))
			for i, v := range k.values {
				out[i] = choice{label: k.labels[i], value: v}
			}
			return out
		},
		cur:  cur,
		pick: set,
	}
}

// colorPair is one of the colour flyout's choices: a bit depth with a chroma.
type colorPair struct {
	depth  defaults.BitDepthPref
	chroma defaults.ChromaPref
}

func (p colorPair) label() string {
	ch := "4:2:0"
	if p.chroma == "444" {
		ch = "4:4:4"
	}
	return fmt.Sprintf("%s-bit %s", p.depth, ch)
}

func (p colorPair) value() string { return string(p.depth) + "/" + string(p.chroma) }

var colorPairs = []colorPair{{"8", "420"}, {"10", "420"}, {"10", "444"}}

// colorFlyout sets bit depth and chroma together. The pair in force is the
// overrides' when both are set, else what the stream resolved to.
func (a *App) colorFlyout(m *mui.MenuParts, e *overrideEdit) {
	cur := func() colorPair {
		o := e.o()
		c := colorPair{o.BitDepth, o.Chroma}
		if c.depth == defaults.Auto || c.chroma == defaults.Auto {
			c = resolvedColor(a.tel())
		}
		return c
	}
	cs := choices{
		list: func() []choice {
			c := cur()
			pairs := colorPairs
			if indexOf(pairs, c) < 0 && c.depth != defaults.Auto {
				pairs = append(pairs[:len(pairs):len(pairs)], c)
			}
			reason := no444Reason(a.tel().Profile)
			var out []choice
			for _, p := range pairs {
				ch := choice{label: p.label(), value: p.value()}
				if p.chroma == "444" && p != c {
					ch.reason = reason
				}
				out = append(out, ch)
			}
			return out
		},
		cur: func() string { return cur().value() },
		pick: func(v string) {
			d, c, _ := strings.Cut(v, "/")
			e.update(func(o *defaults.UserOverrides) {
				o.BitDepth, o.Chroma = defaults.BitDepthPref(d), defaults.ChromaPref(c)
			})
		},
	}
	value := func() string {
		if c := cur(); c.depth != defaults.Auto {
			return c.label()
		}
		return ""
	}
	a.flyout(m, "Color", rowParts{icon: theme.IconColor, value: value}, rebuildNote, cs, true)
}

func resolvedColor(tel Telemetry) colorPair {
	p := colorPair{depth: "8", chroma: "420"}
	switch {
	case tel.Profile != nil:
		if tel.Profile.BitDepth == 10 {
			p.depth = "10"
		}
		if tel.Profile.Chroma444 {
			p.chroma = "444"
		}
	case tel.Chroma != 0:
		if tel.Chroma.TenBit() {
			p.depth = "10"
		}
		if tel.Chroma.Full() {
			p.chroma = "444"
		}
	default:
		return colorPair{defaults.Auto, defaults.Auto}
	}
	return p
}

// no444Reason says why this stream cannot take 4:4:4, from what the host
// resolved: empty when it could.
func no444Reason(p *defaults.ResolvedProfile) string {
	if p == nil {
		return ""
	}
	for _, d := range p.Decisions {
		if d.Knob == "chroma" && d.Why == "4:4:4 not on both ends" {
			if p.EncoderAPI != "" {
				return "4:4:4 needs an encoder and a decoder that both do it. This host is encoding on " + p.EncoderAPI + ", without 4:4:4 here."
			}
			return "4:4:4 needs an encoder and a decoder that both do it, and this stream's do not."
		}
	}
	return ""
}

// bitratePanel is Auto, or a bitrate the slider sets.
func (a *App) bitratePanel(m *mui.MenuParts, e *overrideEdit) {
	value := func() string {
		if b := e.o().BitrateMbps; b != 0 {
			return fmt.Sprintf("%d Mbps", b)
		}
		return "Auto · " + formatMbps(a.tel().BitrateMbps) + " Mbps"
	}
	a.controlPanel(m, "Bitrate", rowParts{icon: theme.IconBitrate, value: value}, func(sub *mui.MenuParts) {
		chips(sub, "Bitrate", choices{
			list: fixed([]choice{{label: "Auto", value: "auto"}}),
			cur: func() string {
				if e.o().BitrateMbps == 0 {
					return "auto"
				}
				return ""
			},
			pick: func(string) { e.update(func(o *defaults.UserOverrides) { o.BitrateMbps = 0 }) },
		})
		v := bound(func() float64 {
			if b := e.o().BitrateMbps; b != 0 {
				return float64(b)
			}
			return min(max(a.tel().BitrateMbps, minBitrateMbps), maxManualBitrateMbps)
		}, func(x float64) {
			e.update(func(o *defaults.UserOverrides) { o.BitrateMbps = max(int(math.Round(x/5)*5), minBitrateMbps) })
		})
		panelSlider("Video bitrate", v, minBitrateMbps, maxManualBitrateMbps, func() bool { return e.o().BitrateMbps > 0 },
			fmt.Sprint(minBitrateMbps), fmt.Sprint(maxManualBitrateMbps)+" Mbps")
	})
}

func (a *App) soundGroup(m *mui.MenuParts) {
	groupLabel("Sound & input", false)
	level := func() string {
		s, t := a.settings(), a.tel()
		l := fmt.Sprintf("%.0f %%", s.AudioVolume*100)
		if s.AudioMuted {
			l = "muted"
		}
		if t.MicMuted {
			return l + " · mic off"
		}
		return l + " · mic on"
	}
	a.controlPanel(m, "Sound & mic", rowParts{icon: theme.IconSound, value: level}, func(sub *mui.MenuParts) {
		v := bound(func() float64 { return a.settings().AudioVolume * 100 }, func(x float64) {
			a.updateSettings(func(s *Settings) { s.AudioVolume = math.Round(x) / 100 })
		})
		panelSlider("Volume", v, 0, 100, func() bool { return !a.settings().AudioMuted }, "0", "100 %")
		switchItem(sub, "Mute", func() bool { return a.settings().AudioMuted }, rowParts{icon: theme.IconSound}, nil, func() {
			a.updateSettings(func(s *Settings) { s.AudioMuted = !s.AudioMuted })
		})
		switchItem(sub, "Microphone", func() bool { return !a.tel().MicMuted }, rowParts{icon: theme.IconSound}, a.keyOf(HotkeyMicrophone),
			func() { go a.ToggleMic() })
		hint := func() string { a.tracks(); return a.micHint(a.tel()) }
		mui.Show(func() bool { return hint() != "" }, func() {
			mui.Text(hint).Style(style.Font(theme.FontUI), style.FontSize(theme.TextCaption), style.FixedLineHeight(15),
				style.TextColor(theme.RoleText3), style.Width(style.Fill))
		})
	})
	both := func() bool { s := a.settings(); return s.ClipboardSend && s.ClipboardReceive }
	clip := rowParts{icon: theme.IconClipboard, value: func() string {
		s := a.settings()
		switch {
		case s.ClipboardSend && s.ClipboardReceive:
		case s.ClipboardSend:
			return "send only"
		case s.ClipboardReceive:
			return "receive only"
		}
		return ""
	}}
	switchItem(m, "Shared clipboard", both, clip, nil, func() {
		a.updateSettings(func(s *Settings) {
			on := !(s.ClipboardSend && s.ClipboardReceive)
			s.ClipboardSend, s.ClipboardReceive = on, on
		})
	})
}

// micHint says where the microphone goes, or why it cannot.
func (a *App) micHint(t Telemetry) string {
	a.mu.Lock()
	err := a.micErr
	a.mu.Unlock()
	switch {
	case t.MicDevice != "" && t.MicMuted:
		return "Off · plays into " + t.MicDevice + " on the host"
	case t.MicDevice != "":
		return "Live in " + t.MicDevice + " on the host"
	case err != "":
		return err
	}
	return t.MicHint
}

func (a *App) overlayGroup(m *mui.MenuParts) {
	o := &a.ovl
	groupLabel("Overlay", false)
	caption := func() string {
		if a.ovlTracks().vh < compactBelow {
			return "Compact under a 720 px window"
		}
		return ""
	}
	switchItem(m, "Metrics window", func() bool { return a.ovlTracks().metrics.shown }, rowParts{icon: theme.IconMetrics, caption: caption},
		a.keyOf(HotkeyMetrics), func() {
			o.metrics.toggle(o.vh)
			a.ovlStep()
		})
	hide := m.Item().OnClick(a.toggleHidden)
	menuRow(hide, "Hide button", rowParts{icon: theme.IconHide, trailing: func() { keyBadge(a.keyOf(HotkeyHideButton)) }})
}

// menuFoot is Disconnect, the menu's one destructive action.
func (a *App) menuFoot(m *mui.MenuParts) {
	mui.Row().Style(style.Width(style.Fill), style.Height(48), style.Padding(0, 8), style.Align(style.Center),
		style.BorderWidth(1, 0, 0, 0), style.BorderColor(theme.HUDDivider)).Children(func() {
		d := m.Item().Label("Disconnect").OnClick(a.disconnect).Style(style.Width(style.Fill), style.Height(32), style.Radius(theme.RadiusSm),
			style.BorderWidth(1), style.BorderColor(theme.RoleFault), style.Padding(0, 10), style.Gap(10), style.Align(style.Center),
			style.Cursor(style.CursorPointer), style.Focused(style.Background(theme.RoleFault.Alpha(0.12))))
		d.Children(func() {
			mui.Icon(theme.IconPower).Style(style.Width(16), style.Height(16), style.TextColor(theme.RoleFault))
			mui.Text("Disconnect").Style(style.Font(theme.FontUI), style.FontSize(theme.TextBody), style.FontWeight(600),
				style.TextColor(theme.RoleFault), style.Grow(1))
			k := a.keyOf(HotkeyDisconnect)
			mui.Show(func() bool { return k() != "" }, func() {
				mui.Row().Style(style.Height(18), style.PaddingX(5), style.Align(style.Center), style.Radius(3), style.BorderWidth(1),
					style.BorderColor(theme.RoleFault.Alpha(0.5))).Children(func() {
					mui.Text(k).Style(style.Font(theme.FontMono), style.FontSize(theme.TextMini), style.TextColor(theme.RoleFault), style.SingleLine(true))
				})
			})
		})
	})
}
