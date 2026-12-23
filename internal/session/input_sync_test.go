package session

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/planckdotgg/planck/pkg/config"
	"github.com/planckdotgg/planck/pkg/gamepad"
	"github.com/planckdotgg/planck/pkg/input"
	"github.com/planckdotgg/planck/pkg/transport"
	"github.com/planckdotgg/planck/pkg/wire"
)

func TestReliableReleaseBarrier(t *testing.T) {
	inj := newPadInjector()
	h := startPadHost(t, config.DefaultGamepadConfig(), inj)
	c := connectPadClient(t, h, nil)
	waitFor(t, "host stream", func() bool { return h.current() != nil })
	from := h.current().sess
	// Only the down edges arrive. The client is already empty at the next barrier.
	key := wire.Input{Seq: 1, Type: wire.InputKey, Code: input.KeyW, Down: true}
	button := wire.Input{Seq: 2, Type: wire.InputMouseButton, Button: uint8(input.ButtonLeft), Down: true}
	h.onInput(from, key)
	h.onInput(from, button)
	c.conn.inputSeq.Store(4)
	c.SyncInput()
	waitFor(t, "key and button releases", func() bool { return len(inj.events()) == 4 })
	if got := inj.events(); len(got) != 4 || got[2].Button.Pressed || got[3].Key.Pressed {
		t.Fatalf("missing releases: %+v", got)
	}
	h.onInput(from, key)
	h.onInput(from, button)
	if got := inj.events(); len(got) != 4 {
		t.Fatal("stale presses injected", got)
	}
}

func TestUnplugRepeatsNeutral(t *testing.T) {
	src := newFakePads(1)
	src.set(10, func(r *gamepad.RawState) { r.Buttons[2] = true })
	p := NewGamepadPump(func() (GamepadSource, error) { return src, nil }, nil, t.Logf)
	t.Cleanup(p.Close)
	rec := &recordSends{}
	p.Attach(rec.send)
	p.Rumble(wire.Rumble{Low: 65535})
	waitFor(t, "rumble", func() bool { return src.lastRumble()[1] > 0 })
	src.unplug(10)
	waitFor(t, "neutral rumble", func() bool { return src.lastRumble() == [3]int{10, 0, 0} })
	n := 0
	for _, g := range rec.all() {
		if g == (input.GamepadState{}) {
			n++
		}
	}
	if n < 3 || src.lastRumble() != [3]int{10, 0, 0} {
		t.Fatal(n, src.lastRumble())
	}
}

func TestStallNoticeRecovery(t *testing.T) {
	h := startRouteHost(t)
	r := newRouteClient(t, t.TempDir(), RouteConfig{StallTimeout: 5 * time.Second})
	var paused, shown atomic.Bool
	paused.Store(true)
	r.client.activity = func(s *transport.Session) uint64 {
		if paused.Load() {
			return 0
		}
		return s.Stats().PacketsReceived
	}
	r.client.cfg.OnReconnecting = shown.Store
	if err := connect(t, r, h.Addr().String()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "stall notice", shown.Load)
	paused.Store(false)
	waitFor(t, "resumed", func() bool { return !shown.Load() })
}

func TestPeriodicSnapshotRepairsMissingPress(t *testing.T) {
	inj := newPadInjector()
	h := startPadHost(t, config.DefaultGamepadConfig(), inj)
	c := connectPadClient(t, h, nil)
	cc := c.conn
	// Model a press whose datagram never made it to the host.
	cc.inputMu.Lock()
	cc.inputState.Keys = []uint16{input.KeyW}
	cc.inputMu.Unlock()
	waitFor(t, "periodic key press", func() bool { return len(inj.events()) > 0 })
	if err := c.SendInput(input.Event{Type: input.TypeKey, Key: input.KeyEvent{Usage: input.KeyW}}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "release-to-empty barrier", func() bool {
		h.injMu.Lock()
		defer h.injMu.Unlock()
		return !h.held.KeyDown(input.KeyW) && h.inputOrder.barrier.seq >= 3
	})
	if got := inj.events(); len(got) != 2 || !got[0].Key.Pressed || got[1].Key.Pressed {
		t.Fatal(got)
	}
}

func TestSnapshotOrder(t *testing.T) {
	inj := newPadInjector()
	h := startPadHost(t, config.DefaultGamepadConfig(), inj)
	connectPadClient(t, h, nil)
	waitFor(t, "host stream", func() bool { return h.current() != nil })
	from := h.current().sess
	h.onInput(from, wire.Input{Seq: 11, Type: wire.InputKey, Code: input.KeyW, Down: true})
	h.reconcileInput(from, &wire.InputState{Seq: 10, Buttons: 1 << input.ButtonLeft})
	h.reconcileInput(from, &wire.InputState{Seq: 9})
	h.onInput(from, wire.Input{Seq: 10, Type: wire.InputMouseButton, Button: uint8(input.ButtonLeft)})
	if got := inj.events(); len(got) != 2 || !got[0].Key.Pressed || !got[1].Button.Pressed {
		t.Fatal(got)
	}
}

func TestMissingHeldSnapshotsReleaseKeys(t *testing.T) {
	inj := newPadInjector()
	h := startPadHost(t, config.DefaultGamepadConfig(), inj)
	connectPadClient(t, h, nil)
	waitFor(t, "host stream", func() bool { return h.current() != nil })
	from := h.current().sess
	h.onInput(from, wire.Input{Seq: 1, Type: wire.InputKey, Code: input.KeyW, Down: true})
	waitFor(t, "watchdog release", func() bool { return len(inj.events()) >= 2 })
	if got := inj.events(); len(got) != 2 || got[1].Key.Pressed || got[1].Key.Usage != input.KeyW {
		t.Fatal(got)
	}
}
