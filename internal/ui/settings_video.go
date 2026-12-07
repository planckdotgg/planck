package ui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
	"github.com/planckdotgg/planck/internal/ui/theme"
	"github.com/planckdotgg/planck/pkg/defaults"
)

// resolutionLabels are the Resolution dropdown's: literal 16:9 sizes, and
// Auto, which follows the window or the host's screen.
var resolutionLabels = []string{"Auto", "1920×1080", "2560×1440", "3840×2160", "Custom…"}

func (a *App) videoPage(f *settingsFrame) {
	settingsHeader("Video & Display", "What this "+machineWord(a.goos)+" asks a remote host for. The host’s policy wins.", nil)
	a.scopeBar(f.e)
	e := f.e
	mui.DynamicOn(func() string { return e.scope().hostID }, func(string) {
		columns(1, 1, func() {
			a.autoTunePanel(e)
			setPanel("Codec", overriddenTag(e, false, knobCodec), func() { a.entries(f, "video.codec") })
			setPanel("Colour", overriddenTag(e, false, knobChroma, knobBitDepth), func() {
				a.entries(f, "video.chroma", "video.bitDepth")
				infoWell(func() string { return a.colourReason(f) })
			})
			setPanel("Presentation", nil, func() { a.entries(f, "video.presentation") })
		}, func() {
			setPanel("Display & rate", overriddenTag(e, true, knobResolution, knobFPS, knobDirect, knobVSync, knobHDR), func() {
				a.entries(f, "video.resolution", "video.fps", "video.bitrate", "video.direct", "video.vsync", "video.hdr", "video.multi")
			})
			a.advancedEncoder(f)
		})
	})
}

// overriddenTag is a panel's "overridden for <host>" tag, shown while the
// host's scope sets one of ks for itself.
func overriddenTag(e *overrideEdit, bitrate bool, ks ...knob) func() {
	return func() {
		mui.Show(func() bool { return e.overrides(bitrate, ks...) }, func() {
			mui.Box().Style(style.Height(18), style.PaddingX(6), style.Align(style.Center), style.Justify(style.Center),
				style.Radius(theme.RadiusXs), style.Background(theme.RoleWell)).Children(func() {
				mono(func() string { return "overridden for " + e.scope().name }).Style(style.FontSize(theme.TextMini), style.TextColor(theme.RoleText2))
			})
		})
	}
}

// scopeKey is the scope bar's choices and which one is picked.
type scopeKey struct {
	ids, names string
}

// scopeChoices are the scopes the bar offers: every host, and each paired
// host or the one picked.
func (a *App) scopeChoices() []overrideScope {
	cur := a.settingsScope()
	scopes := []overrideScope{{name: "All hosts"}}
	for _, h := range a.hosts() {
		if h.Paired || h.ID == cur.hostID {
			scopes = append(scopes, overrideScope{hostID: h.ID, name: h.Name})
		}
	}
	return scopes
}

// scopeBar picks whose stream format Settings edits, says how much of it
// is the host's own, and clears that.
func (a *App) scopeBar(e *overrideEdit) {
	mui.Row().Style(style.Width(style.Fill), style.MinHeight(48), style.Padding(theme.Space2, theme.Space4), style.Gap(theme.Space3),
		style.Align(style.Center), style.Wrap(true), style.Background(theme.RoleSurface), style.BorderWidth(1),
		style.BorderColor(theme.RoleBorder), style.Radius(theme.RadiusMd)).Children(func() {
		label("Stream format for").Style(style.FontSize(12), style.FontWeight(500), style.TextColor(theme.RoleText2))
		mui.DynamicOn(func() scopeKey {
			var k scopeKey
			for _, sc := range a.scopeChoices() {
				k.ids += sc.hostID + "\x00"
				k.names += sc.name + "\x00"
			}
			return k
		}, func(scopeKey) {
			scopes := mui.Untrack(a.scopeChoices)
			names := make([]string, len(scopes))
			for i, sc := range scopes {
				names[i] = sc.name
			}
			sel := bound(func() int {
				id := e.scope().hostID
				for i, sc := range scopes {
					if sc.hostID == id {
						return i
					}
				}
				return 0
			}, func(i int) {
				a.ovScope = scopes[i]
				a.drafts.err = ""
				a.bump()
			})
			segmented("Stream format for", sel, names...)
		})
		mui.DynamicOn(func() bool { return e.scope().all() }, func(all bool) {
			if all {
				caption("Every value on Auto lets the host and this client choose.")
				return
			}
			mui.Row().Style(style.Gap(4), style.Align(style.Baseline), style.Shrink(1)).Children(func() {
				caption(func() string { return e.scope().name + " overrides" })
				mono(func() string { n, _ := e.overridden(); return strconv.Itoa(n) }).Style(style.FontSize(theme.TextCaption), style.TextColor(theme.RoleText2))
				caption(func() string {
					_, of := e.overridden()
					return fmt.Sprintf("of %d values. The rest follow All hosts.", of)
				})
			})
		})
		mui.Spacer()
		mui.Show(func() bool { return !e.isAuto() }, func() {
			button(buttonSecondary, "Clear overrides", false).Style(style.Height(28)).OnClick(func() {
				e.resetToAuto()
				a.drafts.err = ""
				a.bump()
			})
		})
	})
}

// forcedKey is what a host's policy sets a knob to, if anything.
type forcedKey struct {
	v  string
	ok bool
}

// lockedOr shows k's value as set by the host while its policy sets one,
// width wide, and control while not.
func (e *overrideEdit) lockedOr(k knob, name string, width float32, control func()) {
	mui.DynamicOn(func() forcedKey { v, ok := e.forced(k); return forcedKey{v, ok} }, func(fk forcedKey) {
		if fk.ok {
			mui.Box().Style(style.Width(width)).Children(func() { lockedControl(name, fk.v, mui.Untrack(e.scope).name) })
			return
		}
		control()
	})
}

// knobRow is a stream knob, titled title: its segmented choice, or the
// host's value when its policy sets it.
func (f *settingsFrame) knobRow(k knob, title, help string) { f.knobRowF(k, title, fixed(help)) }

// knobRowF is knobRow with help that may change.
func (f *settingsFrame) knobRowF(k knob, title string, help func() string) {
	e := f.e
	row(f, title, func() string {
		if s := e.inherited(k); s != "" {
			return s
		}
		return help()
	}, func() {
		e.lockedOr(k, k.title, 220, func() { e.knobControl(k) })
	})
}

// liveFor: the stream now is one of the edit's scope.
func (f *settingsFrame) liveFor(st SessionStats) bool {
	sc := f.e.scope()
	return st.Live && st.Profile != nil && (sc.all() || sc.hostID == st.HostID)
}

func (a *App) codecRow(f *settingsFrame) {
	e := f.e
	help := func() string {
		if s := e.inherited(knobCodec); s != "" {
			return s
		}
		return knobCodec.desc
	}
	mui.DynamicOn(func() forcedKey { v, ok := e.forced(knobCodec); return forcedKey{v, ok} }, func(fk forcedKey) {
		if fk.ok {
			row(f, "Codec", help, func() {
				mui.Box().Style(style.Width(220)).Children(func() { lockedControl("Codec", fk.v, mui.Untrack(e.scope).name) })
			})
			return
		}
		pick := func(value, text string) {
			chip("Codec: "+text, text, func() bool { return string(e.o().Codec) == value }, theme.SizeControl).
				OnClick(func() { e.update(func(o *defaults.UserOverrides) { o.Codec = defaults.CodecPref(value) }) })
		}
		mui.Column().Style(style.Width(style.Fill), style.Gap(theme.Space2)).Children(func() {
			mui.Row().Style(style.Gap(theme.Space2), style.Wrap(true)).Children(func() {
				for _, v := range []string{"auto", "hevc", "av1", "h264"} {
					pick(v, knobCodec.labels[indexOf(knobCodec.values, v)])
				}
			})
			mui.Row().Style(style.Gap(theme.Space2), style.Align(style.Center)).Children(func() {
				pick("pyrowave", "PyroWave")
				mui.Box().Style(style.Height(18), style.PaddingX(6), style.Align(style.Center), style.Justify(style.Center),
					style.Radius(theme.RadiusXs), style.Background(theme.RoleWell)).Children(func() {
					mono("LAN only").Style(style.FontSize(theme.TextMini), style.TextColor(theme.RoleText2))
				})
			})
			caption(help)
			mui.Show(func() bool { return f.liveFor(f.stats()) }, func() {
				caption(func() string {
					st := f.stats()
					if st.Profile == nil {
						return ""
					}
					p := st.Profile
					return fmt.Sprintf("%s streams %s now, on %s %s.", st.HostName, codecName(p.Codec), shortGPU(p.EncodeAdapter.Name), p.EncoderAPI)
				}).Style(style.TextColor(theme.RoleText2))
			})
		})
	})
}

// colourReason explains what the host can give: why a live stream cannot
// take 4:4:4, or what takes it.
func (a *App) colourReason(f *settingsFrame) string {
	if st := f.stats(); st.Live {
		if r := no444Reason(st.Profile); r != "" {
			return "On " + st.HostName + ": " + r
		}
	}
	return "4:4:4 keeps text and UI sharp; 10-bit removes banding. NVENC and oneVPL encode 4:4:4; AMF and Apple Silicon encode 4:2:0, and Planck says so in the stream menu rather than failing quietly."
}

func (a *App) resolutionRow(f *settingsFrame) {
	e := f.e
	row(f, "Resolution", func() string { return e.inherited(knobResolution) }, func() {
		e.lockedOr(knobResolution, "Resolution", 260, func() {
			mui.Box().Style(style.Width(260)).Children(func() {
				dropdown("Resolution", func() string { return string(e.o().Resolution) }, func(v string) {
					e.update(func(o *defaults.UserOverrides) {
						o.Resolution = defaults.ResolutionPref(v)
						switch {
						case v != "custom":
							o.CustomWidth, o.CustomHeight = 0, 0
						case o.CustomWidth == 0 || o.CustomHeight == 0:
							o.CustomWidth, o.CustomHeight = customWidth, customHeight
						}
					})
				}, knobResolution.values, resolutionLabels, 260)
			})
		})
	})
	mui.Show(func() bool { return e.o().Resolution == "custom" }, func() {
		f.row("Custom size", fmt.Sprintf("Even sizes from %d×%d to %d×%d (8K).",
			defaults.MinCustomWidth, defaults.MinCustomHeight, defaults.MaxCustomWidth, defaults.MaxCustomHeight), func() {
			mui.Row().Style(style.Gap(theme.Space2), style.Align(style.Center)).Children(func() {
				a.drafts.field("Custom width", func() string { return strconv.Itoa(e.o().CustomWidth) }, "", 80, func(v string) {
					e.update(func(o *defaults.UserOverrides) {
						o.CustomWidth = a.drafts.size(v, o.CustomWidth, defaults.MinCustomWidth, defaults.MaxCustomWidth)
					})
					a.bump()
				})
				label("×").Style(style.TextColor(theme.RoleText3))
				a.drafts.field("Custom height", func() string { return strconv.Itoa(e.o().CustomHeight) }, "", 80, func(v string) {
					e.update(func(o *defaults.UserOverrides) {
						o.CustomHeight = a.drafts.size(v, o.CustomHeight, defaults.MinCustomHeight, defaults.MaxCustomHeight)
					})
					a.bump()
				})
			})
		})
	})
}

// policyBitrate is the bitrate the host's policy caps a stream at, 0 for
// none.
func (e *overrideEdit) policyBitrate() int {
	if p := e.hostPolicy(); p != nil {
		return p.BitrateMbps
	}
	return 0
}

// bitrateRow is Auto or Manual, with a 5–1000 Mbps slider under Manual,
// or the host's cap when its policy sets one.
func (a *App) bitrateRow(f *settingsFrame) {
	e := f.e
	mui.DynamicOn(func() bool { return e.policyBitrate() > 0 }, func(capped bool) {
		if capped {
			f.row("Bitrate", "", func() {
				mui.Box().Style(style.Width(260)).Children(func() {
					mui.DynamicOn(e.policyBitrate, func(mbps int) {
						lockedControl("Bitrate", fmt.Sprintf("%d Mbps", mbps), mui.Untrack(e.scope).name)
					})
				})
			})
			return
		}
		row(f, "Bitrate", e.inheritedBitrate, func() {
			mui.Show(func() bool { return e.o().BitrateMbps == 0 }, func() { caption("follows the route") })
			mode := bound(func() int {
				if e.o().BitrateMbps > 0 {
					return 1
				}
				return 0
			}, func(m int) {
				e.update(func(o *defaults.UserOverrides) {
					o.BitrateMbps = 0
					if m == 1 {
						o.BitrateMbps = manualBitrateMbps
					}
				})
			})
			segmented("Bitrate", mode, "Auto", "Manual")
		})
		mui.Show(func() bool { return e.o().BitrateMbps != 0 }, func() {
			mui.Column().Style(style.Width(style.Fill), style.Padding(0, 0, theme.Space2), style.Gap(theme.Space2)).Children(func() {
				mui.Row().Style(style.Width(style.Fill), style.Align(style.Baseline)).Children(func() {
					caption("Video bitrate").Style(style.Grow(1))
					hudReading(func() string { return strconv.Itoa(e.o().BitrateMbps) }, "Mbps")
				})
				v := bound(func() float64 { return float64(e.o().BitrateMbps) }, func(x float64) {
					e.update(func(o *defaults.UserOverrides) { o.BitrateMbps = int(x) })
				})
				mui.StepSlider(v, minBitrateMbps, maxManualBitrateMbps, 5).Label("Video bitrate").Style(style.Width(style.Fill))
			})
		})
	})
}

// hdrRow is HDR10 output, Auto or Off, with why a live stream is SDR.
func (a *App) hdrRow(f *settingsFrame) {
	f.knobRowF(knobHDR, "HDR10 output", func() string {
		st := f.stats()
		if !f.liveFor(st) {
			return knobHDR.desc
		}
		p := st.Profile
		switch why := decisionWhy(p, "hdr10"); {
		case p.HDR10:
			return st.HostName + " streams HDR10 now."
		case why != "" && why != "override":
			return st.HostName + " streams SDR: " + why + "."
		}
		return knobHDR.desc
	})
}

// decisionWhy is why p settled knob as it did, "" without a decision.
func decisionWhy(p *defaults.ResolvedProfile, knob string) string {
	for _, d := range p.Decisions {
		if d.Knob == knob {
			return d.Why
		}
	}
	return ""
}

// multiDisplayRows are Open all host displays and, while it is on, how
// many windows it opens at most.
func (a *App) multiDisplayRows(f *settingsFrame) {
	f.sSwitch("Open all host displays", "A window for each display of a host that streams several at once. A host that streams one moves between them with "+
		a.keyText(HotkeySwitchDisplay)+" or the stream menu.", func(s *Settings) *bool { return &s.OpenEveryHostDisplay })
	mui.Show(func() bool { return f.s().OpenEveryHostDisplay }, func() {
		labels := make([]string, 0, MaxStreamWindows-MinStreamWindows+1)
		for n := MinStreamWindows; n <= MaxStreamWindows; n++ {
			labels = append(labels, strconv.Itoa(n))
		}
		f.row("Most windows", "Displays past this many stay one switch away.", func() {
			sel := bound(func() int {
				return min(max(f.s().MaxStreamWindows, MinStreamWindows), MaxStreamWindows) - MinStreamWindows
			}, func(i int) { f.setS(func(s *Settings) { s.MaxStreamWindows = i + MinStreamWindows }) })
			segmented("Most windows", sel, labels...)
		})
	})
}

// advancedEncoder is the disclosure of the knobs few need: slices, the
// NVENC split, and the host's virtual display.
func (a *App) advancedEncoder(f *settingsFrame) {
	e := f.e
	open := func() bool { a.tracks(); return !a.set.advancedClosed }
	mui.Column().Style(style.Width(style.Fill), style.Background(theme.RoleSurface), style.BorderWidth(1), style.BorderColor(theme.RoleBorder),
		style.Radius(theme.RadiusMd), style.Padding(theme.Space3, theme.Space4), style.Gap(theme.Space2)).Children(func() {
		head := mui.ButtonBase().Label("Advanced encoder").Checked(open).Style(style.Width(style.Fill), style.MinHeight(20),
			style.Gap(theme.Space2), style.Direction(style.Horizontal), style.Align(style.Center), style.Cursor(style.CursorPointer))
		head.Children(func() {
			mui.Icon(theme.IconChevronRight).Style(style.Width(12), style.Height(12), style.TextColor(theme.RoleText3),
				style.When(open, style.Rotate(90)))
			sectionLabel("Advanced encoder")
			mui.Spacer()
			overriddenTag(e, false, knobSlices, knobSplit, knobVDD)()
		})
		head.OnClick(func() {
			a.set.advancedClosed = !a.set.advancedClosed
			a.bump()
		})
		mui.Show(open, func() {
			a.entries(f, "video.slices", "video.split", "video.vdd")
			mui.Show(func() bool { return e.o().VirtualDisplay != defaults.ToggleOff }, func() {
				divider()
				entryByID["video.vddGPU"].build(a, f)
			})
		})
	})
}

// gpuRow names the host GPU for the virtual display, by part of its name.
func (a *App) gpuRow(f *settingsFrame) {
	e := f.e
	help := func() string {
		if base := e.base(); base != nil && e.o().VirtualDisplayGPU == "" && base.VirtualDisplayGPU != "" {
			return "Auto follows all hosts: " + base.VirtualDisplayGPU
		}
		return "The host GPU that renders the virtual display and encodes, by part of its name, so the frame never crosses GPUs."
	}
	row(f, "Virtual display GPU", help, func() {
		a.drafts.field("Virtual display GPU", func() string { return e.o().VirtualDisplayGPU }, "Auto", 160, func(v string) {
			e.update(func(o *defaults.UserOverrides) { o.VirtualDisplayGPU = strings.TrimSpace(v) })
		})
	})
}

// presentationRows are the presentation choices this build has no
// control of yet.
func (f *settingsFrame) presentationRows() {
	for i, r := range []struct{ title, choices string }{
		{"Scaling", "Fit · Fill · 1:1"},
		{"Decoder", "Hardware · Allow software"},
		{"Keep sending on a still desktop", "Constant frame rate"},
	} {
		if i > 0 {
			divider()
		}
		f.row(r.title, "", func() { mono(r.choices).Style(style.FontSize(theme.TextCaption), style.TextColor(theme.RoleText3)) })
	}
	caption("Scaling, the decoder and a constant frame rate are not adjustable in this build yet.")
}

// settingsScope is the scope Settings edits: every host, or a paired host
// picked in the scope bar or from its card. Bindings follow it.
func (a *App) settingsScope() overrideScope {
	a.tracks()
	sc := a.ovScope
	if sc.all() {
		return overrideScope{name: "All hosts"}
	}
	for _, h := range a.hosts() {
		if h.ID == sc.hostID {
			sc.name = h.Name
		}
	}
	return sc
}
