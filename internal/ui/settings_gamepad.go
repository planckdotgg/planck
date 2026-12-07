package ui

import (
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
	"github.com/planckdotgg/planck/internal/ui/theme"
	"github.com/planckdotgg/planck/pkg/config"
	"github.com/planckdotgg/planck/pkg/gamepad"
)

// gamepadEdit is the Gamepad page's own state.
type gamepadEdit struct {
	// sel is the controller the preview and mapping show, by ID; target
	// is the input the mapping controls act on, by SDL name.
	sel    string
	target string
	// err is the last mapping action's failure, note its success.
	err, note string
}

// padPoll is how often a page showing controllers asks for them again:
// the live state moves with no change of the backend's to tell.
const padPoll = time.Second / 30

func (a *App) gamepadPage(f *settingsFrame) {
	settingsHeader("Gamepad", "Controllers on this "+machineWord(a.goos)+", and what clients’ controllers become.", nil)
	f.gamepads()
	columns(1, 1, func() {
		setPanel("Connected controllers", nil, func() {
			mui.DynamicOn(func() bool { return len(f.gamepads()) == 0 }, func(empty bool) {
				if empty {
					a.entries(f, "gamepad.controllers")
					return
				}
				a.entries(f, "gamepad.controllers", "gamepad.preview", "gamepad.mapping")
			})
		})
		setPanel("Calibration and feel", nil, func() {
			a.entries(f, "gamepad.leftDeadzone", "gamepad.rightDeadzone", "gamepad.trigger", "gamepad.invertLeft", "gamepad.invertRight",
				"gamepad.rumble", "gamepad.rumbleStrength")
		})
	}, func() {
		setPanel("When hosting", nil, func() { a.entries(f, "gamepad.allowGuests", "gamepad.virtualType", "gamepad.driver") })
		setPanel("Controller slots", nil, func() { a.entries(f, "gamepad.slots") })
	})
}

// gamepads are the backend's controllers, asked padPoll apart while the
// view that first asked shows, and only by a row that shows them.
func (f *settingsFrame) gamepads() []GamepadInfo {
	if f.pads == nil {
		a := f.a
		tick := mui.NewSignal[uint64](0)
		f.pads = mui.NewMemoFunc(func() []GamepadInfo {
			a.tracks()
			tick.Get()
			return a.backend.Gamepads()
		}, func(x, y []GamepadInfo) bool { return reflect.DeepEqual(x, y) })
		c := mui.Current()
		var cancel func()
		var poll func()
		poll = func() {
			tick.Set(tick.Peek() + 1)
			cancel = c.After(padPoll, poll)
		}
		cancel = c.After(padPoll, poll)
		mui.OnCleanup(func() { cancel() })
	}
	return f.pads.Get()
}

// selectedPad is the controller the preview and mapping act on: the one
// picked, else the first.
func (a *App) selectedPad(f *settingsFrame) (GamepadInfo, bool) {
	pads := f.gamepads()
	a.tracks()
	for _, p := range pads {
		if p.ID == a.set.pad.sel {
			return p, true
		}
	}
	if len(pads) > 0 {
		return pads[0], true
	}
	return GamepadInfo{}, false
}

// padIDs are the controllers' IDs, a key for what to make again.
func (f *settingsFrame) padIDs() string {
	var b strings.Builder
	for _, p := range f.gamepads() {
		b.WriteString(p.ID + "\x00")
	}
	return b.String()
}

func (a *App) controllerList(f *settingsFrame) {
	mui.DynamicOn(f.padIDs, func(ids string) {
		if ids == "" {
			mui.Column().Label("No controllers").Style(style.Width(style.Fill), style.Padding(theme.Space4, 0), style.Gap(theme.Space1)).Children(func() {
				f.title("No controllers attached", theme.RoleText)
				caption("Plug one in, or pair it over Bluetooth. It shows here as soon as this " + machineWord(a.goos) + " sees it.").
					Style(style.FixedLineHeight(theme.LeadingCaption))
			})
			return
		}
		mui.Column().Style(style.Width(style.Fill), style.Gap(2)).Children(func() {
			for _, p := range mui.Untrack(f.gamepads) {
				id := p.ID
				a.controllerRow(func() GamepadInfo {
					for _, q := range f.gamepads() {
						if q.ID == id {
							return q
						}
					}
					return GamepadInfo{ID: id}
				}, func() bool { s, _ := a.selectedPad(f); return s.ID == id })
			}
		})
	})
}

// padLook is what a controller row shows of its controller.
type padLook struct {
	name, transport string
	battery, slot   int
}

func (a *App) controllerRow(pad func() GamepadInfo, selected func() bool) {
	look := func() padLook { p := pad(); return padLook{p.Name, p.Transport, p.BatteryPct, p.Slot} }
	b := mui.ButtonBase().Label(func() string { return look().name }).Selected(selected).Style(style.Width(style.Fill), style.MinHeight(40),
		style.PaddingX(10), style.Gap(theme.Space3), style.Direction(style.Horizontal), style.Align(style.Center), style.Radius(theme.RadiusSm),
		style.Cursor(style.CursorPointer), style.Hover(style.Background(theme.RoleHover)), style.When(selected, style.Background(theme.RoleRaised)))
	b.Children(func() {
		mui.DynamicOn(look, func(p padLook) {
			mui.Column().Style(style.Grow(1), style.Shrink(1), style.Gap(2)).Children(func() {
				label(p.name).Style(style.FontWeight(500), style.SingleLine(true))
				caption("Pad " + strconv.Itoa(p.slot+1) + " in a stream")
			})
			if p.battery >= 0 {
				mui.Row().Label("Battery "+strconv.Itoa(p.battery)+" %").Style(style.Gap(4), style.Align(style.Center)).Children(func() {
					col := theme.RoleDirect
					if p.battery <= 25 {
						col = theme.RoleFault
					}
					sliceMeter(fixed((p.battery+24)/25), 4, fixed(col))
					mono(strconv.Itoa(p.battery)+" %").Style(style.FontSize(theme.TextCaption), style.TextColor(theme.RoleText2))
				})
			}
			if p.transport != "" {
				mui.Box().Style(style.Height(20), style.PaddingX(6), style.Align(style.Center), style.Justify(style.Center),
					style.Radius(theme.RadiusXs), style.BorderWidth(1), style.BorderColor(theme.RoleBorderStrong)).Children(func() {
					mono(p.transport).Style(style.FontSize(theme.TextMini), style.TextColor(theme.RoleText2))
				})
			}
		})
	})
	b.OnClick(func() {
		a.set.pad.sel = mui.Untrack(pad).ID
		a.set.pad.err, a.set.pad.note = "", ""
		a.bump()
	})
}

// padButtons are the buttons the live state shows, in XInput order.
var padButtons = []struct {
	bit  uint32
	name string
}{
	{gamepad.ButtonA, "A"}, {gamepad.ButtonB, "B"}, {gamepad.ButtonX, "X"}, {gamepad.ButtonY, "Y"},
	{gamepad.ButtonLeftShoulder, "LB"}, {gamepad.ButtonRightShoulder, "RB"},
	{gamepad.ButtonBack, "Back"}, {gamepad.ButtonStart, "Start"}, {gamepad.ButtonGuide, "Guide"},
	{gamepad.ButtonLeftThumb, "LS"}, {gamepad.ButtonRightThumb, "RS"},
	{gamepad.ButtonDPadUp, "↑"}, {gamepad.ButtonDPadDown, "↓"}, {gamepad.ButtonDPadLeft, "←"}, {gamepad.ButtonDPadRight, "→"},
}

// livePreview is the selected controller's state as a stream sends it,
// and Test rumble.
func (a *App) livePreview(f *settingsFrame) {
	state := func() GamepadState { p, _ := a.selectedPad(f); return p.State }
	mui.Show(func() bool { _, ok := a.selectedPad(f); return ok }, func() {
		mui.Column().Label("Live state").Style(style.Width(style.Fill), style.Gap(theme.Space2)).Children(func() {
			mui.Row().Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
				f.title("Live state", theme.RoleText)
				mui.Spacer()
				button(buttonSecondary, "Test rumble", false).OnClick(func() {
					p := mui.Untrack(func() GamepadInfo { p, _ := a.selectedPad(f); return p })
					a.set.pad.err, a.set.pad.note = "", ""
					if err := a.backend.TestGamepadRumble(p.ID); err != nil {
						a.set.pad.err = "Could not rumble: " + err.Error()
					}
					a.bump()
				})
			})
			mui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(4)).Children(func() {
				for _, pb := range padButtons {
					padButton(pb.name, func() bool { return state().Buttons&pb.bit != 0 })
				}
			})
			axisRow("Left stick", func() float64 { return stickNorm(state().LX) }, func() float64 { return stickNorm(state().LY) })
			axisRow("Right stick", func() float64 { return stickNorm(state().RX) }, func() float64 { return stickNorm(state().RY) })
			mui.Row().Style(style.Width(style.Fill), style.Gap(theme.Space3), style.Align(style.Center)).Children(func() {
				triggerBar("LT", func() uint8 { return state().LT })
				triggerBar("RT", func() uint8 { return state().RT })
			})
		})
	})
}

func stickNorm(v int16) float64 { return float64(v) / 32767 }

func padButton(name string, down func() bool) {
	box := mui.Box().Label(func() string {
		if down() {
			return name + " pressed"
		}
		return name + " released"
	}).Style(style.Height(22), style.MinWidth(26), style.PaddingX(6), style.Align(style.Center), style.Justify(style.Center),
		style.Radius(theme.RadiusXs), style.BorderWidth(1), style.BorderColor(theme.RoleBorder),
		style.When(down, style.Background(theme.RoleAccent), style.BorderColor(theme.RoleAccent)))
	box.Children(func() {
		mono(name).Style(style.FontSize(theme.TextMini), style.TextColor(theme.RoleText3), style.When(down, style.TextColor(theme.RoleOnAccent)))
	})
}

// axisRow shows a stick's X and Y, each a bar from the centre and its
// value in percent.
func axisRow(name string, x, y func() float64) {
	mui.Row().Label(func() string { return fmt.Sprintf("%s X %+.0f %%, Y %+.0f %%", name, x()*100, y()*100) }).
		Style(style.Width(style.Fill), style.Gap(theme.Space3), style.Align(style.Center)).Children(func() {
		caption(name).Style(style.Width(84))
		for _, v := range [2]func() float64{x, y} {
			bar := mui.Box().Style(style.Grow(1), style.Basis(0), style.Height(6))
			bar.Draw(func(p *mui.Painter, r mui.Rect) {
				p.Fill(r, theme.RoleWell, 3)
				mid := r.X + r.W/2
				w := float32(mui.Untrack(v)) * r.W / 2
				if w < 0 {
					p.Fill(mui.Rect{X: mid + w, Y: r.Y, W: -w, H: r.H}, theme.RoleAccent, 3)
				} else {
					p.Fill(mui.Rect{X: mid, Y: r.Y, W: w, H: r.H}, theme.RoleAccent, 3)
				}
				p.Fill(mui.Rect{X: mid - 0.5, Y: r.Y - 1, W: 1, H: r.H + 2}, theme.RoleBorderStrong, 0)
			})
			repaintOn(bar, func() { v() })
			mono(func() string { return fmt.Sprintf("%+4.0f", v()*100) }).
				Style(style.FontSize(theme.TextCaption), style.TextColor(theme.RoleText2), style.Width(36))
		}
	})
}

func triggerBar(name string, v func() uint8) {
	frac := func() float32 { return float32(v()) / 255 }
	mui.Row().Label(func() string { return fmt.Sprintf("%s %.0f %%", name, frac()*100) }).
		Style(style.Grow(1), style.Basis(0), style.Gap(theme.Space2), style.Align(style.Center)).Children(func() {
		mono(name).Style(style.FontSize(theme.TextCaption), style.TextColor(theme.RoleText2), style.Width(20))
		bar := mui.Box().Style(style.Grow(1), style.Height(6))
		bar.Draw(func(p *mui.Painter, r mui.Rect) {
			p.Fill(r, theme.RoleWell, 3)
			p.Fill(mui.Rect{X: r.X, Y: r.Y, W: r.W * mui.Untrack(frac), H: r.H}, theme.RoleAccent, 3)
		})
		repaintOn(bar, func() { frac() })
	})
}

// padInputs are the inputs a mapping binds, by SDL name, and how the
// picker names them.
var (
	padInputs = func() []string {
		out := make([]string, gamepad.NumInputs)
		for i := range out {
			out[i] = gamepad.Input(i).String()
		}
		return out
	}()
	padInputLabels = []string{"A", "B", "X", "Y", "Back", "Guide", "Start", "Left stick press", "Right stick press",
		"Left bumper", "Right bumper", "D-pad up", "D-pad down", "D-pad left", "D-pad right",
		"Left stick X", "Left stick Y", "Right stick X", "Right stick Y", "Left trigger", "Right trigger"}
)

func padInputLabel(name string) string {
	if i := indexOf(padInputs, name); i >= 0 {
		return padInputLabels[i]
	}
	return name
}

// learnPrompt says what to move for target while Map waits.
func learnPrompt(target string) string {
	l := padInputLabel(target)
	switch target {
	case "leftx", "rightx":
		return "Push the stick for " + l + " to the right."
	case "lefty", "righty":
		return "Push the stick for " + l + " down."
	case "lefttrigger", "righttrigger":
		return "Pull the trigger for " + l + "."
	}
	return "Press the control for " + l + "."
}

// bindingText is what drives target in a mapping line, "" when nothing.
func bindingText(line, target string) string {
	m, err := gamepad.ParseSDLMapping(line)
	in, ierr := gamepad.ParseInput(target)
	if err != nil || ierr != nil {
		return ""
	}
	parts := []string{}
	if b := m.Bindings[in].String(); b != "" {
		parts = append(parts, b)
	}
	for i, sign := range [2]string{"+", "-"} {
		if b := m.Halves[in][i].String(); b != "" {
			parts = append(parts, sign+" "+b)
		}
	}
	return strings.Join(parts, ", ")
}

// padTarget is the input the mapping acts on.
func (a *App) padTarget() string {
	a.tracks()
	if t := a.set.pad.target; indexOf(padInputs, t) >= 0 {
		return t
	}
	return padInputs[0]
}

// mappingRows pick an input of the selected controller to map, unmap or
// reset, and copy or paste the whole mapping as an SDL gamecontrollerdb
// line.
func (a *App) mappingRows(f *settingsFrame) {
	ed := &a.set.pad
	pad := func() GamepadInfo { p, _ := a.selectedPad(f); return p }
	c := mui.Current()
	mui.Show(func() bool { _, ok := a.selectedPad(f); return ok }, func() {
		mui.Column().Label("Button mapping").Style(style.Width(style.Fill), style.Gap(theme.Space2)).Children(func() {
			row(f, "Button mapping", func() string { return mappingHelp(pad()) }, func() {})
			mui.Row().Style(style.Width(style.Fill), style.Gap(theme.Space2), style.Align(style.Center)).Children(func() {
				dropdown("Input to map", a.padTarget, func(v string) {
					ed.target = v
					a.bump()
				}, padInputs, padInputLabels, 168)
				mono(func() string {
					if b := bindingText(pad().Mapping, a.padTarget()); b != "" {
						return b
					}
					return "unmapped"
				}).Style(style.FontSize(12), style.TextColor(theme.RoleText2), style.Grow(1), style.Shrink(1), style.SingleLine(true))
			})
			mui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(theme.Space2)).Children(func() {
				act := func(text string, do func(id, target string) error) {
					button(buttonSecondary, text, false).OnClick(func() {
						ed.err, ed.note = "", ""
						if err := do(mui.Untrack(pad).ID, mui.Untrack(a.padTarget)); err != nil {
							ed.err = err.Error()
						}
						a.bump()
					})
				}
				act("Map", a.backend.MapGamepadButton)
				act("Unmap", a.backend.UnmapGamepadButton)
				act("Reset to default", func(id, _ string) error { return a.backend.ResetGamepadMapping(id) })
				button(buttonGhost, "Copy SDL map", false).OnClick(func() {
					c.WriteClipboard(mui.Untrack(pad).Mapping)
					ed.err, ed.note = "", "Copied the mapping."
					a.bump()
				})
				button(buttonGhost, "Paste SDL map", false).OnClick(func() {
					ed.err, ed.note = "", ""
					if err := a.backend.SetGamepadSDLMapping(mui.Untrack(pad).ID, c.Clipboard().Text()); err != nil {
						ed.err = "That is not an SDL mapping: " + strings.TrimPrefix(err.Error(), "gamepad: ")
					} else {
						ed.note = "Pasted the mapping."
					}
					a.bump()
				})
			})
			mui.DynamicOn(func() [3]string {
				a.tracks()
				return [3]string{pad().Learning, ed.err, ed.note}
			}, func(k [3]string) {
				switch {
				case k[0] != "":
					infoWell(learnPrompt(k[0]) + " Map waits ten seconds.")
				case k[1] != "":
					warningLine(k[1])
				case k[2] != "":
					caption(k[2]).Style(style.TextColor(theme.RoleDirect))
				}
			})
		})
	})
}

func mappingHelp(p GamepadInfo) string {
	if p.Custom {
		return "A saved mapping for every " + p.Name + "."
	}
	return "The default mapping for " + p.Name + "."
}

// percentRow is a 0 to limit percent slider of the gamepad setting field
// picks.
func (f *settingsFrame) percentRow(title, help string, field func(*GamepadSettings) *int, limit int) {
	get := func() int { gp := f.gp(); return *field(&gp) }
	f.row(title, help, func() {
		x := bound(func() float64 { return float64(get()) }, func(v float64) {
			f.setGP(func(gp *GamepadSettings) { *field(gp) = int(math.Round(v)) })
		})
		mui.Slider(x, 0, float64(limit)).Label(title).Style(style.Width(160))
		mono(func() string { return strconv.Itoa(get()) + " %" }).
			Style(style.FontSize(theme.TextCaption), style.TextColor(theme.RoleText2), style.Width(44))
	})
}

// The limits of GamepadSettings' percentages.
const (
	gamepadMaxDeadzone = config.MaxGamepadDeadzone
	gamepadMaxTrigger  = config.MaxGamepadTriggerThreshold
	gamepadMaxRumble   = config.MaxGamepadRumbleStrength
)

var (
	virtualPadValues = []string{VirtualPadXbox360, VirtualPadDS4, VirtualPadDualSense}
	virtualPadLabels = []string{"Xbox 360", "DualShock 4", "DualSense"}
)

func (a *App) padStatus() VirtualPadStatus { a.tracks(); return a.backend.VirtualPadStatus() }

func (a *App) virtualTypeRow(f *settingsFrame) {
	f.row("Virtual controller type", "What games see a client’s controllers as.", func() {
		dropdown("Virtual controller type", func() string { return f.gp().VirtualType },
			func(v string) { f.setGP(func(gp *GamepadSettings) { gp.VirtualType = v }) }, virtualPadValues, virtualPadLabels, 160)
	})
	mui.Show(func() bool {
		st := a.padStatus()
		return f.gp().VirtualType == VirtualPadDualSense && st.Installed && st.Effective(gamepad.PadDualSense) != gamepad.PadDualSense
	}, func() {
		infoWell(func() string {
			return a.padStatus().DriverName + " has no DualSense. Games see a DualShock 4, which most treat the same."
		})
	})
}

// driverLook is what the virtual gamepad driver line shows.
type driverLook struct {
	installed  bool
	text, hint string
}

// virtualPadStatusLine says whether this machine has a virtual controller
// driver and, when not, how to get one.
func (a *App) virtualPadStatusLine(f *settingsFrame) {
	look := func() driverLook {
		switch st := a.padStatus(); {
		case st.Installed:
			return driverLook{true, st.DriverName + " is installed.", ""}
		case st.DriverName != "":
			return driverLook{false, st.DriverName + " is not installed.", st.InstallHint}
		case st.InstallHint == "":
			return driverLook{false, "Checking for a virtual gamepad driver…", ""}
		default:
			return driverLook{false, st.InstallHint, ""}
		}
	}
	f.row("Virtual gamepad driver", "", func() {})
	mui.Column().Label("Virtual gamepad driver status").Style(style.Width(style.Fill), style.Gap(theme.Space1)).Children(func() {
		mui.Row().Style(style.Width(style.Fill), style.Gap(theme.Space2), style.Align(style.Center)).Children(func() {
			sliceMeter(func() int {
				if look().installed {
					return 3
				}
				return 0
			}, 3, func() style.Color {
				if look().installed {
					return theme.RoleDirect
				}
				return theme.RoleText3
			})
			secondary(func() string { return look().text }).Style(style.Grow(1), style.Shrink(1))
		})
		hint := func() string { return look().hint }
		mui.Show(func() bool { return hint() != "" }, func() {
			caption(hint).Style(style.FixedLineHeight(theme.LeadingCaption))
		})
	})
}

// slotsKey is the host's slots, a key for what to make again: "" when
// it is not hosting.
func (a *App) slotsKey() string {
	a.tracks()
	slots := a.backend.HostGamepadSlots()
	if slots == nil {
		return ""
	}
	return fmt.Sprint(slots)
}

// slotRows are the host's four virtual controller slots, each with its
// moves, and Reset slots.
func (a *App) slotRows(f *settingsFrame) {
	mui.Column().Label("Controller slots").Style(style.Width(style.Fill), style.Gap(theme.Space2)).Children(func() {
		mui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(theme.Space4)).Children(func() {
			mui.Column().Style(style.Grow(1), style.Shrink(1), style.Gap(2)).Children(func() {
				f.title("Controller slots", theme.RoleText)
				caption("A game’s players 1 to 4. A client’s controllers take them in the order they first send input.").
					Style(style.FixedLineHeight(theme.LeadingCaption))
			})
			mui.Show(func() bool { return a.slotsKey() != "" }, func() {
				button(buttonSecondary, "Reset slots", false).OnClick(func() { a.setSettingsErr(a.backend.ResetGamepadSlots()) })
			})
		})
		mui.DynamicOn(a.slotsKey, func(key string) {
			if key == "" {
				caption("Slots fill while this " + machineWord(a.goos) + " hosts.").Style(style.TextColor(theme.RoleText3))
				return
			}
			slots := a.backend.HostGamepadSlots()
			for i, s := range slots {
				mui.Row().Style(style.Width(style.Fill), style.MinHeight(32), style.Gap(theme.Space2), style.Align(style.Center)).Children(func() {
					mono(strconv.Itoa(s.Slot+1)).Style(style.FontSize(12), style.TextColor(theme.RoleText3), style.Width(16))
					who, col := "Empty", theme.RoleText3
					if s.Pad >= 0 {
						who, col = "Client controller "+strconv.Itoa(s.Pad+1), theme.RoleText
					}
					label(who).Style(style.TextColor(col), style.Grow(1), style.Shrink(1), style.SingleLine(true))
					move := func(dir string, to int) {
						off := to < 0 || to >= len(slots)
						b := mui.ButtonBase().Label("Move slot "+strconv.Itoa(s.Slot+1)+" "+strings.ToLower(dir)).Disabled(off).Group().
							Style(style.Height(theme.SizeControl), style.PaddingX(theme.Space2), style.Align(style.Center), style.Radius(theme.RadiusSm))
						fg := style.Of(style.TextColor(theme.RoleBorderStrong))
						if !off {
							b.Style(style.Cursor(style.CursorPointer), style.Hover(style.Background(theme.RoleHover)))
							fg = style.Of(style.TextColor(theme.RoleText2), style.GroupHover(style.TextColor(theme.RoleText)))
						}
						b.Children(func() { label(dir).Style(style.FontWeight(600), fg) })
						b.OnClick(func() { a.setSettingsErr(a.backend.ReorderGamepadSlot(i, to)) })
					}
					move("Up", i-1)
					move("Down", i+1)
				})
			}
		})
	})
}
