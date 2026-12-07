package ui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
	"github.com/planckdotgg/planck/internal/ui/theme"
)

func (a *App) audioPage(f *settingsFrame) {
	settingsHeader("Audio", "What this "+machineWord(a.goos)+" plays, its microphone, and the sound it sends.", nil)
	columns(1, 1, func() {
		setPanel("Stream audio", nil, func() { a.entries(f, "audio.stream", "audio.volume", "audio.mute", "audio.output") })
		setPanel("Microphone", nil, func() { a.entries(f, "audio.mic", "audio.micDevice") })
	}, func() {
		setPanel("Audio when hosting", nil, func() { a.entries(f, "audio.hostCapture", "audio.virtualMic", "audio.exclude") })
	})
}

func (a *App) volumeRow(f *settingsFrame) {
	f.row("Volume", "", func() {
		v := bound(func() float64 { return f.s().AudioVolume }, func(x float64) { f.setS(func(s *Settings) { s.AudioVolume = x }) })
		mui.Slider(v, 0, 1).Label("Volume").Style(style.Width(200))
		mono(func() string { return fmt.Sprintf("%.0f %%", v.Get()*100) }).
			Style(style.FontSize(theme.TextCaption), style.TextColor(theme.RoleText2), style.Width(44))
	})
}

// deviceChoices are a device picker's values and labels: first for "",
// then each device, then cur when no device has it any more.
func deviceChoices(devs []AudioDevice, cur, first, gone string) (values, labels []string) {
	values, labels = []string{""}, []string{first}
	for _, d := range devs {
		values = append(values, d.ID)
		labels = append(labels, d.Name)
	}
	if cur != "" && !slices.Contains(values, cur) {
		values = append(values, cur)
		labels = append(labels, gone)
	}
	return values, labels
}

// choicesKey is a dropdown's values and labels, as a comparable key.
type choicesKey struct{ values, labels string }

// choiceDropdown is a dropdown whose choices may change: it is made again
// when they do.
func choiceDropdown(name string, choices func() (values, labels []string), get func() string, set func(string), width float32) {
	mui.DynamicOn(func() choicesKey {
		v, l := choices()
		return choicesKey{strings.Join(v, "\x00"), strings.Join(l, "\x00")}
	}, func(choicesKey) {
		var values, labels []string
		mui.Untrack(func() bool { values, labels = choices(); return true })
		dropdown(name, get, set, values, labels, width)
	})
}

func (a *App) outputDeviceRow(f *settingsFrame) {
	f.laneRow("Output device", 124, func() {
		choiceDropdown("Output device", func() ([]string, []string) {
			return deviceChoices(f.audioDevices().Outputs, f.s().OutputDevice, "System default", "Unplugged, plays on the default")
		}, func() string { return f.s().OutputDevice }, func(v string) { f.setS(func(s *Settings) { s.OutputDevice = v }) }, 0)
	})
	caption("A change applies from the next stream.")
}

func (a *App) micDeviceRow(f *settingsFrame) {
	f.laneRow("Microphone device", 124, func() {
		choiceDropdown("Microphone device", func() ([]string, []string) {
			return deviceChoices(f.audioDevices().Inputs, f.s().MicDevice, "System default", "Unplugged, records from the default")
		}, func() string { return f.s().MicDevice }, func(v string) { f.setS(func(s *Settings) { s.MicDevice = v }) }, 0)
	})
}

// hostCaptureRow is the sound a host streams: on macOS, ScreenCaptureKit's
// mix of everything but Planck; elsewhere, one output device or all of
// them.
func (a *App) hostCaptureRow(f *settingsFrame) {
	if a.goos == "darwin" {
		f.laneRow("Capture device", 124, func() {
			mui.Row().Label("Capture device: System mix").Style(style.Grow(1), style.Height(theme.SizeControl), style.PaddingX(10),
				style.Align(style.Center), style.Radius(theme.RadiusSm), style.Background(theme.RoleWell), style.BorderWidth(1),
				style.BorderColor(theme.RoleBorder)).Children(func() {
				mono("System mix · ScreenCaptureKit").Style(style.FontSize(12), style.TextColor(theme.RoleText2))
			})
		})
		return
	}
	f.laneRow("Capture device", 124, func() {
		choiceDropdown("Capture device", func() ([]string, []string) {
			return deviceChoices(f.audioDevices().Outputs, f.hs().AudioDevice, "Everything this PC plays", "Unplugged, streams everything")
		}, func() string { return f.hs().AudioDevice }, func(v string) { f.setHS(func(hs *HostSettings) { hs.AudioDevice = v }) }, 0)
	})
}

// virtualMicRow picks where a client's microphone plays on this machine.
func (a *App) virtualMicRow(f *settingsFrame) {
	f.laneRow("Virtual mic sink", 124, func() {
		choiceDropdown("Virtual mic sink", func() ([]string, []string) {
			values, labels := []string{""}, []string{"Auto (find a virtual mic)"}
			for _, d := range f.audioDevices().Outputs {
				values = append(values, d.ID)
				labels = append(labels, d.Name)
			}
			values, labels = append(values, VirtualMicOff), append(labels, "Off")
			if cur := f.hs().VirtualMic; !slices.Contains(values, cur) {
				values, labels = append(values, cur), append(labels, cur)
			}
			return values, labels
		}, func() string { return f.hs().VirtualMic }, func(v string) { f.setHS(func(hs *HostSettings) { hs.VirtualMic = v }) }, 0)
	})
	mui.Show(func() bool { return f.hs().VirtualMic != VirtualMicOff }, func() {
		virtualAudioStatusLine(func() VirtualAudioStatus { a.tracks(); return a.backend.VirtualAudio() })
	})
}

// virtualAudioStatusLine says whether Planck Virtual Audio is running and,
// when not, what Auto falls back to and how to install it.
func virtualAudioStatusLine(status func() VirtualAudioStatus) {
	type look struct {
		bars int
		col  style.Color
		text string
	}
	lk := func() look {
		switch st := status(); {
		case st.Active:
			return look{3, theme.RoleDirect, "Planck Virtual Audio is running."}
		case st.DeviceName != "":
			return look{1, theme.RoleRelay, "Auto plays into " + st.DeviceName + "."}
		}
		return look{0, theme.RoleText3, "No virtual mic found."}
	}
	hint := func() string { return status().InstallHint }
	mui.Column().Label("Virtual audio status").Style(style.Width(style.Fill), style.Gap(theme.Space1)).Children(func() {
		mui.Row().Style(style.Width(style.Fill), style.Gap(theme.Space2), style.Align(style.Center)).Children(func() {
			sliceMeter(func() int { return lk().bars }, 3, func() style.Color { return lk().col })
			secondary(func() string { return lk().text }).Style(style.Grow(1), style.Shrink(1))
		})
		mui.Show(func() bool { return hint() != "" }, func() {
			caption(hint).Style(style.FixedLineHeight(theme.LeadingCaption))
		})
	})
}

// quickApps are the apps people most often keep out of a stream's sound.
var quickApps = []string{"Discord", "Microsoft Teams", "Slack"}

// excludeAppsRow is the apps left out of the sound a host streams: a chip
// each with its remove, and + App, which opens a field and quick picks.
func (a *App) excludeAppsRow(f *settingsFrame) {
	names := func() []string { return f.hs().ExcludeApps.Names() }
	setNames := func(fn func(names []string) []string) {
		f.setHS(func(hs *HostSettings) { hs.ExcludeApps = NewAppList(fn(slices.Clone(hs.ExcludeApps.Names()))...) })
	}
	add := func(n string) { setNames(func(ns []string) []string { return append(ns, n) }) }
	adding := func() bool { a.tracks(); return a.set.appAdding }
	mui.Column().Label("Leave out apps").Style(style.Width(style.Fill), style.Gap(theme.Space2)).Children(func() {
		f.laneRow("Leave out", 124, func() {
			mui.Row().Style(style.Grow(1), style.Shrink(1), style.Wrap(true), style.Gap(theme.Space2), style.Align(style.Center)).Children(func() {
				mui.For(names, func(n string) string { return n }, func(n string) {
					mui.Row().Style(style.Height(26), style.PaddingStart(10), style.PaddingEnd(4), style.Gap(4), style.Align(style.Center),
						style.Radius(theme.RadiusXs), style.BorderWidth(1), style.BorderColor(theme.RoleBorderStrong)).Children(func() {
						mono(n).Style(style.FontSize(theme.TextCaption))
						closeButton("Stop leaving out "+n, func() {
							setNames(func(ns []string) []string { return slices.DeleteFunc(ns, func(s string) bool { return s == n }) })
						})
					})
				})
				mui.Show(func() bool { return !adding() }, func() {
					b := mui.ButtonBase().Label("Add an app to leave out").Style(style.Height(26), style.PaddingX(10), style.Align(style.Center),
						style.Radius(theme.RadiusXs), style.Cursor(style.CursorPointer))
					b.Draw(func(p *mui.Painter, r mui.Rect) { p.StrokeDashed(r, theme.RoleBorderStrong, theme.RadiusXs, 1) })
					b.Children(func() { caption("+ App").Style(style.TextColor(theme.RoleText2)) })
					b.OnClick(func() {
						a.set.appAdding = true
						a.set.appDraft.Set("")
						a.bump()
					})
				})
			})
		})
		mui.Show(adding, func() { a.appPicker(names, add) })
		if a.goos != "darwin" {
			caption("Leaving apps out needs a macOS host for now. This PC streams everything but Planck.").Style(style.FixedLineHeight(theme.LeadingCaption))
		}
	})
}

// appPicker adds an app by name, typed or picked from the common and the
// running ones.
func (a *App) appPicker(have func() []string, add func(string)) {
	closePicker := func() {
		a.set.appAdding = false
		a.set.appDraft.Set("")
		a.bump()
	}
	in := mui.TextInput(a.set.appDraft).Placeholder("App name, as Discord").OnSubmit(func() {
		if n := strings.TrimSpace(a.set.appDraft.Peek()); n != "" {
			add(n)
		}
		a.set.appDraft.Set("")
	})
	in.Label("App name").OnShortcut(0, mui.KeyEscape, closePicker).Style(style.Width(style.Fill), style.Height(theme.SizeControl),
		style.Radius(theme.RadiusSm), style.Font(theme.FontMono), style.FontSize(12), style.Background(theme.RoleRaised),
		style.BorderWidth(1), style.BorderColor(theme.RoleControlEdge))
	picks := func() []string {
		a.tracks()
		var picks []string
		taken := have()
		for _, n := range append(slices.Clone(quickApps), a.backend.RunningApps()...) {
			if len(picks) == 12 {
				break
			}
			same := func(s string) bool { return strings.EqualFold(s, n) }
			if strings.TrimSpace(n) != "" && !slices.ContainsFunc(taken, same) && !slices.ContainsFunc(picks, same) {
				picks = append(picks, n)
			}
		}
		return picks
	}
	mui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(theme.Space2), style.Align(style.Center)).Children(func() {
		mui.For(picks, func(n string) string { return n }, func(n string) {
			chip("Leave out "+n, "+ "+n, fixed(false), 26).OnClick(func() { add(n) })
		})
		mui.Spacer()
		textLink("Done", theme.RoleText2, closePicker)
	})
}
