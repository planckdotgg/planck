package ui

import (
	"github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
	"github.com/planckdotgg/planck/internal/ui/theme"
)

func indexOf[T comparable](list []T, v T) int {
	for i, x := range list {
		if x == v {
			return i
		}
	}
	return -1
}

// pickFrom is a segmented control of list's values, showing get's and
// handing set the one picked: a value the list lacks shows no segment
// chosen.
func pickFrom[T comparable](name string, list []T, labels []string, get func() T, set func(T)) mui.Element {
	sel := bound(func() int { return indexOf(list, get()) }, func(i int) {
		if i >= 0 {
			set(list[i])
		}
	})
	return segmented(name, sel, labels...)
}

// stage is one part of glass-to-glass, colored along the blackbody
// spectrum in pipeline order.
type stage struct {
	title string
	ms    float64
	col   style.Color
}

func stages(t Telemetry) [5]stage {
	return [5]stage{
		{"Capture", t.CaptureMs, theme.SpectrumK2000},
		{"Encode", t.EncodeMs, theme.SpectrumK3000},
		{"Network", t.NetMs, theme.SpectrumK4000},
		{"Decode", t.DecodeMs, theme.SpectrumK6500},
		{"Present", t.PresentMs, theme.SpectrumK10000},
	}
}

// stageBar draws each stage as a slice as wide as its share of the stages'
// sum, following tel.
func stageBar(tel func() Telemetry) {
	el := mui.Box().Label("Stage times").Style(style.Width(style.Fill), style.Height(6))
	el.Draw(func(p *mui.Painter, r mui.Rect) {
		st := stages(mui.Untrack(tel))
		var sum float64
		for _, s := range st {
			sum += s.ms
		}
		if sum <= 0 {
			p.Fill(r, theme.RoleBorder, 2)
			return
		}
		const gap = 3
		avail := r.W - gap*float32(len(st)-1)
		x := r.X
		for _, s := range st {
			if s.ms <= 0 {
				continue
			}
			w := avail * float32(s.ms/sum)
			p.Fill(mui.Rect{X: x, Y: r.Y, W: w, H: r.H}, s.col, 2)
			x += w + gap
		}
	})
	repaintOn(el, func() { stages(tel()) })
}

func hudReading[V mui.StringValue](v V, unit string) {
	mui.Row().Style(style.Align(style.Baseline), style.Gap(3)).Children(func() {
		mono(v).Style(style.FontWeight(500))
		mono(unit).Style(style.FontSize(theme.TextCaption), style.TextColor(theme.RoleText3))
	})
}

// streamShape is what the stream's window shows: the stream, the connect
// under way, or the empty well.
type streamShape struct {
	live       bool
	connecting string
}

// streamScreen is the stream and its overlay, or the connect under way.
// stream says it is the stream's own window, which shows a connect to
// another host over the stream it replaces.
func (a *App) streamScreen(stream bool) {
	shape := func() streamShape {
		tel, conn := a.tel(), a.connectingName()
		live := tel.Connected
		if stream && conn != "" {
			live = false
		}
		return streamShape{live, conn}
	}
	if stream {
		mui.Watch(func() bool { return a.tel().Connected && a.connectingName() != "" }, func(switching, _ bool) {
			if switching {
				a.noteOverlay(true, nil)
			}
		})
	}
	well := mui.Box().Style(style.Width(style.Fill), style.Height(style.Fill),
		style.When(func() bool { return !shape().live || a.streamView == nil }, style.Background(theme.RoleWell)))
	well.Children(func() {
		mui.DynamicOn(shape, func(s streamShape) {
			switch {
			case !s.live && s.connecting == "":
			case !s.live:
				mui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center),
					style.Justify(style.Center), style.Gap(theme.Space4)).Children(func() {
					sliceMeter(fixed(1), 4, fixed(theme.RoleAccent))
					heading("Connecting to "+s.connecting, theme.TextDisplay)
					button(buttonGhost, "Cancel", false).OnClick(a.cancelConnect)
				})
			default:
				if a.streamView != nil {
					mui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(a.streamView)
				}
				a.overlayView(well)
			}
		})
	})
}
