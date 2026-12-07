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

// knob is one stream override: its row, its choices, auto first, and the
// UserOverrides field it sets.
type knob struct {
	id, title, desc string
	values, labels  []string
	field           func(o *defaults.UserOverrides) *string
}

var (
	knobCodec = knob{id: "codec", title: "Codec", desc: "Auto picks for the GPUs and the route. PyroWave is for wired LANs.",
		values: []string{"auto", "pyrowave", "hevc", "av1", "h264"}, labels: []string{"Auto", "PyroWave", "HEVC", "AV1", "H.264"},
		field: func(o *defaults.UserOverrides) *string { return (*string)(&o.Codec) }}
	knobChroma = knob{id: "chroma", title: "Chroma", desc: "4:4:4 keeps text and UI sharp. NVENC and oneVPL encode it; AMF and Apple Silicon encode 4:2:0.",
		values: []string{"auto", "420", "444"}, labels: []string{"Auto", "4:2:0", "4:4:4"},
		field: func(o *defaults.UserOverrides) *string { return (*string)(&o.Chroma) }}
	knobBitDepth = knob{id: "bitDepth", title: "Bit depth", desc: "10-bit removes banding in gradients.",
		values: []string{"auto", "8", "10"}, labels: []string{"Auto", "8-bit", "10-bit"},
		field: func(o *defaults.UserOverrides) *string { return (*string)(&o.BitDepth) }}
	knobResolution = knob{id: "resolution", title: "Resolution", desc: "Auto streams the host's screen, or this screen's size on a virtual display. Other sizes need one.",
		values: []string{"auto", "1080p", "1440p", "4k", "custom"}, labels: []string{"Auto", "1080p", "1440p", "4K", "Custom"},
		field: func(o *defaults.UserOverrides) *string { return (*string)(&o.Resolution) }}
	knobFPS = knob{id: "fps", title: "Frame rate", desc: "Auto follows the refresh rate of this screen and the host's.",
		values: []string{"auto", "60", "120", "144", "240"}, labels: []string{"Auto", "60", "120", "144", "240"},
		field: func(o *defaults.UserOverrides) *string { return (*string)(&o.FPS) }}
	knobVDD = knob{id: "virtualDisplay", title: "Virtual display", desc: "A SudoVDA display on a Windows host, at the stream's size.",
		values: []string{"auto", "on", "off"}, labels: []string{"Auto", "On", "Off"},
		field: func(o *defaults.UserOverrides) *string { return (*string)(&o.VirtualDisplay) }}
	knobSlices = knob{id: "subFrameSlices", title: "Sub-frame slices", desc: "Encode each frame in parts so the first part leaves sooner.",
		values: []string{"auto", "1", "4", "8"}, labels: []string{"Auto", "1", "4", "8"},
		field: func(o *defaults.UserOverrides) *string { return (*string)(&o.SubFrameSlices) }}
	knobSplit = knob{id: "nvenc2EngineSplit", title: "NVENC two-engine split", desc: "Split each frame across two NVENC engines, for 1440p and up or high frame rates.",
		values: []string{"auto", "on", "off"}, labels: []string{"Auto", "On", "Off"},
		field: func(o *defaults.UserOverrides) *string { return (*string)(&o.NVENC2EngineSplit) }}
	knobDirect = knob{id: "metalDirectDisplay", title: "Direct to display", desc: "In full screen on macOS, the video skips the compositor while the stream controls are closed.",
		values: []string{"auto", "on", "off"}, labels: []string{"Auto", "On", "Off"},
		field: func(o *defaults.UserOverrides) *string { return (*string)(&o.MetalDirectDisplay) }}
	knobVSync = knob{id: "vsyncMode", title: "VSync", desc: "On shows one frame a refresh, in step with the display: smoother, up to a refresh slower. Off shows each frame at once. Auto is off on the LAN.",
		values: []string{"auto", "off", "on"}, labels: []string{"Auto", "Off", "On"},
		field: func(o *defaults.UserOverrides) *string { return (*string)(&o.VSyncMode) }}
	knobHDR = knob{id: "hdr10", title: "HDR10 output", desc: "Auto streams 10-bit BT.2020 PQ when the host desktop and this display are both in HDR.",
		values: []string{"auto", "off"}, labels: []string{"Auto", "Off"},
		field: func(o *defaults.UserOverrides) *string { return (*string)(&o.HDR10) }}
	knobRoute = knob{id: "routePolicy", title: "Route", desc: "Auto uses the LAN when it reaches the host, and Tailscale when not.",
		values: []string{"auto", "lan", "tailscale"}, labels: []string{"Auto", "LAN", "Tailscale"},
		field: func(o *defaults.UserOverrides) *string { return (*string)(&o.RoutePolicy) }}

	allKnobs = []knob{knobCodec, knobChroma, knobBitDepth, knobResolution, knobFPS, knobVDD, knobSlices, knobSplit, knobDirect, knobVSync, knobHDR, knobRoute}
)

const (
	// manualBitrateMbps is where Manual starts; the slider spans
	// minBitrateMbps to maxManualBitrateMbps.
	manualBitrateMbps    = 100
	maxManualBitrateMbps = 1000
	// customWidth and customHeight are where Custom starts.
	customWidth, customHeight = 1920, 1080
)

// overrideScope is what the overrides being edited apply to: every host,
// or one.
type overrideScope struct {
	hostID, name string
}

func (s overrideScope) all() bool { return s.hostID == "" }

// overrideEdit edits one scope's overrides: o reads them, following the
// backend, and update writes them, from a handler. base is what the
// scope's auto knobs follow: nil for every host.
type overrideEdit struct {
	a     *App
	scope func() overrideScope
	// policy is what the scope's host forces, while it streams: a knob it
	// sets shows as Set by host. nil, or a nil result, forces nothing.
	policy func() *defaults.UserOverrides
}

func (a *App) editOverrides(scope func() overrideScope) *overrideEdit {
	return &overrideEdit{a: a, scope: scope}
}

// o is the scope's overrides now. Bindings read it.
func (e *overrideEdit) o() defaults.UserOverrides {
	e.a.tracks()
	return e.a.backend.Overrides(e.scope().hostID).Normalize()
}

// base is what the scope's auto knobs follow: nil for every host.
func (e *overrideEdit) base() *defaults.UserOverrides {
	if e.scope().all() {
		return nil
	}
	e.a.tracks()
	g := e.a.backend.Overrides("").Normalize()
	return &g
}

func (e *overrideEdit) hostPolicy() *defaults.UserOverrides {
	if e.policy == nil {
		return nil
	}
	return e.policy()
}

// update changes the scope's overrides with fn and stores them if fn
// changed them, keeping the error for the top of Settings. Handlers only.
func (e *overrideEdit) update(fn func(o *defaults.UserOverrides)) {
	hostID := mui.Untrack(e.scope).hostID
	before := e.a.backend.Overrides(hostID).Normalize()
	o := before
	fn(&o)
	if o == before {
		return
	}
	msg := ""
	if err := e.a.backend.SaveOverrides(hostID, o); err != nil {
		msg = err.Error()
	}
	e.a.mu.Lock()
	e.a.settingsErr = msg
	e.a.mu.Unlock()
	e.a.bump()
}

// resetToAuto makes every knob of the edit's scope auto. Handlers only.
func (e *overrideEdit) resetToAuto() {
	e.update(func(o *defaults.UserOverrides) { *o = defaults.UserOverrides{}.Normalize() })
}

func (e *overrideEdit) isAuto() bool { return e.o() == defaults.UserOverrides{}.Normalize() }

// value is knob k's value in the scope now.
func (e *overrideEdit) value(k knob) string {
	o := e.o()
	return *k.field(&o)
}

// set sets knob k in the scope. Handlers only.
func (e *overrideEdit) set(k knob, v string) {
	e.update(func(o *defaults.UserOverrides) { *k.field(o) = v })
}

// inherited is the description of a knob left on auto in one host's scope
// while every host's sets it.
func (e *overrideEdit) inherited(k knob) string {
	base := e.base()
	if base == nil || e.value(k) != defaults.Auto {
		return ""
	}
	v := *k.field(base)
	if v == defaults.Auto {
		return ""
	}
	return "Auto follows all hosts: " + k.labels[indexOf(k.values, v)]
}

// inheritedBitrate is inherited for the bitrate, which is not a knob.
func (e *overrideEdit) inheritedBitrate() string {
	base := e.base()
	if base == nil || e.o().BitrateMbps != 0 || base.BitrateMbps <= 0 {
		return ""
	}
	return fmt.Sprintf("Auto follows all hosts: %d Mbps", base.BitrateMbps)
}

// knobControl is the knob's segmented control.
func (e *overrideEdit) knobControl(k knob) mui.Element {
	return pickFrom(k.title, k.values, k.labels, func() string { return e.value(k) }, func(v string) { e.set(k, v) })
}

// forced is the value the host's policy sets k to, if it sets one.
func (e *overrideEdit) forced(k knob) (string, bool) {
	p := e.hostPolicy()
	if p == nil {
		return "", false
	}
	v := *k.field(p)
	if v == "" || v == defaults.Auto {
		return "", false
	}
	if i := indexOf(k.values, v); i >= 0 {
		return k.labels[i], true
	}
	return v, true
}

// overridden counts the values a host's scope sets for itself, of all it
// could.
func (e *overrideEdit) overridden() (n, of int) {
	o := e.o()
	for _, k := range allKnobs {
		if *k.field(&o) != defaults.Auto {
			n++
		}
	}
	if o.BitrateMbps != 0 {
		n++
	}
	if o.VirtualDisplayGPU != "" {
		n++
	}
	return n, len(allKnobs) + 2
}

// overrides: the scope sets one of ks, or the bitrate with bitrate, for
// itself.
func (e *overrideEdit) overrides(bitrate bool, ks ...knob) bool {
	if e.scope().all() {
		return false
	}
	o := e.o()
	if bitrate && o.BitrateMbps != 0 {
		return true
	}
	for _, k := range ks {
		if *k.field(&o) != defaults.Auto {
			return true
		}
	}
	return false
}

// drafts are text fields that edit a draft and commit it on Enter or when
// the focus leaves, so a value is checked once, not at every key.
type drafts struct {
	err string
}

// field makes a draft field width wide, or as wide as its parent for 0,
// showing value while it is not focused, and hands commit the draft as the
// user commits it.
func (d *drafts) field(name string, value func() string, placeholder string, width float32, commit func(string)) *mui.TextInputElement {
	text := mui.NewSignal(mui.Untrack(value))
	var in *mui.TextInputElement
	in = mui.TextInput(text).Placeholder(placeholder).OnSubmit(func() { commit(text.Peek()) })
	in.Label(name).OnFocus(func(on bool) {
		if !on {
			commit(text.Peek())
			text.Set(mui.Untrack(value))
		}
	}).Style(style.Height(theme.SizeControl), style.Font(theme.FontMono), style.FontSize(12), style.Radius(theme.RadiusSm),
		style.Background(theme.RoleRaised), style.BorderWidth(1), style.BorderColor(theme.RoleControlEdge))
	if width > 0 {
		in.Style(style.Width(width))
	} else {
		in.Style(style.Width(style.Fill))
	}
	mui.Watch(value, func(v, _ string) {
		if !in.Focused() {
			text.Set(v)
		}
	})
	return in
}

// size parses a custom size draft: an even number in [lo, hi], or old with
// the reason kept in err.
func (d *drafts) size(s string, old, lo, hi int) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < lo || n > hi || n%2 != 0 {
		d.err = fmt.Sprintf("%q is not an even size from %d to %d", s, lo, hi)
		return old
	}
	d.err = ""
	return n
}

func codecName(c defaults.Codec) string {
	switch c {
	case defaults.CodecH264:
		return "H.264"
	case defaults.CodecHEVC:
		return "HEVC"
	case defaults.CodecAV1:
		return "AV1"
	case defaults.CodecPyroWave:
		return "PyroWave"
	}
	return "Unknown"
}

// shortGPU drops the vendor's brand words: "NVIDIA GeForce RTX 4080" is
// "RTX 4080".
func shortGPU(name string) string {
	for _, p := range []string{"NVIDIA ", "GeForce ", "AMD ", "Radeon(TM) ", "Intel(R) ", "Apple "} {
		name = strings.TrimPrefix(name, p)
	}
	return strings.TrimSpace(name)
}
