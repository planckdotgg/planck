package ui

import (
	"cmp"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
	"github.com/planckdotgg/planck/internal/ui/theme"
	"github.com/planckdotgg/planck/pkg/audio"
)

// statsSample is one second of a stream, for the Statistics page's charts.
type statsSample struct {
	latencyMs, bitrateMbps, lossPct float64
	// lost is the frames parity could not rebuild that second.
	lost uint64
}

// statsKeep is how many seconds of a stream the charts keep.
const statsKeep = 3600

// statsTick is how often the live page reads the stream's statistics:
// they move with no change of the backend's to tell.
const statsTick = 250 * time.Millisecond

// statsHistory is the live stream's samples, one a second, and the window
// the glass-to-glass chart shows.
type statsHistory struct {
	started  time.Time
	last     time.Time
	lostSeen uint64
	samples  []statsSample
	window   int
	// polled is when the stream's statistics were last read for a sample.
	polled time.Time
}

// statsWindows are the glass-to-glass chart's windows, in seconds; 0 is
// the whole session.
var statsWindows = []int{60, 300, 0}

// add keeps s if a second has passed since the last sample, starting over
// for a new stream.
func (h *statsHistory) add(s SessionStats, now time.Time) {
	if !s.Started.Equal(h.started) {
		*h = statsHistory{started: s.Started, window: h.window, lostSeen: s.FramesLost, polled: h.polled}
	}
	if !h.last.IsZero() && now.Sub(h.last) < time.Second {
		return
	}
	h.last = now
	lost := s.FramesLost - min(h.lostSeen, s.FramesLost)
	h.lostSeen = s.FramesLost
	if len(h.samples) == statsKeep {
		h.samples = slices.Delete(h.samples, 0, 1)
	}
	h.samples = append(h.samples, statsSample{latencyMs: s.Total.P50, bitrateMbps: s.BitrateMbps, lossPct: s.LossPct, lost: lost})
}

// sampleStats keeps the charts' history whatever page is open, reading
// the stream's statistics at most once a second. Handlers and Watch
// applies only.
func (a *App) sampleStats(now time.Time) {
	if !a.stats.polled.IsZero() && now.Sub(a.stats.polled) < time.Second {
		return
	}
	a.stats.polled = now
	if st := a.backend.SessionStats(); st.Live {
		a.stats.add(st, now)
		a.statsGen.Set(a.statsGen.Peek() + 1)
	}
}

// sampleEverySecond samples the stream's statistics each second while the
// window c shows.
func (a *App) sampleEverySecond(c *mui.Context) {
	var cancel func()
	var tick func()
	tick = func() {
		a.sampleStats(c.Now())
		cancel = c.After(time.Second, tick)
	}
	cancel = c.After(time.Second, tick)
	mui.OnCleanup(func() { cancel() })
}

// tail is the last n samples, or all of them for n 0.
func (h *statsHistory) tail(n int) []statsSample {
	if n <= 0 || n > len(h.samples) {
		return h.samples
	}
	return h.samples[len(h.samples)-n:]
}

// liveTail is tail for a binding: it follows the samples kept.
func (a *App) liveTail(n func() int) []statsSample {
	a.statsGen.Get()
	return a.stats.tail(n())
}

// statsWindow is the glass-to-glass chart's window, for a binding.
func (a *App) statsWindow() int {
	a.statsGen.Get()
	return a.stats.window
}

// statsView is what the live page reads: the stream's statistics, read
// again each statsTick, and the time now.
type statsView struct {
	st  func() SessionStats
	now func() time.Time
}

func (a *App) statisticsScreen() {
	c := mui.Current()
	tick := mui.NewSignal[uint64](0)
	var cancel func()
	var loop func()
	loop = func() {
		tick.Set(tick.Peek() + 1)
		cancel = c.After(statsTick, loop)
	}
	cancel = c.After(statsTick, loop)
	mui.OnCleanup(func() { cancel() })
	stM := mui.NewMemoFunc(func() SessionStats {
		a.tracks()
		tick.Get()
		return a.backend.SessionStats()
	}, func(x, y SessionStats) bool { return reflect.DeepEqual(x, y) })
	v := statsView{st: stM.Get, now: func() time.Time { tick.Get(); return c.Now() }}
	mui.WatchFunc(stM.Get, func(st, _ SessionStats) {
		if st.Live {
			a.stats.add(st, c.Now())
			a.statsGen.Set(a.statsGen.Peek() + 1)
		}
	}, nil)
	mui.Column().Style(style.Width(style.Fill), style.MaxWidth(hostsColumn), style.AlignSelf(style.Center), style.Gap(theme.Space4)).Children(func() {
		mui.DynamicOn(func() bool { return v.st().Live }, func(live bool) {
			if live {
				a.liveStats(c, v)
				return
			}
			a.idleStats()
		})
	})
}

// statPanel is a Statistics panel: a section label, an optional head on
// its right, and its body.
func statPanel(title string, head func(), body func()) mui.Element {
	return mui.Column().Style(style.Background(theme.RoleSurface), style.BorderWidth(1), style.BorderColor(theme.RoleBorder),
		style.Radius(theme.RadiusMd), style.Padding(theme.Space4, 20), style.Gap(theme.Space3)).Children(func() {
		mui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(theme.Space2)).Children(func() {
			sectionLabel(title)
			mui.Spacer()
			if head != nil {
				head()
			}
		})
		body()
	})
}

// figure is a big mono reading and its unit.
func figure[V mui.StringValue](v V, unit string, size float32, col style.Color) {
	mui.Row().Style(style.Align(style.Baseline), style.Gap(6)).Children(func() {
		mono(v).Style(style.FontSize(size), style.FontWeight(500), style.TextColor(col))
		mono(unit).Style(style.FontSize(theme.TextBody+1), style.TextColor(theme.RoleText3))
	})
}

// counter is a label over a mono value.
func counter[V mui.StringValue](name string, value V, col func() style.Color) mui.Element {
	return mui.Column().Style(style.Grow(1), style.Basis(0), style.Gap(2)).Children(func() {
		caption(name)
		mono(value).Style(style.Dynamic(func() style.Attr { return style.TextColor(col()) }))
	})
}

// capPill is one of the session header's capabilities.
func capPill(fn func()) {
	mui.Row().Style(style.Height(theme.SizeTargetMin), style.PaddingX(theme.Space2), style.Gap(6), style.Align(style.Center),
		style.Radius(theme.RadiusXs), style.BorderWidth(1), style.BorderColor(theme.RoleBorderStrong)).Children(fn)
}

func capText[V mui.StringValue](s V) mui.Element {
	return mono(s).Style(style.FontSize(theme.TextCaption), style.TextColor(theme.RoleText2))
}

// checkMark draws a tick in col.
func checkMark(size float32, col style.Color) {
	mui.Box().Style(style.Width(size), style.Height(size), style.NoShrink(true)).Draw(func(p *mui.Painter, r mui.Rect) {
		s := r.W / 12
		p.StrokePolyline([][2]float32{{r.X + 2*s, r.Y + 6.5*s}, {r.X + 4.75*s, r.Y + 9.25*s}, {r.X + 10*s, r.Y + 3*s}}, 1.5, col)
	})
}

// formatClock reads a duration as 00:42:17.
func formatClock(d time.Duration) string {
	d = d.Round(time.Second)
	return fmt.Sprintf("%02d:%02d:%02d", int(d.Hours()), int(d.Minutes())%60, int(d.Seconds())%60)
}

// formatFormat reads the stream's format as "HEVC 4:4:4 10-bit".
func formatFormat(st SessionStats) string {
	if st.Codec == 0 {
		return ""
	}
	parts := []string{st.Codec.String()}
	if st.Chroma.Full() {
		parts = append(parts, "4:4:4")
	}
	if st.BitDepth > 0 {
		parts = append(parts, fmt.Sprintf("%d-bit", st.BitDepth))
	}
	return strings.Join(parts, " ")
}

// frameBudgetMs is one frame at the stream's rate; 0 is unknown.
func frameBudgetMs(fps int) float64 {
	if fps <= 0 {
		return 0
	}
	return 1000 / float64(fps)
}

// showText shows text while it is not empty.
func showText(text func() string, fn func(text func() string)) {
	mui.Show(func() bool { return text() != "" }, func() { fn(text) })
}

func (a *App) liveStats(c *mui.Context, v statsView) {
	a.sessionHeader(v)
	mui.Row().Style(style.Width(style.Fill), style.Gap(theme.Space4), style.Align(style.Stretch)).Children(func() {
		a.glassStatPanel(v).Style(style.Grow(648), style.Basis(0))
		framesStatPanel(v).Style(style.Grow(408), style.Basis(0))
	})
	mui.Row().Style(style.Width(style.Fill), style.Gap(theme.Space4), style.Align(style.Stretch)).Children(func() {
		a.bitrateStatPanel(v).Style(style.Grow(360), style.Basis(0))
		a.lossStatPanel(v).Style(style.Grow(360), style.Basis(0))
		audioStatPanel(v).Style(style.Grow(320), style.Basis(0))
	})
	a.diagnostics(c, v)
}

func (a *App) sessionHeader(v statsView) {
	st := v.st
	mui.Column().Style(style.Width(style.Fill), style.Background(theme.RoleSurface), style.BorderWidth(1), style.BorderColor(theme.RoleBorder),
		style.Radius(theme.RadiusMd), style.Padding(theme.Space4, 20), style.Gap(14)).Children(func() {
		mui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(theme.Space3)).Children(func() {
			heading(func() string { return st().HostName }, theme.TextDisplay)
			mui.Row().Style(style.Height(theme.SizeTargetMin), style.PaddingX(10), style.Gap(6), style.Align(style.Center),
				style.Radius(theme.RadiusPill), style.Background(hostingOnFill)).Children(func() {
				mui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(theme.RoleAccent))
				mono(func() string {
					live := "STREAMING"
					if s := st(); !s.Started.IsZero() {
						live += " " + formatClock(v.now().Sub(s.Started))
					}
					return live
				}).Style(style.FontSize(theme.TextCaption), style.LetterSpacing(0.04*theme.TextCaption), style.TextColor(theme.RoleAccent))
			})
			mui.Spacer()
			if a.streamWin != nil {
				button(buttonSecondary, "Bring stream forward", false).OnClick(func() {
					a.streamWin.OpenStreamWindow(mui.Untrack(st).HostName)
				})
			}
			d := mui.ButtonBase().Label("Disconnect").Style(style.Height(theme.SizeControl), style.PaddingX(theme.Space3),
				style.Align(style.Center), style.Radius(theme.RadiusSm), style.BorderWidth(1),
				style.BorderColor(theme.RoleBorder.Mix(theme.RoleFault, 0.55)), style.Cursor(style.CursorPointer),
				style.Hover(style.Background(theme.RoleFault.Alpha(0.12))))
			d.Children(func() { label("Disconnect").Style(style.FontWeight(600), style.TextColor(theme.RoleFault)) })
			d.OnClick(a.disconnect)
		})
		mui.Row().Style(style.Width(style.Fill), style.Gap(theme.Space2), style.Align(style.Center), style.Wrap(true)).Children(func() {
			col := func() style.Color { return signalColor(st().PathKind) }
			capPill(func() {
				sliceMeter(func() int { return pathBars(st().PathKind) }, 3, col)
				label(func() string { return pathLabel(st().PathKind) }).Style(style.FontSize(theme.TextCaption+1), style.FontWeight(500))
				showText(func() string {
					if r := st().RTTMs; r > 0 {
						return fmt.Sprintf("%.2f ms rtt", r)
					}
					return ""
				}, func(t func() string) {
					capText(t).Style(style.Dynamic(func() style.Attr { return style.TextColor(col()) }))
				})
			})
			showText(func() string {
				s := st()
				if s.Width <= 0 {
					return ""
				}
				res := fmt.Sprintf("%d×%d", s.Width, s.Height)
				if s.TargetFPS > 0 {
					res += fmt.Sprintf(" @ %d Hz", s.TargetFPS)
				}
				return res
			}, func(t func() string) { capPill(func() { capText(t) }) })
			showText(func() string { return formatFormat(st()) }, func(t func() string) { capPill(func() { capText(t) }) })
			showText(func() string { return st().EncoderGPU }, func(gpu func() string) {
				capPill(func() {
					capText(func() string { return shortGPU(gpu()) }).Style(style.TextColor(theme.RoleText))
					showText(func() string { return st().EncoderAPI }, func(api func() string) {
						capText(api).Style(style.TextColor(theme.RoleText3))
					})
				})
			})
			mui.Show(func() bool { p := st().Profile; return p != nil && p.DirectDisplay }, func() {
				mui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					checkMark(12, theme.RoleDirect)
					capText("direct to display").Style(style.TextColor(theme.RoleDirect))
				})
			})
		})
	})
}

func (a *App) glassStatPanel(v statsView) mui.Element {
	st := v.st
	budget := func() float64 { return frameBudgetMs(st().TargetFPS) }
	return statPanel("Glass to glass", func() {
		sel := bound(a.statsWindow, func(i int) {
			a.stats.window = i
			a.statsGen.Set(a.statsGen.Peek() + 1)
		})
		segmented("Chart window", sel, "60 s", "5 min", "session")
	}, func() {
		mui.Row().Style(style.Width(style.Fill), style.Align(style.End), style.Gap(theme.Space5)).Children(func() {
			figure(func() string { return formatMs(st().Total.P50) }, "ms p50", 48, theme.RoleAccent)
			mui.Column().Style(style.Gap(2), style.Margin(0, 0, 6)).Children(func() {
				showText(func() string {
					if p := st().Total.P99; p > 0 {
						return formatMs(p) + " ms p99"
					}
					return ""
				}, func(t func() string) { mono(t).Style(style.TextColor(theme.RoleText2)) })
				showText(func() string {
					if b := budget(); b > 0 {
						return fmt.Sprintf("budget %.2f ms at %d Hz", b, st().TargetFPS)
					}
					return ""
				}, func(t func() string) { caption(t) })
			})
			mui.Spacer()
			mui.DynamicOn(func() int {
				b, p := budget(), st().Total.P50
				switch {
				case b <= 0 || p <= 0:
					return 0
				case p <= b:
					return 1
				}
				return 2
			}, func(k int) {
				if k == 0 {
					return
				}
				mui.Row().Style(style.Gap(6), style.Align(style.Center), style.Margin(0, 0, 6)).Children(func() {
					if k == 1 {
						checkMark(12, theme.RoleDirect)
						caption("inside one frame").Style(style.TextColor(theme.RoleDirect))
					} else {
						caption("over budget").Style(style.TextColor(theme.RoleFault))
					}
				})
			})
		})
		stageBreakdown(st)
		latencyChart(func() []statsSample { return a.liveTail(func() int { return statsWindows[a.statsWindow()] }) }, budget)
		mui.Row().Style(style.Width(style.Fill)).Children(func() {
			mono(func() string {
				switch n := statsWindows[a.statsWindow()]; {
				case n >= 120:
					return fmt.Sprintf("%d min ago", n/60)
				case n > 0:
					return fmt.Sprintf("%d s ago", n)
				}
				return "session start"
			}).Style(style.FontSize(theme.TextMini), style.TextColor(theme.RoleText3))
			mui.Spacer()
			showText(func() string {
				if b := budget(); b > 0 {
					return fmt.Sprintf("--- %.2f ms frame budget", b)
				}
				return ""
			}, func(t func() string) { mono(t).Style(style.FontSize(theme.TextMini), style.TextColor(theme.RoleText3)) })
			mui.Spacer()
			mono("now").Style(style.FontSize(theme.TextMini), style.TextColor(theme.RoleText3))
		})
	})
}

// liveStages are the stream's stages in pipeline order, coloured along the
// blackbody spectrum.
func liveStages(st SessionStats) [5]stage {
	return [5]stage{
		{"Capture", st.Capture.P50, theme.SpectrumK2000},
		{"Encode", st.Encode.P50, theme.SpectrumK3000},
		{"Network", st.Network.P50, theme.SpectrumK4000},
		{"Decode", st.Decode.P50, theme.SpectrumK6500},
		{"Present", st.Present.P50, theme.SpectrumK10000},
	}
}

// stageBreakdown is the stage bar, each segment as wide as its stage's
// share, with its legend under it in the same proportions.
func stageBreakdown(st func() SessionStats) {
	stg := func() [5]stage { return liveStages(st()) }
	sum := func() float64 {
		var s float64
		for _, x := range stg() {
			s += x.ms
		}
		return s
	}
	bar := mui.Box().Label("Stage times").Style(style.Width(style.Fill), style.Height(14))
	bar.Draw(func(p *mui.Painter, r mui.Rect) {
		stages, total := mui.Untrack(stg), mui.Untrack(sum)
		if total <= 0 {
			p.Fill(r, theme.RoleBorder, 2)
			return
		}
		const gap = 2
		avail := r.W - gap*float32(len(stages)-1)
		x := r.X
		for _, s := range stages {
			if s.ms <= 0 {
				continue
			}
			w := avail * float32(s.ms/total)
			p.Fill(mui.Rect{X: x, Y: r.Y, W: w, H: r.H}, s.col, 2)
			x += w + gap
		}
	})
	repaintOn(bar, func() { stg() })
	mui.Row().Style(style.Width(style.Fill), style.Gap(2)).Children(func() {
		for i := range 5 {
			ms := func() float64 { return stg()[i].ms }
			mui.Show(func() bool { return ms() > 0 || sum() <= 0 }, func() {
				mui.Column().Style(style.Basis(0), style.MinWidth(56), style.Gap(2),
					style.Grow(func() float32 { return float32(max(ms(), 0.5)) })).Children(func() {
					caption(stg()[i].title)
					mono(func() string { return fmt.Sprintf("%.2f", ms()) })
				})
			})
		}
		mui.Column().Style(style.NoShrink(true), style.Align(style.End), style.Gap(2)).Children(func() {
			caption("ms, p50")
			mono(func() string { return fmt.Sprintf("= %.2f", sum()) }).Style(style.TextColor(theme.RoleText2))
		})
	})
}

// dashedLine draws a horizontal dashed rule.
func dashedLine(p *mui.Painter, x0, x1, y float32, col style.Color) {
	for x := x0; x < x1; x += 6 {
		p.Line(x, y, min(x+3, x1), y, 1, col)
	}
}

// chartPoints maps values onto r, oldest at the left, between lo and hi.
func chartPoints(r mui.Rect, vals []float64, lo, hi float64) [][2]float32 {
	pts := make([][2]float32, len(vals))
	for i, v := range vals {
		x := r.X + r.W
		if len(vals) > 1 {
			x = r.X + r.W*float32(i)/float32(len(vals)-1)
		}
		k := (v - lo) / (hi - lo)
		k = math.Min(math.Max(k, 0), 1)
		pts[i] = [2]float32{x, r.Y + r.H - float32(k)*r.H}
	}
	return pts
}

// areaChart draws vals as a line over a filled area, with a dashed line at
// mark when it is above 0. It draws again as vals and mark change.
func areaChart(name string, h float32, vals func() []float64, mark func() float64, col style.Color, fill float32, dot bool) {
	el := mui.Box().Label(name).Style(style.Width(style.Fill), style.Height(h), style.Radius(4), style.Background(theme.RoleWell))
	el.Draw(func(p *mui.Painter, r mui.Rect) {
		vs, m := mui.Untrack(vals), mui.Untrack(mark)
		for i := 1; i <= 3; i++ {
			y := r.Y + r.H*float32(i)/4
			p.Line(r.X, y, r.X+r.W, y, 1, theme.RoleBorder.Alpha(0.6))
		}
		hi := m * 1.6
		for _, v := range vs {
			hi = math.Max(hi, v*1.15)
		}
		if hi <= 0 || len(vs) == 0 {
			return
		}
		in := mui.Rect{X: r.X, Y: r.Y + 4, W: r.W, H: r.H - 8}
		pts := chartPoints(in, vs, 0, hi)
		if m > 0 {
			y := chartPoints(in, []float64{m}, 0, hi)[0][1]
			dashedLine(p, r.X, r.X+r.W, y, theme.RoleText3)
		}
		if len(pts) > 1 {
			area := &mui.Path{}
			area.MoveTo(pts[0][0], r.Y+r.H)
			for _, pt := range pts {
				area.LineTo(pt[0], pt[1])
			}
			area.LineTo(pts[len(pts)-1][0], r.Y+r.H)
			area.Close()
			p.FillPath(area, col.Alpha(fill))
			p.StrokePolyline(pts, 1.5, col)
		}
		if dot {
			last := pts[len(pts)-1]
			p.Fill(mui.Rect{X: last[0] - 2.5, Y: last[1] - 2.5, W: 5, H: 5}, col, 2.5)
		}
	})
	repaintOn(el, func() { vals(); mark() })
}

// downsample keeps at most n values, each the mean of its bucket.
func downsample(vals []float64, n int) []float64 {
	if len(vals) <= n {
		return vals
	}
	out := make([]float64, n)
	for i := range n {
		lo, hi := i*len(vals)/n, (i+1)*len(vals)/n
		var s float64
		for _, v := range vals[lo:hi] {
			s += v
		}
		out[i] = s / float64(hi-lo)
	}
	return out
}

func latencyChart(hist func() []statsSample, budget func() float64) {
	areaChart("Glass to glass history", 76, func() []float64 {
		h := hist()
		vals := make([]float64, len(h))
		for i, s := range h {
			vals[i] = s.latencyMs
		}
		return downsample(vals, 300)
	}, budget, theme.RoleAccent, 0.13, true)
}

// frameStats are the mean of the frame times and their jitter: the p95 of
// each one's distance from the mean.
func frameStats(ft []float64) (mean, jitter float64) {
	if len(ft) == 0 {
		return 0, 0
	}
	for _, v := range ft {
		mean += v
	}
	mean /= float64(len(ft))
	dev := make([]float64, len(ft))
	for i, v := range ft {
		dev[i] = math.Abs(v - mean)
	}
	slices.Sort(dev)
	return mean, dev[int(math.Ceil(0.95*float64(len(dev))))-1]
}

// frameBars is how many frames the pacing chart shows.
const frameBars = 46

// faultIf is the fault colour while n is above 0, else the text's.
func faultIf(n func() uint64) func() style.Color {
	return func() style.Color {
		if n() > 0 {
			return theme.RoleFault
		}
		return theme.RoleText
	}
}

func framesStatPanel(v statsView) mui.Element {
	st := v.st
	return statPanel("Frames & pacing", nil, func() {
		mui.Row().Style(style.Width(style.Fill), style.Align(style.End), style.Gap(theme.Space5)).Children(func() {
			figure(func() string { return fmt.Sprintf("%.0f", st().FPS) }, "fps", 48, theme.RoleText)
			showText(func() string {
				if mean, jitter := frameStats(st().FrameTimesMs); mean > 0 {
					return fmt.Sprintf("%.2f ms ± %.2f", mean, jitter)
				}
				return ""
			}, func(t func() string) {
				mui.Column().Style(style.Gap(2), style.Margin(0, 0, 6)).Children(func() {
					mono(t).Style(style.TextColor(theme.RoleText2))
					caption("frame time, jitter p95")
				})
			})
		})
		mui.Row().Style(style.Width(style.Fill), style.Gap(theme.Space3)).Children(func() {
			counter("Received", func() string { return fmt.Sprint(st().FramesReceived) }, fixed(theme.RoleText))
			counter("Dropped", func() string { return fmt.Sprint(st().FramesDropped) }, faultIf(func() uint64 { return st().FramesDropped }))
			counter("Lost", func() string { return fmt.Sprint(st().FramesLost) }, faultIf(func() uint64 { return st().FramesLost }))
			counter("Keyframes", func() string { return fmt.Sprint(st().Keyframes) }, fixed(theme.RoleText))
		})
		target := func() float64 { return frameBudgetMs(st().TargetFPS) }
		ft := func() []float64 { f := st().FrameTimesMs; return f[max(0, len(f)-frameBars):] }
		chart := mui.Box().Label("Frame times").Style(style.Width(style.Fill), style.Height(76), style.Radius(4), style.Background(theme.RoleWell))
		chart.Draw(func(p *mui.Painter, r mui.Rect) {
			t, times := mui.Untrack(target), mui.Untrack(ft)
			if t <= 0 || len(times) == 0 {
				return
			}
			lo, hi := t*0.7, t*1.45
			const gap = 2
			w := (r.W - gap*(frameBars-1)) / frameBars
			x := r.X + (r.W - float32(len(times))*(w+gap) + gap)
			for _, v := range times {
				k := math.Min(math.Max((v-lo)/(hi-lo), 0.04), 1)
				h := float32(k) * (r.H - 4)
				col := theme.RoleText3.Alpha(0.5)
				if v > t*1.14 {
					col = theme.RoleFault
				}
				p.Fill(mui.Rect{X: x, Y: r.Y + r.H - h, W: w, H: h}, col, 0)
				x += w + gap
			}
			y := r.Y + r.H - float32((t-lo)/(hi-lo))*(r.H-4)
			dashedLine(p, r.X, r.X+r.W, y, theme.RoleText3)
		})
		repaintOn(chart, func() { target(); ft() })
		mui.Row().Style(style.Width(style.Fill)).Children(func() {
			mono(func() string { return fmt.Sprintf("last %d frames", len(ft())) }).Style(style.FontSize(theme.TextMini), style.TextColor(theme.RoleText3))
			mui.Spacer()
			showText(func() string {
				if t := target(); t > 0 {
					return fmt.Sprintf("--- %.2f ms", t)
				}
				return ""
			}, func(t func() string) { mono(t).Style(style.FontSize(theme.TextMini), style.TextColor(theme.RoleText3)) })
		})
	})
}

func (a *App) bitrateStatPanel(v statsView) mui.Element {
	st := v.st
	ceiling := func() float64 { return st().CeilingMbps }
	return statPanel("Bitrate & rate control", nil, func() {
		mui.Row().Style(style.Width(style.Fill), style.Align(style.End)).Children(func() {
			figure(func() string { return fmt.Sprintf("%.1f", st().BitrateMbps) }, "Mbps", theme.TextReadout, theme.RoleText)
			mui.Spacer()
			mui.Show(func() bool { return ceiling() > 0 }, func() {
				mui.Column().Style(style.Align(style.End), style.Gap(2)).Children(func() {
					mono(func() string { return "cap " + formatMbps(ceiling()) }).Style(style.TextColor(theme.RoleText2))
					caption("the most the host accepts here")
				})
			})
		})
		areaChart("Bitrate history", 72, func() []float64 {
			hist := a.liveTail(fixed(60))
			vals := make([]float64, len(hist))
			for i, s := range hist {
				vals[i] = s.bitrateMbps
			}
			return vals
		}, ceiling, theme.RoleText2, 0.10, false)
		mui.Row().Style(style.Width(style.Fill)).Children(func() {
			mono("60 s").Style(style.FontSize(theme.TextMini), style.TextColor(theme.RoleText3))
			mui.Spacer()
			showText(func() string {
				if c := ceiling(); c > 0 {
					return "--- cap " + formatMbps(c) + " Mbps"
				}
				return ""
			}, func(t func() string) { mono(t).Style(style.FontSize(theme.TextMini), style.TextColor(theme.RoleText3)) })
		})
	})
}

func (a *App) lossStatPanel(v statsView) mui.Element {
	st := v.st
	lost := func() uint64 { return st().FramesLost }
	return statPanel("Packet loss & FEC recovery", nil, func() {
		mui.Row().Style(style.Width(style.Fill), style.Align(style.End)).Children(func() {
			figure(func() string { return fmt.Sprintf("%.2f", st().LossPct) }, "% lost", theme.TextReadout, theme.RoleText)
			mui.Spacer()
			mui.DynamicOn(lost, func(n uint64) {
				pill, col := "nothing unrepaired", theme.RoleDirect
				if n > 0 {
					pill, col = fmt.Sprintf("%d unrepaired", n), theme.RoleFault
				}
				mui.Row().Style(style.Height(theme.SizeTargetMin), style.PaddingX(theme.Space2), style.Gap(6), style.Align(style.Center),
					style.Radius(theme.RadiusXs), style.BorderWidth(1), style.BorderColor(theme.RoleBorder.Mix(col, 0.45))).Children(func() {
					if n == 0 {
						checkMark(12, col)
					}
					mono(pill).Style(style.FontSize(theme.TextCaption), style.TextColor(col))
				})
			})
		})
		hist := func() []statsSample { return a.liveTail(fixed(60)) }
		ticks := mui.Box().Label("Loss per second").Style(style.Width(style.Fill), style.Height(24))
		ticks.Draw(func(p *mui.Painter, r mui.Rect) {
			h := mui.Untrack(hist)
			const tick, gap = 4, 1
			x := r.X + r.W - float32(len(h))*(tick+gap)
			for _, s := range h {
				ht, col := float32(4), theme.RoleDirect.Alpha(0.35)
				switch {
				case s.lost > 0:
					ht, col = 17, theme.RoleFault
				case s.lossPct > 1:
					ht, col = 17, theme.RoleRelay
				case s.lossPct > 0.1:
					ht, col = 13, theme.RoleRelay
				case s.lossPct > 0:
					ht, col = 9, theme.RoleRelay
				}
				p.Fill(mui.Rect{X: x, Y: r.Y + r.H - ht, W: tick, H: ht}, col, 0)
				x += tick + gap
			}
		})
		repaintOn(ticks, func() { hist() })
		mono("loss per second, last 60 s").Style(style.FontSize(theme.TextMini), style.TextColor(theme.RoleText3))
		divider()
		mui.Row().Style(style.Width(style.Fill), style.Gap(theme.Space3)).Children(func() {
			counter("Parity", func() string { return fmt.Sprintf("%.0f %%", st().FECParityPct) }, fixed(theme.RoleText))
			counter("Repaired", func() string { return fmt.Sprint(st().FECRepaired) }, fixed(theme.RoleText))
			counter("Unrepaired", func() string { return fmt.Sprint(lost()) }, faultIf(lost))
		})
	})
}

func audioStatPanel(v statsView) mui.Element {
	st := v.st
	return statPanel("Audio & microphone", nil, func() {
		figure(func() string { return fmt.Sprintf("%.0f", st().AudioBufMs) }, "ms buffered", theme.TextReadout, theme.RoleText)
		divider()
		row := func(name string, value func()) {
			mui.Row().Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
				caption(name).Style(style.Width(88), style.NoShrink(true))
				value()
			})
		}
		row("Codec", func() {
			capText(fmt.Sprintf("Opus %d kHz stereo", audio.SampleRate/1000)).Style(style.TextColor(theme.RoleText))
		})
		row("Buffer", func() {
			capText(func() string { return fmt.Sprintf("%.0f ms", st().AudioBufMs) }).Style(style.TextColor(theme.RoleText))
		})
		row("Microphone", func() {
			mui.Row().Style(style.Gap(6), style.Align(style.Center), style.Shrink(1)).Children(func() {
				live := func() bool { s := st(); return !s.MicMuted && s.MicDevice != "" }
				dot := mui.Box().Style(style.Width(6), style.Height(6), style.NoShrink(true))
				dot.Draw(func(p *mui.Painter, r mui.Rect) {
					if mui.Untrack(live) {
						p.Fill(r, theme.RoleDirect, 3)
						return
					}
					p.Border(r, theme.RoleText3, 1.5, 3)
				})
				repaintOn(dot, func() { live() })
				capText(func() string {
					s := st()
					switch {
					case s.MicDevice == "" && s.MicHint != "":
						return s.MicHint
					case live():
						return s.MicDevice + " · live"
					}
					return "muted"
				}).Style(style.TextColor(theme.RoleText), style.Shrink(1))
			})
		})
	})
}

// diagnosticsLine is the route's facts, which Copy diagnostics copies too.
func diagnosticsLine(st SessionStats) string {
	parts := []string{pathLabel(st.PathKind)}
	if st.DatagramBytes > 0 {
		parts = append(parts, fmt.Sprintf("%d B datagrams", st.DatagramBytes))
	}
	parts = append(parts, "AES-128-GCM")
	if p := st.Profile; p != nil {
		if p.Slices > 0 {
			parts = append(parts, fmt.Sprintf("slices %d", p.Slices))
		}
		if p.Split {
			parts = append(parts, "NVENC split on")
		}
		vs := "VSync off"
		if p.VSync {
			vs = "VSync on"
		}
		parts = append(parts, vs)
	}
	switch d := st.Display; d.ScanOut {
	case "direct":
		parts = append(parts, "scan-out direct")
	case "composited":
		parts = append(parts, "scan-out composited, +1 refresh")
	}
	if d := st.Display; d.RefreshHz > 0 {
		ph := fmt.Sprintf("phase %+.1f ms", d.ErrorMs)
		if d.Locked {
			ph = "phase locked"
		}
		parts = append(parts, fmt.Sprintf("%s at %.2f Hz", ph, d.RefreshHz))
	}
	return strings.Join(parts, " · ")
}

// diagnosticsText is everything the page shows, as text to paste.
func diagnosticsText(st SessionStats) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Planck session: %s\n%s\n", st.HostName, diagnosticsLine(st))
	fmt.Fprintf(&b, "format %s %dx%d @ %d, encoder %s %s\n", formatFormat(st), st.Width, st.Height, st.TargetFPS, st.EncoderGPU, st.EncoderAPI)
	for _, s := range liveStages(st) {
		fmt.Fprintf(&b, "%s p50 %.2f ms\n", strings.ToLower(s.title), s.ms)
	}
	fmt.Fprintf(&b, "glass to glass p50 %.2f ms p99 %.2f ms, rtt %.2f ms\n", st.Total.P50, st.Total.P99, st.RTTMs)
	fmt.Fprintf(&b, "fps %.1f of %d, received %d, dropped %d, lost %d, keyframes %d\n", st.FPS, st.TargetFPS, st.FramesReceived, st.FramesDropped, st.FramesLost, st.Keyframes)
	fmt.Fprintf(&b, "bitrate %.1f Mbps cap %.0f, loss %.2f %%, parity %.0f %%, repaired %d, audio %.0f ms\n", st.BitrateMbps, st.CeilingMbps, st.LossPct, st.FECParityPct, st.FECRepaired, st.AudioBufMs)
	return b.String()
}

func (a *App) diagnostics(c *mui.Context, v statsView) {
	mui.Column().Style(style.Width(style.Fill)).Children(func() {
		divider()
		mui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Padding(theme.Space4, 0, 0), style.Gap(theme.Space4)).Children(func() {
			mono(func() string { return diagnosticsLine(v.st()) }).Style(style.FontSize(theme.TextCaption), style.TextColor(theme.RoleText3), style.Shrink(1))
			mui.Spacer()
			button(buttonSecondary, "Copy diagnostics", false).Style(style.Height(28)).OnClick(func() {
				c.WriteClipboard(diagnosticsText(a.backend.SessionStats()))
			})
		})
	})
}

// idleKey is what the idle page shows, to make it again when that
// changes.
type idleKey struct {
	last     SessionStats
	hasLast  bool
	hosting  HostingState
	hs       HostSettings
	displays []DisplayInfo
	paired   int
}

func (a *App) idleStats() {
	c := mui.Current()
	mui.Column().Style(style.Width(style.Fill), style.Margin(0, 0, pageRowGap-theme.Space4)).Children(func() {
		pageHeader("Statistics", "Nothing is streaming right now.", nil)
	})
	mui.Column().Style(style.Width(style.Fill), style.MinHeight(320), style.Padding(theme.Space6), style.Align(style.Center), style.Justify(style.Center),
		style.Gap(theme.Space4), style.Background(theme.RoleSurface), style.BorderWidth(1), style.BorderColor(theme.RoleBorder),
		style.Radius(theme.RadiusMd)).Children(func() {
		mui.Box().Style(style.Width(420), style.Height(112)).Draw(func(p *mui.Painter, r mui.Rect) {
			for i, alpha := range []float32{0.09, 0.12, 0.15} {
				p.Fill(mui.Rect{X: r.X, Y: r.Y + float32(i*28), W: r.W, H: 20}, theme.RoleText3.Alpha(alpha), 2)
			}
			p.Fill(mui.Rect{X: r.X, Y: r.Y + 84, W: 96, H: 20}, theme.RoleText3.Alpha(0.30), 2)
		})
		heading("No slices in flight", theme.TextDisplay)
		label("Start a session and this page fills with glass-to-glass latency, frame pacing, bitrate, loss and audio — made to sit on a second monitor while you play on the first.").
			Style(style.TextColor(theme.RoleText3), style.FixedLineHeight(theme.LeadingBody), style.TextAlign(style.Center), style.MaxWidth(440))
		button(buttonPrimary, "Go to Hosts", false).Style(style.Width(132), style.Height(theme.SizeControlLg)).OnClick(func() { a.setScreen(ScreenHosts) })
	})
	key := mui.NewMemoFunc(func() idleKey {
		a.tracks()
		var k idleKey
		k.last, k.hasLast = a.backend.LastSession()
		if k.hosting = a.backend.Hosting(); k.hosting.On {
			k.hs = a.backend.HostSettings()
			k.displays = a.backend.Displays()
			k.paired = len(a.backend.PairedClients())
		}
		return k
	}, func(x, y idleKey) bool { return reflect.DeepEqual(x, y) })
	gen := mui.NewSignal[uint64](0)
	mui.WatchFunc(key.Get, func(_, _ idleKey) { gen.Set(gen.Peek() + 1) }, nil)
	mui.DynamicOn(gen.Get, func(uint64) {
		k := mui.Untrack(key.Get)
		if k.hasLast {
			lastSession(k.last, c.Now())
		}
		if k.hosting.On {
			a.hostingStatus(k)
		}
	})
}

// sessionSpan reads when a session ran: "today 18:04 – 18:46".
func sessionSpan(st SessionStats, now time.Time) string {
	if st.Started.IsZero() {
		return ""
	}
	day := st.Started.Format("Jan 2")
	if y, m, d := now.Date(); st.Started.Year() == y && st.Started.Month() == m && st.Started.Day() == d {
		day = "today"
	}
	s := day + " " + st.Started.Format("15:04")
	if !st.Ended.IsZero() {
		s += " – " + st.Ended.Format("15:04")
	}
	return s
}

func lastSession(st SessionStats, now time.Time) {
	mui.Column().Label("Last session").Style(style.Width(style.Fill), style.Background(theme.RoleSurface), style.BorderWidth(1),
		style.BorderColor(theme.RoleBorder), style.Radius(theme.RadiusMd), style.Padding(theme.Space4, 20), style.Gap(theme.Space3)).Children(func() {
		mui.Row().Style(style.Width(style.Fill), style.Gap(theme.Space3), style.Align(style.Center)).Children(func() {
			sectionLabel("Last session")
			who := st.HostName
			if s := sessionSpan(st, now); s != "" {
				who += " · " + s
			}
			mono(who).Style(style.FontSize(12), style.TextColor(theme.RoleText2))
		})
		lane := func(name, value string) {
			mui.Column().Style(style.NoShrink(true), style.Gap(2)).Children(func() {
				caption(name)
				mono(value).Style(style.FontSize(theme.TextTitle), style.FixedLineHeight(22))
			})
		}
		mui.Row().Style(style.Width(style.Fill), style.Gap(theme.Space5), style.Justify(style.SpaceBetween), style.Wrap(true)).Children(func() {
			if !st.Started.IsZero() && !st.Ended.IsZero() {
				lane("Duration", fmt.Sprintf("%.0f min", st.Ended.Sub(st.Started).Minutes()))
			}
			lane("Latency p50 / p99", fmt.Sprintf("%s / %s ms", formatMs(st.Total.P50), formatMs(st.Total.P99)))
			lane("Frames", fmt.Sprintf("%.1f fps", st.FPS))
			lane("Bitrate", formatMbps(st.BitrateMbps)+" Mbps")
			lane("Loss", fmt.Sprintf("%.2f %%", st.LossPct))
			lane("Path", pathLabel(st.PathKind))
			if f := formatFormat(st); f != "" {
				lane("Format", f)
			}
		})
	})
}

// hostingStatus is the bar that says this machine is hosting, while it is.
func (a *App) hostingStatus(k idleKey) {
	h, hs := k.hosting, k.hs
	name := cmp.Or(hs.Name, a.machineName)
	mui.Row().Style(style.Width(style.Fill), style.Background(theme.RoleSurface), style.BorderWidth(1), style.BorderColor(theme.RoleBorder),
		style.Radius(theme.RadiusMd), style.Padding(theme.Space4, 20), style.Gap(theme.Space5), style.Align(style.Center)).Children(func() {
		mui.Icon(theme.IconHosting).Style(style.Width(theme.SizeRailIcon), style.Height(theme.SizeRailIcon), style.TextColor(theme.RoleAccent))
		mui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			label("This "+machineWord(a.goos)+" is hosting").Style(style.FontSize(14), style.FontWeight(600))
			who := "waiting for a client"
			if h.Client != "" {
				who = "streaming to " + h.Client
			}
			parts := []string{who, name}
			if h.Using.Control > 0 {
				parts = append(parts, fmt.Sprintf("%d / %d", h.Using.Control, h.Using.Media))
			}
			mono(strings.Join(parts, " · ")).Style(style.FontSize(theme.TextCaption), style.TextColor(theme.RoleText3), style.Ellipsis("…"))
		})
		mui.Box().Style(style.Width(1), style.Height(32), style.Background(theme.RoleBorder))
		group := func(key, v string) {
			mui.Column().Style(style.NoShrink(true), style.Gap(2)).Children(func() {
				caption(key)
				mono(v).Style(style.FontSize(12))
			})
		}
		if h.Encoder != "" {
			group("Encoder", h.Encoder)
		}
		if d, ok := displayName(k.displays, hs.Display); ok {
			group("Capture", d)
		}
		group("Paired", fmt.Sprintf("%d %s", k.paired, plural(k.paired, "device", "devices")))
		button(buttonSecondary, "Stop hosting", false).OnClick(func() { a.setHosting(false) })
	})
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
