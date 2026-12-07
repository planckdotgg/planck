package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
	"github.com/planckdotgg/planck/internal/ui/theme"
	"github.com/planckdotgg/planck/pkg/defaults"
	"github.com/planckdotgg/planck/pkg/discovery"
)

func showMetrics(t *testing.T, tt *mui.Tester) mui.Rect {
	t.Helper()
	tt.Key(mui.Ctrl|mui.Alt, mui.KeyM)
	tt.Frame()
	return bounds(t, tt, "Metrics")
}

// TestMetricsOpensTopRightCompactKeepsCorner: off by default, top-right
// 16 px in when shown, and compact and back keep its top-right corner.
func TestMetricsOpensTopRightCompactKeepsCorner(t *testing.T) {
	f := streamFake()
	_, tt, _ := newStreamTester(t, f)
	if shows(tt, "Metrics") {
		t.Fatal("metrics window shows by default")
	}
	m := showMetrics(t, tt)
	if want := (mui.Rect{X: testWidth - 16 - metricsW, Y: 16, W: metricsW, H: metricsH}); m != want {
		t.Fatalf("metrics at %+v, want %+v", m, want)
	}
	snapshot(t, tt, "metrics-expanded")
	click(t, tt, "Compact metrics")
	if c := bounds(t, tt, "Metrics"); c.X+c.W != m.X+m.W || c.Y != m.Y || c.W != compactW || c.H != compactH {
		t.Fatalf("compact at %+v, want compactW x compactH with its top-right corner at %v, %v", c, m.X+m.W, m.Y)
	}
	snapshot(t, tt, "metrics-compact")
	click(t, tt, "Expand metrics")
	if e := bounds(t, tt, "Metrics"); e != m {
		t.Fatalf("expanded again at %+v, want %+v", e, m)
	}
	click(t, tt, "Close metrics")
	if shows(tt, "Metrics") {
		t.Fatal("close left the window")
	}
}

// TestMetricsDragsByHeadOnly: dragging the head moves the window, held
// inside the view; dragging its body moves nothing; a window let go near
// a corner goes into it.
func TestMetricsDragsByHeadOnly(t *testing.T) {
	f := streamFake()
	_, tt, p := newStreamTester(t, f)
	m := showMetrics(t, tt)
	drag(tt, m.X+m.W/2, m.Y+m.H/2, m.X+m.W/2-400, m.Y+m.H/2+200)
	if got := bounds(t, tt, "Metrics"); got != m {
		t.Fatalf("dragging the body moved the window from %+v to %+v", m, got)
	}
	if p.presses != 0 {
		t.Fatalf("dragging the body reached the stream %d times", p.presses)
	}
	head := bounds(t, tt, "Metrics window bar")
	hx, hy := head.X+40, head.Y+head.H/2
	drag(tt, hx, hy, hx-400, hy+200)
	got := bounds(t, tt, "Metrics")
	if got.X != m.X-400 || got.Y != m.Y+200 {
		t.Fatalf("dragging the head by -400, 200 moved the window from %+v to %+v", m, got)
	}
	head = bounds(t, tt, "Metrics window bar")
	drag(tt, head.X+40, head.Y+10, head.X+40+2000, head.Y+10+2000)
	got = bounds(t, tt, "Metrics")
	if got.X != testWidth-metricsInset-metricsW || got.Y != testHeight-metricsInset-metricsH {
		t.Fatalf("thrown past the corner: at %+v, want held 12 px in", got)
	}
	head = bounds(t, tt, "Metrics window bar")
	drag(tt, head.X+40, head.Y+10, head.X+40-(testWidth-2*metricsInset-metricsW-15), head.Y+10-15)
	got = bounds(t, tt, "Metrics")
	if got.X != metricsInset || got.Y != testHeight-metricsInset-metricsH {
		t.Fatalf("let go 15 px from the bottom-left corner: at %+v, want in it", got)
	}
	if p.presses != 0 {
		t.Fatalf("dragging the window reached the stream %d times", p.presses)
	}
	want := Placement{AnchorX: AnchorStart, AnchorY: AnchorEnd, OffsetX: metricsInset, OffsetY: metricsInset}
	if !f.layout.Metrics || f.layout.MetricsPlace != want {
		t.Fatalf("stored layout %+v", f.layout)
	}
	again, tt2, _ := newStreamTester(t, f)
	tt2.Frame()
	if b := bounds(t, tt2, "Metrics"); b != got {
		t.Fatalf("next stream: window at %+v, want %+v", b, got)
	}
	_ = again
}

// TestMetricsKeepsClearOfDockedEdge: with the button docked left, the
// window stops 28 px short of the left edge.
func TestMetricsKeepsClearOfDockedEdge(t *testing.T) {
	f := streamFake()
	f.layout = OverlayLayout{Placed: true, Dock: DockLeft, DockFrac: 0.5}
	_, tt, _ := newStreamTester(t, f)
	tt.MoveTo(mui.Point{X: 700, Y: 400})
	tt.Frame()
	showMetrics(t, tt)
	head := bounds(t, tt, "Metrics window bar")
	drag(tt, head.X+40, head.Y+10, head.X+40-2000, head.Y+10+300)
	if got := bounds(t, tt, "Metrics"); got.X != metricsKeepOut {
		t.Fatalf("window at %+v, want 28 px from the docked edge", got)
	}
}

func TestMetricsCompactUnder720(t *testing.T) {
	f := streamFake()
	a := NewApp(f)
	a.goos = "windows"
	tt := mui.NewTester(a.View, 1280, 700)
	tt.Frame()
	m := showMetrics(t, tt)
	if m.W != compactW || m.H != compactH {
		t.Fatalf("metrics under 720 px: %+v, want compact", m)
	}
	openMenu(t, tt)
	if !tt.HasText("Compact under a 720 px window") {
		t.Fatalf("the menu's Metrics row does not say so: %q", tt.Texts())
	}
}

// TestMetricsReadings: the five stages with capture and the round trip,
// formatted four times a second, and each degraded state named in words.
func TestMetricsReadings(t *testing.T) {
	f := streamFake()
	f.tel.CaptureMs, f.tel.RTTMs, f.tel.CeilingMbps = 2.9, 0.41, 200
	_, tt, _ := newStreamTester(t, f)
	showMetrics(t, tt)
	for _, s := range []string{"Capture", "2.90", "Encode", "1.50", "Network", "0.70", "Decode", "1.00", "Present", "2.50",
		"0.41", "80.0", "40 % of ceiling", "HEVC · 10-bit · 4:2:0", "RTX 4080 VDD", "LAN direct"} {
		if !tt.HasText(s) && !tt.HasText("drag the bar · "+s) {
			t.Errorf("missing %q", s)
		}
	}
	f.set(func(f *fakeBackend) { f.tel.CaptureMs = 3.5 })
	tt.Frame()
	if tt.HasText("3.50") {
		t.Fatal("reading changed before the 4 Hz tick")
	}
	tt.Advance(textEvery)
	if !tt.HasText("3.50") {
		t.Fatal("reading did not change on the 4 Hz tick")
	}

	f.set(func(f *fakeBackend) {
		f.tel.PathKind = discovery.PathTailscaleDERP
		f.tel.TotalMs = 30
		f.tel.LossPct = 1.2
	})
	tt.Advance(textEvery)
	if !tt.HasText("DERP relay") || !tt.HasText("late") {
		t.Fatalf("relay and late not named: %q", tt.Texts())
	}
	snapshot(t, tt, "metrics-degraded")
	f.set(func(f *fakeBackend) { f.tel.FramesDropped = 3 })
	tt.Advance(textEvery)
	if !tt.HasText("dropping") || tt.HasText("late") {
		t.Fatalf("dropping not named over late: %q", tt.Texts())
	}
	tt.Advance(1500 * time.Millisecond)
	if tt.HasText("dropping") {
		t.Fatal("dropping still named a second after the last drop")
	}
}

func TestReadMetricsSignals(t *testing.T) {
	tel := sampleTelemetry()
	tel.Profile = &defaults.ResolvedProfile{FPS: 120, FEC: defaults.FECProfile{Adaptive: true, MinParityPercent: 10}}
	if r := readMetrics(tel, false); r.late || r.lossy || r.fecRaised {
		t.Fatalf("healthy stream: %+v", r)
	}
	tel.TotalMs, tel.LossPct, tel.FECPct = 16.8, 0.6, 25
	r := readMetrics(tel, false)
	if !r.late || !r.lossy || !r.fecRaised {
		t.Fatalf("late, lossy, raised FEC: %+v", r)
	}
	if col, name := r.figureColor(); name != "late" || col == (style.Color{}) {
		t.Fatalf("figure %v %q", col, name)
	}
	tel.TotalMs = 16.6
	if readMetrics(tel, false).late {
		t.Fatal("16.6 ms at 120 fps is within two frames")
	}
}

func TestSparklineAllocatesNothing(t *testing.T) {
	var w metricsWindow
	for k := range sparkLen {
		for i := range w.samples {
			w.samples[i][k] = float32(k % 7)
		}
	}
	w.n = sparkLen
	r := mui.Rect{W: 54, H: 12}
	w.sparkPath(r, 0)
	if n := testing.AllocsPerRun(100, func() { w.sparkPath(r, 0) }); n != 0 {
		t.Fatalf("sparkline allocates %.1f times a draw", n)
	}
}

// TestMetricsCompactFitsEveryPath: in the compact bar, every figure and
// label sits inside the window, in order and clear of its neighbours, for
// each path and for the widest readings; the expand button works on each.
func TestMetricsCompactFitsEveryPath(t *testing.T) {
	paths := []discovery.PathKind{discovery.PathLANDirect, discovery.PathTailscaleDirect, discovery.PathTailscaleDERP, discovery.PathKind(99)}
	for _, k := range paths {
		f := streamFake()
		f.tel.PathKind, f.tel.TotalMs, f.tel.FPS = k, 124.5, 240
		_, tt, _ := newStreamTester(t, f)
		showMetrics(t, tt)
		click(t, tt, "Compact metrics")
		win := bounds(t, tt, "Metrics")
		if win.W != compactW || win.H != compactH {
			t.Fatalf("path %v: compact window %+v, want %v x %v", k, win, compactW, compactH)
		}
		route := pathShort(k)
		names := []string{"124.5", "ms", "240", "fps", route, "Expand metrics"}
		var prev mui.Rect
		for i, n := range names {
			r, ok := tt.Find(n)
			if !ok {
				t.Fatalf("path %v: no %q in %q", k, n, tt.Texts())
			}
			t.Logf("path %v %-14q x=%.1f..%.1f y=%.1f h=%.1f (window %.1f..%.1f)", k, n, r.X, r.X+r.W, r.Y, r.H, win.X, win.X+win.W)
			if r.X < win.X || r.X+r.W > win.X+win.W || r.Y < win.Y || r.Y+r.H > win.Y+win.H {
				t.Errorf("path %v: %q at %+v leaves the window %+v", k, n, r, win)
			}
			if i > 0 && r.X < prev.X+prev.W {
				t.Errorf("path %v: %q at %+v overlaps the one before at %+v", k, n, r, prev)
			}
			prev = r
		}
		x, _ := tt.Find("Expand metrics")
		if win.X+win.W-(x.X+x.W) < 6 {
			t.Errorf("path %v: expand button %.1f px from the right edge", k, win.X+win.W-(x.X+x.W))
		}
		click(t, tt, "Expand metrics")
		if e := bounds(t, tt, "Metrics"); e.W != metricsW || e.H != metricsH {
			t.Errorf("path %v: expand left the window at %+v", k, e)
		}
	}
}

func within(r, o mui.Rect) bool {
	return r.X >= o.X && r.Y >= o.Y && r.X+r.W <= o.X+o.W && r.Y+r.H <= o.Y+o.H
}

// TestMetricsHeadKeepsBadgeOnLongHostname: a 63-character host name gives
// way alone; the route badge keeps its width and both buttons stay whole
// and clickable.
func TestMetricsHeadKeepsBadgeOnLongHostname(t *testing.T) {
	for _, k := range []discovery.PathKind{discovery.PathTailscaleDirect, discovery.PathTailscaleDERP} {
		badge := func(host string) mui.Rect {
			f := streamFake()
			f.tel.PathKind, f.tel.HostName = k, host
			_, tt, _ := newStreamTester(t, f)
			showMetrics(t, tt)
			head, win := bounds(t, tt, "Metrics window bar"), bounds(t, tt, "Metrics")
			for _, n := range []string{"Compact metrics", "Close metrics"} {
				if r := bounds(t, tt, n); !within(r, head) || !within(r, win) || r.W != 20 {
					t.Errorf("path %v host %q: %q at %+v leaves the head %+v", k, host, n, r, head)
				}
			}
			b := bounds(t, tt, pathLabel(k))
			if !within(b, head) {
				t.Errorf("path %v host %q: badge %+v leaves the head", k, host, b)
			}
			click(t, tt, "Compact metrics")
			if c := bounds(t, tt, "Metrics"); c.W != compactW {
				t.Errorf("path %v host %q: Compact metrics did not compact: %+v", k, host, c)
			}
			return b
		}
		short := badge("bigboi")
		for _, host := range []string{strings.Repeat("a", 63), strings.Repeat("host.", 12) + "tail1234.ts.net"} {
			if long := badge(host); long.W != short.W {
				t.Errorf("path %v host %q: badge width %.1f, want %.1f", k, host, long.W, short.W)
			}
		}
		f := streamFake()
		f.tel.PathKind, f.tel.HostName = k, strings.Repeat("a", 63)
		_, tt, _ := newStreamTester(t, f)
		showMetrics(t, tt)
		click(t, tt, "Close metrics")
		if shows(tt, "Metrics") {
			t.Errorf("path %v: Close metrics left the window open", k)
		}
	}
}

// TestMetricsCompactHoldsStillAt4Hz: the readouts and the route label keep
// their x as the figures change.
func TestMetricsCompactHoldsStillAt4Hz(t *testing.T) {
	f := streamFake()
	f.tel.PathKind, f.tel.TotalMs, f.tel.FPS = discovery.PathTailscaleDirect, 8.4, 60
	_, tt, _ := newStreamTester(t, f)
	showMetrics(t, tt)
	click(t, tt, "Compact metrics")
	xs := func() [4]float32 {
		var o [4]float32
		for i, n := range []string{"ms", "fps", "Tailscale", "Expand metrics"} {
			r, ok := tt.Find(n)
			if !ok {
				t.Fatalf("no %q in %q", n, tt.Texts())
			}
			o[i] = r.X
		}
		return o
	}
	before := xs()
	f.set(func(f *fakeBackend) { f.tel.TotalMs, f.tel.FPS = 124.5, 240 })
	tt.Advance(textEvery)
	if !tt.HasText("124.5") || !tt.HasText("240") {
		t.Fatalf("readings did not change: %q", tt.Texts())
	}
	if after := xs(); after != before {
		t.Fatalf("x moved at the 4 Hz tick: %v then %v", before, after)
	}
}

// TestMetricsCompactStallStaysInSlot: a stall of a second or ten never
// leaves the latency slot or touches the expand button.
func TestMetricsCompactStallStaysInSlot(t *testing.T) {
	for _, ms := range []float64{999.9, 1000, 10000, 123456.7} {
		f := streamFake()
		f.tel.PathKind, f.tel.TotalMs, f.tel.FPS = discovery.PathTailscaleDirect, ms, 240
		_, tt, _ := newStreamTester(t, f)
		showMetrics(t, tt)
		click(t, tt, "Compact metrics")
		win := bounds(t, tt, "Metrics")
		var prev mui.Rect
		for i, n := range []string{"ms", "240", "fps", "Tailscale", "Expand metrics"} {
			r, ok := tt.Find(n)
			if !ok {
				t.Fatalf("%v ms: no %q in %q", ms, n, tt.Texts())
			}
			if !within(r, win) {
				t.Errorf("%v ms: %q at %+v leaves %+v", ms, n, r, win)
			}
			if i > 0 && r.X < prev.X+prev.W {
				t.Errorf("%v ms: %q at %+v overlaps %+v", ms, n, r, prev)
			}
			prev = r
		}
		if ms >= 1000 && !tt.HasText("999+") {
			t.Errorf("%v ms: want 999+ in %q", ms, tt.Texts())
		}
		click(t, tt, "Expand metrics")
		if e := bounds(t, tt, "Metrics"); e.W != metricsW {
			t.Errorf("%v ms: expand left %+v", ms, e)
		}
	}
}

// TestMetricsCompactNeverEllipsizes: each compact readout keeps its
// natural width, as this platform's text engine shapes it, never one
// clipped to a slot; the widest figures are checked on every path.
func TestMetricsCompactNeverEllipsizes(t *testing.T) {
	natural := func(s string, size float32, weight int) float32 {
		var w float32
		for _, g := range mui.Shape(s, mui.Font{Family: theme.FontMono, Size: size, Weight: weight}) {
			w = max(w, g.X+g.Advance)
		}
		return w
	}
	for _, k := range []discovery.PathKind{discovery.PathLANDirect, discovery.PathTailscaleDirect, discovery.PathTailscaleDERP, discovery.PathKind(99)} {
		for _, ms := range []float64{8.4, 124.5, 999.9, 10000} {
			f := streamFake()
			f.tel.PathKind, f.tel.TotalMs, f.tel.FPS = k, ms, 240
			a, tt, _ := newStreamTester(t, f)
			showMetrics(t, tt)
			click(t, tt, "Compact metrics")
			tt.Frame()
			snapshot(t, tt, fmt.Sprintf("metrics-compact-%v-%v", k, ms))
			num := a.ovl.metrics.text.compactTotal()
			for _, c := range []struct {
				text   string
				size   float32
				weight int
			}{{num, 15, 500}, {"ms", theme.TextMicro, 400}, {"240", theme.TextCaption, 400}, {"fps", theme.TextMicro, 400}, {pathShort(k), theme.TextMicro, 400}} {
				r, ok := tt.Find(c.text)
				if !ok {
					t.Fatalf("path %v %v ms: no %q in %q", k, ms, c.text, tt.Texts())
				}
				want := natural(c.text, c.size, c.weight)
				if want <= 0 {
					t.Fatalf("path %v %v ms: %q shapes to no width", k, ms, c.text)
				}
				if r.W < want-0.01 {
					t.Errorf("path %v %v ms: %q is %.2f px wide, natural width is %.2f (clipped)", k, ms, c.text, r.W, want)
				}
			}
		}
	}
}
