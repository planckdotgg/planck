package ui

import (
	"github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
	"github.com/planckdotgg/planck/internal/ui/theme"
	"github.com/planckdotgg/planck/pkg/discovery"
)

func label[V mui.StringValue](s V) mui.Element {
	return mui.Text(s).Style(style.Font(theme.FontUI), style.FontSize(theme.TextBody), style.TextColor(theme.RoleText))
}

func caption[V mui.StringValue](s V) mui.Element {
	return mui.Text(s).Style(style.Font(theme.FontUI), style.FontSize(theme.TextCaption), style.TextColor(theme.RoleText3))
}

func secondary[V mui.StringValue](s V) mui.Element {
	return mui.Text(s).Style(style.Font(theme.FontUI), style.FontSize(theme.TextCaption+1), style.TextColor(theme.RoleText2))
}

func mono[V mui.StringValue](s V) mui.Element {
	return mui.Text(s).Style(style.Font(theme.FontMono), style.FontSize(theme.TextBody), style.TextColor(theme.RoleText), style.SingleLine(true))
}

func heading[V mui.StringValue](s V, size float32) mui.Element {
	e := mui.Text(s).Style(style.Font(theme.FontDisplay), style.FontSize(size), style.FontWeight(600), style.TextColor(theme.RoleText))
	if size >= theme.TextDisplay {
		e.Style(style.LetterSpacing(-0.01 * size))
	}
	return e
}

// bound returns a signal for a control to edit that follows get, and
// hands set what the user picks: a value of the backend's, which the
// control may not write itself. A pick the backend refuses goes back to
// what get says.
func bound[T comparable](get func() T, set func(T)) *mui.Signal[T] {
	sig := mui.NewSignal(mui.Untrack(get))
	mui.Watch(get, func(v, _ T) { sig.Set(v) })
	mui.Watch(sig.Get, func(v, _ T) {
		if v == mui.Untrack(get) {
			return
		}
		set(v)
		if now := mui.Untrack(get); now != v {
			sig.Set(now)
		}
	})
	return sig
}

// repaintOn draws el again whenever what deps reads changes: a Draw
// follows nothing by itself.
func repaintOn(el mui.Element, deps func()) mui.Element {
	mui.Effect(func() {
		deps()
		el.Repaint()
	})
	return el
}

// hovered returns a signal of whether the pointer is over el.
func hovered(el mui.Element) *mui.Signal[bool] {
	in := mui.NewSignal(false)
	el.OnHover(func(on bool) { in.Set(on) })
	return in
}

// The title block is pageTitleLine + pageHeaderGap + pageSubLine = 52 px
// tall, and the first row under it starts pageRowGap below. Every rail
// screen starts at pagePadTop, so the first row's top is the same
// pageRowTop on all of them and the rail aligns to it.
const (
	pagePadTop    = 24
	pageTitleLine = 34
	pageSubLine   = 14
	pageHeaderGap = 4
	pageHeaderH   = pageTitleLine + pageHeaderGap + pageSubLine
	pageRowGap    = 24
	pageRowTop    = pagePadTop + pageHeaderH + pageRowGap
	pageFirstRowH = 48
)

// pageTitle is the title and subtitle of a page header. Their boxes are
// sized, not only their lines: a line is never shorter than its font's
// ascent and descent, which Pango rounds to whole pixels and a fallback
// font for a symbol can raise, and the rail aligns to this block. An
// empty subtitle shows nothing.
func pageTitle[V mui.StringValue](title string, sub V) {
	heading(title, theme.TextReadout).Style(style.FixedLineHeight(pageTitleLine), style.Height(pageTitleLine))
	if s, ok := any(sub).(string); ok && s == "" {
		return
	}
	secondary(sub).Style(style.SingleLine(true), style.FixedLineHeight(pageSubLine), style.Height(pageSubLine))
}

// pageHeader is the title block every rail screen opens with.
func pageHeader[V mui.StringValue](title string, sub V, trailing func()) {
	mui.Row().Style(style.Width(style.Fill), style.Align(style.End)).Children(func() {
		mui.Column().Style(style.Gap(pageHeaderGap), style.Grow(1)).Children(func() {
			pageTitle(title, sub)
		})
		if trailing != nil {
			trailing()
		}
	})
}

type buttonKind int

const (
	buttonPrimary buttonKind = iota
	buttonSecondary
	buttonGhost
	buttonDestructive
)

// button is the design system's button: primary (one per view),
// secondary, ghost and destructive. Height is SizeControl unless large.
func button[V mui.StringValue](kind buttonKind, text V, large bool) mui.Element {
	b := mui.ButtonBase().Label(text).Group().Style(style.Radius(theme.RadiusSm), style.Cursor(style.CursorPointer),
		style.Direction(style.Horizontal), style.Align(style.Center), style.Justify(style.Center))
	h, pad, size := theme.SizeControl, theme.Space3, theme.TextBody
	if large {
		h, pad, size = theme.SizeControlLg+4, theme.Space5, theme.TextTitle
	}
	b.Style(style.Height(h), style.PaddingX(pad))
	fg := style.Of(style.TextColor(theme.RoleText))
	switch kind {
	case buttonPrimary:
		b.Style(style.Background(theme.RoleAccent), style.Hover(style.Background(theme.RoleAccentHover)),
			style.Pressed(style.Background(theme.RoleAccentPressed)))
		fg = style.TextColor(theme.RoleOnAccent)
	case buttonSecondary:
		b.Style(style.Background(theme.RoleRaised), style.BorderWidth(1), style.BorderColor(theme.RoleBorderStrong),
			style.Hover(style.Background(theme.RoleHover)))
	case buttonGhost:
		b.Style(style.Hover(style.Background(theme.RoleHover)))
		fg = style.Of(style.TextColor(theme.RoleText2), style.GroupHover(style.TextColor(theme.RoleText)))
	case buttonDestructive:
		b.Style(style.BorderWidth(1), style.BorderColor(theme.RoleFault), style.Hover(style.Background(theme.RoleFault.Alpha(0.12))))
		fg = style.TextColor(theme.RoleFault)
	}
	b.Children(func() {
		mui.Text(text).Style(style.Font(theme.FontUI), style.FontSize(size), style.FontWeight(600), fg, style.SingleLine(true))
	})
	return b
}

// sliceMeter draws the stacked-bar glyph: bars of 4 (or 3) filled from the
// top in col, the rest in the strong border color. filled and col may
// change: they are read as it draws, and it draws again as they do.
func sliceMeter(filled func() int, total int, col func() style.Color) mui.Element {
	const barH, gap, w = 2, 2, 12
	h := float32(total*barH + (total-1)*gap)
	el := mui.Box().Style(style.Width(w), style.Height(h), style.NoShrink(true))
	el.Draw(func(p *mui.Painter, r mui.Rect) {
		n, c := mui.Untrack(filled), mui.Untrack(col)
		for i := 0; i < total; i++ {
			bc := theme.RoleBorderStrong
			if i < n {
				bc = c
			}
			p.Fill(mui.Rect{X: r.X, Y: r.Y + float32(i*(barH+gap)), W: w, H: barH}, bc, 0)
		}
	})
	return repaintOn(el, func() { filled(); col() })
}

// fixed returns a function of v, for a helper that takes what may change.
func fixed[T any](v T) func() T { return func() T { return v } }

func signalColor(k discovery.PathKind) style.Color {
	if k == discovery.PathTailscaleDERP {
		return theme.RoleRelay
	}
	return theme.RoleDirect
}

func divider() mui.Element {
	return mui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(theme.RoleBorder))
}

// segmented is the design system's segmented control: a 30 px well, the
// chosen segment on the hover fill in weight 600; sel is the index chosen.
func segmented(name string, sel *mui.Signal[int], labels ...string) mui.Element {
	parts := mui.SegmentedBase(sel)
	track := parts.Group.Label(name).Style(style.Direction(style.Horizontal), style.Height(30), style.Padding(2),
		style.Gap(2), style.Radius(theme.RadiusSm), style.Background(theme.RoleWell))
	track.Children(func() {
		for i, l := range labels {
			chosen := func() bool { return sel.Get() == i }
			parts.Segment().Label(name+": "+l).Group().Style(style.Height(26), style.PaddingX(10), style.Radius(4),
				style.Cursor(style.CursorPointer), style.Align(style.Center), style.Justify(style.Center),
				style.When(chosen, style.Background(theme.RoleHover))).
				Children(func() {
					mui.Text(l).Style(style.Font(theme.FontUI), style.FontSize(theme.TextBody), style.SingleLine(true),
						style.FontWeight(500), style.TextColor(theme.RoleText3), style.GroupHover(style.TextColor(theme.RoleText2)),
						style.When(chosen, style.FontWeight(600), style.TextColor(theme.RoleText)))
				})
		}
	})
	return track
}

// switchTrack draws the 32 x 18 toggle: ember with an ink knob when on,
// the control edge when off.
func switchTrack(on func() bool) mui.Element {
	el := mui.Box().Style(style.Width(32), style.Height(18), style.NoShrink(true))
	el.Draw(func(p *mui.Painter, r mui.Rect) {
		const knob = 12
		y := r.Y + (r.H-knob)/2
		if mui.Untrack(on) {
			p.Fill(r, theme.RoleAccent, r.H/2)
			p.Fill(mui.Rect{X: r.X + r.W - knob - 3, Y: y, W: knob, H: knob}, theme.RoleOnAccent, knob/2)
			return
		}
		p.Border(r, theme.RoleControlEdge, 1.5, r.H/2)
		p.Fill(mui.Rect{X: r.X + 3, Y: y, W: knob, H: knob}, theme.RoleControlEdge, knob/2)
	})
	return repaintOn(el, func() { on() })
}

// tooltip shows a design-system tip beside anchor, to its right; text
// names anchor to assistive technology.
func tooltip[V mui.StringValue](anchor mui.Element, text V, fn func()) {
	mui.TooltipBase(anchor, text, func(tip mui.Element) {
		tip.Style(style.Attach(style.AnchorEnd, style.AnchorStart), style.MarginStart(theme.Space2),
			style.Padding(theme.Space2, theme.Space3), style.Radius(theme.RadiusSm), style.Background(theme.RoleRaised),
			style.BorderWidth(1), style.BorderColor(theme.RoleBorderStrong),
			style.Shadow(style.BoxShadow{Y: 16, Blur: 40, Color: theme.FloatShadow})).
			Children(fn)
	})
}
