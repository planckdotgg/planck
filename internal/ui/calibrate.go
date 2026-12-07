package ui

import (
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
	"github.com/planckdotgg/planck/internal/ui/theme"
	"github.com/planckdotgg/planck/pkg/defaults"
	"github.com/planckdotgg/planck/pkg/discovery"
)

// calibrateUI is the Auto-tune window's own state; the run it shows is the
// backend's Calibration.
type calibrateUI struct {
	open             bool
	hostID, hostName string
	// startErr is why StartCalibration refused, actErr why Apply or Reset
	// did, and note what the last of them did.
	startErr, actErr, note string
	applied                bool
}

const (
	calModalWidth = 840
	calPad        = theme.Space5
)

// calPhases are the stepper's stops, in the order a run takes them.
var calPhases = []struct {
	phase CalibrationPhase
	name  string
}{
	{CalibratingNetwork, "Network"},
	{CalibratingCodec, "Codec"},
	{CalibratingDisplay, "Display"},
	{CalibrationFinished, "Done"},
}

// openCalibration opens the Auto-tune window on a host and starts the run.
// Handlers only.
func (a *App) openCalibration(hostID, hostName string) {
	a.cal = calibrateUI{open: true, hostID: hostID, hostName: hostName}
	a.startCalibration()
}

// startCalibration (re)starts the run; a run already measuring this host is
// joined, not refused. Handlers only.
func (a *App) startCalibration() {
	defer a.bump()
	a.cal.startErr, a.cal.actErr, a.cal.note, a.cal.applied = "", "", "", false
	err := a.backend.StartCalibration(a.cal.hostID)
	if st := a.backend.Calibration(); errors.Is(err, ErrCalibrating) && st.Running && st.HostID == a.cal.hostID {
		return
	}
	if err != nil {
		a.cal.startErr = err.Error()
	}
}

// closeCalibration closes the window; a run measuring ends only with Cancel.
// Handlers only.
func (a *App) closeCalibration() {
	if a.backend.Calibration().Running && a.cal.startErr == "" {
		return
	}
	a.cal = calibrateUI{}
	a.bump()
}

func (a *App) applyCalibration() {
	defer a.bump()
	if err := a.backend.ApplyCalibration(a.cal.hostID); err != nil {
		a.cal.actErr = err.Error()
		return
	}
	a.cal.actErr, a.cal.applied = "", true
	a.cal.note = a.cal.hostName + " streams with these settings on this route wherever the stream format is Auto."
}

// calUI is the Auto-tune window's state, for a binding.
func (a *App) calUI() calibrateUI { a.tracks(); return a.cal }

// calSummary is the kept calibration a host's card shows: the one on its
// current route, else the first.
func (a *App) calSummary(h HostInfo) (CalibrationSummary, bool) {
	a.tracks()
	all := a.backend.CalibrationStatus(h.ID)
	for _, s := range all {
		if s.PathKind == h.PathKind {
			return s, true
		}
	}
	if len(all) > 0 {
		return all[0], true
	}
	return CalibrationSummary{}, false
}

// calLine is what a host card's Auto-tune line shows.
type calLine struct {
	hidden, tuned, streaming, offline bool
	text                              string
	col                               style.Color
}

// calStatusLine is the host card's line: what is kept for the route, and
// the way to tune it.
func (a *App) calStatusLine(h func() HostInfo, st func() cardState) {
	line := func() calLine {
		host, s := h(), st()
		sum, tuned := a.calSummary(host)
		streaming := host.Connected || locked(a, func() bool { return a.streaming })
		l := calLine{tuned: tuned, streaming: streaming, offline: s == cardOffline, col: theme.RoleText3, text: "Not tuned"}
		l.hidden = !tuned && (s == cardOffline || s == cardUnpaired)
		switch {
		case tuned:
			l.col = theme.RoleDirect
			if len(sum.Warnings) > 0 {
				l.col = theme.RoleRelay
			}
			l.text = "Tuned · " + routeShort(sum.PathKind)
			if sum.GlassMs > 0 {
				l.text = "Tuned · " + formatMs(sum.GlassMs) + " ms · " + routeShort(sum.PathKind)
			}
		case streaming:
			l.text = "End the stream to auto-tune"
		}
		return l
	}
	mui.Show(func() bool { return !line().hidden }, func() {
		disabled := func() bool { return line().streaming }
		b := mui.ButtonBase().Label(func() string {
			name := "Auto-tune " + h().Name
			if disabled() {
				name += ", end the stream first"
			}
			return name
		}).Disabled(disabled).Group().Style(style.Width(style.Fill), style.Height(16), style.Gap(6), style.Direction(style.Horizontal),
			style.Align(style.Center), style.Radius(theme.RadiusXs), style.Cursor(style.CursorPointer))
		b.Children(func() {
			dot := mui.Box().Style(style.Width(6), style.Height(6), style.NoShrink(true))
			dot.Draw(func(p *mui.Painter, r mui.Rect) {
				l := mui.Untrack(line)
				if l.tuned {
					p.Fill(r, l.col, 3)
				} else {
					p.Border(r, l.col, 1.5, 3)
				}
			})
			repaintOn(dot, func() { line() })
			mono(func() string { return line().text }).Style(style.FontSize(theme.TextCaption), style.Shrink(1),
				style.Dynamic(func() style.Attr { return style.TextColor(line().col) }))
			mui.Spacer()
			mui.Show(func() bool { l := line(); return !l.streaming && !l.offline }, func() {
				caption(func() string {
					if line().tuned {
						return "Re-tune"
					}
					return "Auto-tune"
				}).Style(style.TextColor(theme.RoleAccent), style.GroupHover(style.TextColor(theme.RoleAccentHover)), style.FontWeight(600),
					style.Underline(true), style.SingleLine(true), style.NoShrink(true))
			})
		})
		b.OnClick(func() {
			if l := mui.Untrack(line); !l.streaming && !l.offline {
				host := mui.Untrack(h)
				a.openCalibration(host.ID, host.Name)
			}
		})
	})
}

// autoTunePanel is Settings → Video & Display's Auto-tune panel for the
// host whose stream format is on screen.
func (a *App) autoTunePanel(e *overrideEdit) {
	setPanel("Auto-tune", nil, func() {
		sc := mui.Untrack(e.scope)
		if sc.all() {
			infoWell("Choose a host under “Stream format for” to auto-tune it. Calibration is kept per host and route.")
			return
		}
		host := func() HostInfo {
			for _, h := range a.hosts() {
				if h.ID == sc.hostID {
					return h
				}
			}
			return HostInfo{}
		}
		kept := func() []CalibrationSummary { a.tracks(); return a.backend.CalibrationStatus(sc.hostID) }
		mui.DynamicOn(func() string { return fmt.Sprint(kept()) }, func(string) {
			list := a.backend.CalibrationStatus(sc.hostID)
			if len(list) == 0 {
				caption(sc.name+" is not tuned. Auto-tune measures the route and picks the codec, slices, vsync and bitrate for it.").
					Style(style.TextColor(theme.RoleText2), style.Width(style.Fill))
			}
			for _, s := range list {
				calKeptRow(s)
			}
		})
		blocked := func() string {
			h := host()
			switch {
			case h.Connected || locked(a, func() bool { return a.streaming }):
				return "End the stream to auto-tune."
			case !h.Online:
				return sc.name + " is offline."
			}
			return ""
		}
		mui.Row().Style(style.Width(style.Fill), style.Gap(theme.Space2), style.Align(style.Center), style.Margin(theme.Space1, 0, 0)).Children(func() {
			button(buttonSecondary, "Auto-tune", false).Disabled(func() bool { return blocked() != "" }).
				OnClick(func() { a.openCalibration(sc.hostID, sc.name) })
			mui.Show(func() bool { return len(kept()) > 0 }, func() {
				button(buttonDestructive, "Reset calibration", false).OnClick(func() {
					msg := ""
					if err := a.backend.ResetCalibration(sc.hostID); err != nil {
						msg = err.Error()
					}
					a.mu.Lock()
					a.settingsErr = msg
					a.mu.Unlock()
					a.bump()
				})
			})
			mui.Show(func() bool { return blocked() != "" }, func() { caption(blocked).Style(style.Shrink(1)) })
		})
	})
}

// calKeptRow is one kept calibration: its route and what it measured.
func calKeptRow(s CalibrationSummary) {
	mui.Column().Style(style.Width(style.Fill), style.Gap(theme.Space2), style.Padding(theme.Space2, theme.Space3), style.Radius(theme.RadiusSm),
		style.Background(theme.RoleWell)).Children(func() {
		mui.Row().Style(style.Width(style.Fill), style.Gap(theme.Space2), style.Align(style.Center)).Children(func() {
			routeChip(s.PathKind)
			mono("tuned "+s.At.Local().Format("Jan 2, 15:04")).Style(style.FontSize(theme.TextCaption), style.TextColor(theme.RoleText2))
		})
		var parts []string
		if s.GlassMs > 0 {
			parts = append(parts, formatMs(s.GlassMs)+" ms to glass")
		}
		if s.RTTMs > 0 {
			parts = append(parts, "round trip "+formatMs(s.RTTMs)+" ms")
		}
		if s.BandwidthMbps > 0 {
			parts = append(parts, strconv.Itoa(s.BandwidthMbps)+" Mbps")
		}
		if s.QueueBytes > 0 {
			parts = append(parts, fmt.Sprintf("queue %d KB, drains %d Mbps", s.QueueBytes/1024, s.DrainMbps))
		}
		mui.Row().Style(style.Width(style.Fill), style.Gap(theme.Space3), style.Wrap(true)).Children(func() {
			for _, p := range parts {
				mono(p).Style(style.FontSize(theme.TextCaption), style.TextColor(theme.RoleText2))
			}
		})
		if chips := recommendedChips(s.Overrides); len(chips) > 0 {
			caption("Picks "+strings.Join(chips, ", ")).Style(style.TextColor(theme.RoleText3), style.Width(style.Fill))
		}
		for _, w := range s.Warnings {
			calCallout(w)
		}
	})
}

// routeChip is the route's name in the signal colour of its kind.
func routeChip(k discovery.PathKind) {
	col := signalColor(k)
	mui.Row().Style(style.Height(20), style.PaddingX(theme.Space2), style.Gap(6), style.Align(style.Center), style.Radius(theme.RadiusPill),
		style.Background(theme.RoleRaised), style.BorderWidth(1), style.BorderColor(theme.RoleBorder), style.NoShrink(true)).Children(func() {
		routeMeter(fixed(pathBars(k)), fixed(col))
		mui.Text(pathLabel(k)).Style(style.Font(theme.FontUI), style.FontSize(theme.TextCaption), style.FontWeight(500), style.TextColor(col),
			style.SingleLine(true))
	})
}

// calCallout is an advisory: something that costs latency, and its fix.
func calCallout(text string) {
	mui.Row().Label("Warning: "+text).Style(style.Width(style.Fill), style.Gap(10), style.Padding(10, theme.Space3), style.Align(style.Start),
		style.Radius(theme.RadiusSm), style.Background(theme.RoleRelay.Alpha(0.08)), style.BorderWidth(1),
		style.BorderColor(theme.RoleRelay.Alpha(0.55))).Children(func() {
		mui.Icon(theme.IconWarning).Style(style.Width(14), style.Height(14), style.TextColor(theme.RoleRelay), style.Margin(1, 0, 0), style.NoShrink(true))
		mui.Text(text).Style(style.Font(theme.FontUI), style.FontSize(theme.TextBody-1), style.TextColor(theme.RoleText), style.Grow(1), style.Shrink(1))
	})
}

// recommendedChips names the knobs a calibration settled, as "Codec HEVC".
func recommendedChips(o defaults.UserOverrides) []string {
	var out []string
	for _, k := range allKnobs {
		v := *k.field(&o)
		if v == "" || v == defaults.Auto {
			continue
		}
		val := v
		if i := indexOf(k.values, v); i >= 0 {
			val = k.labels[i]
		}
		if k.id == "resolution" && v == "custom" && o.CustomWidth > 0 {
			val = fmt.Sprintf("%d×%d", o.CustomWidth, o.CustomHeight)
		}
		out = append(out, k.title+" "+val)
	}
	if v := string(o.PhaseLock); v != "" && v != defaults.Auto {
		out = append(out, "Phase lock "+strings.ToUpper(v[:1])+v[1:])
	}
	if o.BitrateMbps > 0 {
		out = append(out, fmt.Sprintf("Bitrate %d Mbps", o.BitrateMbps))
	}
	return out
}

// calibrationModal draws the Auto-tune window over the launcher.
func (a *App) calibrationModal() {
	mui.Show(func() bool { return a.calUI().open }, a.calWindow)
}

// calState is the run the window shows: the backend's for its host, or the
// run starting.
func (a *App) calState() CalibrationState {
	ui := a.calUI()
	st := a.backend.Calibration()
	if st.HostID != ui.hostID {
		st = CalibrationState{HostID: ui.hostID, HostName: ui.hostName, Running: ui.startErr == "", Phase: CalibratingNetwork, Step: "Starting"}
	}
	return st
}

// calView is the window's state as one binding reads it.
type calView struct {
	st      *mui.Memo[CalibrationState]
	running func() bool
	failed  func() bool
}

func (a *App) calWindow() {
	c := mui.Current()
	st := mui.NewMemoFunc(a.calState, func(x, y CalibrationState) bool { return reflect.DeepEqual(x, y) })
	v := calView{
		st:      st,
		running: func() bool { return st.Get().Running && a.calUI().startErr == "" },
		failed:  func() bool { s := st.Get(); return a.calUI().startErr != "" || s.Err != "" || s.Cancelled },
	}
	scrim := mui.Column().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0),
		style.Background(theme.RoleGround.Alpha(0.78)), style.Align(style.Center), style.Justify(style.Center))
	scrim.Children(func() {
		panel := mui.Column().Label(func() string { return "Auto-tune " + a.calUI().hostName }).
			OnShortcut(0, mui.KeyEscape, a.closeCalibration).
			Style(style.Radius(theme.RadiusMd), style.Overflow(style.Clip), style.Background(theme.RoleSurface), style.BorderWidth(1),
				style.BorderColor(theme.RoleBorderStrong), style.Shadow(style.BoxShadow{Y: 16, Blur: 40, Color: theme.FloatShadow}),
				style.Dynamic(func() style.Attr {
					sz := c.Size().Get()
					return style.Of(style.Width(min(calModalWidth, sz.Width-2*theme.Space6)), style.MaxHeight(sz.Height-2*theme.Space6))
				}))
		panel.Children(func() {
			a.calHeader(v)
			divider()
			mui.ScrollView().Style(style.Width(style.Fill), style.Shrink(1)).Children(func() {
				mui.Column().Style(style.Width(style.Fill), style.Padding(calPad), style.Gap(theme.Space4)).Children(func() {
					a.calBody(v)
				})
			})
			divider()
			a.calFooter(v)
		})
	})
}

func (a *App) calHeader(v calView) {
	type status struct {
		text string
		col  style.Color
	}
	stat := func() status {
		s := v.st.Get()
		switch {
		case a.calUI().startErr != "" || s.Err != "":
			return status{"Failed", theme.RoleFault}
		case s.Cancelled:
			return status{"Cancelled", theme.RoleText3}
		case s.Result != nil:
			return status{"Finished", theme.RoleDirect}
		case !v.running():
			return status{"Ready", theme.RoleText3}
		}
		return status{"Measuring", theme.RoleAccent}
	}
	mui.Column().Style(style.Width(style.Fill), style.Padding(theme.Space4, calPad), style.Gap(theme.Space3)).Children(func() {
		mui.Row().Style(style.Width(style.Fill), style.Gap(theme.Space3), style.Align(style.Center)).Children(func() {
			heading("Auto-tune", theme.TextHeading).Style(style.FixedLineHeight(theme.LeadingHeading), style.SingleLine(true))
			mono(func() string { return a.calUI().hostName }).Style(style.FontSize(theme.TextBody), style.TextColor(theme.RoleText2), style.Shrink(1))
			mui.Spacer()
			mono(func() string { return stat().text }).Style(style.FontSize(theme.TextCaption),
				style.Dynamic(func() style.Attr { return style.TextColor(stat().col) }))
		})
		mui.Show(func() bool {
			s := v.st.Get()
			return a.calUI().startErr == "" && (v.running() || s.Result != nil || s.Err != "" || s.Cancelled)
		}, func() { calStepper(v.st.Get) })
	})
}

// stepKey is the stepper's shape: the phase on, and how the run stands.
type stepKey struct {
	cur                       int
	finished, stopped, failed bool
}

// calStepper is the run's phases as four slices, then the step and the
// run's share done.
func calStepper(state func() CalibrationState) {
	mui.DynamicOn(func() stepKey {
		s := state()
		k := stepKey{finished: s.Result != nil, stopped: s.Cancelled || s.Err != "", failed: s.Err != ""}
		for i, p := range calPhases {
			if p.phase == s.Phase {
				k.cur = i
			}
		}
		return k
	}, func(k stepKey) {
		mui.Row().Style(style.Width(style.Fill), style.Gap(theme.Space2)).Children(func() {
			for i, p := range calPhases {
				col, tcol, weight := theme.RoleBorderStrong, theme.RoleText3, 500
				switch {
				case k.finished:
					col, tcol = theme.RoleDirect, theme.RoleText2
				case i < k.cur:
					col, tcol = theme.RoleText2, theme.RoleText2
				case i == k.cur && !k.stopped:
					col, tcol, weight = theme.RoleAccent, theme.RoleText, 600
				case i == k.cur:
					col = theme.RoleFault
				}
				st := "pending"
				switch {
				case k.finished || i < k.cur:
					st = "done"
				case i == k.cur:
					st = "active"
				}
				mui.Column().Label("Phase "+p.name+", "+st).Style(style.Grow(1), style.Basis(0), style.Gap(6)).Children(func() {
					mui.Box().Style(style.Width(style.Fill), style.Height(4), style.Radius(1), style.Background(col))
					mui.Row().Style(style.Gap(6), style.Align(style.Baseline)).Children(func() {
						mono(strconv.Itoa(i+1)).Style(style.FontSize(theme.TextMini), style.TextColor(tcol))
						mui.Text(p.name).Style(style.Font(theme.FontUI), style.FontSize(theme.TextCaption+1), style.FontWeight(weight),
							style.TextColor(tcol), style.SingleLine(true))
					})
				})
			}
		})
		if k.finished || k.stopped {
			return
		}
		pct := func() int { return min(max(state().Percent, 0), 100) }
		mui.Row().Style(style.Width(style.Fill), style.Gap(theme.Space3), style.Align(style.Center)).Children(func() {
			bar := mui.Box().Label(func() string { return "Progress " + strconv.Itoa(pct()) + " percent" }).Style(style.Grow(1), style.Height(6))
			bar.Draw(func(p *mui.Painter, r mui.Rect) {
				p.Fill(r, theme.RoleWell, 3)
				if n := mui.Untrack(pct); n > 0 {
					p.Fill(mui.Rect{X: r.X, Y: r.Y, W: max(r.W*float32(n)/100, 6), H: r.H}, theme.RoleAccent, 3)
				}
			})
			repaintOn(bar, func() { pct() })
			mono(func() string { return strconv.Itoa(pct()) + "%" }).Style(style.FontSize(theme.TextBody), style.TextColor(theme.RoleText),
				style.Width(40), style.NoShrink(true))
		})
		step := func() string { return state().Step }
		mui.Show(func() bool { return step() != "" }, func() {
			secondary(step).Style(style.Width(style.Fill), style.SingleLine(true))
		})
	})
}

func (a *App) calBody(v calView) {
	// The body is made again only when what it shows changes, not with
	// each step and percent of a run.
	shown := mui.NewMemoFunc(func() CalibrationState {
		s := v.st.Get()
		s.Percent, s.Step = 0, ""
		return s
	}, func(x, y CalibrationState) bool { return reflect.DeepEqual(x, y) })
	gen := mui.NewSignal[uint64](0)
	mui.WatchFunc(shown.Get, func(_, _ CalibrationState) { gen.Set(gen.Peek() + 1) }, nil)
	type bodyKey struct {
		gen     uint64
		running bool
		ui      calibrateUI
	}
	mui.DynamicOn(func() bodyKey { return bodyKey{gen.Get(), v.running(), a.calUI()} }, func(k bodyKey) {
		st := mui.Untrack(shown.Get)
		if k.ui.startErr != "" {
			calFailure("Could not start", k.ui.startErr)
			return
		}
		if st.Err != "" {
			calFailure("Calibration failed", st.Err)
		}
		if st.Cancelled {
			infoWell("Calibration cancelled. Nothing was kept; the settings you had are unchanged.")
		}
		if r := st.Result; r != nil {
			calOutcome(r.BeforeMs, r.AfterMs, r.Display.Status == CalibrationDisplayMeasured, r.Recommended)
			for _, w := range r.Warnings {
				calCallout(w)
			}
			calLink(&r.Link)
			calCandidates(r.Candidates)
			calDisplay(&r.Display)
		} else {
			switch {
			case st.Link != nil:
				calLink(st.Link)
			case k.running:
				caption("Measuring the route to " + k.ui.hostName + "…").Style(style.TextColor(theme.RoleText2))
			}
			calCandidates(st.Candidates)
			if st.Display != nil {
				calDisplay(st.Display)
			}
		}
		if k.ui.note != "" {
			mui.Row().Style(style.Width(style.Fill), style.Gap(10), style.Padding(10, theme.Space3), style.Align(style.Start), style.Radius(theme.RadiusSm),
				style.Background(theme.RoleDirect.Alpha(0.10)), style.BorderWidth(1), style.BorderColor(theme.RoleDirect.Alpha(0.5))).Children(func() {
				mui.Icon(theme.IconShieldCheck).Style(style.Width(14), style.Height(14), style.TextColor(theme.RoleDirect), style.Margin(1, 0, 0),
					style.NoShrink(true))
				label(k.ui.note).Style(style.Grow(1), style.Shrink(1))
			})
		}
		if k.ui.actErr != "" {
			warningLine(k.ui.actErr)
		}
	})
}

func calFailure(title, msg string) {
	mui.Row().Label(title+": "+msg).Style(style.Width(style.Fill), style.Gap(10), style.Padding(theme.Space3, theme.Space4), style.Align(style.Start),
		style.Radius(theme.RadiusSm), style.Background(theme.RoleFault.Alpha(0.08)), style.BorderWidth(1), style.BorderColor(theme.RoleFault)).Children(func() {
		mui.Icon(theme.IconWarning).Style(style.Width(16), style.Height(16), style.TextColor(theme.RoleFault), style.Margin(1, 0, 0), style.NoShrink(true))
		mui.Column().Style(style.Grow(1), style.Shrink(1), style.Gap(2)).Children(func() {
			label(title).Style(style.FontWeight(600), style.TextColor(theme.RoleFault))
			label(msg).Style(style.TextColor(theme.RoleText))
		})
	})
}

// calSection is a titled block of the window.
func calSection(title string, tag string, body func()) {
	mui.Column().Style(style.Width(style.Fill), style.Gap(theme.Space2)).Children(func() {
		mui.Row().Style(style.Width(style.Fill), style.Gap(theme.Space2), style.Align(style.Baseline)).Children(func() {
			sectionLabel(title)
			if tag != "" {
				mono(tag).Style(style.FontSize(theme.TextMini), style.TextColor(theme.RoleText3))
			}
		})
		body()
	})
}

// calOutcome is the finished run's headline: the before and after p50s,
// to glass when the display phase measured it, otherwise to the decoded
// picture, and the settings that make the difference.
func calOutcome(before, after float64, toGlass bool, rec defaults.UserOverrides) {
	ms := func(v float64) string {
		if v <= 0 {
			return "—"
		}
		return formatMs(v)
	}
	span, note := "capture to decode", "p50 capture to decode: from the host’s capture to the decoded picture. The display phase did not measure the time to glass."
	if toGlass {
		span, note = "to glass", "p50 to glass: from the host’s capture to the picture on this screen."
	}
	mui.Column().Style(style.Width(style.Fill), style.Gap(theme.Space3), style.Padding(theme.Space4, calPad), style.Radius(theme.RadiusMd),
		style.Background(theme.RoleWell), style.BorderWidth(1), style.BorderColor(theme.RoleBorder.Mix(theme.RoleAccent, 0.35))).Children(func() {
		mui.Row().Style(style.Width(style.Fill), style.Gap(theme.Space5), style.Align(style.End), style.Wrap(true)).Children(func() {
			mui.Column().Label("Before " + ms(before) + " milliseconds " + span).Style(style.Gap(2)).Children(func() {
				caption("BEFORE · DEFAULTS")
				mui.Row().Style(style.Gap(6), style.Align(style.Baseline)).Children(func() {
					mono(ms(before)).Style(style.FontSize(theme.TextDisplay), style.TextColor(theme.RoleText2))
					mono("ms").Style(style.FontSize(theme.TextBody), style.TextColor(theme.RoleText3))
				})
			})
			mui.Icon(theme.IconChevronRight).Style(style.Width(20), style.Height(20), style.TextColor(theme.RoleText3), style.Margin(0, 0, 6))
			mui.Column().Label("After " + ms(after) + " milliseconds " + span).Style(style.Gap(2)).Children(func() {
				caption("AFTER · AUTO-TUNED").Style(style.TextColor(theme.RoleAccent))
				mui.Row().Style(style.Gap(6), style.Align(style.Baseline)).Children(func() {
					mono(ms(after)).Style(style.FontSize(theme.TextReadout), style.TextColor(theme.RoleAccent))
					mono("ms").Style(style.FontSize(theme.TextBody), style.TextColor(theme.RoleText3))
				})
			})
			mui.Spacer()
			if before > 0 && after > 0 {
				d := before - after
				text, col := fmt.Sprintf("%s ms faster · %.0f%% lower", formatMs(d), 100*d/before), theme.RoleDirect
				if d < 0.05 {
					text, col = "No faster than the defaults", theme.RoleText2
				}
				mono(text).Style(style.FontSize(theme.TextBody), style.TextColor(col), style.Margin(0, 0, 6))
			}
		})
		caption(note).Style(style.Width(style.Fill))
		divider()
		chips := recommendedChips(rec)
		mui.Row().Style(style.Width(style.Fill), style.Gap(theme.Space2), style.Align(style.Center), style.Wrap(true)).Children(func() {
			label("Recommended").Style(style.FontWeight(600), style.FontSize(12), style.TextColor(theme.RoleText2))
			if len(chips) == 0 {
				caption("the defaults are already the best pick on this route")
			}
			for _, ch := range chips {
				mui.Box().Style(style.Height(22), style.PaddingX(theme.Space2), style.Align(style.Center), style.Radius(theme.RadiusXs),
					style.Background(theme.RoleRaised), style.BorderWidth(1), style.BorderColor(theme.RoleBorderStrong)).Children(func() {
					mono(ch).Style(style.FontSize(theme.TextCaption))
				})
			}
		})
	})
}

// calLink is the route as calibration measured it.
func calLink(l *CalibrationLink) {
	queue := "no limit"
	if l.QueueDatagrams > 0 {
		queue = fmt.Sprintf("%d dgrams · %d Mbps", l.QueueDatagrams, l.DrainMbps)
	}
	rtt := formatMs(l.RTT.P50) + " ms"
	if l.RTT.P99 > 0 {
		rtt += " · p99 " + formatMs(l.RTT.P99)
	}
	lossCol := theme.RoleText
	if l.LossPct >= 1 {
		lossCol = theme.RoleRelay
	}
	calSection("ROUTE", "", func() {
		mui.Row().Style(style.Width(style.Fill), style.Gap(theme.Space2), style.Wrap(true)).Children(func() {
			calTile("Path", func() { routeChip(l.PathKind) })
			calTile("Round trip", func() { calValue(rtt, theme.RoleText) })
			calTile("Jitter", func() { calValue(formatMs(l.JitterMs)+" ms", theme.RoleText) })
			calTile("Bandwidth", func() { calValue(formatMbps(l.BandwidthMbps)+" Mbps", theme.RoleText) })
			calTile("Loss", func() { calValue(fmt.Sprintf("%.1f%%", l.LossPct), lossCol) })
			calTile("Receive queue", func() { calValue(queue, theme.RoleText) })
		})
	})
}

func calValue(s string, col style.Color) {
	mono(s).Style(style.FontSize(theme.TextBody), style.TextColor(col))
}

func calTile(title string, body func()) {
	mui.Column().Label("Route "+strings.ToLower(title)).Style(style.Height(52), style.PaddingX(theme.Space3), style.Gap(6),
		style.Justify(style.Center), style.Radius(theme.RadiusSm), style.Background(theme.RoleWell)).Children(func() {
		caption(title).Style(style.SingleLine(true))
		body()
	})
}

// calCol is a table column; width 0 takes what the others leave.
type calCol struct {
	title string
	width float32
	right bool
}

// calCell is a table cell, in a colour when tinted.
type calCell struct {
	text string
	col  style.Color
	tint bool
}

func plain(s string) calCell { return calCell{text: s} }

func tinted(s string, col style.Color) calCell { return calCell{text: s, col: col, tint: true} }

type calRow struct {
	cells []calCell
	// err replaces the measurements of a row that did not run.
	err  string
	best bool
}

// calTable draws rows under cols, the best row marked with the ember.
func calTable(name string, cols []calCol, rows []calRow) {
	cell := func(i int, text string, col style.Color, size float32, weight int) {
		cc := cols[i]
		box := mui.Row().Style(style.Height(26), style.Align(style.Center), style.NoShrink(true), style.PaddingEnd(theme.Space2))
		if cc.width == 0 {
			box.Style(style.Grow(1), style.Shrink(1), style.MinWidth(0))
		} else {
			box.Style(style.Width(cc.width))
		}
		if cc.right {
			box.Style(style.Justify(style.End))
		}
		box.Children(func() {
			mono(text).Style(style.FontSize(size), style.TextColor(col), style.FontWeight(weight))
		})
	}
	mui.Column().Label(name).Style(style.Width(style.Fill), style.Radius(theme.RadiusSm), style.BorderWidth(1), style.BorderColor(theme.RoleBorder),
		style.Overflow(style.Clip)).Children(func() {
		mui.Row().Style(style.Width(style.Fill), style.PaddingX(theme.Space3), style.Background(theme.RoleWell)).Children(func() {
			for i, cc := range cols {
				cell(i, cc.title, theme.RoleText3, theme.TextMini, 500)
			}
		})
		for _, r := range rows {
			row := mui.Row().Style(style.Width(style.Fill), style.PaddingX(theme.Space3), style.Align(style.Center))
			if r.best {
				row.Style(style.Background(theme.RoleAccent.Alpha(0.10)))
			}
			row.Children(func() {
				if r.best {
					mui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Bottom(0), style.Width(2),
						style.Background(theme.RoleAccent))
				}
				for i := range cols {
					text, col := "", theme.RoleText
					if i < len(r.cells) {
						text = r.cells[i].text
						if r.cells[i].tint {
							col = r.cells[i].col
						}
					}
					if r.err != "" && i > 0 {
						if i == 1 {
							mui.Row().Style(style.Grow(1), style.Height(26), style.Align(style.Center)).Children(func() {
								mono(r.err).Style(style.FontSize(theme.TextCaption), style.TextColor(theme.RoleFault), style.Shrink(1))
							})
						}
						continue
					}
					weight := 500
					if r.best {
						weight = 600
					}
					cell(i, text, col, theme.TextCaption, weight)
				}
			})
		}
	})
}

func calStat(s StageStat) calCell {
	if s.P50 <= 0 {
		return plain("—")
	}
	return plain(formatMs(s.P50))
}

var candidateCols = []calCol{
	{"CANDIDATE", 0, false}, {"BEST", 44, false}, {"CODEC", 96, false},
	{"ENC", 52, true}, {"NET", 52, true}, {"DEC", 52, true}, {"TOTAL", 58, true},
	{"MBPS", 52, true}, {"BAD", 48, true}, {"SCORE", 56, true},
}

func calCandidates(cs []CalibrationCandidate) {
	if len(cs) == 0 {
		return
	}
	rows := make([]calRow, len(cs))
	for i, k := range cs {
		best := plain("")
		if k.Best {
			best = tinted("BEST", theme.RoleAccent)
		}
		codec := k.Codec.String()
		if k.BitDepth > 0 {
			codec += fmt.Sprintf(" %d-bit", k.BitDepth)
		}
		bad := plain(fmt.Sprintf("%.1f%%", k.BadPct))
		if k.BadPct >= 1 {
			bad = tinted(bad.text, theme.RoleRelay)
		}
		rows[i] = calRow{best: k.Best, err: k.Err, cells: []calCell{
			plain(k.Name), best, plain(codec), calStat(k.Encode), calStat(k.Network), calStat(k.Decode), calStat(k.Total),
			plain(formatMbps(k.BitrateMbps)), bad, plain(formatMs(k.Score)),
		}}
	}
	calSection("CODEC CANDIDATES", "p50 ms · lower score wins", func() {
		calTable("Codec candidates", candidateCols, rows)
	})
}

var displayCols = []calCol{
	{"VARIANT", 0, false}, {"BEST", 44, false}, {"SCAN-OUT", 140, false},
	{"GLASS", 64, true}, {"TOTAL", 64, true}, {"REFRESH", 72, true}, {"LOCK", 60, true},
}

func calDisplay(d *CalibrationDisplay) {
	calSection("DISPLAY", "present to glass, p50 ms", func() {
		switch d.Status {
		case CalibrationDisplaySkipped, CalibrationDisplayUnavailable:
			note := d.Note
			if note == "" {
				note = "The display phase did not measure this run."
			}
			infoWell(note)
			return
		}
		if d.Note != "" {
			caption(d.Note).Style(style.Width(style.Fill), style.TextColor(theme.RoleText2))
		}
		rows := make([]calRow, len(d.Variants))
		for i, v := range d.Variants {
			best := plain("")
			if v.Best {
				best = tinted("BEST", theme.RoleAccent)
			}
			scan := plain("—")
			switch v.ScanOut {
			case "direct":
				scan = tinted("direct", theme.RoleDirect)
			case "composited":
				text := "composited"
				if v.CompositedPct > 0 {
					text = fmt.Sprintf("composited %.0f%%", v.CompositedPct)
				}
				scan = tinted(text, theme.RoleRelay)
			}
			hz, lock := plain("—"), plain("off")
			if v.RefreshHz > 0 {
				hz = plain(fmt.Sprintf("%.0f Hz", v.RefreshHz))
			}
			if v.Locked {
				lock = tinted("locked", theme.RoleDirect)
			}
			rows[i] = calRow{best: v.Best, err: v.Err, cells: []calCell{plain(v.Name), best, scan, calStat(v.Glass), calStat(v.Total), hz, lock}}
		}
		calTable("Display variants", displayCols, rows)
	})
}

// footKey is the footer's shape.
type footKey struct {
	running, failed, kept, result, applied bool
}

func (a *App) calFooter(v calView) {
	kept := func() bool { a.tracks(); return len(a.backend.CalibrationStatus(a.calUI().hostID)) > 0 }
	mui.Row().Style(style.Width(style.Fill), style.Padding(theme.Space3, calPad), style.Gap(theme.Space2), style.Align(style.Center),
		style.Background(theme.RoleSurface)).Children(func() {
		mui.DynamicOn(func() footKey {
			return footKey{v.running(), v.failed(), kept(), v.st.Get().Result != nil, a.calUI().applied}
		}, func(k footKey) {
			switch {
			case k.running:
				caption("About 40 seconds. The stream window opens for the display phase.").Style(style.Shrink(1))
				mui.Spacer()
				button(buttonSecondary, "Cancel", false).OnClick(a.backend.CancelCalibration)
			case k.failed:
				mui.Spacer()
				button(buttonGhost, "Close", false).OnClick(a.closeCalibration)
				button(buttonPrimary, "Re-run", false).OnClick(a.startCalibration)
			default:
				if k.kept {
					button(buttonDestructive, "Reset calibration", false).OnClick(func() {
						if err := a.backend.ResetCalibration(a.cal.hostID); err != nil {
							a.cal.actErr = err.Error()
						} else {
							a.cal.actErr, a.cal.applied = "", false
							a.cal.note = a.cal.hostName + " streams with the defaults again."
						}
						a.bump()
					})
				}
				mui.Spacer()
				button(buttonGhost, "Close", false).OnClick(a.closeCalibration)
				button(buttonSecondary, "Re-run", false).OnClick(a.startCalibration)
				apply := "Apply"
				if k.applied {
					apply = "Applied"
				}
				button(buttonPrimary, apply, false).Disabled(!k.result || k.applied).OnClick(a.applyCalibration)
			}
		})
	})
}
