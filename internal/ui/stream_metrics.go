package ui

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
	"github.com/planckdotgg/planck/internal/ui/theme"
	"github.com/planckdotgg/planck/pkg/discovery"
)

const (
	metricsW, metricsH = 300, 361
	compactW, compactH = 268, 36
	// The compact readouts sit in fixed slots, right-aligned, so the rest
	// of the bar does not move as the figures change four times a second.
	compactLatencyW, compactFPSW       = 70, 42
	compactLatencyNumW, compactFPSNumW = 54, 22
	// metricsInset holds the window inside the view; it stays
	// metricsKeepOut from the edge the button is docked to.
	metricsInset   = 12
	metricsKeepOut = 28
	metricsSnap    = 20
	metricsMargin  = 16
	// metricsSlop is how far a press on the head moves before it drags, so
	// that a click on its buttons never moves the window.
	metricsSlop = 4
	// compactBelow is the view height under which the window opens
	// compact.
	compactBelow = 720
	sparkLen     = 120
	sampleEvery  = 100 * time.Millisecond
	textEvery    = 250 * time.Millisecond
	// lossFault is the loss above which the LOSS cell shows a fault.
	lossFault = 0.5
)

// metricsWindow is the floating metrics window: where it is, how big, and
// the readings it shows, formatted four times a second and sampled for the
// sparklines ten times a second.
type metricsWindow struct {
	shown, compact, placed bool
	// at is where the window was left. pos is where a drag has it; only a
	// drag's end changes at. pressAt is where the press on the head went
	// down, in the window, and pressPos where the window was then.
	at                Placement
	pos               mui.Point
	pressAt, pressPos mui.Point
	pressing          bool
	dragging          bool

	samples  [5][sparkLen]float32
	head, n  int
	sampleAt time.Time
	textAt   time.Time
	text     metricsText
	paths    [5]mui.Path
	sparkCol [5]style.Color

	dropped   uint64
	droppedAt time.Time
}

// metricsText is a reading, formatted on the 4 Hz tick.
type metricsText struct {
	total, fps                       string
	stages                           [5]string
	bitrate, loss, fec, rtt, ceiling string
	format, gpu, size, datagram      string
	ceilingFrac                      float32
	late, dropping, lossy, fecRaised bool
}

func (w *metricsWindow) begin(l OverlayLayout, vw, vh float32) {
	*w = metricsWindow{shown: l.Metrics, compact: l.MetricsCompact || vh < compactBelow}
	switch {
	case l.MetricsPlace.set():
		w.at, w.placed = l.MetricsPlace, true
	case l.MetricsX != 0 || l.MetricsY != 0:
		sw, sh := w.size()
		b := w.bounds(vw, vh, l.Dock)
		p := clampPoint(mui.Point{X: round32(l.MetricsX * vw), Y: round32(l.MetricsY * vh)}, b)
		w.at, w.placed = placementAt(p, sw, sh, vw, vh, b, metricsInset), true
	}
	if w.shown && !w.placed {
		w.place()
	}
}

func (w *metricsWindow) store(l *OverlayLayout) {
	l.Metrics, l.MetricsCompact = w.shown, w.compact
	if w.placed {
		l.MetricsPlace = w.at
	}
}

// place opens the window top-right, 16 px in.
func (w *metricsWindow) place() {
	w.at = Placement{AnchorX: AnchorEnd, AnchorY: AnchorStart, OffsetX: metricsMargin, OffsetY: metricsMargin}
	w.placed = true
}

func (w *metricsWindow) toggle(vh float32) {
	w.shown = !w.shown
	if !w.shown {
		return
	}
	if vh < compactBelow {
		w.compact = true
	}
	if !w.placed {
		w.place()
	}
}

// cycle steps the HUD through its modes: off, the full window, the
// compact bar, and off again. A view too short for the full window opens
// compact.
func (w *metricsWindow) cycle(vh float32) {
	switch {
	case !w.shown:
		w.shown, w.compact = true, vh < compactBelow
		if !w.placed {
			w.place()
		}
	case !w.compact:
		w.compact = true
	default:
		w.shown = false
	}
}

func (w *metricsWindow) size() (float32, float32) {
	if w.compact {
		return compactW, compactH
	}
	return metricsW, metricsH
}

// bounds is where the window's top-left corner may go: inside the view,
// and short of the edge the button is docked to.
func (w *metricsWindow) bounds(vw, vh float32, dock DockEdge) mui.Rect {
	sw, sh := w.size()
	x0, y0, x1, y1 := float32(metricsInset), float32(metricsInset), vw-metricsInset-sw, vh-metricsInset-sh
	switch dock {
	case DockLeft:
		x0 = metricsKeepOut
	case DockRight:
		x1 = vw - metricsKeepOut - sw
	case DockTop:
		y0 = metricsKeepOut
	case DockBottom:
		y1 = vh - metricsKeepOut - sh
	}
	return mui.Rect{X: x0, Y: y0, W: max(x1-x0, 0), H: max(y1-y0, 0)}
}

// metricsPos is where the window draws: where a drag has it, else where
// it was left, held inside the view.
func (o *overlay) metricsPos() mui.Point {
	w := &o.metrics
	if w.dragging {
		return w.pos
	}
	sw, sh := w.size()
	return clampPoint(w.at.resolve(o.vw, o.vh, sw, sh), w.bounds(o.vw, o.vh, o.dock))
}

func clampPoint(p mui.Point, b mui.Rect) mui.Point {
	return mui.Point{X: min(max(p.X, b.X), b.X+b.W), Y: min(max(p.Y, b.Y), b.Y+b.H)}
}

// snapCorner pulls a window let go within metricsSnap of a corner of its
// bounds into that corner.
func snapCorner(p mui.Point, b mui.Rect) mui.Point {
	nearX, nearY := false, false
	for _, x := range []float32{b.X, b.X + b.W} {
		if abs32(p.X-x) <= metricsSnap {
			p.X, nearX = x, true
			break
		}
	}
	for _, y := range []float32{b.Y, b.Y + b.H} {
		if abs32(p.Y-y) <= metricsSnap {
			p.Y, nearY = y, true
			break
		}
	}
	if nearX && nearY {
		return p
	}
	return mui.Point{}
}

func round32(v float32) float32 { return float32(math.Round(float64(v))) }

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// sample keeps the stage times for the sparklines and formats the reading
// when their ticks are due. It reports what it did, and how long until
// the next tick.
func (w *metricsWindow) sample(tel Telemetry, now time.Time) (sampled, formatted bool, next time.Duration) {
	if tel.FramesDropped > w.dropped {
		w.droppedAt = now
	}
	w.dropped = tel.FramesDropped
	if !now.Before(w.sampleAt) {
		w.sampleAt = now.Add(sampleEvery)
		for i, s := range stages(tel) {
			w.samples[i][w.head] = float32(s.ms)
		}
		w.head = (w.head + 1) % sparkLen
		w.n = min(w.n+1, sparkLen)
		sampled = true
	}
	if !now.Before(w.textAt) {
		w.textAt = now.Add(textEvery)
		w.text = readMetrics(tel, now.Sub(w.droppedAt) < time.Second && !w.droppedAt.IsZero())
		for i, s := range stages(tel) {
			w.sparkCol[i] = s.col
		}
		if w.text.dropping {
			w.sparkCol[4] = theme.RoleFault
		}
		formatted = true
	}
	return sampled, formatted, min(w.sampleAt.Sub(now), w.textAt.Sub(now))
}

// compactTotal is the glass-to-glass figure for the compact slot, which
// holds five characters: a stall of a second or more reads "999+".
func (t *metricsText) compactTotal() string {
	if len(t.total) > 5 {
		return "999+"
	}
	return t.total
}

func readMetrics(tel Telemetry, dropping bool) metricsText {
	t := metricsText{total: formatMs(tel.TotalMs), fps: fmt.Sprintf("%.0f", tel.FPS), dropping: dropping}
	for i, s := range stages(tel) {
		t.stages[i] = fmt.Sprintf("%.2f", s.ms)
	}
	t.bitrate = fmt.Sprintf("%.1f", tel.BitrateMbps)
	t.loss = fmt.Sprintf("%.1f", tel.LossPct)
	t.fec = fmt.Sprintf("%.0f", tel.FECPct)
	t.rtt = fmt.Sprintf("%.2f", tel.RTTMs)
	t.lossy = tel.LossPct > lossFault
	if tel.CeilingMbps > 0 {
		t.ceilingFrac = min(float32(tel.BitrateMbps/tel.CeilingMbps), 1)
		t.ceiling = fmt.Sprintf("%.0f %% of ceiling", 100*tel.BitrateMbps/tel.CeilingMbps)
	}
	fps := tel.FPS
	p := tel.Profile
	if p != nil && p.FPS > 0 {
		fps = float64(p.FPS)
	}
	t.late = fps > 0 && tel.TotalMs > 2*1000/fps
	if p != nil {
		t.fecRaised = p.FEC.Adaptive && tel.FECPct > float64(p.FEC.MinParityPercent)+0.5
		depth := "8-bit"
		if p.BitDepth == 10 {
			depth = "10-bit"
		}
		ch := "4:2:0"
		if p.Chroma444 {
			ch = "4:4:4"
		}
		t.format = strings.Join([]string{codecName(p.Codec), depth, ch}, " · ")
		t.gpu = shortGPU(p.EncodeAdapter.Name)
		if p.VirtualDisplay {
			t.gpu = strings.TrimSpace(t.gpu + " VDD")
		}
	} else if s := codecLabel(tel.Codec, tel.Chroma); s != "" {
		t.format = s
	}
	if tel.Width > 0 && tel.Height > 0 {
		t.size = fmt.Sprintf("%d × %d @ %.0f fps", tel.Width, tel.Height, fps)
	}
	if tel.DatagramBytes > 0 {
		t.datagram = fmt.Sprintf("%d B", tel.DatagramBytes)
	}
	return t
}

// figureColor is glass to glass in ember, or the state that degrades it,
// which a chip names as well.
func (t *metricsText) figureColor() (style.Color, string) {
	switch {
	case t.dropping:
		return theme.RoleFault, "dropping"
	case t.late:
		return theme.RoleRelay, "late"
	}
	return theme.RoleAccent, ""
}

// metricsReading is the window's reading, which its bindings follow: it
// changes on the 4 Hz tick.
type metricsReading func() *metricsText

// metricsView draws the window where it was left, kept inside the view;
// only its head drags it. While it shows it samples the stream ten times
// a second and formats the reading four times.
func (a *App) metricsView() {
	c := a.ovlC
	o := &a.ovl
	w := &o.metrics
	gen := mui.NewSignal[uint64](0)
	reading := metricsReading(func() *metricsText { gen.Get(); return &w.text })
	var sparks []mui.Element
	var cancel func()
	var tick func()
	tick = func() {
		sampled, formatted, next := w.sample(a.backend.Telemetry(), c.Now())
		if sampled {
			for _, s := range sparks {
				s.Repaint()
			}
		}
		if formatted {
			gen.Set(gen.Peek() + 1)
		}
		cancel = c.After(next, tick)
	}
	w.sampleAt, w.textAt = time.Time{}, time.Time{}
	_, _, next := w.sample(a.backend.Telemetry(), c.Now())
	cancel = c.After(next, tick)
	mui.OnCleanup(func() { cancel() })

	size := func() (float32, float32) { return a.ovlTracks().metrics.size() }
	win := mui.Column().Label("Metrics").Style(style.Position(style.Absolute), style.Radius(theme.RadiusMd), style.Overflow(style.Clip),
		style.Background(theme.HUDGlass), style.BorderWidth(1), style.BorderColor(theme.HUDEdge),
		style.Shadow(style.BoxShadow{Y: 16, Blur: 40, Color: theme.FloatShadow}),
		style.Dynamic(func() style.Attr {
			p := a.ovlTracks().metricsPos()
			sw, sh := size()
			return style.Of(style.Left(p.X), style.Top(p.Y), style.Width(sw), style.Height(sh))
		}))
	// The window takes the presses on it, its body's too, which the
	// stream under it must not get.
	win.OnPointer(func(mui.PointerEvent) {})
	win.Children(func() {
		mui.DynamicOn(func() bool { return a.ovlTracks().metrics.compact }, func(compact bool) {
			sparks = sparks[:0]
			if compact {
				a.dragMetrics(a.compactMetrics(reading))
				return
			}
			a.dragMetrics(a.metricsHead())
			sparks = a.metricsBody(reading)
		})
	})
}

// dragMetrics moves the window by its head alone, once a press on it
// moved metricsSlop, pulls it into a corner it is let go near, and
// anchors it where it rests.
func (a *App) dragMetrics(head mui.Element) {
	o := &a.ovl
	w := &o.metrics
	head.OnPointer(func(ev mui.PointerEvent) {
		if ev.Button != 0 {
			return
		}
		b := w.bounds(o.vw, o.vh, o.dock)
		switch ev.Kind {
		case mui.PointerPress:
			w.pressing, w.pressAt, w.pressPos = true, ev.Window, o.metricsPos()
		case mui.PointerMove:
			if !w.pressing {
				return
			}
			dx, dy := ev.Window.X-w.pressAt.X, ev.Window.Y-w.pressAt.Y
			if !w.dragging && float32(math.Hypot(float64(dx), float64(dy))) < metricsSlop {
				return
			}
			w.dragging = true
			w.pos = clampPoint(mui.Point{X: w.pressPos.X + dx, Y: w.pressPos.Y + dy}, b)
			a.ovlStep()
		case mui.PointerRelease, mui.PointerCancel:
			w.pressing = false
			if !w.dragging {
				return
			}
			w.dragging = false
			if p := snapCorner(w.pos, b); p != (mui.Point{}) {
				w.pos = p
			}
			sw, sh := w.size()
			w.at = placementAt(w.pos, sw, sh, o.vw, o.vh, b, metricsInset)
			a.ovlStep()
		}
	})
}

func grip() {
	mui.Box().Style(style.Width(10), style.Height(14), style.NoShrink(true)).Draw(func(p *mui.Painter, r mui.Rect) {
		for i, l := range [4]float32{10, 7, 10, 5} {
			p.Fill(mui.Rect{X: r.X, Y: r.Y + float32(i*4), W: l, H: 2}, theme.Carbon500, 0)
		}
	})
}

func iconButton(label string, icon *mui.SVG, size float32, rotate float32) mui.Element {
	b := mui.ButtonBase().Label(label).Style(style.Width(size), style.Height(size), style.Radius(4), style.Align(style.Center),
		style.Justify(style.Center), style.Cursor(style.CursorPointer), style.NoShrink(true),
		style.Hover(style.Background(theme.HUDRowHover)))
	b.Children(func() {
		mui.Icon(icon).Style(style.Width(12), style.Height(12), style.TextColor(theme.RoleText2), style.Rotate(rotate))
	})
	return b
}

// setMetrics changes the window from a handler and moves the overlay on.
func (a *App) setMetrics(fn func(w *metricsWindow)) func() {
	return func() {
		fn(&a.ovl.metrics)
		a.ovlStep()
	}
}

func (a *App) metricsHead() mui.Element {
	path := func() discovery.PathKind { return a.tel().PathKind }
	return mui.Row().Label("Metrics window bar").Style(style.Width(style.Fill), style.Height(34), style.Padding(0, 6, 0, 10), style.Gap(8),
		style.Align(style.Center), style.BorderWidth(0, 0, 1, 0), style.BorderColor(theme.HUDDivider), style.Cursor(style.CursorGrab)).Children(func() {
		grip()
		mui.Text(func() string { return a.tel().HostName }).Style(style.Font(theme.FontUI), style.FontSize(theme.TextCaption+1),
			style.FontWeight(600), style.TextColor(theme.RoleText), style.SingleLine(true), style.MinWidth(0), style.Shrink(1))
		pathBadge(path, func() string { return pathLabel(path()) }, theme.TextMicro).Style(style.NoShrink(true))
		mui.Box().Style(style.Grow(1))
		iconButton("Compact metrics", theme.IconChevron, 20, 180).OnClick(a.setMetrics(func(w *metricsWindow) { w.compact = true }))
		iconButton("Close metrics", theme.IconClose, 20, 0).OnClick(a.setMetrics(func(w *metricsWindow) { w.shown = false }))
	})
}

func (a *App) compactMetrics(t metricsReading) mui.Element {
	path := func() discovery.PathKind { return a.tel().PathKind }
	figure := func() style.Color { c, _ := t().figureColor(); return c }
	return mui.Row().Label("Metrics window bar").Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(0, 8), style.Gap(7),
		style.Align(style.Center), style.Cursor(style.CursorGrab)).Children(func() {
		grip()
		mui.Row().Label(func() string { _, s := t().figureColor(); return s }).Style(style.Align(style.Baseline), style.Gap(2),
			style.Width(compactLatencyW), style.NoShrink(true)).Children(func() {
			mui.Row().Style(style.Width(compactLatencyNumW), style.Justify(style.End), style.NoShrink(true)).Children(func() {
				mono(func() string { return t().compactTotal() }).Style(style.FontSize(15), style.FontWeight(500), style.NoShrink(true),
					style.Dynamic(func() style.Attr { return style.TextColor(figure()) }))
			})
			mono("ms").Style(style.FontSize(theme.TextMicro), style.TextColor(theme.RoleText3), style.NoShrink(true))
		})
		mui.Box().Style(style.Width(1), style.Height(16), style.Background(theme.RoleText.Alpha(0.12)))
		mui.Row().Style(style.Align(style.Baseline), style.Gap(2), style.Width(compactFPSW), style.NoShrink(true)).Children(func() {
			mui.Row().Style(style.Width(compactFPSNumW), style.Justify(style.End), style.NoShrink(true)).Children(func() {
				mono(func() string { return t().fps }).Style(style.FontSize(theme.TextCaption), style.NoShrink(true))
			})
			mono("fps").Style(style.FontSize(theme.TextMicro), style.TextColor(theme.RoleText3), style.NoShrink(true))
		})
		mui.Box().Style(style.Width(1), style.Height(16), style.Background(theme.RoleText.Alpha(0.12)))
		col := style.Dynamic(func() style.Attr {
			return style.Of(style.TextColor(signalColor(path())), style.Background(signalColor(path())))
		})
		mui.Row().Label(func() string { return pathLabel(path()) }).Style(style.Gap(4), style.Align(style.Center), style.Grow(1),
			style.NoShrink(true)).Children(func() {
			mui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), col)
			mono(func() string { return pathShort(path()) }).Style(style.FontSize(theme.TextMicro), style.NoShrink(true),
				style.Dynamic(func() style.Attr { return style.TextColor(signalColor(path())) }))
		})
		iconButton("Expand metrics", theme.IconChevron, 18, 0).OnClick(a.setMetrics(func(w *metricsWindow) { w.compact = false }))
	})
}

// metricsBody is the full window under its head. It returns the
// sparklines, which the sampling tick draws again.
func (a *App) metricsBody(t metricsReading) []mui.Element {
	w := &a.ovl.metrics
	small := func(s func() string, col style.Color) mui.Element {
		return mono(s).Style(style.FontSize(theme.TextMini), style.TextColor(col))
	}
	mui.Column().Style(style.Width(style.Fill), style.Padding(10, 12, 0, 12), style.Gap(3)).Children(func() {
		mui.Row().Style(style.Width(style.Fill)).Children(func() {
			small(func() string { return t().format }, theme.RoleText2).Style(style.Grow(1))
			small(func() string { return t().gpu }, theme.RoleText3)
		})
		mui.Row().Style(style.Width(style.Fill)).Children(func() {
			small(func() string { return t().size }, theme.RoleText2).Style(style.Grow(1))
			small(func() string { return t().datagram }, theme.RoleText3)
		})
	})
	figure := func() style.Color { c, _ := t().figureColor(); return c }
	state := func() string { _, s := t().figureColor(); return s }
	mui.Row().Style(style.Width(style.Fill), style.Padding(12, 12, 0, 12), style.Align(style.Baseline), style.Gap(4)).Children(func() {
		mono(func() string { return t().total }).Label(func() string { return "Glass to glass " + t().total + " ms" }).
			Style(style.FontSize(theme.TextReadout), style.FontWeight(500), style.Dynamic(func() style.Attr { return style.TextColor(figure()) }))
		mono("ms").Style(style.FontSize(theme.TextCaption), style.TextColor(theme.RoleText3))
		mui.Show(func() bool { return state() != "" }, func() {
			mui.Row().Style(style.Height(18), style.PaddingX(7), style.Align(style.Center), style.Radius(theme.RadiusPill), style.BorderWidth(1),
				style.Dynamic(func() style.Attr { return style.BorderColor(figure().Alpha(0.55)) })).Children(func() {
				mono(state).Style(style.FontSize(theme.TextMicro), style.Dynamic(func() style.Attr { return style.TextColor(figure()) }))
			})
		})
		mui.Box().Style(style.Grow(1))
		mui.Text("glass to glass").Style(style.Font(theme.FontUI), style.FontSize(theme.TextCaption), style.TextColor(theme.RoleText3),
			style.SingleLine(true))
	})
	mui.Box().Style(style.Width(style.Fill), style.Padding(10, 12, 0, 12)).Children(func() { stageBar(a.tel) })
	var sparks []mui.Element
	mui.Column().Style(style.Width(style.Fill), style.Padding(11, 12, 0, 12), style.Gap(3)).Children(func() {
		for i, s := range stages(Telemetry{}) {
			mui.Row().Label(s.title).Style(style.Width(style.Fill), style.Height(19), style.Align(style.Center), style.Gap(8)).Children(func() {
				mui.Box().Style(style.Width(2), style.Height(10), style.Radius(1), style.Background(s.col))
				mui.Text(s.title).Style(style.Font(theme.FontUI), style.FontSize(theme.TextCaption), style.TextColor(theme.RoleText2),
					style.Width(54), style.SingleLine(true))
				sp := mui.Box().Style(style.Width(54), style.Height(12))
				sp.Draw(func(p *mui.Painter, r mui.Rect) { w.drawSpark(p, r, i) })
				sparks = append(sparks, sp)
				mui.Box().Style(style.Grow(1))
				mono(func() string { return t().stages[i] }).Style(style.FontSize(theme.TextCaption))
				mono("ms").Style(style.FontSize(theme.TextMicro), style.TextColor(theme.RoleText3), style.NoShrink(true))
			})
		}
	})
	mui.Column().Style(style.Width(style.Fill), style.Padding(12, 12, 0, 12), style.Gap(9)).Children(func() {
		mui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(theme.HUDDivider))
		mui.Row().Style(style.Width(style.Fill), style.Height(28)).Children(func() {
			healthCell("BITRATE", func() string { return t().bitrate }, "Mbps", fixed(theme.RoleText), false)
			healthCell("LOSS", func() string { return t().loss }, "%", func() style.Color {
				if t().lossy {
					return theme.RoleFault
				}
				return theme.RoleText
			}, true)
			healthCell("FEC", func() string { return t().fec }, "%", func() style.Color {
				if t().fecRaised {
					return theme.RoleRelay
				}
				return theme.RoleText
			}, true)
			healthCell("RTT", func() string { return t().rtt }, "ms", fixed(theme.RoleText), true)
		})
		bar := mui.Box().Style(style.Width(style.Fill), style.Height(3))
		bar.Draw(func(p *mui.Painter, r mui.Rect) {
			p.Fill(r, theme.RoleHover, 2)
			p.Fill(mui.Rect{X: r.X, Y: r.Y, W: r.W * w.text.ceilingFrac, H: r.H}, theme.RoleAccent.Alpha(0.55), 2)
		})
		repaintOn(bar, func() { t() })
	})
	mui.Box().Style(style.Grow(1))
	mui.Row().Style(style.Width(style.Fill), style.Height(28), style.Padding(0, 10, 0, 12), style.Align(style.Center),
		style.BorderWidth(1, 0, 0, 0), style.BorderColor(theme.HUDDivider)).Children(func() {
		mono(func() string {
			foot := "drag the bar"
			if c := t().ceiling; c != "" {
				foot += " · " + c
			}
			return foot
		}).Style(style.FontSize(theme.TextMicro), style.TextColor(theme.RoleText3), style.Grow(1))
		k := a.keyOf(HotkeyMetrics)
		mui.Show(func() bool { return k() != "" }, func() {
			mui.Row().Style(style.Height(16), style.PaddingX(4), style.Align(style.Center), style.Radius(3), style.BorderWidth(1),
				style.BorderColor(theme.RoleBorder)).Children(func() {
				mono(k).Style(style.FontSize(theme.TextMicro), style.TextColor(theme.RoleText3))
			})
		})
	})
	return sparks
}

// healthCell is one reading of the health strip; a fault colours its
// label, value and unit alike, so the state does not rest on the value's
// colour alone.
func healthCell(name string, value func() string, unit string, col func() style.Color, rule bool) {
	mui.Row().Style(style.Grow(1), style.Basis(0), style.Height(style.Fill), style.Gap(8)).Children(func() {
		if rule {
			mui.Box().Style(style.Width(1), style.Height(style.Fill), style.Background(theme.HUDDivider))
		}
		label := func() style.Color {
			if c := col(); c == theme.RoleFault {
				return c
			}
			return theme.RoleText3
		}
		mui.Column().Label(func() string { return name + " " + value() + " " + unit }).Style(style.Gap(2)).Children(func() {
			mono(name).Style(style.FontSize(theme.TextMicro), style.LetterSpacing(0.06*theme.TextMicro),
				style.Dynamic(func() style.Attr { return style.TextColor(label()) }))
			mui.Row().Style(style.Align(style.Baseline), style.Gap(2)).Children(func() {
				mono(value).Style(style.FontSize(theme.TextCaption), style.Dynamic(func() style.Attr { return style.TextColor(col()) }))
				mono(unit).Style(style.FontSize(theme.TextMicro), style.Dynamic(func() style.Attr { return style.TextColor(label()) }))
			})
		})
	})
}

// drawSpark draws stage i's last samples as a line, scaled to their range.
func (w *metricsWindow) drawSpark(p *mui.Painter, r mui.Rect, i int) {
	if path := w.sparkPath(r, i); path != nil {
		p.StrokePath(path, 1.2, w.sparkCol[i])
	}
}

// sparkPath lays stage i's samples out in r, in a path that allocates
// nothing once it has grown to its size; nil before two samples.
func (w *metricsWindow) sparkPath(r mui.Rect, i int) *mui.Path {
	if w.n < 2 {
		return nil
	}
	ring := &w.samples[i]
	lo, hi := float32(1e9), float32(-1e9)
	for k := 0; k < w.n; k++ {
		v := ring[(w.head-w.n+k+sparkLen)%sparkLen]
		lo, hi = min(lo, v), max(hi, v)
	}
	span := hi - lo
	if span < 1e-3 {
		span = 1
	}
	path := &w.paths[i]
	path.Reset()
	step := r.W / float32(sparkLen-1)
	x0 := r.X + r.W - step*float32(w.n-1)
	for k := 0; k < w.n; k++ {
		v := ring[(w.head-w.n+k+sparkLen)%sparkLen]
		x, y := x0+step*float32(k), r.Y+r.H-1-(r.H-2)*(v-lo)/span
		if k == 0 {
			path.MoveTo(x, y)
		} else {
			path.LineTo(x, y)
		}
	}
	return path
}
