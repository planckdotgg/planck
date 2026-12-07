package ui

import (
	"github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
	"github.com/planckdotgg/planck/internal/ui/theme"
)

var railItems = []struct {
	screen Screen
	name   string
	icon   **mui.SVG
}{
	{ScreenHosts, "Hosts", &theme.IconHosts},
	{ScreenStatistics, "Statistics", &theme.IconStatisticsNav},
	{ScreenSettings, "Settings", &theme.IconSetting},
}

// The rail's vertical rhythm. The logo box is centred on the page header
// block (pagePadTop..pagePadTop+pageHeaderH, centre 50), and the Hosts button
// is centred on the first row below the header (pageRowTop, pageFirstRowH
// tall, centre 124), so its top is 96 and the active marker sits at 112,
// 176 and 240.
const (
	railLogoBox   = 40
	railPadTop    = pagePadTop + (pageHeaderH-railLogoBox)/2
	railPadBottom = 20
	railNavTop    = pageRowTop + (pageFirstRowH-theme.SizeRailButton)/2
	railNavGap    = railNavTop - railPadTop - railLogoBox
)

// rail is the 88 px icon rail: the mark, the three destinations, and the
// hosting toggle at the foot.
func (a *App) rail() {
	mui.Column().Style(style.Width(theme.SizeRail), style.Height(style.Fill), style.NoShrink(true),
		style.Background(theme.RoleSurface), style.BorderWidth(style.Pad(0, 1, 0, 0).Logical()),
		style.BorderColor(theme.RoleBorder), style.Align(style.Center), style.Padding(railPadTop, 0, railPadBottom)).Children(func() {
		mui.Box().Style(style.Width(railLogoBox), style.Height(railLogoBox), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			mui.Image(theme.Mark).Style(style.Width(22), style.Height(34)).Label("Planck")
		})
		mui.Column().Style(style.Margin(railNavGap, 0, 0), style.Gap(theme.Space2)).Children(func() {
			for _, it := range railItems {
				active := func() bool { a.tracks(); return a.screen == it.screen }
				b := railButton(*it.icon, it.name, active)
				tooltip(b, it.name, func() { label(it.name).Style(style.FontSize(12)) })
				b.OnClick(func() { a.setScreen(it.screen) })
			}
		})
		mui.Spacer()
		a.hostingButton()
	})
}

func railButton(icon *mui.SVG, name string, active func() bool) mui.Element {
	b := mui.ButtonBase().Label(name).Selected(active).Group().Style(style.Width(theme.SizeRailButton),
		style.Height(theme.SizeRailButton), style.Radius(theme.RadiusMd), style.Cursor(style.CursorPointer),
		style.Align(style.Center), style.Justify(style.Center),
		style.Hover(style.Background(theme.RoleHover)), style.When(active, style.Background(theme.RoleRaised)))
	b.Children(func() {
		mui.Icon(icon).Style(style.Width(theme.SizeRailIcon), style.Height(theme.SizeRailIcon),
			style.TextColor(theme.RoleText3), style.GroupHover(style.TextColor(theme.RoleText2)),
			style.When(active, style.TextColor(theme.RoleText)))
		mui.Show(active, func() {
			// The marker sits on the rail's left edge, (88-56)/2 px out.
			mui.Box().Style(style.Position(style.Absolute), style.Left(-(theme.SizeRail-theme.SizeRailButton)/2),
				style.Top((theme.SizeRailButton-24)/2), style.Width(3), style.Height(24), style.Background(theme.RoleAccent),
				style.Radius(0, 2, 2, 0))
		})
	})
	return b
}

// hostingTipWidth wraps a long hosting error rather than stretching the
// tooltip across the window.
const hostingTipWidth = 280

// hostingOnFill and hostingOnEdge are the hosting toggle's ember wash, the
// same on the rail and in Settings → Host.
var (
	hostingOnFill = theme.RoleSurface.Mix(theme.RoleAccent, 0.14)
	hostingOnEdge = theme.RoleBorder.Mix(theme.RoleAccent, 0.45)
)

// hostingState is the hosting toggle's state word, and whether a change is
// under way.
func (a *App) hostingState(h HostingState) (string, bool) {
	busy := locked(a, func() bool { return a.hostingBusy })
	switch {
	case busy && h.On:
		return "stopping", true
	case busy:
		return "starting", true
	case h.On:
		return "on", false
	}
	return "off", false
}

func (a *App) hostingButton() {
	name := "Host this " + machineWord(a.goos)
	on := func() bool { return a.hosting().On }
	stateWord := func() string { s, _ := a.hostingState(a.hosting()); return s }
	b := mui.ButtonBase().Label(name).Description(func() string { return name + ", " + stateWord() }).Checked(on).Group().
		Style(style.Width(theme.SizeRailButton), style.Height(theme.SizeRailButton), style.Radius(theme.RadiusMd),
			style.Cursor(style.CursorPointer), style.Align(style.Center), style.Justify(style.Center),
			style.BorderWidth(1), style.BorderColor(style.Transparent),
			style.Hover(style.Background(theme.RoleHover)),
			style.When(on, style.Background(hostingOnFill), style.BorderColor(hostingOnEdge)))
	b.Children(func() {
		mui.Icon(theme.IconHosting).Style(style.Width(theme.SizeRailIcon), style.Height(theme.SizeRailIcon),
			style.TextColor(theme.RoleText3), style.GroupHover(style.TextColor(theme.RoleText2)),
			style.When(on, style.TextColor(theme.RoleAccent)))
	})
	tooltip(b, func() string { return name + ", " + stateWord() }, func() {
		mui.Column().Style(style.Gap(2), style.MaxWidth(hostingTipWidth)).Children(func() {
			mui.Row().Style(style.Gap(theme.Space2), style.Align(style.Center)).Children(func() {
				label(name).Style(style.FontWeight(600), style.FontSize(12))
				mono(stateWord).Style(style.FontSize(theme.TextMini), style.TextColor(theme.RoleText3),
					style.When(on, style.TextColor(theme.RoleAccent)))
			})
			enc := func() string { return a.hosting().Encoder }
			mui.Show(func() bool { return enc() != "" }, func() {
				label(enc).Style(style.FontSize(theme.TextCaption), style.TextColor(theme.RoleText2))
			})
			errText := func() string { return a.hosting().Err }
			mui.Show(func() bool { return errText() != "" }, func() {
				label(errText).Style(style.FontSize(theme.TextCaption), style.TextColor(theme.RoleFault))
			})
		})
	})
	b.OnClick(func() {
		h := a.backend.Hosting()
		if _, busy := a.hostingState(h); !busy {
			a.setHosting(!h.On)
		}
	})
}
