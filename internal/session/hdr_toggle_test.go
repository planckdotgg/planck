package session

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/planckdotgg/planck/pkg/audio"
	"github.com/planckdotgg/planck/pkg/capture"
	"github.com/planckdotgg/planck/pkg/decode"
	"github.com/planckdotgg/planck/pkg/defaults"
	"github.com/planckdotgg/planck/pkg/encode"
	"github.com/planckdotgg/planck/pkg/gpu"
	"github.com/planckdotgg/planck/pkg/transport"
)

// toggleSource is a desktop whose HDR the user turns on and off, as DXGI
// duplication sees it: the switch loses access, and after Recover the
// frames come FP16 (HDR) or BGRA8 (SDR) and say which. Convert stands in
// for the GPU conversion.
type toggleSource struct {
	w, h, fps int
	next      int64

	mu        sync.Mutex
	hdr, lost bool
	recovers  int
	converted map[[2]bool]int // [frame HDR, pq] -> count
}

func newToggleSource(w, h, fps int) *toggleSource {
	return &toggleSource{w: w, h: h, fps: fps, converted: map[[2]bool]int{}}
}

func (s *toggleSource) Next(time.Duration) (capture.Frame, error) {
	if s.next == 0 {
		s.next = transport.Mono()
	}
	transport.SleepUntilMono(s.next)
	s.next += int64(time.Second) / int64(s.fps)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lost {
		return capture.Frame{}, capture.ErrAccessLost
	}
	f := capture.Frame{Width: s.w, Height: s.h, Format: capture.FormatBGRA8}
	if s.hdr {
		f.Format, f.HDR = capture.FormatRGBA16F, true
	}
	return f, nil
}

func (s *toggleSource) Recover(time.Duration, time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lost = false
	s.recovers++
	return nil
}

func (s *toggleSource) LiveHDR() bool { return true }

func (s *toggleSource) Convert(f capture.Frame, pq bool) (capture.Frame, error) {
	s.mu.Lock()
	s.converted[[2]bool{f.HDR, pq}]++
	s.mu.Unlock()
	f.Format = capture.FormatBGRA8
	if pq {
		f.Format = capture.FormatRGB10A2
	}
	return f, nil
}

// setHDR turns the desktop's HDR on or off, which loses duplication.
func (s *toggleSource) setHDR(on bool) {
	s.mu.Lock()
	s.hdr, s.lost = on, true
	s.mu.Unlock()
}

func (s *toggleSource) count(frameHDR, pq bool) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.converted[[2]bool{frameHDR, pq}]
}

func (s *toggleSource) Release() error { return nil }
func (s *toggleSource) Close() error   { return nil }

// keyLog records each encoder's config and whether its first picture was
// a keyframe.
type keyLog struct {
	mu    sync.Mutex
	cfgs  []encode.Config
	first []bool
}

type keyEncoder struct {
	l *keyLog
	i int
	n uint32
}

func (l *keyLog) open(cfg encode.Config, _ ...gpu.Device) (encode.Encoder, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.cfgs = append(l.cfgs, cfg)
	l.first = append(l.first, false)
	return &keyEncoder{l: l, i: len(l.cfgs) - 1}, nil
}

func (e *keyEncoder) Caps() encode.Caps { return encode.Caps{} }
func (e *keyEncoder) Encode(_ capture.Frame, key bool, dst []byte) (encode.Packet, error) {
	if e.n == 0 {
		e.l.mu.Lock()
		e.l.first[e.i] = key
		e.l.mu.Unlock()
	}
	pkt := encode.Packet{Data: frameBytes(dst, e.n, key), Keyframe: key, PTS: int64(e.n)}
	e.n++
	return pkt, nil
}
func (e *keyEncoder) SetBitrate(int) error { return nil }
func (e *keyEncoder) Close() error         { return nil }

func (l *keyLog) snapshot() ([]encode.Config, []bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]encode.Config(nil), l.cfgs...), append([]bool(nil), l.first...)
}

type toggleHost struct {
	h     *Host
	encs  *keyLog
	mu    sync.Mutex
	src   *toggleSource
	pipes []VideoParams
}

func startToggleHost(t *testing.T) *toggleHost {
	t.Helper()
	th := &toggleHost{encs: &keyLog{}}
	h, err := NewHost(HostConfig{
		ConfigDir: t.TempDir(), Name: "toggle-host", ListenAddr: "127.0.0.1:0", DiscoveryAddr: "off",
		NoTailscale: true, NoAudio: true, Capabilities: twoDisplayCaps(false), Logf: t.Logf,
		OpenVideo: func(p VideoParams) (VideoPipe, error) {
			th.mu.Lock()
			defer th.mu.Unlock()
			th.pipes = append(th.pipes, p)
			th.src = newToggleSource(p.Width, p.Height, p.FPS)
			return &sourcePipe{src: th.src, params: p, openEnc: th.encs.open, info: VideoInfo{Width: p.Width, Height: p.Height, FPS: p.FPS, Source: "toggle"}}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Stop)
	th.h = h
	return th
}

func (th *toggleHost) source() *toggleSource {
	th.mu.Lock()
	defer th.mu.Unlock()
	return th.src
}

// connectToggle connects a client to the host's SDR display1 and returns
// it with its sinks and the stream epochs it switched to.
func connectToggle(t *testing.T, th *toggleHost, caps defaults.ClientCapabilities) (*Client, *hdrSinks, func() []string) {
	t.Helper()
	sinks := &hdrSinks{}
	var mu sync.Mutex
	var streams []string
	c, err := NewClient(ClientConfig{
		ConfigDir: t.TempDir(), Name: "toggle-client", PIN: th.h.PIN(), NoAudio: true,
		Overrides:    defaults.UserOverrides{Display: display1, Codec: "hevc"},
		Capabilities: func() defaults.ClientCapabilities { return caps },
		OpenSink:     sinks.opener, OpenAudioPlayer: func() (audio.Player, error) { return &fakePlayer{}, nil },
		Tailscale: noTailscale{}, ViewSize: func() (int, int) { return 1600, 900 },
		Logf: func(f string, a ...any) {
			line := fmt.Sprintf(f, a...)
			if i := strings.Index(line, "(stream "); i >= 0 && strings.Contains(line, "the host streams") {
				mu.Lock()
				streams = append(streams, line[i:])
				mu.Unlock()
			}
			t.Log(line)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Disconnect)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := c.Connect(ctx, Target{Addr: th.h.Addr().String()}); err != nil {
		t.Fatal(err)
	}
	return c, sinks, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), streams...)
	}
}

// TestHDRToggleMidStream: the user turns Windows HDR on and off during a
// stream to an HDR client. Each switch loses duplication; the pipe
// recovers in place and the stream follows: HDR10 on when the desktop is
// in HDR, SDR when it leaves, each a new stream epoch with a keyframe.
// The session never fails and the pipeline never reopens.
func TestHDRToggleMidStream(t *testing.T) {
	th := startToggleHost(t)
	caps := testClientCaps()
	caps.Display.HDR, caps.PresentHDR10 = true, true
	c, sinks, streams := connectToggle(t, th, caps)

	waitFor(t, "SDR frames", func() bool { return sinks.units(false) >= 5 })
	th.mu.Lock()
	p := th.pipes[0]
	th.mu.Unlock()
	if !p.HDR10 || !p.Chroma.TenBit() {
		t.Fatalf("pipeline %+v, want 10-bit with HDR10 allowed on the SDR desktop", p)
	}
	if prof := c.Stats().Profile; prof == nil || prof.HDR10 || !prof.HDR10Allowed || prof.BitDepth != 10 {
		t.Fatalf("client profile %+v, want SDR with HDR10 allowed", prof)
	}

	src := th.source()
	src.setHDR(true)
	waitFor(t, "HDR10 frames", func() bool { return sinks.units(true) >= 5 })
	if prof := c.Stats().Profile; prof == nil || !prof.HDR10 {
		t.Errorf("client profile HDR10 %v after HDR on", prof != nil && prof.HDR10)
	}
	sdrBefore := sinks.units(false)
	src.setHDR(false)
	waitFor(t, "SDR frames again", func() bool { return sinks.units(false) >= sdrBefore+5 })

	cfgs, keys := th.encs.snapshot()
	var hdrs []bool
	for i, cfg := range cfgs {
		if len(hdrs) == 0 || hdrs[len(hdrs)-1] != cfg.HDR10 {
			hdrs = append(hdrs, cfg.HDR10)
		}
		if !keys[i] && i < len(cfgs)-1 {
			t.Errorf("encoder %d (%+v) did not start on a keyframe", i, cfg)
		}
		if cfg.HDR10 && cfg.Source != capture.FormatRGB10A2 || !cfg.HDR10 && cfg.Source != capture.FormatBGRA8 {
			t.Errorf("encoder %d: HDR10 %v from %s", i, cfg.HDR10, cfg.Source)
		}
	}
	if fmt.Sprint(hdrs) != "[false true false]" {
		t.Errorf("encoders went HDR10 %v, want [false true false]", hdrs)
	}
	if got := streams(); len(got) < 2 {
		t.Errorf("client switched streams %v, want one for HDR on and one for HDR off", got)
	}
	if src.count(true, true) == 0 {
		t.Error("no HDR frame was converted to PQ")
	}
	th.mu.Lock()
	pipes := len(th.pipes)
	th.mu.Unlock()
	if pipes != 1 {
		t.Errorf("%d pipelines opened, want the first one recovered in place", pipes)
	}
	if e := th.h.Stats().LastError; e != "" {
		t.Errorf("host error %q", e)
	}
}

// TestHDRToggleSDRClient: a client that cannot show HDR stays SDR while
// the host desktop goes HDR: the frames are tone mapped, the encoder never
// signals HDR10, and the client's sink never opens as PQ.
func TestHDRToggleSDRClient(t *testing.T) {
	th := startToggleHost(t)
	c, sinks, _ := connectToggle(t, th, testClientCaps())
	waitFor(t, "SDR frames", func() bool { return sinks.units(false) >= 5 })
	src := th.source()
	src.setHDR(true)
	waitFor(t, "tone-mapped HDR frames", func() bool { return src.count(true, false) >= 5 })
	n := sinks.units(false)
	waitFor(t, "frames of the HDR desktop", func() bool { return sinks.units(false) >= n+5 })
	cfgs, _ := th.encs.snapshot()
	for i, cfg := range cfgs {
		if cfg.HDR10 || cfg.Source != capture.FormatBGRA8 {
			t.Errorf("encoder %d: HDR10 %v from %s, want SDR BGRA8", i, cfg.HDR10, cfg.Source)
		}
	}
	if u := sinks.units(true); u > 0 {
		t.Errorf("%d frames shown on an HDR10 sink", u)
	}
	if prof := c.Stats().Profile; prof == nil || prof.HDR10 || prof.HDR10Allowed {
		t.Errorf("client profile %+v", prof)
	}
	if src.count(true, true) != 0 {
		t.Error("an HDR frame was converted to PQ for an SDR client")
	}
}

// TestNewSinkForHDRSwitch: an HDR10 change alone reopens the client's
// sink, in both directions; a size change of a non-PyroWave stream does
// not.
func TestNewSinkForHDRSwitch(t *testing.T) {
	sdr := decode.Config{Codec: encode.HEVC, Width: 1920, Height: 1080, FPS: 120, Chroma: encode.P010}
	hdr := sdr
	hdr.HDR10 = true
	if !newSinkFor(sdr, hdr) {
		t.Error("SDR -> HDR10 kept the SDR sink")
	}
	if !newSinkFor(hdr, sdr) {
		t.Error("HDR10 -> SDR kept the HDR10 sink")
	}
	if newSinkFor(hdr, hdr) {
		t.Error("an unchanged HDR10 stream reopened the sink")
	}
	resized := hdr
	resized.Width, resized.Height = 2560, 1440
	if newSinkFor(hdr, resized) {
		t.Error("a resize alone reopened the sink")
	}
}

// TestRepeatLog: a reopen failure that repeats every second logs once, then
// once per repeatEvery with its count; a different message or a delivered
// frame logs again at once.
func TestRepeatLog(t *testing.T) {
	var r repeatLog
	t0 := time.Unix(0, 0)
	logged := 0
	for i := range 60 {
		if _, ok := r.note("video: HRESULT 0x80070005", t0.Add(time.Duration(i)*time.Second)); ok {
			logged++
		}
	}
	if logged != 2 {
		t.Errorf("60 failures a second apart logged %d lines, want 2", logged)
	}
	line, ok := r.note("video: HRESULT 0x80070005", t0.Add(59500*time.Millisecond))
	if ok {
		t.Errorf("logged %q again within repeatEvery", line)
	}
	if _, ok := r.note("video: HRESULT 0x887a0004", t0.Add(61*time.Second)); !ok {
		t.Error("a new failure was not logged")
	}
	r.reset()
	if _, ok := r.note("video: HRESULT 0x80070005", t0.Add(62*time.Second)); !ok {
		t.Error("a failure after a frame was not logged")
	}
	if line, ok := r.note("x", t0); !ok || line != "x" {
		t.Errorf("first note %q %v", line, ok)
	}
	r.note("x", t0.Add(time.Second))
	if line, ok := r.note("x", t0.Add(repeatEvery)); !ok || !strings.Contains(line, "2 times") {
		t.Errorf("summary %q %v", line, ok)
	}
}
