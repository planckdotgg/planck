package ui

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
	"github.com/planckdotgg/planck/internal/ui/theme"
	"github.com/planckdotgg/planck/pkg/defaults"
)

func (a *App) hostPage(f *settingsFrame) {
	settingsHeader("Host", "This "+machineWord(a.goos)+", when other devices connect to it.", func() {
		a.hostingCapsule(f)
	})
	columns(1, 1, func() {
		setPanel("This machine", nil, func() { a.entries(f, "host.name", "host.display", "host.encoder", "host.vddPrimary") })
		setPanel("Host policy", func() { caption("beats every client’s choice") }, func() { a.entries(f, "host.policy") })
		a.entries(f, "host.ports")
	}, func() {
		setPanel("Session & privacy", nil, func() {
			a.entries(f, "host.stayAwake", "host.lock", "host.mute", "host.privacy", "host.idle")
		})
		setPanel("Security & pairing", nil, func() {
			a.entries(f, "host.pinMode", "host.pinLAN", "host.tailnet", "host.paired")
		})
		setPanel("Clients", nil, func() { a.entries(f, "host.kick", "host.allowInput", "host.clipboard", "host.fileTransfer") })
	})
}

// hostingCapsule is the Hosting switch, the same state as the rail's foot.
func (a *App) hostingCapsule(f *settingsFrame) {
	on := bound(func() bool { return f.hosting().On }, func(v bool) {
		if _, busy := a.hostingState(a.backend.Hosting()); !busy {
			a.setHosting(v)
		}
	})
	state := func() string { s, _ := a.hostingState(f.hosting()); return s }
	r := mui.SwitchBase(on).Label("Hosting").Description(func() string { return "Hosting, " + state() }).
		Style(style.Height(theme.SizeControlLg), style.PaddingX(theme.Space4), style.Gap(theme.Space3), style.Direction(style.Horizontal),
			style.Align(style.Center), style.Radius(theme.RadiusMd), style.Background(theme.RoleRaised), style.BorderWidth(1),
			style.BorderColor(theme.RoleBorder.Mix(theme.RoleAccent, 0.40)), style.Cursor(style.CursorPointer))
	r.Children(func() {
		label("Hosting").Style(style.FontWeight(600))
		settingsSwitch(func() bool { return f.hosting().On }, false)
	})
}

func (a *App) hostNameRow(f *settingsFrame) {
	f.laneRow("Host name", 124, func() {
		a.drafts.field("Host name", func() string { return f.s().HostName }, a.machineName, 0, func(v string) {
			f.setS(func(s *Settings) { s.HostName = strings.TrimSpace(v) })
		})
	})
}

// displayName is how the capture picker names display id: its number,
// size and rate. "" is the primary display.
func displayName(ds []DisplayInfo, id string) (string, bool) {
	for i, d := range ds {
		if d.ID == id || id == "" && d.Primary {
			return displayLabel(i, d), true
		}
	}
	return "", false
}

func displayLabel(i int, d DisplayInfo) string {
	s := fmt.Sprintf("Display %d · %d×%d", i+1, d.Width, d.Height)
	if d.RefreshHz > 0 {
		s += fmt.Sprintf(" @ %d", d.RefreshHz)
	}
	return s
}

func (a *App) captureDisplayRow(f *settingsFrame) {
	f.laneRow("Capture display", 124, func() {
		mui.DynamicOn(func() string {
			a.tracks()
			k := ""
			for i, d := range a.backend.Displays() {
				k += d.ID + "\x00" + displayLabel(i, d) + "\x00"
			}
			return k
		}, func(string) {
			ds := a.backend.Displays()
			values, labels := []string{""}, []string{"Primary display"}
			for i, d := range ds {
				values = append(values, d.ID)
				labels = append(labels, displayLabel(i, d))
			}
			dropdown("Capture display", func() string { return f.hs().Display },
				func(v string) { f.setHS(func(hs *HostSettings) { hs.Display = v }) }, values, labels, 0)
		})
	})
}

// measuring reports whether Measure again is under way.
func (a *App) measuring() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.measureBusy
}

// measureEncoders times every encoder, one after another, off the main
// thread; Encoders reports the readings.
func (a *App) measureEncoders(gpus []string) {
	a.mu.Lock()
	if a.measureBusy {
		a.mu.Unlock()
		return
	}
	a.measureBusy, a.measureErr = true, ""
	a.mu.Unlock()
	a.bump()
	go func() {
		msg := ""
		for _, g := range gpus {
			if _, err := a.backend.MeasureEncoder(context.Background(), g); err != nil {
				msg = err.Error()
			}
		}
		a.mu.Lock()
		a.measureBusy, a.measureErr = false, msg
		a.mu.Unlock()
		a.Notify()
	}()
}

func (a *App) encoderRows(f *settingsFrame) {
	encoders := func() []EncoderInfo { a.tracks(); return a.backend.Encoders() }
	sel := bound(func() string { return f.s().Encoder }, func(v string) { f.setS(func(s *Settings) { s.Encoder = v }) })
	mui.Column().Style(style.Width(style.Fill), style.Gap(theme.Space2)).Children(func() {
		mui.Row().Style(style.Width(style.Fill), style.MinHeight(28), style.Align(style.Center)).Children(func() {
			f.title("Encoder GPU", theme.RoleText)
			mui.Spacer()
			mui.DynamicOn(func() int {
				switch {
				case locked(a, func() bool { return a.measureBusy }):
					return 1
				case len(encoders()) > 0:
					return 2
				}
				return 0
			}, func(k int) {
				switch k {
				case 1:
					caption("Measuring…")
				case 2:
					textLink("Measure again", theme.RoleText2, func() {
						encs := a.backend.Encoders()
						gpus := make([]string, len(encs))
						for i, e := range encs {
							gpus[i] = e.GPU
						}
						a.measureEncoders(gpus)
					})
				}
			})
		})
		mui.Column().Style(style.Width(style.Fill), style.Radius(theme.RadiusSm), style.BorderWidth(1), style.BorderColor(theme.RoleBorder),
			style.Overflow(style.Clip)).Children(func() {
			encoderOption(sel, "", "Automatic", "the host picks", "")
			mui.For(encoders, func(e EncoderInfo) EncoderInfo { return e }, func(e EncoderInfo) {
				divider()
				reading := ""
				if e.EncodeMs > 0 {
					reading = formatMs(e.EncodeMs) + " ms"
				}
				encoderOption(sel, e.GPU, e.GPU, e.API, reading)
			})
		})
		merr := func() string { return locked(a, func() string { return a.measureErr }) }
		mui.Show(func() bool { return merr() != "" }, func() { warningLine(merr) })
		caption(func() string {
			if len(encoders()) == 1 {
				return "Planck encodes on the GPU that drew the frame. This " + machineWord(a.goos) + " has one."
			}
			return "Planck encodes on the GPU that drew the frame; measured here, same-GPU encode beats sending frames across GPUs."
		})
	})
}

func encoderOption(sel *mui.Signal[string], value, name, detail, reading string) {
	chosen := func() bool { return sel.Get() == value }
	r := mui.RadioBase(sel, value).Label(name).Style(style.Width(style.Fill), style.Height(theme.SizeControlLg), style.PaddingX(theme.Space3),
		style.Direction(style.Horizontal), style.Align(style.Center), style.Gap(theme.Space3), style.Cursor(style.CursorPointer),
		style.Hover(style.Background(theme.RoleRaised)))
	r.Children(func() {
		dot := mui.Box().Style(style.Width(16), style.Height(16), style.NoShrink(true))
		dot.Draw(func(p *mui.Painter, b mui.Rect) {
			if mui.Untrack(chosen) {
				p.Border(b, theme.RoleAccent, 1.5, 8)
				p.Fill(mui.Rect{X: b.X + 4, Y: b.Y + 4, W: 8, H: 8}, theme.RoleAccent, 4)
				return
			}
			p.Border(b, theme.RoleControlEdge, 1.5, 8)
		})
		repaintOn(dot, func() { chosen() })
		label(name).Style(style.FontWeight(500), style.SingleLine(true), style.Shrink(1))
		if detail != "" {
			mono(detail).Style(style.FontSize(theme.TextCaption), style.TextColor(theme.RoleText3), style.Shrink(1))
		}
		mui.Spacer()
		if reading != "" {
			mui.Row().Style(style.Height(22), style.PaddingX(theme.Space2), style.Gap(6), style.Align(style.Center), style.Radius(theme.RadiusXs),
				style.Background(theme.RoleWell)).Children(func() {
				mono("encode p50").Style(style.FontSize(theme.TextCaption), style.TextColor(theme.RoleText2))
				mono(reading).Style(style.FontSize(theme.TextCaption))
			})
		}
	})
}

// policyCodecs are the codecs a host may force.
var (
	policyCodecValues = []defaults.CodecPref{"auto", "hevc", "av1", "h264", "pyrowave"}
	policyCodecLabels = []string{"Auto", "HEVC", "AV1", "H.264", "PyroWave"}
)

// policyRows edit what this host forces on every client.
func (a *App) policyRows(f *settingsFrame) {
	pol := func() defaults.UserOverrides { return f.hs().Policy }
	setPol := func(fn func(p *defaults.UserOverrides)) { f.setHS(func(hs *HostSettings) { fn(&hs.Policy) }) }
	field := func(name string, grow float32, fn func()) {
		mui.Column().Style(style.Grow(grow), style.Basis(0), style.MinWidth(0), style.Gap(4)).Children(func() {
			caption(name).Style(style.FontWeight(500), style.TextColor(theme.RoleText2))
			fn()
		})
	}
	mui.Column().Style(style.Width(style.Fill), style.Gap(theme.Space3)).Children(func() {
		mui.Row().Style(style.Width(style.Fill), style.Gap(theme.Space2)).Children(func() {
			field("Codec", 1, func() {
				dropdown("Policy codec", func() defaults.CodecPref { return pol().Codec },
					func(v defaults.CodecPref) { setPol(func(p *defaults.UserOverrides) { p.Codec = v }) }, policyCodecValues, policyCodecLabels, 0)
			})
			field("Resolution", 1.4, func() {
				dropdown("Policy resolution", func() string { return string(pol().Resolution) },
					func(v string) { setPol(func(p *defaults.UserOverrides) { p.Resolution = defaults.ResolutionPref(v) }) },
					knobResolution.values[:4], resolutionLabels[:4], 0)
			})
			field("Frame rate", 0.8, func() {
				dropdown("Policy frame rate", func() string { return string(pol().FPS) },
					func(v string) { setPol(func(p *defaults.UserOverrides) { p.FPS = defaults.FPSPref(v) }) },
					knobFPS.values, knobFPS.labels, 0)
			})
			field("Bitrate", 1, func() {
				mui.Row().Style(style.Width(style.Fill), style.Gap(4), style.Align(style.Center)).Children(func() {
					a.drafts.field("Policy bitrate", func() string {
						if n := pol().BitrateMbps; n > 0 {
							return strconv.Itoa(n)
						}
						return ""
					}, "Auto", 0, func(s string) {
						setPol(func(p *defaults.UserOverrides) { p.BitrateMbps = a.drafts.bitrate(s, p.BitrateMbps) })
						a.bump()
					})
					mono("Mbps").Style(style.FontSize(theme.TextCaption), style.TextColor(theme.RoleText3), style.NoShrink(true))
				})
			})
		})
		mui.Row().Style(style.Width(style.Fill), style.Gap(theme.Space2), style.Align(style.Center)).Children(func() {
			caption("Allowed colour").Style(style.FontSize(12), style.TextColor(theme.RoleText), style.Width(100))
			chipFixed("4:2:0 8-bit")
			chip("Allow 10-bit", "10-bit", func() bool { return pol().BitDepth != "8" }, 26).OnClick(func() {
				setPol(func(p *defaults.UserOverrides) {
					p.BitDepth = flip[defaults.BitDepthPref](p.BitDepth == "8", defaults.Auto, "8")
				})
			})
			chip("Allow 4:4:4", "4:4:4", func() bool { return pol().Chroma != "420" }, 26).OnClick(func() {
				setPol(func(p *defaults.UserOverrides) {
					p.Chroma = flip[defaults.ChromaPref](p.Chroma == "420", defaults.Auto, "420")
				})
			})
		})
		caption("Anything not on Auto is what every client gets, shown there as Set by host.")
	})
}

// flip returns on when cond, else off, in the type of a preference.
func flip[T ~string](cond bool, on, off string) T {
	if cond {
		return T(on)
	}
	return T(off)
}

// chipFixed is a checked chip that cannot be turned off.
func chipFixed(text string) {
	mui.Row().Label(text+", always allowed").Style(style.Height(26), style.PaddingX(10), style.Gap(6), style.Align(style.Center),
		style.Radius(theme.RadiusXs), style.Background(theme.RoleHover), style.BorderWidth(1), style.BorderColor(theme.RoleBorderStrong)).Children(func() {
		checkMark(11, theme.RoleText)
		mono(text).Style(style.FontSize(theme.TextCaption))
	})
}

// bitrate parses a policy bitrate draft: empty or 0 is Auto, else 5 to
// 1000 Mbps, or old with the reason kept in err.
func (d *drafts) bitrate(s string, old int) int {
	s = strings.TrimSpace(s)
	if s == "" || s == "0" || strings.EqualFold(s, "auto") {
		d.err = ""
		return 0
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < minBitrateMbps || n > maxManualBitrateMbps {
		d.err = fmt.Sprintf("%q is not a bitrate from %d to %d Mbps", s, minBitrateMbps, maxManualBitrateMbps)
		return old
	}
	d.err = ""
	return n
}

// portText reads a port setting: its number, or what 0 means.
func portText(port int, zero string) string {
	if port == 0 {
		return zero
	}
	return strconv.Itoa(port)
}

// portsRow is the ports' disclosure: what they are set to, folded, and
// their fields with what hosting holds now and what is wrong, open. The
// ports are tested each time they come into view, as another app may
// have taken one while they were out of it, and each time they change.
func (a *App) portsRow(f *settingsFrame) {
	ports := func() HostPorts { return f.hs().Ports }
	open := func() bool { a.tracks(); return a.set.portsOpen || f.searching }
	status := mui.NewSignal(PortStatus{})
	bad := func() bool { return open() && status.Get() != (PortStatus{}) }
	mui.Column().Style(style.Width(style.Fill), style.Background(theme.RoleSurface), style.BorderWidth(1), style.BorderColor(theme.RoleBorder),
		style.Radius(theme.RadiusMd), style.Padding(theme.Space3, theme.Space4), style.Gap(theme.Space3)).Children(func() {
		head := mui.ButtonBase().Label("Ports").Checked(open).Style(style.Width(style.Fill), style.MinHeight(22), style.Gap(theme.Space3),
			style.Direction(style.Horizontal), style.Align(style.Center), style.Cursor(style.CursorPointer))
		head.Children(func() {
			mui.Icon(theme.IconChevronRight).Style(style.Width(12), style.Height(12), style.TextColor(theme.RoleText3),
				style.When(open, style.Rotate(90)))
			f.title("Ports", theme.RoleText)
			mui.Spacer()
			mui.Show(bad, func() {
				mui.Icon(theme.IconWarning).Style(style.Width(12), style.Height(12), style.TextColor(theme.RoleFault))
			})
			mono(func() string {
				p := ports()
				return fmt.Sprintf("control %s · media %s · discovery %s", portText(p.Control, "auto"), portText(p.Media, "auto"),
					portText(p.Discovery, "off"))
			}).Style(style.FontSize(theme.TextCaption), style.TextColor(theme.RoleText3))
		})
		head.OnClick(func() {
			if !f.searching {
				a.set.portsOpen = !a.set.portsOpen
				a.bump()
			}
		})
		mui.Show(open, func() {
			mui.Watch(ports, func(p, _ HostPorts) {
				status.Set(a.backend.TestPorts(p))
			})
			mui.Row().Style(style.Width(style.Fill), style.Gap(theme.Space3), style.Align(style.Start)).Children(func() {
				a.portField(f, "Control port", func(p *HostPorts) *int { return &p.Control }, func(u HostPorts) int { return u.Control }, "0 = pick one")
				a.portField(f, "Media port", func(p *HostPorts) *int { return &p.Media }, func(u HostPorts) int { return u.Media }, "0 = pick one")
				a.portField(f, "Discovery port", func(p *HostPorts) *int { return &p.Discovery }, func(u HostPorts) int { return u.Discovery }, "0 = off")
			})
			for _, w := range []struct {
				name string
				why  func(PortStatus) string
			}{
				{"Control", func(s PortStatus) string { return s.Control }},
				{"Media", func(s PortStatus) string { return s.Media }},
				{"Discovery", func(s PortStatus) string { return s.Discovery }},
			} {
				why := func() string { return w.why(status.Get()) }
				mui.Show(func() bool { return why() != "" }, func() {
					warningLine(func() string { return w.name + " port: " + why() })
				})
			}
		})
	})
}

func (a *App) portField(f *settingsFrame, name string, port func(*HostPorts) *int, using func(HostPorts) int, zero string) {
	mui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(4)).Children(func() {
		caption(name).Style(style.FontWeight(500), style.TextColor(theme.RoleText2))
		a.drafts.field(name, func() string { p := f.hs().Ports; return strconv.Itoa(*port(&p)) }, "0", 0, func(v string) {
			n, err := strconv.Atoi(strings.TrimSpace(v))
			if err != nil || n < 0 || n > 65535 {
				a.drafts.err = fmt.Sprintf("%q is not a port from 0 to 65535", v)
			} else {
				a.drafts.err = ""
				f.setHS(func(hs *HostSettings) { *port(&hs.Ports) = n })
			}
			a.bump()
		})
		mono(func() string {
			if h := f.hosting(); h.On {
				return "Currently using " + portText(using(h.Using), "none")
			}
			return zero
		}).Style(style.FontSize(theme.TextMini), style.TextColor(theme.RoleText3))
	})
}

// pinModeRow picks a rotating code or a fixed one, and shows the code.
func (a *App) pinModeRow(f *settingsFrame) {
	fixedMode := func() bool { a.tracks(); return f.hs().FixedPIN != "" || a.set.wantFixed }
	code := func() string {
		hs, h := f.hs(), f.hosting()
		if !fixedMode() && h.On {
			return h.PIN
		}
		return hs.FixedPIN
	}
	f.row("Pairing code", "", func() {
		mode := bound(func() int {
			if fixedMode() {
				return 1
			}
			return 0
		}, func(m int) {
			a.set.wantFixed = m == 1
			if m == 0 {
				f.setHS(func(hs *HostSettings) { hs.FixedPIN = "" })
			}
			a.bump()
		})
		segmented("Pairing code", mode, "Rotating", "Fixed")
		mui.Show(func() bool { return code() != "" }, func() {
			mui.Box().Label("Current code").Style(style.Height(theme.SizeControl), style.PaddingX(theme.Space3), style.Align(style.Center),
				style.Justify(style.Center), style.Radius(theme.RadiusSm), style.Background(theme.RoleWell), style.BorderWidth(1),
				style.BorderColor(theme.RoleBorder)).Children(func() {
				mono(func() string { return spacedPIN(code()) }).Style(style.FontSize(theme.TextBody), style.LetterSpacing(0.08*theme.TextBody))
			})
		})
	})
	mui.DynamicOn(func() int {
		switch {
		case fixedMode():
			return 1
		case !f.hosting().On:
			return 2
		}
		return 0
	}, func(k int) {
		switch k {
		case 1:
			f.row("Fixed code", "Six digits clients type to pair. It stays until you change it.", func() {
				a.drafts.field("Fixed code", func() string { return f.hs().FixedPIN }, "000000", 110, func(v string) {
					if p := cleanPIN(v); len(p) == pinLength && p == strings.TrimSpace(v) {
						a.drafts.err = ""
						f.setHS(func(hs *HostSettings) { hs.FixedPIN = p })
					} else {
						a.drafts.err = "a fixed code is six digits"
					}
					a.bump()
				})
			})
		case 2:
			caption("A new code shows here while this " + machineWord(a.goos) + " hosts, and changes after each pairing.")
		}
	})
}

// spacedPIN reads a six-digit code as "418 207".
func spacedPIN(p string) string {
	if len(p) != pinLength {
		return p
	}
	return p[:3] + " " + p[3:]
}

// ago reads how long ago t was: "2 h ago", "yesterday".
func ago(t, now time.Time) string {
	if t.IsZero() {
		return "never"
	}
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d h ago", int(d.Hours()))
	case d < 48*time.Hour:
		return "yesterday"
	}
	return fmt.Sprintf("%d d ago", int(d.Hours()/24))
}

// pairedTable lists the devices this machine trusts, each with Revoke,
// which asks first.
func (a *App) pairedTable(f *settingsFrame) {
	list := func() []PairedClient { a.tracks(); return a.backend.PairedClients() }
	revoking := func() string { a.tracks(); return a.set.revoking }
	c := mui.Current()
	mui.Column().Label("Paired devices").Style(style.Width(style.Fill), style.Gap(0)).Children(func() {
		mui.Row().Style(style.Width(style.Fill), style.Height(28), style.Align(style.Center), style.Gap(theme.Space2)).Children(func() {
			sectionLabel("Paired device").Style(style.Width(118))
			sectionLabel("Fingerprint").Style(style.Width(104))
			sectionLabel("Last seen").Style(style.Grow(1))
		})
		mui.DynamicOn(func() bool { return len(list()) == 0 }, func(empty bool) {
			if empty {
				divider()
				caption("No device has paired with this " + machineWord(a.goos) + " yet.").Style(style.Margin(theme.Space2, 0, 0))
				return
			}
			mui.For(list, func(p PairedClient) PairedClient { return p }, func(p PairedClient) {
				divider()
				a.pairedRow(p, c, revoking)
			})
			divider()
			mui.Row().Style(style.Width(style.Fill), style.MinHeight(32), style.Align(style.Center), style.Gap(6)).Children(func() {
				mui.DynamicOn(func() bool { return revoking() == "*" }, func(all bool) {
					if all {
						caption("Revoke all? Even tailnet devices will need the pairing code.").Style(style.TextColor(theme.RoleText2), style.Grow(1), style.Shrink(1))
						cardButton(ctaDisconnect, "Revoke all", "Confirm revoke all", nil).Style(style.Height(24)).OnClick(func() { a.revoke("*") })
						cardButton(ctaMuted, "Cancel", "Keep every device", nil).Style(style.Height(24)).OnClick(func() {
							a.set.revoking = ""
							a.bump()
						})
						return
					}
					mui.Icon(theme.IconShieldCheck).Style(style.Width(12), style.Height(12), style.TextColor(theme.RoleDirect))
					caption("marks tailnet devices. All revoked devices need the pairing code.").Style(style.Grow(1), style.Shrink(1))
					textLink("Revoke all", theme.RoleFault, func() {
						a.set.revoking, a.set.revokeErr = "*", ""
						a.bump()
					})
				})
			})
		})
		errText := func() string { a.tracks(); return a.set.revokeErr }
		mui.Show(func() bool { return errText() != "" }, func() { warningLine(errText) })
	})
}

func (a *App) pairedRow(p PairedClient, c *mui.Context, revoking func() string) {
	mui.Row().Style(style.Width(style.Fill), style.Height(34), style.Align(style.Center), style.Gap(theme.Space2)).Children(func() {
		mui.Row().Style(style.Width(118), style.Gap(6), style.Align(style.Center)).Children(func() {
			label(p.Name).Style(style.SingleLine(true), style.Shrink(1))
			if p.TrustedViaTailnet {
				mui.Icon(theme.IconShieldCheck).Label("trusted through your tailnet").
					Style(style.Width(12), style.Height(12), style.TextColor(theme.RoleDirect))
			}
		})
		mono(shortFingerprint(p.Fingerprint)).Style(style.FontSize(12), style.TextColor(theme.RoleText2), style.Width(104))
		seen := "streaming now"
		if !p.Connected {
			seen = ago(p.LastSeen, c.Now())
		}
		mono(seen).Style(style.FontSize(12), style.TextColor(theme.RoleText2), style.Grow(1), style.Shrink(1))
		mui.DynamicOn(func() bool { return revoking() == p.Fingerprint }, func(asking bool) {
			if asking {
				cardButton(ctaDisconnect, "Revoke", "Confirm revoke "+p.Name, nil).Style(style.Height(24)).OnClick(func() { a.revoke(p.Fingerprint) })
				cardButton(ctaMuted, "Keep", "Keep "+p.Name, nil).Style(style.Height(24)).OnClick(func() {
					a.set.revoking = ""
					a.bump()
				})
				return
			}
			b := mui.ButtonBase().Label("Revoke "+p.Name).Group().Style(style.Width(60), style.Height(24), style.Radius(theme.RadiusXs),
				style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), style.BorderWidth(1),
				style.BorderColor(theme.RoleBorder), style.Hover(style.BorderColor(theme.RoleFault)))
			b.Children(func() {
				label("Revoke").Style(style.FontSize(theme.TextCaption), style.TextColor(theme.RoleText2),
					style.GroupHover(style.TextColor(theme.RoleFault)))
			})
			b.OnClick(func() {
				a.set.revoking, a.set.revokeErr = p.Fingerprint, ""
				a.bump()
			})
		})
	})
}

// revoke forgets fp, or every device for "*". Handlers only.
func (a *App) revoke(fp string) {
	var err error
	if fp == "*" {
		err = a.backend.RevokeAllClients()
	} else {
		err = a.backend.RevokeClient(fp)
	}
	a.set.revoking, a.set.revokeErr = "", ""
	if err != nil {
		a.set.revokeErr = err.Error()
	}
	a.bump()
}

// clipboardDirections are what this machine may share while hosting.
var (
	clipboardValues = []ClipboardDirection{ClipboardOff, ClipboardBoth, ClipboardHostToClient, ClipboardClientToHost}
	clipboardLabels = []string{"Off", "Both ways", "To clients", "From clients"}
)

// privacyRow is privacy mode's switch, or why this machine cannot blank
// its displays. One left on where it cannot work stays switchable off.
func (a *App) privacyRow(f *settingsFrame) {
	const title = "Privacy mode — blank the physical displays"
	problem := func() string { a.tracks(); return a.backend.PrivacyModeProblem() }
	mui.DynamicOn(func() bool { return problem() != "" && !f.hs().PrivacyMode }, func(unavailable bool) {
		if unavailable {
			f.unavailableRow(title, mui.Untrack(problem))
			return
		}
		switchRow(f, title, func() string {
			if p := problem(); p != "" {
				return p
			}
			return "The displays stay off while a client streams from a virtual display. Applies from the next stream."
		}, func() bool { return f.hs().PrivacyMode }, func(v bool) { f.setHS(func(hs *HostSettings) { hs.PrivacyMode = v }) })
	})
}

// idleChoices are the idle disconnects on offer, in minutes; 0 is never.
var (
	idleValues = []int{0, 15, 30, 60}
	idleLabels = []string{"Off", "15 min", "30 min", "60 min"}
)

func (a *App) idleRow(f *settingsFrame) {
	f.row("Disconnect idle clients after", "A client that sends no input for this long is disconnected.", func() {
		mui.DynamicOn(func() int {
			if m := f.hs().IdleTimeoutMinutes; !slices.Contains(idleValues, m) {
				return m
			}
			return -1
		}, func(extra int) {
			values, labels := idleValues, idleLabels
			if extra >= 0 {
				values, labels = append(slices.Clone(values), extra), append(slices.Clone(labels), strconv.Itoa(extra)+" min")
			}
			dropdown("Disconnect idle clients after", func() int { return f.hs().IdleTimeoutMinutes },
				func(v int) { f.setHS(func(hs *HostSettings) { hs.IdleTimeoutMinutes = v }) }, values, labels, 110)
		})
	})
}

// kickRow names the device streaming from this machine, with Kick, which
// disconnects it; it may connect again.
func (a *App) kickRow(f *settingsFrame) {
	client := func() string { return f.hosting().Client }
	row(f, "Connected client", func() string {
		if cl := client(); cl != "" {
			return cl + " is streaming now. It may connect again."
		}
		return "No device is streaming from this " + machineWord(a.goos) + "."
	}, func() {
		mui.Show(func() bool { return client() != "" }, func() {
			cardButton(ctaDisconnect, "Kick", func() string { return "Kick " + client() }, nil).Style(style.Height(28)).
				OnClick(func() { a.setSettingsErr(a.backend.KickClient()) })
		})
	})
}
